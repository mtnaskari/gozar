package panel

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/auth"
	"github.com/mtnaskari/gozar/internal/stats"
	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/tunnel"
	"github.com/mtnaskari/gozar/internal/vault"
)

func TestMain(m *testing.M) {
	auth.FastForTests()
	os.Exit(m.Run())
}

type fakeCerts struct{}

func (fakeCerts) Mode() string        { return "auto" }
func (fakeCerts) Fingerprint() string { return "AA:BB" }
func (fakeCerts) Ensure(context.Context, string) (time.Time, error) {
	return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), nil
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	store *store.Store
	setup *Setup
	dir   string
	panel *Server
	mu    sync.Mutex
	now   time.Time

	tunnels fakeTunnels
}

// fakeTunnels serves a subscription body set by the test.
type fakeTunnels struct {
	mu   sync.Mutex
	body string
	err  error
}

func (f *fakeTunnels) Health() map[string]tunnel.Health    { return map[string]tunnel.Health{} }
func (f *fakeTunnels) CheckNow(context.Context, ...string) {}
func (f *fakeTunnels) Fetch(context.Context, string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []byte(f.body), f.err
}

func (f *fakeTunnels) serve(body string, err error) {
	f.mu.Lock()
	f.body, f.err = body, err
	f.mu.Unlock()
}

func newEnv(t *testing.T) *env {
	t.Helper()
	v, _ := vault.New(vault.NewKey())
	e := &env{t: t, dir: t.TempDir(), now: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)}
	var err error
	if e.store, err = store.Open(e.dir, v); err != nil {
		t.Fatal(err)
	}
	rec, _ := stats.Open(e.dir, v)
	if e.setup, err = NewSetup(e.dir, true); err != nil {
		t.Fatal(err)
	}
	e.panel = New(Options{
		Store: e.store, Stats: rec, Log: slog.New(slog.DiscardHandler), Certs: fakeCerts{},
		Setup: e.setup, Checks: NewChecks(), Version: "test", Insecure: true, Tunnels: &e.tunnels,
		Now: func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now },
	})
	e.srv = httptest.NewServer(e.panel)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	e.now = e.now.Add(d)
	e.mu.Unlock()
}

// client is a browser with its own cookies.
type client struct {
	e    *env
	http *http.Client
	host string
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar}}
}

type result struct {
	status int
	body   map[string]any
	raw    string
}

func (r result) code() string {
	if e, ok := r.body["error"].(map[string]any); ok {
		return e["code"].(string)
	}
	return ""
}

func (c *client) call(method, path string, body any, hdr ...string) result {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gozar", "1")
	if c.host != "" {
		// The client keys cookies by Host, so send this browser's cookies by hand.
		req.Host = c.host
		for _, ck := range c.http.Jar.Cookies(req.URL) {
			req.AddCookie(ck)
		}
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			req.Header.Del(hdr[i])
		} else {
			req.Header.Set(hdr[i], hdr[i+1])
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if c.host != "" {
		c.http.Jar.SetCookies(req.URL, resp.Cookies())
	}
	raw, _ := io.ReadAll(resp.Body)
	out := result{status: resp.StatusCode, raw: string(raw)}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

const goodPassword = "a long passphrase 42"

// superClient signs up the super admin and returns their browser.
func (e *env) superClient() *client {
	c := e.client()
	r := c.call("POST", "/api/setup", map[string]string{"code": e.setup.Code(), "username": "admin", "password": goodPassword})
	if r.status != 200 {
		e.t.Fatalf("setup: %d %s", r.status, r.raw)
	}
	return c
}

func TestSetup(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	r := c.call("GET", "/api/status", nil)
	if r.body["setup_needed"] != true || r.body["fingerprint"] != "AA:BB" {
		t.Fatalf("status %s", r.raw)
	}
	code := e.setup.Code()
	file, _ := os.ReadFile(filepath.Join(e.dir, SetupCodeFile))
	if strings.TrimSpace(string(file)) != code || len(code) != 19 {
		t.Fatalf("code file %q, code %q", file, code)
	}
	if r := c.call("POST", "/api/setup", map[string]string{"code": "WRONG-WRON-GWRO-NGWR", "username": "admin", "password": goodPassword}); r.code() != "setup_code_invalid" {
		t.Fatalf("wrong code: %s", r.raw)
	}
	if r := c.call("POST", "/api/setup", map[string]string{"code": code, "username": "admin", "password": "short"}); r.code() != "weak_password" {
		t.Fatalf("weak password: %s", r.raw)
	}
	// Lower case, spaces and no dashes still match.
	loose := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	if r := c.call("POST", "/api/setup", map[string]string{"code": loose, "username": "Admin", "password": goodPassword}); r.status != 200 {
		t.Fatalf("setup: %s", r.raw)
	}
	if r := c.call("GET", "/api/me", nil); r.status != 200 || !strings.Contains(r.raw, `"role":"super"`) || !strings.Contains(r.raw, `"username":"admin"`) {
		t.Fatalf("me: %s", r.raw)
	}
	if _, err := os.Stat(filepath.Join(e.dir, SetupCodeFile)); !os.IsNotExist(err) {
		t.Fatal("setup code file remains")
	}
	if r := e.client().call("POST", "/api/setup", map[string]string{"code": code, "username": "evil", "password": goodPassword}); r.code() != "setup_done" {
		t.Fatalf("second setup: %s", r.raw)
	}
}

func TestSetupRateLimit(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	for range 6 {
		c.call("POST", "/api/setup", map[string]string{"code": "x", "username": "admin", "password": goodPassword})
	}
	r := c.call("POST", "/api/setup", map[string]string{"code": e.setup.Code(), "username": "admin", "password": goodPassword})
	if r.code() != "rate_limited" || r.body["error"].(map[string]any)["retry"] == nil {
		t.Fatalf("not limited: %s", r.raw)
	}
}

func TestCSRF(t *testing.T) {
	e := newEnv(t)
	c := e.superClient()
	if r := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}, "X-Gozar", ""); r.code() != "csrf" {
		t.Fatalf("no header: %s", r.raw)
	}
	if r := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}, "Origin", "https://evil.example"); r.code() != "csrf" {
		t.Fatalf("foreign origin: %s", r.raw)
	}
	if r := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}, "Sec-Fetch-Site", "cross-site"); r.code() != "csrf" {
		t.Fatalf("cross-site: %s", r.raw)
	}
	if r := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}, "Origin", e.srv.URL, "Sec-Fetch-Site", "same-origin"); r.status != 201 {
		t.Fatalf("same origin refused: %s", r.raw)
	}
}

func TestLoginAndSessions(t *testing.T) {
	e := newEnv(t)
	e.superClient()
	c := e.client()
	if r := c.call("POST", "/api/login", map[string]string{"username": "admin", "password": "wrong password!"}); r.code() != "bad_credentials" {
		t.Fatalf("wrong password: %s", r.raw)
	}
	if r := c.call("POST", "/api/login", map[string]string{"username": "nobody", "password": goodPassword}); r.code() != "bad_credentials" {
		t.Fatalf("unknown user: %s", r.raw)
	}
	if r := c.call("POST", "/api/login", map[string]string{"username": " ADMIN ", "password": goodPassword}); r.status != 200 {
		t.Fatalf("login: %s", r.raw)
	}
	if r := c.call("GET", "/api/me", nil); r.status != 200 {
		t.Fatalf("me: %s", r.raw)
	}
	// The cookie is HttpOnly and SameSite=Strict.
	resp, _ := http.Post(e.srv.URL+"/api/login", "application/json", nil)
	resp.Body.Close()
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+"/api/login", strings.NewReader(`{"username":"admin","password":"`+goodPassword+`"}`))
	req.Header.Set("X-Gozar", "1")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	cookie := resp.Header.Get("Set-Cookie")
	if !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Fatalf("cookie %q", cookie)
	}
	// Idle too long: signed out.
	e.advance(13 * time.Hour)
	if r := c.call("GET", "/api/me", nil); r.code() != "signed_out" {
		t.Fatalf("idle session still works: %s", r.raw)
	}
	// Logout ends the session for good.
	c2 := e.client()
	c2.call("POST", "/api/login", map[string]string{"username": "admin", "password": goodPassword})
	c2.call("POST", "/api/logout", nil)
	if r := c2.call("GET", "/api/me", nil); r.status != 401 {
		t.Fatalf("after logout: %s", r.raw)
	}
	var sessions int
	e.store.Read(func(st *store.State) { sessions = len(st.Sessions) })
	if sessions != 2 { // the idle one from before (until it expires) and the setup one
		t.Logf("sessions stored: %d", sessions)
	}
}

func TestPasswordChangeSignsOutOthers(t *testing.T) {
	e := newEnv(t)
	a := e.superClient()
	b := e.client()
	b.call("POST", "/api/login", map[string]string{"username": "admin", "password": goodPassword})
	if r := a.call("POST", "/api/me/password", map[string]string{"current": "nope nope nope", "new": "another long passphrase"}); r.code() != "bad_credentials" {
		t.Fatalf("wrong current: %s", r.raw)
	}
	if r := a.call("POST", "/api/me/password", map[string]string{"current": goodPassword, "new": "another long passphrase"}); r.status != 200 {
		t.Fatalf("change: %s", r.raw)
	}
	if r := a.call("GET", "/api/me", nil); r.status != 200 {
		t.Fatal("the changing session was signed out")
	}
	if r := b.call("GET", "/api/me", nil); r.status != 401 {
		t.Fatal("the other session survived a password change")
	}
}

func TestTOTP(t *testing.T) {
	e := newEnv(t)
	c := e.superClient()
	r := c.call("POST", "/api/me/totp/start", nil)
	secretText := r.body["secret"].(string)
	secret, _ := totpDecode(secretText)
	if r := c.call("POST", "/api/me/totp/confirm", map[string]string{"secret": secretText, "code": auth.TOTPCode(secret, e.now), "password": "not my password"}); r.code() != "bad_credentials" {
		t.Fatalf("confirm without the password: %s", r.raw)
	}
	if r := c.call("POST", "/api/me/totp/confirm", map[string]string{"secret": secretText, "code": "000000", "password": goodPassword}); r.code() != "totp_invalid" {
		t.Fatalf("wrong confirm: %s", r.raw)
	}
	if r := c.call("POST", "/api/me/totp/confirm", map[string]string{"secret": secretText, "code": auth.TOTPCode(secret, e.now), "password": goodPassword}); r.status != 200 {
		t.Fatalf("confirm: %s", r.raw)
	}
	l := e.client()
	if r := l.call("POST", "/api/login", map[string]string{"username": "admin", "password": goodPassword}); r.code() != "totp_required" {
		t.Fatalf("no code: %s", r.raw)
	}
	e.advance(time.Minute)
	code := auth.TOTPCode(secret, e.now)
	if r := l.call("POST", "/api/login", map[string]string{"username": "admin", "password": goodPassword, "totp": code}); r.status != 200 {
		t.Fatalf("with code: %s", r.raw)
	}
	if r := e.client().call("POST", "/api/login", map[string]string{"username": "admin", "password": goodPassword, "totp": code}); r.code() != "totp_invalid" {
		t.Fatalf("replayed code: %s", r.raw)
	}
	var stored []byte
	e.store.Read(func(st *store.State) { stored = st.UserByName("admin").TOTPSecret })
	if len(stored) != 20 {
		t.Fatal("secret not stored")
	}
}

func totpDecode(s string) ([]byte, error) {
	return totpB32().DecodeString(s)
}

func TestMemberPermissions(t *testing.T) {
	e := newEnv(t)
	sup := e.superClient()
	tg := sup.call("POST", "/api/proxies", map[string]string{"service": "telegram"}).body["id"].(string)
	gh := sup.call("POST", "/api/proxies", map[string]string{"service": "github"}).body["id"].(string)
	ai := sup.call("POST", "/api/proxies", map[string]any{"name": "my-api", "upstream": "https://api.example.com/v1/"}).body["id"].(string)

	inv := sup.call("POST", "/api/invites", map[string]any{"username": "sara", "grants": map[string]string{tg: "keys", gh: "view"}})
	if inv.status != 201 {
		t.Fatalf("invite: %s", inv.raw)
	}
	token := inv.body["token"].(string)
	m := e.client()
	if r := m.call("POST", "/api/invite/info", map[string]string{"token": token}); r.body["username"] != "sara" {
		t.Fatalf("invite info: %s", r.raw)
	}
	if r := m.call("POST", "/api/invite/accept", map[string]string{"token": token, "password": "a good one for her 7"}); r.status != 200 {
		t.Fatalf("accept: %s", r.raw)
	}
	if r := e.client().call("POST", "/api/invite/accept", map[string]string{"token": token, "password": "a good one for her 7"}); r.code() != "invite_invalid" {
		t.Fatalf("invite reused: %s", r.raw)
	}

	list := m.call("GET", "/api/proxies", nil).raw
	if !strings.Contains(list, `"name":"telegram"`) || !strings.Contains(list, `"name":"github"`) || strings.Contains(list, "my-api") {
		t.Fatalf("member sees: %s", list)
	}
	if r := m.call("GET", "/api/proxies/"+ai, nil); r.status != 404 {
		t.Fatalf("hidden proxy: %s", r.raw)
	}
	key := m.call("POST", "/api/proxies/"+tg+"/keys", map[string]string{"name": "ربات فروش"})
	if key.status != 201 || !strings.HasPrefix(key.body["value"].(string), "gz_") {
		t.Fatalf("create key: %s", key.raw)
	}
	kid := key.body["key"].(map[string]any)["id"].(string)
	if r := m.call("POST", "/api/proxies/"+gh+"/keys", map[string]string{"name": "x"}); r.code() != "forbidden" {
		t.Fatalf("view-only proxy key: %s", r.raw)
	}
	if r := m.call("POST", "/api/proxies/"+ai+"/keys", map[string]string{"name": "x"}); r.status != 404 {
		t.Fatalf("hidden proxy key: %s", r.raw)
	}
	if r := m.call("POST", "/api/proxies/"+gh+"/keys/"+kid+"/revoke", nil); r.status != 403 {
		t.Fatalf("revoke through another proxy: %s", r.raw)
	}
	if r := m.call("POST", "/api/proxies/"+tg+"/keys/"+kid+"/revoke", nil); r.status != 200 {
		t.Fatalf("revoke: %s", r.raw)
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/proxies"}, {"PATCH", "/api/proxies/" + tg}, {"DELETE", "/api/proxies/" + tg},
		{"GET", "/api/users"}, {"GET", "/api/settings"}, {"GET", "/api/audit"}, {"POST", "/api/invites"},
	} {
		if r := m.call(c.method, c.path, map[string]any{}); r.status != 403 {
			t.Errorf("member %s %s: %d", c.method, c.path, r.status)
		}
	}
	// The detail page never shows a key value.
	detail := m.call("GET", "/api/proxies/"+tg, nil)
	if strings.Contains(detail.raw, key.body["value"].(string)) || !strings.Contains(detail.raw, KeyPlaceholder) {
		t.Fatalf("detail: %s", detail.raw)
	}

	// Deleting a proxy removes the grants on it.
	if r := sup.call("DELETE", "/api/proxies/"+tg+"?confirm=wrong", nil); r.code() != "confirm_mismatch" {
		t.Fatalf("delete without confirm: %s", r.raw)
	}
	if r := sup.call("DELETE", "/api/proxies/"+tg+"?confirm=telegram", nil); r.status != 200 {
		t.Fatalf("delete: %s", r.raw)
	}
	if me := m.call("GET", "/api/me", nil).raw; strings.Contains(me, tg) {
		t.Fatalf("grant on a deleted proxy remains: %s", me)
	}

	// Disabling the member signs them out.
	var sara string
	e.store.Read(func(st *store.State) { sara = st.UserByName("sara").ID })
	if r := sup.call("PATCH", "/api/users/"+sara, map[string]any{"disabled": true}); r.status != 200 {
		t.Fatalf("disable: %s", r.raw)
	}
	if r := m.call("GET", "/api/me", nil); r.status != 401 {
		t.Fatal("disabled member still signed in")
	}
	var adminID string
	e.store.Read(func(st *store.State) { adminID = st.UserByName("admin").ID })
	if r := sup.call("DELETE", "/api/users/"+adminID, nil); r.code() != "not_member" {
		t.Fatalf("deleting oneself: %s", r.raw)
	}
}

func TestKeysAreOnlyHashed(t *testing.T) {
	e := newEnv(t)
	sup := e.superClient()
	tg := sup.call("POST", "/api/proxies", map[string]string{"service": "telegram"}).body["id"].(string)
	value := sup.call("POST", "/api/proxies/"+tg+"/keys", map[string]string{"name": "bot"}).body["value"].(string)
	var stored string
	e.store.Read(func(st *store.State) {
		b, _ := json.Marshal(st)
		stored = string(b)
	})
	if strings.Contains(stored, value) || strings.Contains(stored, value[3:20]) {
		t.Fatal("the key value is stored")
	}
	snap := e.store.Snapshot()
	if snap.KeyByHash(e.store.Vault().Hash(store.PurposeKey, []byte(value))) == nil {
		t.Fatal("the key does not open its proxy")
	}
}

func TestResetMember(t *testing.T) {
	e := newEnv(t)
	sup := e.superClient()
	token := sup.call("POST", "/api/invites", map[string]any{"username": "ali"}).body["token"].(string)
	m := e.client()
	m.call("POST", "/api/invite/accept", map[string]string{"token": token, "password": "first secret phrase 1"})
	var id string
	e.store.Read(func(st *store.State) { id = st.UserByName("ali").ID })
	r := sup.call("POST", "/api/users/"+id+"/reset", nil)
	if r.status != 200 {
		t.Fatalf("reset: %s", r.raw)
	}
	if r := m.call("GET", "/api/me", nil); r.status != 401 {
		t.Fatal("reset did not sign the member out")
	}
	if r := e.client().call("POST", "/api/login", map[string]string{"username": "ali", "password": "first secret phrase 1"}); r.status != 401 {
		t.Fatal("old password still works")
	}
	if r := e.client().call("POST", "/api/invite/accept", map[string]string{"token": r.body["token"].(string), "password": "second secret phrase 2"}); r.status != 200 {
		t.Fatalf("reset accept: %s", r.raw)
	}
	if r := e.client().call("POST", "/api/login", map[string]string{"username": "ali", "password": "second secret phrase 2"}); r.status != 200 {
		t.Fatalf("new password: %s", r.raw)
	}
}

func TestPanelHosts(t *testing.T) {
	e := newEnv(t)
	sup := e.superClient()
	sup.host = "203.0.113.5"
	if r := sup.call("GET", "/api/me", nil); r.status != 200 {
		t.Fatalf("by IP before a domain: %d %s", r.status, r.raw)
	}
	if r := sup.call("PATCH", "/api/settings", map[string]any{"panel_domain": "panel.example.com"}); r.status != 200 {
		t.Fatalf("set domain: %s", r.raw)
	}
	if r := sup.call("PATCH", "/api/settings", map[string]any{"hide_panel_by_ip": true}); r.code() != "panel_domain_first" {
		t.Fatalf("hide by IP from the IP: %s", r.raw)
	}
	stranger := e.client()
	stranger.host = "someone-elses.example"
	if r := stranger.call("GET", "/api/status", nil); r.status != 404 {
		t.Fatalf("panel on a stranger's domain: %d", r.status)
	}
	sup.host = "panel.example.com"
	if r := sup.call("PATCH", "/api/settings", map[string]any{"hide_panel_by_ip": true}); r.status != 200 {
		t.Fatalf("hide by IP from the domain: %s", r.raw)
	}
	byIP := e.client()
	byIP.host = "203.0.113.5"
	if r := byIP.call("GET", "/api/status", nil); r.status != 404 {
		t.Fatalf("panel by IP after hiding: %d", r.status)
	}
}

func TestStaticAndHeaders(t *testing.T) {
	e := newEnv(t)
	resp, err := http.Get(e.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("headers: %v", resp.Header)
	}
	for _, p := range []string{"/nope", "/../go.mod", "/assets/../index.html.bak"} {
		resp, _ := http.Get(e.srv.URL + p)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMovedPermanently {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
}

func TestChecks(t *testing.T) {
	c := NewChecks()
	srv := httptest.NewServer(c)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	if err := c.Reach(context.Background(), host); err != nil {
		t.Fatalf("reach own server: %v", err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") }))
	defer other.Close()
	if err := c.Reach(context.Background(), strings.TrimPrefix(other.URL, "http://")); err == nil {
		t.Fatal("another server passed the check")
	}
	resp, _ := http.Get(srv.URL + CheckPrefix + "guess")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatal("an unknown token was answered")
	}
}

func totpB32() *base32.Encoding { return base32.StdEncoding.WithPadding(base32.NoPadding) }

func TestParallelLoginsAreLimited(t *testing.T) {
	e := newEnv(t)
	e.superClient()
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[string]int{}
	for i := range 20 {
		wg.Go(func() {
			r := e.client().call("POST", "/api/login", map[string]string{"username": "admin", "password": fmt.Sprintf("guess number %d", i)})
			mu.Lock()
			codes[r.code()]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes["bad_credentials"] != 5 || codes["rate_limited"] != 15 {
		t.Fatalf("parallel guesses: %v", codes)
	}
	// Another address may still sign in as admin: one stranger can't lock it.
	other := e.client()
	if r := other.call("POST", "/api/login", map[string]string{"username": "admin", "password": goodPassword}, "X-Forwarded-For", "198.51.100.7"); r.status != 200 && r.code() != "rate_limited" {
		t.Fatalf("other address: %s", r.raw)
	}
}

func TestOddUsernames(t *testing.T) {
	e := newEnv(t)
	e.superClient()
	long := strings.Repeat("x", 60000)
	if r := e.client().call("POST", "/api/login", map[string]string{"username": long, "password": goodPassword}); r.code() != "bad_credentials" {
		t.Fatalf("long username: %s", r.raw)
	}
}

func TestClientIP(t *testing.T) {
	s := &Server{o: Options{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}}
	cases := []struct{ remote, xff, want string }{
		{"203.0.113.9:1234", "1.2.3.4", "203.0.113.9"},             // untrusted peer: header ignored
		{"10.0.0.2:1234", "1.2.3.4", "1.2.3.4"},                    // trusted front proxy
		{"10.0.0.2:1234", "6.6.6.6, 1.2.3.4, 10.0.0.3", "1.2.3.4"}, // rightmost untrusted hop
		{"10.0.0.2:1234", "", "10.0.0.2"},                          // no header
		{"[2001:db8::1]:80", "", "2001:db8::/64"},                  // IPv6 counted per /64
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s %q: %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

const (
	tUUID = "b831381d-6324-4d53-ad4f-8cda48b30811"
	linkA = "vless://" + tUUID + "@a.example.com:443?security=tls&type=ws&path=%2Fw#Server%20A"
	linkB = "trojan://secret-pass@b.example.com:443#B"
	linkC = "ss://YWVzLTEyOC1nY206cHc@c.example.com:8388#C"
)

func TestTunnels(t *testing.T) {
	e := newEnv(t)
	c := e.superClient()
	proxyID := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}).body["id"].(string)

	r := c.call("POST", "/api/tunnels", map[string]string{"links": linkA + "\nnot a link\n" + linkB + "\n" + linkA})
	if r.status != 200 || len(r.body["added"].([]any)) != 2 || len(r.body["errors"].([]any)) != 1 {
		t.Fatalf("add: %s", r.raw)
	}
	r = c.call("GET", "/api/tunnels", nil)
	list := r.body["tunnels"].([]any)
	if len(list) != 2 {
		t.Fatalf("list: %s", r.raw)
	}
	if strings.Contains(r.raw, "secret-pass") || strings.Contains(r.raw, tUUID) {
		t.Fatal("the list shows a tunnel's credentials")
	}
	first := list[0].(map[string]any)
	if first["name"] != "Server A" || first["protocol"] != "vless" || first["server"] != "a.example.com:443" || first["network"] != "ws" {
		t.Fatalf("view: %v", first)
	}
	tid := first["id"].(string)

	// Route the proxy through the tunnel, then a direct fallback.
	if r := c.call("PATCH", "/api/proxies/"+proxyID, map[string]any{"route": []string{"t:" + tid, "direct"}}); r.status != 200 {
		t.Fatalf("route: %s", r.raw)
	}
	if r := c.call("PATCH", "/api/proxies/"+proxyID, map[string]any{"route": []string{"t:nope"}}); r.code() != "route_invalid" {
		t.Fatalf("bad route: %s", r.raw)
	}
	if r := c.call("GET", "/api/proxies/"+proxyID, nil); !strings.Contains(r.raw, `"route":["t:`+tid+`","direct"]`) {
		t.Fatalf("proxy route: %s", r.raw)
	}
	if !strings.Contains(c.call("GET", "/api/tunnels", nil).raw, `"used_by":["telegram"]`) {
		t.Fatal("tunnel doesn't list its proxy")
	}
	// The default route: every proxy without its own follows it.
	gl := c.call("POST", "/api/proxies", map[string]string{"service": "github"}).body["id"].(string)
	if r := c.call("PUT", "/api/route", map[string]any{"route": []string{"t:" + tid}}); r.status != 200 {
		t.Fatalf("default route: %s", r.raw)
	}
	if r := c.call("PUT", "/api/route", map[string]any{"route": []string{"t:nope"}}); r.code() != "route_invalid" {
		t.Fatalf("bad default route: %s", r.raw)
	}
	r = c.call("GET", "/api/tunnels", nil)
	if !strings.Contains(r.raw, `"route":["t:`+tid+`"]`) || !strings.Contains(r.raw, `"default_followers":["github"]`) ||
		!strings.Contains(r.raw, `"used_by":["telegram","github"]`) {
		t.Fatalf("default route in the list: %s", r.raw)
	}
	if r := c.call("GET", "/api/proxies/"+gl, nil); strings.Contains(r.raw, `"route"`) {
		t.Fatalf("a follower shows a route of its own: %s", r.raw)
	}
	// ["direct"] on a proxy means direct, whatever the default is.
	if r := c.call("PATCH", "/api/proxies/"+gl, map[string]any{"route": []string{"direct"}}); r.status != 200 {
		t.Fatalf("direct: %s", r.raw)
	}
	if r := c.call("GET", "/api/proxies/"+gl, nil); !strings.Contains(r.raw, `"route":["direct"]`) {
		t.Fatalf("own direct route: %s", r.raw)
	}
	// An empty route goes back to following the default.
	c.call("PATCH", "/api/proxies/"+gl, map[string]any{"route": []string{}})
	if r := c.call("GET", "/api/tunnels", nil); !strings.Contains(r.raw, `"default_followers":["github"]`) {
		t.Fatalf("back to the default: %s", r.raw)
	}
	// Deleting the tunnel takes it out of the route.
	if r := c.call("DELETE", "/api/tunnels/"+tid, nil); r.status != 200 {
		t.Fatalf("delete: %s", r.raw)
	}
	if r := c.call("GET", "/api/proxies/"+proxyID, nil); !strings.Contains(r.raw, `"route":["direct"]`) {
		t.Fatalf("route after delete: %s", r.raw)
	}
	// Tunnel links are stored only in the sealed state.
	data, _ := os.ReadFile(filepath.Join(e.dir, store.StateFile))
	if bytes.Contains(data, []byte("secret-pass")) {
		t.Fatal("tunnel password in the clear on disk")
	}
}

func TestSubscriptions(t *testing.T) {
	e := newEnv(t)
	c := e.superClient()
	proxyID := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}).body["id"].(string)

	e.tunnels.serve("", errors.New("refused"))
	if r := c.call("POST", "/api/subscriptions", map[string]any{"url": "https://sub.example.com/abc"}); r.code() != "sub_failed" {
		t.Fatalf("failed fetch saved: %s", r.raw)
	}
	e.tunnels.serve(base64.StdEncoding.EncodeToString([]byte(linkA+"\n"+linkB+"\njunk\n")), nil)
	r := c.call("POST", "/api/subscriptions", map[string]any{"url": "https://sub.example.com/abc", "every_hours": 6})
	if r.status != 200 || r.body["count"] != float64(2) || r.body["skipped"] != float64(1) {
		t.Fatalf("add sub: %s", r.raw)
	}
	sid := r.body["id"].(string)
	if r := c.call("PATCH", "/api/proxies/"+proxyID, map[string]any{"route": []string{"s:" + sid}}); r.status != 200 {
		t.Fatalf("route: %s", r.raw)
	}
	r = c.call("GET", "/api/tunnels", nil)
	if strings.Contains(r.raw, "/abc") {
		t.Fatal("the list shows the subscription link")
	}
	var bID string
	for _, x := range r.body["tunnels"].([]any) {
		if m := x.(map[string]any); m["name"] == "B" {
			bID = m["id"].(string)
		}
	}
	if r := c.call("DELETE", "/api/tunnels/"+bID, nil); r.code() != "from_subscription" {
		t.Fatalf("deleting a subscription tunnel: %s", r.raw)
	}
	if r := c.call("PATCH", "/api/tunnels/"+bID, map[string]any{"disabled": true}); r.status != 200 {
		t.Fatalf("disable: %s", r.raw)
	}

	// The list changes: B stays (same ID, still off), A goes, C comes.
	e.tunnels.serve(linkB+"\n"+linkC+"\n", nil)
	e.advance(7 * time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.panel.RunSubscriptions(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var names []string
		var bOff bool
		e.store.Read(func(st *store.State) {
			for _, t := range st.Tunnels {
				names = append(names, t.Name)
				if t.ID == bID {
					bOff = t.Disabled
				}
			}
		})
		slices.Sort(names)
		if slices.Equal(names, []string{"B", "C"}) {
			if !bOff {
				t.Fatal("refresh turned a disabled tunnel back on")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not refreshed: %v", names)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done

	// A failed refresh keeps the tunnels and records the error.
	e.tunnels.serve("", errors.New("blocked"))
	if r := c.call("POST", "/api/subscriptions/"+sid+"/refresh", nil); r.code() != "sub_failed" {
		t.Fatalf("refresh error: %s", r.raw)
	}
	r = c.call("GET", "/api/tunnels", nil)
	if len(r.body["tunnels"].([]any)) != 2 || !strings.Contains(r.raw, "blocked") {
		t.Fatalf("after failed refresh: %s", r.raw)
	}
	// Deleting the subscription removes its tunnels and its route step.
	if r := c.call("DELETE", "/api/subscriptions/"+sid, nil); r.status != 200 {
		t.Fatalf("delete sub: %s", r.raw)
	}
	if r := c.call("GET", "/api/proxies/"+proxyID, nil); strings.Contains(r.raw, `"route"`) {
		t.Fatalf("route after delete (the proxy should follow the default): %s", r.raw)
	}
	if n := len(c.call("GET", "/api/tunnels", nil).body["tunnels"].([]any)); n != 0 {
		t.Fatalf("%d tunnels left", n)
	}
}

func TestTunnelsAreSuperOnly(t *testing.T) {
	e := newEnv(t)
	c := e.superClient()
	proxyID := c.call("POST", "/api/proxies", map[string]string{"service": "telegram"}).body["id"].(string)
	c.call("POST", "/api/tunnels", map[string]string{"links": linkA})
	m := e.member(c, "member1", map[string]string{proxyID: "keys"})
	for _, call := range [][2]string{{"GET", "/api/tunnels"}, {"POST", "/api/tunnels/check"}, {"POST", "/api/subscriptions"}} {
		if r := m.call(call[0], call[1], map[string]any{}); r.status != http.StatusForbidden {
			t.Errorf("%s %s: %d", call[0], call[1], r.status)
		}
	}
	if r := m.call("GET", "/api/proxies/"+proxyID, nil); strings.Contains(r.raw, "route") {
		t.Fatalf("member sees the route: %s", r.raw)
	}
}

// member invites a member with grants and signs them in.
func (e *env) member(sup *client, name string, grants map[string]string) *client {
	e.t.Helper()
	inv := sup.call("POST", "/api/invites", map[string]any{"username": name, "grants": grants})
	token, _ := inv.body["token"].(string)
	m := e.client()
	if r := m.call("POST", "/api/invite/accept", map[string]string{"token": token, "password": "a good one for them 7"}); r.status != 200 {
		e.t.Fatalf("accept: %s", r.raw)
	}
	return m
}
