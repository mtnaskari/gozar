// Package proxy is the HTTP handler at the heart of gozar: it finds the proxy
// a request's key opens, forwards the request to that proxy's upstream, and
// counts the result. Requests without a key go to the panel.
package proxy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/mtnaskari/gozar/internal/stats"
	"github.com/mtnaskari/gozar/internal/store"
)

// KeyHeader carries the access key for clients that would rather not put it in the path.
const KeyHeader = "X-Gozar-Key"

// RedirectPrefix starts the path that reaches one of a proxy's redirect hosts:
// /<key>/_gozar/<host>/… goes to https://<host>/….
const RedirectPrefix = "/_gozar/"

// Options configure a Handler.
type Options struct {
	Store *store.Store
	Stats *stats.Recorder
	Log   *slog.Logger
	// Panel serves requests that carry no key and aren't for a proxy domain.
	Panel http.Handler
	// Transport picks the outbound transport for a proxy. Nil uses one shared
	// direct transport.
	Transport func(p *store.LiveProxy) http.RoundTripper
	// MaxBody limits request bodies in bytes. 0 or less means no limit.
	MaxBody int64
	// LogRequests writes a line per request, without its path.
	LogRequests bool
}

// Handler serves every request. It is safe for concurrent use.
type Handler struct {
	o     Options
	proxy *httputil.ReverseProxy
}

// New returns a handler.
func New(o Options) *Handler {
	if o.Transport == nil {
		t := NewTransport()
		o.Transport = func(*store.LiveProxy) http.RoundTripper { return t }
	}
	if o.Panel == nil {
		o.Panel = http.NotFoundHandler()
	}
	h := &Handler{o: o}
	h.proxy = &httputil.ReverseProxy{
		Rewrite:        rewrite,
		ModifyResponse: modifyResponse,
		ErrorHandler:   h.errorHandler,
		Transport:      dispatch{h},
		FlushInterval:  -1, // pass streamed responses (AI chat, server-sent events) through at once
		ErrorLog:       slog.NewLogLogger(o.Log.Handler(), slog.LevelDebug),
	}
	return h
}

// NewTransport returns a direct outbound transport. It honours HTTPS_PROXY and
// NO_PROXY, so gozar can itself go out through another proxy.
func NewTransport() *http.Transport {
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   50,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		// Long enough for a slow, non-streamed AI answer.
		ResponseHeaderTimeout: 10 * time.Minute,
	}
}

type ctxKey struct{}

// route is everything decided about one proxied request.
type route struct {
	p       *store.LiveProxy
	keyID   string
	keyName string
	pathKey string   // the key as written in the path, or "" when it came in the header
	target  *url.URL // where the request goes
	scheme  string   // scheme the client used
	host    string   // Host the client used, with any port
	reason  string   // why it failed, without a path
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok\n"))
		return
	}
	snap := h.o.Store.Snapshot()
	host := HostOnly(r.Host)
	byDomain := snap.ProxyByDomain(host)

	path := r.URL.EscapedPath()
	var key *store.LiveKey
	pathKey := ""
	if hk := r.Header.Get(KeyHeader); hk != "" {
		key = h.lookup(snap, hk)
	} else if seg, rest := firstSegment(path); looksLikeKey(seg) {
		if key = h.lookup(snap, seg); key != nil {
			pathKey, path = seg, rest
		}
	}

	switch {
	case byDomain != nil && (key == nil || key.Proxy.ID != byDomain.ID):
		// A proxy domain answers only to its own keys, and looks empty otherwise.
		http.NotFound(w, r)
		return
	case key == nil:
		h.o.Panel.ServeHTTP(w, r)
		return
	case key.Proxy.Disabled:
		writeError(w, http.StatusServiceUnavailable, "this proxy is turned off in the panel")
		return
	}

	rt := &route{p: key.Proxy, keyID: key.ID, keyName: key.Name, pathKey: pathKey, scheme: clientScheme(r), host: r.Host}
	target, ok := resolve(key.Proxy, path)
	if !ok {
		writeError(w, http.StatusNotFound, "this host is not one of the proxy's redirect hosts")
		return
	}
	rt.target = target

	if h.o.MaxBody > 0 {
		if r.ContentLength > h.o.MaxBody {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is larger than the limit")
			h.record(rt, http.StatusRequestEntityTooLarge, 0)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, h.o.MaxBody)
	}

	start := time.Now()
	rec := &recorder{ResponseWriter: w}
	h.proxy.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), ctxKey{}, rt)))
	ms := time.Since(start).Milliseconds()
	status := rec.status()
	if rt.reason == "" && status >= 500 {
		rt.reason = "upstream answered " + http.StatusText(status)
	}
	if r.Context().Err() != nil && rec.code == 0 {
		status = 499 // the client went away before an answer
	}
	h.record(rt, status, ms)
	if h.o.LogRequests {
		// Never the path or query: Telegram puts the bot token in the path.
		h.o.Log.Info("request", "proxy", rt.p.Name, "method", r.Method, "status", status, "ms", ms, "key", rt.keyName)
	}
}

func (h *Handler) record(rt *route, status int, ms int64) {
	if h.o.Stats == nil {
		return
	}
	h.o.Stats.Record(stats.Event{ProxyID: rt.p.ID, KeyID: rt.keyID, Status: status, Reason: rt.reason, Ms: ms})
}

func (h *Handler) lookup(snap *store.Snapshot, presented string) *store.LiveKey {
	if !looksLikeKey(presented) {
		return nil
	}
	return snap.KeyByHash(h.o.Store.Vault().Hash(store.PurposeKey, []byte(presented)))
}

// looksLikeKey skips hashing for path segments that can't be keys.
func looksLikeKey(s string) bool {
	if len(s) < 16 || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// resolve maps the path below the key to the upstream URL, or to a redirect
// host for paths under RedirectPrefix.
func resolve(p *store.LiveProxy, rest string) (*url.URL, bool) {
	base := *p.URL
	if hostAndPath, ok := strings.CutPrefix(rest, RedirectPrefix); ok {
		host, below := firstSegment("/" + hostAndPath)
		host = strings.ToLower(host)
		if !p.Redirect[host] {
			return nil, false
		}
		base = url.URL{Scheme: "https", Host: host}
		rest = below
	}
	full := base.EscapedPath() + rest
	if full == "" {
		full = "/"
	}
	out := base
	if p, err := url.PathUnescape(full); err == nil {
		out.Path, out.RawPath = p, full
	} else {
		out.Path, out.RawPath = full, ""
	}
	return &out, true
}

// firstSegment splits "/a/b/c" into "a" and "/b/c".
func firstSegment(p string) (string, string) {
	p = strings.TrimPrefix(p, "/")
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return p[:i], p[i:]
	}
	return p, ""
}

// HostOnly lowercases a Host header and drops its port and a final dot.
func HostOnly(h string) string {
	h = strings.ToLower(h)
	if hst, _, err := net.SplitHostPort(h); err == nil {
		h = hst
	}
	h = strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	return strings.TrimSuffix(h, ".")
}

func clientScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	// Behind a TLS proxy such as Cloudflare. It only changes the URLs this
	// client is shown, so trusting it can't send anyone else anywhere.
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return "https"
	}
	return "http"
}

// PanelCookies are the panel's session cookies. They never leave gozar:
// browsers send them along when a proxy is reached at the panel's address.
var PanelCookies = []string{"__Host-gozar", "gozar"}

// stripHeaders are removed before forwarding, so the upstream doesn't learn the
// client's address, the access key or details of the front proxy.
var stripHeaders = []string{KeyHeader, "Forwarded", "X-Real-Ip", "True-Client-Ip", "Via", "Cdn-Loop", "X-Client-Ip", "Fastly-Client-Ip"}

func rewrite(pr *httputil.ProxyRequest) {
	rt, _ := pr.In.Context().Value(ctxKey{}).(*route)
	out := pr.Out
	out.URL.Scheme = rt.target.Scheme
	out.URL.Host = rt.target.Host
	out.URL.Path, out.URL.RawPath = rt.target.Path, rt.target.RawPath
	out.Host = ""
	for _, name := range stripHeaders {
		out.Header.Del(name)
	}
	for name := range out.Header {
		if strings.HasPrefix(name, "Cf-") || strings.HasPrefix(name, "X-Forwarded-") {
			out.Header.Del(name)
		}
	}
	stripPanelCookies(out.Header)
	// Go adds its own User-Agent when none is set; keep the client's choice of none.
	if _, ok := out.Header["User-Agent"]; !ok {
		out.Header["User-Agent"] = nil
	}
}

// dispatch sends each request through its proxy's transport.
type dispatch struct{ h *Handler }

func (d dispatch) RoundTrip(r *http.Request) (*http.Response, error) {
	rt, _ := r.Context().Value(ctxKey{}).(*route)
	return d.h.o.Transport(rt.p).RoundTrip(r)
}

func modifyResponse(resp *http.Response) error {
	rt, _ := resp.Request.Context().Value(ctxKey{}).(*route)
	if rt == nil {
		return nil
	}
	resp.Header.Del("Alt-Svc") // it describes the upstream host, not this one
	// The response may be served at the panel's own address. Sandboxing it
	// gives it an opaque origin, so a page from an upstream can't call the
	// panel's API with the admin's session, and it can't replace the panel's
	// cookies. API clients ignore both.
	resp.Header.Add("Content-Security-Policy", "sandbox")
	resp.Header.Set("X-Content-Type-Options", "nosniff")
	dropPanelSetCookies(resp.Header)
	if loc := resp.Header.Get("Location"); loc != "" {
		if rewritten, ok := rewriteLocation(loc, resp.Request.URL, rt); ok {
			resp.Header.Set("Location", rewritten)
		}
	}
	return nil
}

// rewriteLocation points a redirect to the proxy's upstream or one of its
// redirect hosts back through gozar, so clients that can't reach them follow it.
func rewriteLocation(loc string, outURL *url.URL, rt *route) (string, bool) {
	u, err := url.Parse(loc)
	if err != nil {
		return "", false
	}
	switch {
	case u.IsAbs():
	case strings.HasPrefix(loc, "//"), strings.HasPrefix(u.Path, "/"):
		u = outURL.ResolveReference(u)
	default:
		return "", false // relative to the current path, which already goes through gozar
	}
	up := rt.p.URL
	host := strings.ToLower(u.Host)
	var rest string
	switch {
	case strings.EqualFold(u.Host, up.Host) && u.Scheme == up.Scheme:
		p, base := u.EscapedPath(), up.EscapedPath()
		if base != "" && p != base && !strings.HasPrefix(p, base+"/") {
			return "", false
		}
		rest = strings.TrimPrefix(p, base)
	case u.Scheme == "https" && rt.p.Redirect[host]:
		rest = RedirectPrefix + host + u.EscapedPath()
	default:
		return "", false
	}
	out := publicBase(rt) + rest
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out, true
}

// publicBase is the URL this client uses to reach the proxy, without a trailing slash.
func publicBase(rt *route) string {
	key := ""
	if rt.pathKey != "" {
		key = "/" + rt.pathKey
	}
	return rt.scheme + "://" + rt.host + key
}

func (h *Handler) errorHandler(w http.ResponseWriter, r *http.Request, err error) {
	rt, _ := r.Context().Value(ctxKey{}).(*route)
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is larger than the limit")
		return
	}
	if errors.Is(err, context.Canceled) || r.Context().Err() != nil {
		return // the client went away
	}
	reason := describe(err)
	if rt != nil {
		rt.reason = reason
	}
	h.o.Log.Warn("upstream unreachable", "proxy", rt.p.Name, "error", reason)
	writeError(w, http.StatusBadGateway, "could not reach the upstream service")
}

// describe turns a transport error into a short reason without any URL, since
// a *url.Error holds the full upstream URL and that can contain a token.
func describe(err error) string {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return "timed out"
	case errors.As(err, &dnsErr):
		return "DNS lookup failed: " + dnsErr.Err
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset (often filtering on the way)"
	case errors.Is(err, io.ErrClosedPipe), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the connection closed early (a tunnel that doesn't work, or filtering on the way)"
	}
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":{"type":"gozar_error","message":"gozar: ` + msg + `"}}` + "\n"))
}

// recorder notes the status code. Unwrap lets http.ResponseController reach
// Flush and Hijack on the real writer, for streams and WebSockets.
type recorder struct {
	http.ResponseWriter
	code int
}

func (r *recorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Flush() {
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) status() int {
	if r.code == 0 {
		return http.StatusOK
	}
	return r.code
}

func isPanelCookie(name string) bool {
	for _, c := range PanelCookies {
		if strings.EqualFold(name, c) {
			return true
		}
	}
	return false
}

// stripPanelCookies removes the panel's cookies from a request's Cookie headers.
func stripPanelCookies(h http.Header) {
	lines := h.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	var kept []string
	for _, line := range lines {
		for part := range strings.SplitSeq(line, ";") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if strings.TrimSpace(part) != "" && !isPanelCookie(strings.TrimSpace(name)) {
				kept = append(kept, strings.TrimSpace(part))
			}
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
}

// dropPanelSetCookies removes upstream Set-Cookie headers that would set a
// cookie with the panel's names.
func dropPanelSetCookies(h http.Header) {
	lines := h.Values("Set-Cookie")
	if len(lines) == 0 {
		return
	}
	h.Del("Set-Cookie")
	for _, line := range lines {
		name, _, _ := strings.Cut(line, "=")
		if !isPanelCookie(strings.TrimSpace(name)) {
			h.Add("Set-Cookie", line)
		}
	}
}
