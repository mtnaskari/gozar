// Package panel serves gozar's web panel and its JSON API: sign-in, proxies,
// keys, domains, users and usage.
package panel

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mtnaskari/gozar/internal/auth"
	"github.com/mtnaskari/gozar/internal/proxy"
	"github.com/mtnaskari/gozar/internal/stats"
	"github.com/mtnaskari/gozar/internal/store"
)

//go:embed web
var webFS embed.FS

// Certs reports on and fetches TLS certificates for the panel.
type Certs interface {
	// Mode is "auto" when gozar gets certificates itself, or "off" when TLS
	// is handled elsewhere.
	Mode() string
	// Ensure gets or renews the certificate for host, and returns its expiry.
	Ensure(ctx context.Context, host string) (time.Time, error)
	// Fingerprint is the SHA-256 fingerprint of the temporary certificate
	// served at the IP address, so people can check the browser warning.
	Fingerprint() string
}

// Options configure the panel.
type Options struct {
	Store   *store.Store
	Stats   *stats.Recorder
	Log     *slog.Logger
	Certs   Certs
	Setup   *Setup
	Checks  *Checks
	Version string
	// Insecure serves the panel without TLS (tls: off, for use behind another
	// TLS proxy or on localhost). Cookies then lose the Secure flag unless the
	// request says it came over HTTPS.
	Insecure bool
	// TrustedProxies are the addresses of front proxies (nginx, a CDN) whose
	// X-Forwarded-For header is believed for rate limits.
	TrustedProxies []netip.Prefix
	// Tunnels runs the tunnels. Nil turns tunnel features off.
	Tunnels Tunnels
	// Now is the clock, for tests.
	Now func() time.Time
}

// Server is the panel.
type Server struct {
	o         Options
	mux       *http.ServeMux
	static    http.Handler
	index     []byte
	ipLimit   *auth.Limiter // per client address
	usLimit   *auth.Limiter // per username and address, and per user for re-checks
	acctLimit *auth.Limiter // per username from anywhere
	seen      sync.Map      // session hash → time.Time of last use
}

// Session lifetimes.
const (
	sessionIdle     = 12 * time.Hour
	sessionLifetime = 7 * 24 * time.Hour
	inviteLifetime  = 72 * time.Hour
	maxSessions     = 10 // per user
)

// New returns the panel.
func New(o Options) *Server {
	if o.Now == nil {
		o.Now = time.Now
	}
	sub, _ := fs.Sub(webFS, "web")
	index, _ := fs.ReadFile(sub, "index.html")
	s := &Server{
		o:       o,
		mux:     http.NewServeMux(),
		static:  http.FileServerFS(sub),
		index:   index,
		ipLimit: auth.NewLimiter(5, 2*time.Second, 15*time.Minute, time.Hour),
		usLimit: auth.NewLimiter(5, time.Second, 15*time.Minute, time.Hour),
		// Looser, and capped at 5 minutes, so a stranger who knows a
		// username can slow its sign-in but not lock it out for long.
		acctLimit: auth.NewLimiter(30, 2*time.Second, 5*time.Minute, time.Hour),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.mux
	// Open to everyone.
	m.HandleFunc("GET /api/status", s.status)
	m.HandleFunc("POST /api/setup", s.setup)
	m.HandleFunc("POST /api/login", s.login)
	m.HandleFunc("POST /api/invite/info", s.inviteInfo)
	m.HandleFunc("POST /api/invite/accept", s.inviteAccept)
	// Signed in.
	m.HandleFunc("POST /api/logout", s.authed(s.logout))
	m.HandleFunc("GET /api/me", s.authed(s.me))
	m.HandleFunc("POST /api/me/password", s.authed(s.changePassword))
	m.HandleFunc("POST /api/me/totp/start", s.authed(s.totpStart))
	m.HandleFunc("POST /api/me/totp/confirm", s.authed(s.totpConfirm))
	m.HandleFunc("POST /api/me/totp/disable", s.authed(s.totpDisable))
	m.HandleFunc("POST /api/me/sessions/revoke", s.authed(s.revokeOtherSessions))
	m.HandleFunc("GET /api/overview", s.authed(s.overview))
	m.HandleFunc("GET /api/catalog", s.authed(s.catalog))
	m.HandleFunc("GET /api/proxies", s.authed(s.listProxies))
	m.HandleFunc("GET /api/proxies/{id}", s.authed(s.getProxy))
	m.HandleFunc("POST /api/proxies/{id}/keys", s.authed(s.createKey))
	m.HandleFunc("POST /api/proxies/{id}/keys/{kid}/revoke", s.authed(s.revokeKey))
	m.HandleFunc("GET /api/failures", s.authed(s.failures))
	// Super admin only.
	m.HandleFunc("POST /api/proxies", s.super(s.createProxy))
	m.HandleFunc("PATCH /api/proxies/{id}", s.super(s.updateProxy))
	m.HandleFunc("DELETE /api/proxies/{id}", s.super(s.deleteProxy))
	m.HandleFunc("GET /api/settings", s.super(s.getSettings))
	m.HandleFunc("PATCH /api/settings", s.super(s.updateSettings))
	m.HandleFunc("POST /api/domains/check", s.super(s.checkDomain))
	m.HandleFunc("GET /api/users", s.super(s.listUsers))
	m.HandleFunc("POST /api/invites", s.super(s.createInvite))
	m.HandleFunc("DELETE /api/invites/{id}", s.super(s.deleteInvite))
	m.HandleFunc("PATCH /api/users/{id}", s.super(s.updateUser))
	m.HandleFunc("DELETE /api/users/{id}", s.super(s.deleteUser))
	m.HandleFunc("POST /api/users/{id}/reset", s.super(s.resetUser))
	m.HandleFunc("GET /api/audit", s.super(s.audit))
	m.HandleFunc("GET /api/tunnels", s.super(s.listTunnels))
	m.HandleFunc("POST /api/tunnels", s.super(s.addTunnels))
	m.HandleFunc("POST /api/tunnels/check", s.super(s.checkTunnels))
	m.HandleFunc("PATCH /api/tunnels/{id}", s.super(s.updateTunnel))
	m.HandleFunc("PUT /api/route", s.super(s.setDefaultRoute))
	m.HandleFunc("DELETE /api/tunnels/{id}", s.super(s.deleteTunnel))
	m.HandleFunc("POST /api/subscriptions", s.super(s.addSub))
	m.HandleFunc("PATCH /api/subscriptions/{id}", s.super(s.updateSub))
	m.HandleFunc("DELETE /api/subscriptions/{id}", s.super(s.deleteSub))
	m.HandleFunc("POST /api/subscriptions/{id}/refresh", s.super(s.refreshSubHandler))
}

// ServeHTTP serves the panel on the hosts it belongs to.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.allowedHost(r) {
		http.NotFound(w, r)
		return
	}
	setSecurityHeaders(w, r)
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			writeErr(w, http.StatusForbidden, "csrf", "request refused: it did not come from the panel")
			return
		}
		s.mux.ServeHTTP(w, r)
		return
	}
	switch {
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		http.NotFound(w, r)
	case r.URL.Path == "/" || r.URL.Path == "/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(s.index)
	case strings.HasPrefix(r.URL.Path, "/assets/"):
		w.Header().Set("Cache-Control", "no-cache")
		s.static.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// allowedHost serves the panel at its own domain, and at an IP address unless
// that was turned off. Other names, such as a stranger's domain pointed at
// this server, get nothing.
func (s *Server) allowedHost(r *http.Request) bool {
	host := proxy.HostOnly(r.Host)
	snap := s.o.Store.Snapshot()
	if snap.PanelDomain != "" && host == snap.PanelDomain {
		return true
	}
	if net.ParseIP(host) != nil || host == "localhost" {
		return !snap.HidePanelByIP || snap.PanelDomain == ""
	}
	// No panel domain yet: allow any name, so the first setup works however
	// the server is reached.
	return snap.PanelDomain == "" && !snap.AllowsHost(host)
}

// sameOrigin refuses requests a browser sent from another site. The panel
// always sends X-Gozar, a header other sites can't add without a CORS
// preflight, which the panel never allows.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-Gozar") != "1" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		o := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
		if !strings.EqualFold(o, r.Host) {
			return false
		}
	}
	return true
}

func setSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	// HSTS only on a real domain: on an IP with a temporary certificate it
	// would make the warning impossible to click through.
	if r.TLS != nil && net.ParseIP(proxy.HostOnly(r.Host)) == nil {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

// apiError is the JSON body of every error.
type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Retry   int    `json:"retry,omitempty"` // seconds, for rate_limited
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: msg}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail turns an error from the store into a response.
func (s *Server) fail(w http.ResponseWriter, err error) {
	if ve, ok := errors.AsType[*store.ValidationError](err); ok {
		writeErr(w, http.StatusBadRequest, ve.Code, ve.Message)
		return
	}
	if errors.Is(err, auth.ErrWeakPassword) {
		writeErr(w, http.StatusBadRequest, "weak_password", err.Error())
		return
	}
	if he, ok := errors.AsType[*httpError](err); ok {
		writeErr(w, he.status, he.code, he.msg)
		return
	}
	s.o.Log.Error("panel error", "error", err.Error())
	writeErr(w, http.StatusInternalServerError, "internal", "something went wrong; see the server log")
}

type httpError struct {
	status    int
	code, msg string
}

func (e *httpError) Error() string { return e.msg }

func errNotFound() error {
	return &httpError{http.StatusNotFound, "not_found", "not found"}
}

func errForbidden() error {
	return &httpError{http.StatusForbidden, "forbidden", "you don't have access to this"}
}

func errBad(code, msg string) error { return &httpError{http.StatusBadRequest, code, msg} }

// readJSON decodes a small JSON body into v.
func readJSON(r *http.Request, v any) error { return readJSONMax(r, v, 64<<10) }

// readJSONMax is readJSON with another size limit.
func readJSONMax(r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errBad("bad_request", "the request body is not valid JSON for this action")
	}
	return nil
}

// clientIP is the address used for rate limits. X-Forwarded-For is believed
// only from a trusted front proxy, and read from the right, since anyone can
// put anything at its start.
func (s *Server) clientIP(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	addr := ap.Addr().Unmap()
	if s.trusted(addr) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for _, h := range slices.Backward(hops) {
			hop, err := netip.ParseAddr(strings.TrimSpace(h))
			if err != nil {
				break
			}
			addr = hop.Unmap()
			if !s.trusted(addr) {
				break
			}
		}
	}
	if addr.Is6() {
		// Count an IPv6 /64 as one client: one host usually owns all of it.
		p, _ := addr.Prefix(64)
		return p.String()
	}
	return addr.String()
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.o.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
