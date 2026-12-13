package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/auth"
	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/vault"
)

func TestMain(m *testing.M) {
	Prewarm = false
	auth.FastForTests()
	os.Exit(m.Run())
}

type running struct {
	addrs []string
	cfg   *config.Config
	stop  func()
	done  chan error
}

func start(t *testing.T, cfg *config.Config) *running {
	t.Helper()
	dir := t.TempDir()
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.MasterKey = filepath.Join(dir, "keys", "master.key")
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := vault.Create(cfg.MasterKey); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{cfg: cfg, done: make(chan error, 1)}
	ready := make(chan []string, 1)
	go func() {
		r.done <- Run(ctx, Options{Config: cfg, Log: slog.New(slog.DiscardHandler), Version: "test", Ready: func(a []string) { ready <- a }})
	}()
	select {
	case r.addrs = <-ready:
	case err := <-r.done:
		cancel()
		t.Fatalf("run: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("not ready")
	}
	r.stop = func() {
		cancel()
		if err := <-r.done; err != nil {
			t.Errorf("run: %v", err)
		}
	}
	return r
}

type browser struct {
	t    *testing.T
	base string
	c    *http.Client
}

func (b *browser) call(method, path string, body any) (int, map[string]any) {
	b.t.Helper()
	var rd io.Reader
	if body != nil {
		buf, _ := json.Marshal(body)
		rd = bytes.NewReader(buf)
	}
	req, _ := http.NewRequest(method, b.base+path, rd)
	req.Header.Set("X-Gozar", "1")
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 300 {
		b.t.Logf("%s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	return resp.StatusCode, out
}

func TestEndToEnd(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gozar-Key") != "" {
			t.Error("the key reached the upstream")
		}
		fmt.Fprintf(w, "upstream %s", r.URL.Path)
	}))
	defer upstream.Close()

	r := start(t, &config.Config{TLS: config.TLSOff, Listen: "127.0.0.1:0"})
	base := "http://" + r.addrs[0]
	jar, _ := cookiejar.New(nil)
	b := &browser{t: t, base: base, c: &http.Client{Jar: jar}}

	code, _ := SetupCode(r.cfg.DataDir)
	if len(code) != 19 {
		t.Fatalf("setup code %q", code)
	}
	if s, _ := b.call("POST", "/api/setup", map[string]string{"code": code, "username": "admin", "password": "correct horse battery"}); s != 200 {
		t.Fatal("setup")
	}
	s, out := b.call("POST", "/api/proxies", map[string]string{"name": "echo", "upstream": upstream.URL + "/v1"})
	if s != 201 {
		t.Fatal("create proxy")
	}
	id := out["id"].(string)
	_, out = b.call("POST", "/api/proxies/"+id+"/keys", map[string]string{"name": "ci"})
	key := out["value"].(string)

	resp, err := http.Get(base + "/" + key + "/hello")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "upstream /v1/hello" {
		t.Fatalf("proxied: %d %q", resp.StatusCode, body)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/models", nil)
	req.Header.Set("X-Gozar-Key", key)
	resp, _ = http.DefaultClient.Do(req)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "upstream /v1/models" {
		t.Fatalf("header key: %q", body)
	}

	// The domain check path answers on the main listener with tls: off.
	resp, _ = http.Get(base + "/.well-known/gozar-check/unknown")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("check path: %d", resp.StatusCode)
	}

	_, out = b.call("GET", "/api/proxies/"+id, nil)
	keys := out["keys"].([]any)
	if keys[0].(map[string]any)["count"].(float64) != 2 {
		t.Fatalf("key count: %v", keys[0])
	}

	// Stop, start again with the same data: the admin, proxy, key and counts remain.
	r.stop()
	for _, name := range []string{"state.gzr", "stats.gzr"} {
		raw, err := os.ReadFile(filepath.Join(r.cfg.DataDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("admin")) || bytes.Contains(raw, []byte("echo")) || bytes.Contains(raw, []byte(key[3:12])) {
			t.Fatalf("%s is readable", name)
		}
	}
	cfg := *r.cfg
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg.Listen = "127.0.0.1:0"
	ready := make(chan []string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{Config: &cfg, Log: slog.New(slog.DiscardHandler), Ready: func(a []string) { ready <- a }})
	}()
	addrs := <-ready
	resp, err = http.Get("http://" + addrs[0] + "/" + key + "/again")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "upstream /v1/again" {
		t.Fatalf("after restart: %q", body)
	}
	if c, _ := SetupCode(cfg.DataDir); c != "" {
		t.Fatal("setup code back after restart")
	}
	// A second gozar on the same data refuses to start.
	if err := Run(ctx, Options{Config: &cfg, Log: slog.New(slog.DiscardHandler)}); err == nil || !strings.Contains(err.Error(), "another gozar") {
		t.Fatalf("second gozar: %v", err)
	}
	cancel()
	<-done
}

func TestTemporaryCertificate(t *testing.T) {
	r := start(t, &config.Config{TLS: config.TLSAuto, Listen: "127.0.0.1:0", HTTPListen: "127.0.0.1:0"})
	defer r.stop()
	var seen []byte
	c := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // checking the temporary certificate by hand
			VerifyConnection: func(cs tls.ConnectionState) error {
				seen = cs.PeerCertificates[0].Raw
				return nil
			},
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := c.Get("https://" + r.addrs[0] + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	var status map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&status)
	resp.Body.Close()
	sum := sha256.Sum256(seen)
	if fp, _ := status["fingerprint"].(string); !strings.HasPrefix(fp, fmt.Sprintf("%02X:%02X", sum[0], sum[1])) {
		t.Fatalf("fingerprint %q does not match the served certificate", fp)
	}
	if resp.Header.Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS on the IP address")
	}

	// Port 80 redirects to HTTPS, and answers the domain check.
	resp, err = c.Get("http://" + r.addrs[1] + "/some/page?q=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMovedPermanently || !strings.HasPrefix(resp.Header.Get("Location"), "https://127.0.0.1/some/page?q=1") {
		t.Fatalf("redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = c.Post("http://"+r.addrs[1]+"/x", "text/plain", strings.NewReader("secret"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST over HTTP: %d", resp.StatusCode)
	}
	// The temporary certificate is sealed on disk, and kept across restarts.
	raw, _ := os.ReadFile(filepath.Join(r.cfg.DataDir, "temp-cert.gzr"))
	if len(raw) == 0 || bytes.Contains(raw, []byte("PRIVATE KEY")) {
		t.Fatal("temporary certificate not sealed")
	}
}

func TestCacheNamesHideDomains(t *testing.T) {
	v, _ := vault.New(vault.NewKey())
	c := sealedCache{dir: t.TempDir(), v: v}
	if err := c.Put(context.Background(), "panel.example.com", []byte("cert")); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(c.dir)
	if len(entries) != 1 || strings.Contains(entries[0].Name(), "example") {
		t.Fatalf("cache files: %v", entries)
	}
	if got, err := c.Get(context.Background(), "panel.example.com"); err != nil || string(got) != "cert" {
		t.Fatalf("get: %q %v", got, err)
	}
	if err := c.Delete(context.Background(), "panel.example.com"); err != nil {
		t.Fatal(err)
	}
}
