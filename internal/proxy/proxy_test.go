package proxy

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/config"
)

const key = "gz_testtesttesttesttesttesttest"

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
	h        *Handler
	logs     *syncBuffer
	cfg      *config.Config
}

// setup starts an upstream running up and a gozar proxy in front of it, as
// service "svc". extra is added to the YAML configuration.
func setup(t *testing.T, up http.HandlerFunc, extra string) *env {
	t.Helper()
	e := &env{logs: &syncBuffer{}}
	e.upstream = httptest.NewServer(up)
	t.Cleanup(e.upstream.Close)
	y := "tls: \"off\"\nkeys:\n  - {name: admin, key: " + key + "}\n  - {name: bob, key: " + key + "bob}\n" +
		"services:\n  - {name: svc, upstream: \"" + e.upstream.URL + "\"}\n  - {name: other, upstream: \"https://other.example\"}\n" + extra
	cfg, err := config.Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	e.cfg = cfg
	e.h = New(cfg, slog.New(slog.NewTextHandler(e.logs, nil)), nil)
	e.proxy = httptest.NewServer(e.h)
	t.Cleanup(e.proxy.Close)
	return e
}

func get(t *testing.T, url string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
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

func TestPathMode(t *testing.T) {
	e := setup(t, echo, "")
	_, body := get(t, e.proxy.URL+"/"+key+"/svc/bot123:ABC/getMe?x=1&y=%2F", nil)
	host := strings.TrimPrefix(e.upstream.URL, "http://")
	want := "GET /bot123:ABC/getMe?x=1&y=%2F host=" + host
	if !strings.HasPrefix(body, want) {
		t.Fatalf("got %q, want prefix %q", body, want)
	}
	// Encoded slashes in the path stay encoded.
	_, body = get(t, e.proxy.URL+"/"+key+"/svc/a%2Fb/c", nil)
	if !strings.HasPrefix(body, "GET /a%2Fb/c ") {
		t.Fatalf("escaped path changed: %q", body)
	}
	// The service root.
	_, body = get(t, e.proxy.URL+"/"+key+"/svc", nil)
	if !strings.HasPrefix(body, "GET / ") {
		t.Fatalf("root: %q", body)
	}
}

func TestSubdomainMode(t *testing.T) {
	e := setup(t, echo, "domain: gozar.test\n")
	req, _ := http.NewRequest(http.MethodPost, e.proxy.URL+"/"+key+"/v1/chat?stream=true", strings.NewReader(`{"a":1}`))
	req.Host = "svc.gozar.test"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(string(b), `POST /v1/chat?stream=true host=`+strings.TrimPrefix(e.upstream.URL, "http://")+` body={"a":1}`) {
		t.Fatalf("got %q", b)
	}
}

func TestHeaderKey(t *testing.T) {
	e := setup(t, echo, "")
	_, body := get(t, e.proxy.URL+"/svc/path", map[string]string{KeyHeader: key + "bob"})
	if !strings.HasPrefix(body, "GET /path ") {
		t.Fatalf("got %q", body)
	}
	if strings.Contains(body, "X-Gozar-Key") {
		t.Fatal("the key header reached the upstream")
	}
	// A wrong header key is refused even when the path also has a valid key.
	resp, _ := get(t, e.proxy.URL+"/"+key+"/svc/path", map[string]string{KeyHeader: "gz_wrongwrongwrongwrong"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestRefusals(t *testing.T) {
	hits := 0
	e := setup(t, func(w http.ResponseWriter, r *http.Request) { hits++ }, "domain: gozar.test\n")
	for _, p := range []string{
		"/svc/x",                          // no key
		"/gz_wrongwrongwrongwrong/svc/x",  // wrong key
		"/" + key[:len(key)-1] + "/svc/x", // almost the key
		"/" + key + "/nope/x",             // unknown service
		"/",
		"/" + key + "x/",
	} {
		resp, body := get(t, e.proxy.URL+p, nil)
		if resp.StatusCode != http.StatusNotFound || strings.Contains(body, "gozar") {
			t.Errorf("%s: status %d body %q", p, resp.StatusCode, body)
		}
	}
	// No key on a service subdomain.
	req, _ := http.NewRequest(http.MethodGet, e.proxy.URL+"/x", nil)
	req.Host = "svc.gozar.test"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("subdomain without key: %d", resp.StatusCode)
	}
	if hits != 0 {
		t.Fatalf("upstream was reached %d times", hits)
	}
}

func TestStripsClientHeaders(t *testing.T) {
	e := setup(t, echo, "")
	_, body := get(t, e.proxy.URL+"/"+key+"/svc/", map[string]string{
		"X-Forwarded-For":   "5.6.7.8",
		"X-Forwarded-Host":  "a",
		"X-Forwarded-Proto": "https",
		"X-Forwarded-Port":  "443",
		"X-Real-Ip":         "5.6.7.8",
		"Cf-Connecting-Ip":  "5.6.7.8",
		"Cf-Ipcountry":      "IR",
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
	up := httptest.NewServer(http.HandlerFunc(echo))
	defer up.Close()
	cfg, err := config.Parse([]byte("keys: [{name: a, key: " + key + "}]\nservices: [{name: api, upstream: \"" + up.URL + "/base/v2/\"}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := httptest.NewServer(New(cfg, slog.New(slog.DiscardHandler), nil))
	defer p.Close()
	_, body := get(t, p.URL+"/"+key+"/api/users/7", nil)
	if !strings.HasPrefix(body, "GET /base/v2/users/7 ") {
		t.Fatalf("got %q", body)
	}
	_, body = get(t, p.URL+"/"+key+"/api", nil)
	if !strings.HasPrefix(body, "GET /base/v2 ") {
		t.Fatalf("got %q", body)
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
	}, "log_requests: true\n")
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	resp, err := http.Get(e.proxy.URL + "/" + key + "/svc/stream")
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
	}, "log_requests: true\n")
	conn, err := net.Dial("tcp", strings.TrimPrefix(e.proxy.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(conn, "GET /"+key+"/svc/ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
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
	e := setup(t, echo, "max_body_mb: 1\n")
	big := bytes.Repeat([]byte("a"), 2<<20)
	// Known length: refused before reaching the upstream.
	resp, err := http.Post(e.proxy.URL+"/"+key+"/svc/upload", "application/octet-stream", bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("known length: %d", resp.StatusCode)
	}
	// Unknown length (chunked): cut off while streaming.
	resp, err = http.Post(e.proxy.URL+"/"+key+"/svc/upload", "application/octet-stream", io.MultiReader(bytes.NewReader(big)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked: %d", resp.StatusCode)
	}
	// Under the limit passes.
	resp, err = http.Post(e.proxy.URL+"/"+key+"/svc/upload", "application/octet-stream", bytes.NewReader(big[:1<<19]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("small: %d", resp.StatusCode)
	}
}

func TestLocationRewrite(t *testing.T) {
	var upstreamURL string
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", map[string]string{
			"/same":     upstreamURL + "/next?a=1#frag",
			"/other":    "https://other.example/file.zip",
			"/relative": "/login?r=%2F",
			"/plain":    "elsewhere",
			"/foreign":  "https://not-a-service.example/x",
		}[r.URL.Path])
		w.WriteHeader(http.StatusFound)
	}, "")
	upstreamURL = e.upstream.URL
	base := e.proxy.URL + "/" + key
	host := strings.TrimPrefix(e.proxy.URL, "http://")
	cases := map[string]string{
		"/same":     base + "/svc/next?a=1#frag",
		"/other":    base + "/other/file.zip",
		"/relative": base + "/svc/login?r=%2F",
		"/plain":    "elsewhere",
		"/foreign":  "https://not-a-service.example/x",
	}
	for p, want := range cases {
		resp, _ := get(t, base+"/svc"+p, nil)
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("%s: Location %q, want %q", p, got, want)
		}
	}
	// With the key in a header, rewritten URLs carry no key.
	resp, _ := get(t, e.proxy.URL+"/svc/other", map[string]string{KeyHeader: key})
	if got := resp.Header.Get("Location"); got != "http://"+host+"/other/file.zip" {
		t.Errorf("header mode: %q", got)
	}
	// Behind a TLS proxy, the scheme follows X-Forwarded-Proto.
	resp, _ = get(t, base+"/svc/other", map[string]string{"X-Forwarded-Proto": "https"})
	if got := resp.Header.Get("Location"); got != "https://"+host+"/"+key+"/other/file.zip" {
		t.Errorf("forwarded proto: %q", got)
	}
}

func TestLocationRewriteSubdomain(t *testing.T) {
	e := setup(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://other.example/x")
		w.WriteHeader(http.StatusFound)
	}, "domain: gozar.test\n")
	req, _ := http.NewRequest(http.MethodGet, e.proxy.URL+"/"+key+"/", nil)
	req.Host = "svc.gozar.test:8443"
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Location"); got != "http://other.gozar.test:8443/"+key+"/x" {
		t.Fatalf("got %q", got)
	}
}

func TestUpstreamDown(t *testing.T) {
	e := setup(t, echo, "")
	e.upstream.Close()
	resp, body := get(t, e.proxy.URL+"/"+key+"/svc/bot123:SECRET/getMe", nil)
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "gozar_error") {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
	if resp.Header.Get("Content-Type") != "application/json" {
		t.Fatal("error is not JSON")
	}
	logs := e.logs.String()
	if !strings.Contains(logs, "upstream unreachable") || strings.Contains(logs, "SECRET") || strings.Contains(logs, key) {
		t.Fatalf("log: %s", logs)
	}
}

func TestRequestLogHasNoPath(t *testing.T) {
	e := setup(t, echo, "log_requests: true\n")
	get(t, e.proxy.URL+"/"+key+"/svc/bot123:SECRET/getMe?token=SECRET", nil)
	// The line is written after the response reaches the client, so wait for it.
	var logs string
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		logs = e.logs.String()
		if strings.Contains(logs, "msg=request") || time.Now().After(deadline) {
			break
		}
	}
	if !strings.Contains(logs, "service=svc") || !strings.Contains(logs, "status=200") || !strings.Contains(logs, "key=admin") {
		t.Fatalf("log missing fields: %s", logs)
	}
	if strings.Contains(logs, "SECRET") || strings.Contains(logs, key) || strings.Contains(logs, "getMe") {
		t.Fatalf("log leaks the path: %s", logs)
	}
}

func TestUsagePage(t *testing.T) {
	e := setup(t, echo, "")
	resp, body := get(t, e.proxy.URL+"/"+key+"/", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for k, v := range map[string]string{"Referrer-Policy": "no-referrer", "Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow"} {
		if resp.Header.Get(k) != v {
			t.Errorf("%s = %q", k, resp.Header.Get(k))
		}
	}
	if !strings.Contains(body, e.proxy.URL+"/"+key+"/svc") || !strings.Contains(body, "admin") {
		t.Fatal("page lacks the base URL or key name")
	}
	// The script on the page matches the hash in the CSP, so it can run.
	m := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no script")
	}
	sum := sha256.Sum256([]byte(m[1]))
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
		t.Fatal("CSP hash doesn't match the inline script")
	}
	// Without the trailing slash: redirect.
	resp, _ = get(t, e.proxy.URL+"/"+key, nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/"+key+"/" {
		t.Fatalf("redirect: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// Only GET and HEAD.
	r2, err := http.Post(e.proxy.URL+"/"+key+"/", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusNotFound {
		t.Fatalf("POST: %d", r2.StatusCode)
	}
	// Header mode shows URLs without the key.
	_, body = get(t, e.proxy.URL+"/", map[string]string{KeyHeader: key})
	if strings.Contains(body, key) || !strings.Contains(body, "Header mode") {
		t.Fatal("header-mode page shows the key")
	}
}

func TestUsagePageEscapes(t *testing.T) {
	up := `https://example.com/"><script>alert(1)</script>`
	if _, err := config.Parse([]byte("keys: [{name: a, key: " + key + "}]\nservices: [{name: x, upstream: '" + up + "'}]\n")); err == nil {
		// If such an upstream were ever accepted, the page must still escape it.
		t.Log("upstream accepted; checking escaping")
	}
	cfg, err := config.Parse([]byte("keys: [{name: a, key: " + key + "}]\nservices: [{name: x, upstream: 'https://example.com/a%22b'}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := httptest.NewServer(New(cfg, slog.New(slog.DiscardHandler), nil))
	defer p.Close()
	_, body := get(t, p.URL+"/"+key+"/", nil)
	if strings.Contains(body, `a"b`) {
		t.Fatal("unescaped quote on the page")
	}
}

func TestHealthz(t *testing.T) {
	e := setup(t, echo, "")
	resp, body := get(t, e.proxy.URL+"/healthz", nil)
	if resp.StatusCode != http.StatusOK || body != "ok\n" {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
}

func TestSetConfig(t *testing.T) {
	e := setup(t, echo, "")
	newKey := "gz_newnewnewnewnewnewnewnew"
	y := "keys: [{name: new, key: " + newKey + "}]\nservices: [{name: svc, upstream: \"" + e.upstream.URL + "\"}]\n"
	next, err := config.Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	e.h.SetConfig(next)
	if resp, _ := get(t, e.proxy.URL+"/"+key+"/svc/", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("removed key still works: %d", resp.StatusCode)
	}
	if resp, _ := get(t, e.proxy.URL+"/"+newKey+"/svc/", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("new key refused: %d", resp.StatusCode)
	}
}

func TestConcurrentRequests(t *testing.T) {
	e := setup(t, echo, "log_requests: true\n")
	var wg sync.WaitGroup
	errs := make(chan string, 50)
	for i := range 50 {
		wg.Go(func() {
			resp, err := http.Get(e.proxy.URL + "/" + key + "/svc/n")
			if err != nil {
				errs <- err.Error()
				return
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs <- resp.Status
			}
			if i%10 == 0 {
				next, _ := config.Parse([]byte("keys: [{name: admin, key: " + key + "}]\nservices: [{name: svc, upstream: \"" + e.upstream.URL + "\"}]\n"))
				e.h.SetConfig(next)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
