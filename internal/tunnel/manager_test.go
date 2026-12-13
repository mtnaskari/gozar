package tunnel

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"

	// Server sides, for the test's own Xray server only.
	_ "github.com/xtls/xray-core/proxy/vless/inbound"
	_ "github.com/xtls/xray-core/proxy/vmess/inbound"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

type ports struct {
	vless, vmess, ss, socks, trojan, wg, dead int
	// The client's private key and the server's public key.
	wgKey, wgPub string
}

// wgKeys returns a fresh X25519 key pair, base64 encoded as WireGuard does.
func wgKeys(t *testing.T) (priv, pub string) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k.Bytes()), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
}

// xrayServer starts an Xray server with one inbound per protocol. Whatever
// address a client asks for, the server connects to upstream (host:port), so a
// test can name an address only the server "reaches": a request that arrives
// went through a tunnel. That also suits WireGuard, whose client keeps
// 127.0.0.1 to itself. Xray refuses private addresses by default, so the
// server allows the ones the tests use.
func xrayServer(t *testing.T, upstream string) ports {
	t.Helper()
	p := ports{vless: freePort(t), vmess: freePort(t), ss: freePort(t), socks: freePort(t), trojan: freePort(t), wg: freePort(t), dead: freePort(t)}
	var serverKey, clientPub string
	serverKey, p.wgPub = wgKeys(t)
	p.wgKey, clientPub = wgKeys(t)
	cfg := fmt.Sprintf(`{
	  "log": {"loglevel": "none"},
	  "inbounds": [
	    {"listen": "127.0.0.1", "port": %d, "protocol": "vless", "settings": {"clients": [{"id": %q}], "decryption": "none"}},
	    {"listen": "127.0.0.1", "port": %d, "protocol": "vmess", "settings": {"clients": [{"id": %q}]}},
	    {"listen": "127.0.0.1", "port": %d, "protocol": "shadowsocks", "settings": {"method": "aes-128-gcm", "password": "pw", "network": "tcp"}},
	    {"listen": "127.0.0.1", "port": %d, "protocol": "socks", "settings": {"auth": "password", "accounts": [{"user": "u", "pass": "p"}]}},
	    {"listen": "127.0.0.1", "port": %d, "protocol": "trojan", "settings": {"clients": [{"password": "tpw"}]}},
	    {"listen": "127.0.0.1", "port": %d, "protocol": "wireguard", "settings": {"secretKey": %q, "peers": [{"publicKey": %q, "allowedIPs": ["10.9.0.2/32"]}]}}
	  ],
	  "outbounds": [{"protocol": "freedom", "settings": {"redirect": %q, "firewall": [{"action": "allow", "ip": ["127.0.0.0/8", "192.0.2.0/24"]}]}}]
	}`, p.vless, uuid, p.vmess, uuid, p.ss, p.socks, p.trojan, p.wg, serverKey, clientPub, upstream)
	c, err := serial.DecodeJSONConfig(strings.NewReader(cfg))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := c.Build()
	if err != nil {
		t.Fatal(err)
	}
	inst, err := core.New(pb)
	if err != nil {
		t.Fatal(err)
	}
	if err := inst.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	return p
}

func links(p ports) map[string]string {
	vm := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, `{"v":"2","add":"127.0.0.1","port":"%d","id":%q,"net":"tcp","tls":""}`, p.vmess, uuid))
	ss := base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:pw"))
	return map[string]string{
		"vless": fmt.Sprintf("vless://%s@127.0.0.1:%d?type=tcp&security=none", uuid, p.vless),
		"vmess": "vmess://" + vm,
		"ss":    fmt.Sprintf("ss://%s@127.0.0.1:%d", ss, p.ss),
		"socks": fmt.Sprintf("socks5://u:p@127.0.0.1:%d", p.socks),
		// Trojan normally runs over TLS; the test server has no certificate.
		"trojan": fmt.Sprintf("trojan://tpw@127.0.0.1:%d?security=none", p.trojan),
		"wg":     fmt.Sprintf("wireguard://%s@127.0.0.1:%d?publickey=%s&address=10.9.0.2/32&mtu=1280", url.QueryEscape(p.wgKey), p.wg, url.QueryEscape(p.wgPub)),
		"dead":   fmt.Sprintf("vless://%s@127.0.0.1:%d?type=tcp", uuid, p.dead),
	}
}

func upstream(t *testing.T) *httptest.Server {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/probe" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		b, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %s", r.Method, r.URL.Path, b)
	}))
	t.Cleanup(up.Close)
	return up
}

func newManager(t *testing.T, probe string) *Manager {
	t.Helper()
	m, err := New(Options{ProbeURL: probe, Every: time.Hour, Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func send(t *testing.T, rt http.RoundTripper, method, url, body string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequestWithContext(ctx, method, url, rd)
	if body != "" {
		// Like an incoming request: the body can't be replayed.
		req.GetBody = nil
		req.Body = io.NopCloser(req.Body)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func TestEveryProtocol(t *testing.T) {
	up := upstream(t)
	p := xrayServer(t, up.Listener.Addr().String())
	// 192.0.2.10 (TEST-NET-1) leads nowhere: only the tunnel server's redirect
	// reaches the upstream, so every answer proves the tunnel carried it.
	far := fmt.Sprintf("http://192.0.2.10:%d", up.Listener.Addr().(*net.TCPAddr).Port)
	m := newManager(t, far+"/probe")
	l := links(p)
	var specs []Spec
	for name, link := range l {
		specs = append(specs, Spec{ID: name, Link: link})
	}
	m.Sync(specs)
	for _, name := range []string{"vless", "vmess", "ss", "socks", "trojan", "wg"} {
		got, err := send(t, m.Route([]string{TunnelPrefix + name}), http.MethodPost, far+"/x", "hello "+name)
		if err != nil || got != "POST /x hello "+name {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	m.CheckNow(context.Background())
	h := m.Health()
	for _, name := range []string{"vless", "vmess", "ss", "socks", "trojan", "wg"} {
		if h[name].State != Up || h[name].Latency <= 0 {
			t.Errorf("%s health: %+v", name, h[name])
		}
	}
	if h["dead"].State != Down || h["dead"].Error == "" {
		t.Errorf("dead health: %+v", h["dead"])
	}
}

func TestFallback(t *testing.T) {
	up := upstream(t)
	p := xrayServer(t, up.Listener.Addr().String())
	m := newManager(t, up.URL+"/probe")
	l := links(p)
	m.Sync([]Spec{{ID: "dead", Link: l["dead"]}, {ID: "good", Link: l["vless"]}})
	route := m.Route([]string{TunnelPrefix + "dead", TunnelPrefix + "good"})

	// Before any check: the dead tunnel is tried first, and a GET moves on.
	if got, err := send(t, route, http.MethodGet, up.URL+"/a", ""); err != nil || got != "GET /a " {
		t.Fatalf("GET fallback: %q %v", got, err)
	}
	// A POST to a plain-HTTP upstream whose body was already sent into the
	// dead tunnel must not be sent again.
	if _, err := send(t, route, http.MethodPost, up.URL+"/b", "once"); err == nil {
		t.Log("POST went through: the dead tunnel failed before reading the body")
	}
	// Once checked, the dead tunnel goes last and the POST works at once.
	m.CheckNow(context.Background())
	if got, err := send(t, route, http.MethodPost, up.URL+"/c", "body"); err != nil || got != "POST /c body" {
		t.Fatalf("after check: %q %v", got, err)
	}
	if c := m.candidates([]string{TunnelPrefix + "dead", TunnelPrefix + "good"}); c[0].tag != "good" {
		t.Fatalf("order: %v", c)
	}
}

func TestSubscriptionGroup(t *testing.T) {
	up := upstream(t)
	p := xrayServer(t, up.Listener.Addr().String())
	m := newManager(t, up.URL+"/probe")
	l := links(p)
	m.Sync([]Spec{{ID: "a", SubID: "sub", Link: l["dead"]}, {ID: "b", SubID: "sub", Link: l["ss"]}, {ID: "c", Link: l["vless"]}})
	m.CheckNow(context.Background())
	c := m.candidates([]string{SubPrefix + "sub", Direct})
	if len(c) != 3 || c[0].tag != "b" || c[1].tag != "" || c[2].tag != "a" {
		t.Fatalf("candidates: %+v", c)
	}
	if got, err := send(t, m.Route([]string{SubPrefix + "sub"}), http.MethodGet, up.URL+"/s", ""); err != nil || got != "GET /s " {
		t.Fatalf("sub route: %q %v", got, err)
	}
	// Removing a tunnel takes it out of routes at once.
	m.Sync([]Spec{{ID: "c", Link: l["vless"]}})
	if _, err := send(t, m.Route([]string{SubPrefix + "sub"}), http.MethodGet, up.URL+"/s", ""); !errors.Is(err, ErrNoRoute) {
		t.Fatalf("empty sub: %v", err)
	}
}

func TestSyncKeepsUnchanged(t *testing.T) {
	p := xrayServer(t, "127.0.0.1:1")
	m := newManager(t, "http://127.0.0.1:1/")
	l := links(p)
	m.Sync([]Spec{{ID: "a", Link: l["vless"]}})
	m.mu.Lock()
	first := m.tunnels["a"]
	m.mu.Unlock()
	m.Sync([]Spec{{ID: "a", Link: l["vless"]}})
	m.mu.Lock()
	same := m.tunnels["a"] == first
	m.mu.Unlock()
	if !same {
		t.Fatal("an unchanged tunnel was restarted")
	}
	m.Sync([]Spec{{ID: "a", Link: l["ss"]}})
	m.mu.Lock()
	changed := m.tunnels["a"] != first
	m.mu.Unlock()
	if !changed {
		t.Fatal("a changed tunnel kept its old config")
	}
}

// TestNoDoubleSend checks that a request that may have reached the service is
// not sent again through the next tunnel: here, a POST without a body to an
// HTTPS service that takes the request and then drops the connection.
func TestNoDoubleSend(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		c, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = c.Close()
		}
	}))
	t.Cleanup(up.Close)
	p := xrayServer(t, up.Listener.Addr().String())
	m := newManager(t, "http://127.0.0.1:1/")
	m.tlsConfig = up.Client().Transport.(*http.Transport).TLSClientConfig
	l := links(p)
	m.Sync([]Spec{{ID: "a", Link: l["vless"]}, {ID: "b", Link: l["vmess"]}})
	route := m.Route([]string{TunnelPrefix + "a", TunnelPrefix + "b"})

	if _, err := send(t, route, http.MethodPost, up.URL+"/send", ""); err == nil {
		t.Fatal("POST: want an error")
	}
	if n := hits.Swap(0); n != 1 {
		t.Errorf("POST reached the service %d times, want 1", n)
	}
	// A GET is safe to repeat, so it goes on to the second tunnel.
	if _, err := send(t, route, http.MethodGet, up.URL+"/read", ""); err == nil {
		t.Fatal("GET: want an error")
	}
	if n := hits.Load(); n != 2 {
		t.Errorf("GET reached the service %d times, want 2", n)
	}
}
