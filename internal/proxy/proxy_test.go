package proxy

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/stats"
	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/vault"
)

const (
	key      = "gz_testtesttesttesttesttesttest"
	otherKey = "gz_otherotherotherotherother"
)

// syncBuffer collects log output from concurrent handlers.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type env struct {
	upstream *httptest.Server
	proxy    *httptest.Server
	store    *store.Store
	stats    *stats.Recorder
	logs     *syncBuffer
}

type opt func(*Options)

// setup starts an upstream running up and gozar in front of it. Proxy "svc"
// (key) goes to the upstream; proxy "other" (otherKey) has the domain
// other.test and goes to https://other.example.
func setup(t *testing.T, up http.HandlerFunc, opts ...opt) *env {
	t.Helper()
	e := &env{logs: &syncBuffer{}}
	e.upstream = httptest.NewServer(up)
	t.Cleanup(e.upstream.Close)
	v, _ := vault.New(vault.NewKey())
	dir := t.TempDir()
	var err error
	if e.store, err = store.Open(dir, v); err != nil {
		t.Fatal(err)
	}
	e.stats, _ = stats.Open(dir, v)
	err = e.store.Update(func(st *store.State) error {
		st.Proxies = []store.Proxy{
			{ID: "p1", Name: "svc", Upstream: e.upstream.URL, RedirectHosts: []string{"codeload.example"}},
			{ID: "p2", Name: "other", Upstream: "https://other.example", Domain: "other.test"},
		}
		st.Keys = []store.Key{
			{ID: "k1", ProxyID: "p1", Name: "admin", Hash: v.Hash(store.PurposeKey, []byte(key))},
			{ID: "k2", ProxyID: "p2", Name: "bob", Hash: v.Hash(store.PurposeKey, []byte(otherKey))},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	o := Options{
		Store: e.store, Stats: e.stats, Log: slog.New(slog.NewTextHandler(e.logs, nil)), LogRequests: true,
		Panel: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "panel") }),
	}
	for _, f := range opts {
		f(&o)
	}
	e.proxy = httptest.NewServer(New(o))
	t.Cleanup(e.proxy.Close)
	return e
}

func do(t *testing.T, method, url string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func get(t *testing.T, url string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	return do(t, http.MethodGet, url, hdr)
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// echo answers with what the upstream received.
func echo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	b, _ := io.ReadAll(r.Body)
	var hdr []string
	for k := range r.Header {
		hdr = append(hdr, k)
	}
	io.WriteString(w, r.Method+" "+r.URL.RequestURI()+" host="+r.Host+" body="+string(b)+" headers="+strings.Join(hdr, ","))
}

func TestPathKey(t *testing.T) {
	e := setup(t, echo)
	resp, body := get(t, e.proxy.URL+"/"+key+"/bot123/getMe?x=1", nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(body, "GET /bot123/getMe?x=1 ") {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	if strings.Contains(body, key) {
		t.Fatal("the key reached the upstream")
	}
	_, body = get(t, e.proxy.URL+"/"+key, nil)
	if !strings.HasPrefix(body, "GET / ") {
		t.Fatalf("root: %q", body)
	}
}

func TestHeaderKey(t *testing.T) {
	e := setup(t, echo)
	_, body := get(t, e.proxy.URL+"/v1/models", map[string]string{KeyHeader: key})
	if !strings.HasPrefix(body, "GET /v1/models ") || strings.Contains(body, "X-Gozar-Key") {
		t.Fatalf("%q", body)
	}
}

func TestPanelGetsTheRest(t *testing.T) {
	e := setup(t, echo)
	for _, p := range []string{"/", "/login", "/api/session", "/gz_notarealkeynotarealkey/x", "/" + key[:10]} {
		if _, body := get(t, e.proxy.URL+p, nil); body != "panel" {
			t.Errorf("%s went to %q", p, body)
		}
	}
	// A wrong key in the header is not passed to the panel as a proxy request either.
	if _, body := get(t, e.proxy.URL+"/x", map[string]string{KeyHeader: "gz_wrongwrongwrongwrong"}); body != "panel" {
		t.Errorf("wrong header key: %q", body)
	}
}

func TestProxyDomain(t *testing.T) {
	var reached string
	e := setup(t, echo, func(o *Options) {
		o.Transport = func(p *store.LiveProxy) http.RoundTripper {
			return roundTripFunc(func(r *http.Request) (*http.Response, error) {
				reached = p.Name + " " + r.URL.String()
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}, Request: r}, nil
			})
		}
	})
	host := map[string]string{"Host": "other.test"}
	if resp, body := get(t, e.proxy.URL+"/", host); resp.StatusCode != http.StatusNotFound || body == "panel" {
		t.Fatalf("no key on a proxy domain: %d %q", resp.StatusCode, body)
	}
	if resp, _ := get(t, e.proxy.URL+"/"+key+"/x", host); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("another proxy's key opened this domain: %d", resp.StatusCode)
	}
	if resp, _ := get(t, e.proxy.URL+"/"+otherKey+"/x", host); resp.StatusCode != http.StatusOK || reached != "other https://other.example/x" {
		t.Fatalf("own key: %d, reached %q", resp.StatusCode, reached)
	}
	if resp, _ := get(t, e.proxy.URL+"/y", map[string]string{"Host": "Other.Test.:443", KeyHeader: otherKey}); resp.StatusCode != http.StatusOK || reached != "other https://other.example/y" {
		t.Fatalf("header key on domain: %d, reached %q", resp.StatusCode, reached)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRevokedAndDisabled(t *testing.T) {
	e := setup(t, echo)
	now := time.Now()
	_ = e.store.Update(func(st *store.State) error { st.Key("k1").Revoked = &now; return nil })
	if _, body := get(t, e.proxy.URL+"/"+key+"/x", nil); body != "panel" {
		t.Fatalf("revoked key: %q", body)
	}
	_ = e.store.Update(func(st *store.State) error {
		st.Key("k1").Revoked = nil
		st.Proxy("p1").Disabled = true
		return nil
	})
	if resp, _ := get(t, e.proxy.URL+"/"+key+"/x", nil); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("disabled proxy: %d", resp.StatusCode)
	}
}

func TestRedirectHosts(t *testing.T) {
	var reached string
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", map[string]string{
			"/archive": "https://codeload.example/o/r/zip/main",
			"/foreign": "https://evil.example/x",
		}[r.URL.Path])
		w.WriteHeader(http.StatusFound)
	}, func(o *Options) {
		direct := NewTransport()
		o.Transport = func(*store.LiveProxy) http.RoundTripper {
			return roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "codeload.example" {
					reached = r.URL.String()
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("zip")), Header: http.Header{}, Request: r}, nil
				}
				return direct.RoundTrip(r)
			})
		}
	})
	base := e.proxy.URL + "/" + key
	resp, _ := get(t, base+"/archive", nil)
	if got := resp.Header.Get("Location"); got != base+"/_gozar/codeload.example/o/r/zip/main" {
		t.Fatalf("Location %q", got)
	}
	if resp, body := get(t, base+"/_gozar/codeload.example/o/r/zip/main", nil); resp.StatusCode != http.StatusOK || body != "zip" || reached != "https://codeload.example/o/r/zip/main" {
		t.Fatalf("redirect host: %d %q %q", resp.StatusCode, body, reached)
	}
	if resp, _ := get(t, base+"/_gozar/evil.example/x", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a host that is not allowed was reached: %d", resp.StatusCode)
	}
	resp, _ = get(t, base+"/foreign", nil)
	if got := resp.Header.Get("Location"); got != "https://evil.example/x" {
		t.Fatalf("foreign Location changed: %q", got)
	}
}

func TestLocationRewrite(t *testing.T) {
	var upstreamURL string
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", map[string]string{
			"/same":     upstreamURL + "/next?a=1#frag",
			"/relative": "/login?r=%2F",
			"/plain":    "elsewhere",
		}[r.URL.Path])
		w.WriteHeader(http.StatusFound)
	})
	upstreamURL = e.upstream.URL
	base := e.proxy.URL + "/" + key
	host := strings.TrimPrefix(e.proxy.URL, "http://")
	for p, want := range map[string]string{
		"/same":     base + "/next?a=1#frag",
		"/relative": base + "/login?r=%2F",
		"/plain":    "elsewhere",
	} {
		resp, _ := get(t, base+p, nil)
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("%s: Location %q, want %q", p, got, want)
		}
	}
	resp, _ := get(t, e.proxy.URL+"/same", map[string]string{KeyHeader: key})
	if got := resp.Header.Get("Location"); got != "http://"+host+"/next?a=1#frag" {
		t.Errorf("header mode: %q", got)
	}
	resp, _ = get(t, base+"/same", map[string]string{"X-Forwarded-Proto": "https"})
	if got := resp.Header.Get("Location"); !strings.HasPrefix(got, "https://"+host+"/"+key+"/next") {
		t.Errorf("forwarded proto: %q", got)
	}
}

func TestStripsClientHeaders(t *testing.T) {
	e := setup(t, echo)
	_, body := get(t, e.proxy.URL+"/"+key+"/", map[string]string{
		"X-Forwarded-For":   "5.6.7.8",
		"X-Forwarded-Host":  "a",
		"X-Forwarded-Proto": "https",
		"X-Real-Ip":         "5.6.7.8",
		"Cf-Connecting-Ip":  "5.6.7.8",
		"True-Client-Ip":    "5.6.7.8",
		"Forwarded":         "for=5.6.7.8",
		"Via":               "1.1 cloudflare",
		"Authorization":     "Bearer upstream-token",
	})
	for _, h := range []string{"X-Forwarded", "X-Real-Ip", "Cf-", "True-Client-Ip", "Forwarded", "Via"} {
		if strings.Contains(body, h) {
			t.Errorf("%s reached the upstream: %s", h, body)
		}
	}
	if !strings.Contains(body, "Authorization") {
		t.Error("Authorization for the upstream was dropped")
	}
}

func TestUpstreamWithPath(t *testing.T) {
	e := setup(t, echo)
	_ = e.store.Update(func(st *store.State) error { st.Proxy("p1").Upstream = e.upstream.URL + "/base/v2"; return nil })
	if _, body := get(t, e.proxy.URL+"/"+key+"/users/7", nil); !strings.HasPrefix(body, "GET /base/v2/users/7 ") {
		t.Fatalf("got %q", body)
	}
	if _, body := get(t, e.proxy.URL+"/"+key, nil); !strings.HasPrefix(body, "GET /base/v2 ") {
		t.Fatalf("got %q", body)
	}
}

func TestStatsAndLogs(t *testing.T) {
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bot1:SECRET/bad":
			w.WriteHeader(http.StatusUnauthorized)
		case "/bot1:SECRET/boom":
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	get(t, e.proxy.URL+"/"+key+"/bot1:SECRET/ok", nil)
	get(t, e.proxy.URL+"/"+key+"/bot1:SECRET/bad", nil)
	get(t, e.proxy.URL+"/"+key+"/bot1:SECRET/boom", nil)
	e.upstream.Close()
	if resp, body := get(t, e.proxy.URL+"/"+key+"/bot1:SECRET/down", nil); resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "gozar_error") {
		t.Fatalf("down: %d %q", resp.StatusCode, body)
	}
	p := e.stats.Proxy("p1", time.Now())
	if p.OK != 1 || p.ClientError != 1 || p.Failure != 2 {
		t.Fatalf("stats %+v", p)
	}
	if k := e.stats.Key("k1"); k.Count != 4 {
		t.Fatalf("key count %d", k.Count)
	}
	fails := e.stats.Failures(func(string) bool { return true }, 10)
	if len(fails) != 2 || fails[0].Reason != "connection refused" || !strings.Contains(fails[1].Reason, "Service Unavailable") {
		t.Fatalf("failures %+v", fails)
	}
	var logs string
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if logs = e.logs.String(); strings.Count(logs, "msg=request") >= 4 || time.Now().After(deadline) {
			break
		}
	}
	if !strings.Contains(logs, "proxy=svc") || !strings.Contains(logs, "key=admin") {
		t.Fatalf("log missing fields: %s", logs)
	}
	for _, leak := range []string{"SECRET", key, "getMe", "bot1"} {
		if strings.Contains(logs, leak) {
			t.Fatalf("log leaks %q: %s", leak, logs)
		}
	}
	for _, f := range fails {
		if strings.Contains(f.Reason, "SECRET") || strings.Contains(f.Reason, "127.0.0.1") {
			t.Fatalf("failure reason leaks the URL: %q", f.Reason)
		}
	}
}

func TestStreaming(t *testing.T) {
	release := make(chan struct{})
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release
		io.WriteString(w, "data: second\n\n")
	})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	resp, err := http.Get(e.proxy.URL + "/" + key + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	got := make(chan string, 1)
	go func() {
		line, _ := r.ReadString('\n')
		got <- line
	}()
	select {
	case line := <-got:
		if line != "data: first\n" {
			t.Fatalf("got %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the first event was held back until the response ended")
	}
	close(release)
	rest, _ := io.ReadAll(r)
	if !strings.Contains(string(rest), "data: second") {
		t.Fatalf("rest %q", rest)
	}
}

func TestWebSocketUpgrade(t *testing.T) {
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "websocket" {
			http.Error(w, "no upgrade", http.StatusBadRequest)
			return
		}
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		brw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		brw.Flush()
		line, _ := brw.ReadString('\n')
		brw.WriteString("echo " + line)
		brw.Flush()
	})
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.proxy.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(conn, "GET /"+key+"/ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status %d", resp.StatusCode)
	}
	io.WriteString(conn, "ping\n")
	line, err := br.ReadString('\n')
	if err != nil || line != "echo ping\n" {
		t.Fatalf("got %q, %v", line, err)
	}
}

func TestBodyLimit(t *testing.T) {
	e := setup(t, echo, func(o *Options) { o.MaxBody = 1 << 20 })
	big := bytes.Repeat([]byte("a"), 2<<20)
	for name, body := range map[string]io.Reader{"known length": bytes.NewReader(big), "chunked": io.MultiReader(bytes.NewReader(big))} {
		resp, err := http.Post(e.proxy.URL+"/"+key+"/upload", "application/octet-stream", body)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s: %d", name, resp.StatusCode)
		}
	}
	resp, err := http.Post(e.proxy.URL+"/"+key+"/upload", "application/octet-stream", bytes.NewReader(big[:1<<19]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("small: %d", resp.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	e := setup(t, echo)
	resp, body := get(t, e.proxy.URL+"/healthz", nil)
	if resp.StatusCode != http.StatusOK || body != "ok\n" {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
}

func TestConcurrentChanges(t *testing.T) {
	e := setup(t, echo)
	var wg sync.WaitGroup
	errs := make(chan string, 50)
	for i := range 50 {
		wg.Go(func() {
			resp, err := http.Get(e.proxy.URL + "/" + key + "/n")
			if err != nil {
				errs <- err.Error()
				return
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- resp.Status
			}
			if i%10 == 0 {
				_ = e.store.Update(func(st *store.State) error { st.Settings.Email = "a@b.c"; return nil })
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestHostOnly(t *testing.T) {
	for in, want := range map[string]string{"A.Example.:443": "a.example", "1.2.3.4:8443": "1.2.3.4", "[::1]:443": "::1", "x.test": "x.test"} {
		if got := HostOnly(in); got != want {
			t.Errorf("HostOnly(%q) = %q", in, got)
		}
	}
}

func TestPanelCookiesStayHere(t *testing.T) {
	var gotCookie string
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		w.Header().Add("Set-Cookie", "__Host-gozar=evil; Path=/; Secure")
		w.Header().Add("Set-Cookie", "upstream=1")
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<script>fetch('/api/invites')</script>")
	})
	resp, _ := get(t, e.proxy.URL+"/"+key+"/page", map[string]string{"Cookie": "__Host-gozar=session; theme=dark; gozar=s2"})
	if gotCookie != "theme=dark" {
		t.Fatalf("upstream got cookies %q", gotCookie)
	}
	if sc := resp.Header.Values("Set-Cookie"); len(sc) != 1 || sc[0] != "upstream=1" {
		t.Fatalf("Set-Cookie passed: %q", sc)
	}
	if csp := resp.Header.Values("Content-Security-Policy"); !slices.Contains(csp, "sandbox") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("response not sandboxed: %v", resp.Header)
	}
}
