// Package proxy is the HTTP handler at the heart of gozar: it checks the access
// key, picks the service and forwards the request to its upstream.
package proxy

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mtnaskari/gozar/internal/config"
)

// KeyHeader carries the access key for clients that would rather not put it in the path.
const KeyHeader = "X-Gozar-Key"

// Handler serves every request. It is safe for concurrent use, and its
// configuration can be swapped while it runs.
type Handler struct {
	cfg   atomic.Pointer[config.Config]
	log   *slog.Logger
	proxy *httputil.ReverseProxy
}

// New returns a handler. A nil transport uses NewTransport.
func New(cfg *config.Config, log *slog.Logger, transport http.RoundTripper) *Handler {
	if transport == nil {
		transport = NewTransport()
	}
	h := &Handler{log: log}
	h.cfg.Store(cfg)
	h.proxy = &httputil.ReverseProxy{
		Rewrite:        rewrite,
		ModifyResponse: h.modifyResponse,
		ErrorHandler:   h.errorHandler,
		Transport:      transport,
		FlushInterval:  -1, // pass streamed responses (AI chat, server-sent events) through at once
		ErrorLog:       slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	return h
}

// NewTransport returns the outbound transport. It honours HTTPS_PROXY and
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

// SetConfig replaces the configuration for new requests.
func (h *Handler) SetConfig(c *config.Config) { h.cfg.Store(c) }

// Config returns the configuration in use.
func (h *Handler) Config() *config.Config { return h.cfg.Load() }

type ctxKey struct{}

// route is everything the proxy decided about one request.
type route struct {
	cfg       *config.Config
	svc       *config.Service
	rest      string // escaped path below the service, "" or starting with "/"
	keyName   string
	pathKey   string // the key as written in the path, or "" when it came in the header
	subdomain bool   // reached at <service>.<domain>
	scheme    string // scheme the client used
	host      string // Host the client used, with any port
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok\n"))
		return
	}
	cfg := h.cfg.Load()
	rt := &route{cfg: cfg, scheme: clientScheme(r), host: r.Host}
	host := strings.ToLower(r.Host)
	if hst, _, err := net.SplitHostPort(host); err == nil {
		host = hst
	}
	host = strings.TrimSuffix(host, ".")

	path := r.URL.EscapedPath()
	if hk := r.Header.Get(KeyHeader); hk != "" {
		rt.keyName = cfg.KeyName(hk)
	} else {
		seg, rest := firstSegment(path)
		if name := cfg.KeyName(seg); name != "" {
			rt.keyName, rt.pathKey, path = name, seg, rest
		}
	}
	if rt.keyName == "" {
		// No valid key: look like an empty server rather than a locked door.
		http.NotFound(w, r)
		return
	}

	if svc := cfg.ServiceByHost(host); svc != nil {
		rt.svc, rt.subdomain, rt.rest = svc, true, path
	} else {
		seg, rest := firstSegment(path)
		if seg == "" {
			h.serveHome(w, r, rt, path)
			return
		}
		if rt.svc = cfg.ServiceByName(seg); rt.svc == nil {
			http.NotFound(w, r)
			return
		}
		rt.rest = rest
	}

	if limit := maxBody(cfg); limit > 0 {
		if r.ContentLength > limit {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is larger than max_body_mb")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
	}

	start := time.Now()
	rec := &recorder{ResponseWriter: w}
	h.proxy.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), ctxKey{}, rt)))
	if cfg.LogRequests {
		// Never the path or query: Telegram puts the bot token in the path.
		h.log.Info("request", "service", rt.svc.Name, "method", r.Method, "status", rec.status(),
			"ms", time.Since(start).Milliseconds(), "key", rt.keyName)
	}
}

// serveHome answers /<key>/ with the usage page, and /<key> with a redirect to it.
func (h *Handler) serveHome(w http.ResponseWriter, r *http.Request, rt *route, path string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if rt.pathKey != "" && path == "" {
		http.Redirect(w, r, "/"+rt.pathKey+"/", http.StatusFound)
		return
	}
	servePage(w, r, rt)
}

func maxBody(c *config.Config) int64 {
	switch {
	case c.MaxBodyMB < 0:
		return 0
	case c.MaxBodyMB == 0:
		return config.DefaultMaxBodyMB << 20
	default:
		return int64(c.MaxBodyMB) << 20
	}
}

// firstSegment splits "/a/b/c" into "a" and "/b/c".
func firstSegment(p string) (string, string) {
	p = strings.TrimPrefix(p, "/")
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return p[:i], p[i:]
	}
	return p, ""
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

// stripHeaders are removed before forwarding, so the upstream doesn't learn the
// client's address, the access key or details of the front proxy.
var stripHeaders = []string{KeyHeader, "Forwarded", "X-Real-Ip", "True-Client-Ip", "Via", "Cdn-Loop", "X-Client-Ip", "Fastly-Client-Ip"}

func rewrite(pr *httputil.ProxyRequest) {
	rt, _ := pr.In.Context().Value(ctxKey{}).(*route)
	up := rt.svc.URL()
	full := up.EscapedPath() + rt.rest
	if full == "" {
		full = "/"
	}
	out := pr.Out
	out.URL.Scheme = up.Scheme
	out.URL.Host = up.Host
	out.Host = ""
	if p, err := url.PathUnescape(full); err == nil {
		out.URL.Path, out.URL.RawPath = p, full
	} else {
		out.URL.Path, out.URL.RawPath = full, ""
	}
	for _, name := range stripHeaders {
		out.Header.Del(name)
	}
	for name := range out.Header {
		if strings.HasPrefix(name, "Cf-") || strings.HasPrefix(name, "X-Forwarded-") {
			out.Header.Del(name)
		}
	}
	// Go adds its own User-Agent when none is set; keep the client's choice of none.
	if _, ok := out.Header["User-Agent"]; !ok {
		out.Header["User-Agent"] = nil
	}
}

func (h *Handler) modifyResponse(resp *http.Response) error {
	rt, _ := resp.Request.Context().Value(ctxKey{}).(*route)
	if rt == nil {
		return nil
	}
	resp.Header.Del("Alt-Svc") // it describes the upstream host, not this one
	if loc := resp.Header.Get("Location"); loc != "" {
		if rewritten, ok := rewriteLocation(loc, resp.Request.URL, rt); ok {
			resp.Header.Set("Location", rewritten)
		}
	}
	return nil
}

// rewriteLocation points a redirect to an enabled service back through gozar,
// so clients that can't reach the upstream directly still follow it.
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
	svc, rest := rt.cfg.ServiceForUpstream(u)
	if svc == nil {
		return "", false
	}
	out := publicBase(rt, svc) + rest
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out, true
}

// publicBase is the URL a client of rt uses to reach svc, without a trailing slash.
func publicBase(rt *route, svc *config.Service) string {
	key := ""
	if rt.pathKey != "" {
		key = "/" + rt.pathKey
	}
	if rt.subdomain {
		port := ""
		if _, p, err := net.SplitHostPort(rt.host); err == nil {
			port = ":" + p
		}
		return rt.scheme + "://" + svc.Name + "." + rt.cfg.Domain + port + key
	}
	return rt.scheme + "://" + rt.host + key + "/" + svc.Name
}

func (h *Handler) errorHandler(w http.ResponseWriter, r *http.Request, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is larger than max_body_mb")
		return
	}
	if errors.Is(err, context.Canceled) || r.Context().Err() != nil {
		return // the client went away
	}
	// A *url.Error holds the full upstream URL, which can contain a token.
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	svc := ""
	if rt, _ := r.Context().Value(ctxKey{}).(*route); rt != nil {
		svc = rt.svc.Name
	}
	h.log.Warn("upstream unreachable", "service", svc, "error", err.Error())
	writeError(w, http.StatusBadGateway, "could not reach the upstream service")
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
