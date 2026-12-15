package tunnel

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
)

// selfSigned writes a certificate for name and returns its files and its
// SHA-256, as a link's pcs= carries it.
func selfSigned(t *testing.T, name string) (certFile, keyFile, pin string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kd, _ := x509.MarshalECPrivateKey(k)
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	return certFile, keyFile, hex.EncodeToString(sum[:])
}

// TestTransports runs the setups providers actually hand out: TLS with
// WebSocket, gRPC, XHTTP and Vision, Trojan over TLS, and Reality. The
// destination is a name that only the far end "resolves" (its redirect), so
// a tunnel that looked the name up on this side would fail.
func TestTransports(t *testing.T) {
	up := upstream(t)
	decoy := httptest.NewTLSServer(http.NotFoundHandler()) // Reality's cover site
	t.Cleanup(decoy.Close)
	certFile, keyFile, pin := selfSigned(t, "tun.gozar.test")
	k, _ := ecdh.X25519().GenerateKey(rand.Reader)
	rPriv := base64.RawURLEncoding.EncodeToString(k.Bytes())
	rPub := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())

	ws, grpc, xh, vision, trojan, reality := freePort(t), freePort(t), freePort(t), freePort(t), freePort(t), freePort(t)
	// oneTimeLoading: otherwise Xray's server starts a reload goroutine that
	// rewrites the certificate while handshakes read it (a race in Xray's
	// server, which gozar never runs).
	tlsS := fmt.Sprintf(`"security": "tls", "tlsSettings": {"certificates": [{"certificateFile": %q, "keyFile": %q, "oneTimeLoading": true}]}`, certFile, keyFile)
	vless := func(port int, flow, stream string) string {
		return fmt.Sprintf(`{"listen": "127.0.0.1", "port": %d, "protocol": "vless", "settings": {"clients": [{"id": %q, "flow": %q}], "decryption": "none"}, "streamSettings": {%s}}`, port, uuid, flow, stream)
	}
	cfg := fmt.Sprintf(`{"log": {"loglevel": "none"}, "inbounds": [%s, %s, %s, %s, %s, %s],
	  "outbounds": [{"protocol": "freedom", "settings": {"redirect": %q, "firewall": [{"action": "allow", "ip": ["127.0.0.0/8"]}]}}]}`,
		vless(ws, "", `"network": "ws", "wsSettings": {"path": "/ws"}, `+tlsS),
		vless(grpc, "", `"network": "grpc", "grpcSettings": {"serviceName": "gz"}, `+tlsS),
		vless(xh, "", `"network": "xhttp", "xhttpSettings": {"path": "/xh"}, `+tlsS),
		vless(vision, "xtls-rprx-vision", `"network": "tcp", `+tlsS),
		fmt.Sprintf(`{"listen": "127.0.0.1", "port": %d, "protocol": "trojan", "settings": {"clients": [{"password": "tpw"}]}, "streamSettings": {"network": "tcp", %s}}`, trojan, tlsS),
		vless(reality, "xtls-rprx-vision", fmt.Sprintf(`"network": "tcp", "security": "reality", "realitySettings": {"target": %q, "serverNames": ["www.gozar.test"], "privateKey": %q, "shortIds": ["6ba85179e30d4fc2"]}`, decoy.Listener.Addr().String(), rPriv)),
		up.Listener.Addr().String())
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

	tls := "security=tls&sni=tun.gozar.test&pcs=" + pin
	links := map[string]string{
		"ws":      fmt.Sprintf("vless://%s@127.0.0.1:%d?%s&type=ws&path=%%2Fws", uuid, ws, tls),
		"grpc":    fmt.Sprintf("vless://%s@127.0.0.1:%d?%s&type=grpc&serviceName=gz", uuid, grpc, tls),
		"xhttp":   fmt.Sprintf("vless://%s@127.0.0.1:%d?%s&type=xhttp&path=%%2Fxh&mode=auto", uuid, xh, tls),
		"vision":  fmt.Sprintf("vless://%s@127.0.0.1:%d?%s&type=tcp&flow=xtls-rprx-vision&fp=chrome", uuid, vision, tls),
		"trojan":  fmt.Sprintf("trojan://tpw@127.0.0.1:%d?%s", trojan, tls),
		"reality": fmt.Sprintf("vless://%s@127.0.0.1:%d?security=reality&sni=www.gozar.test&fp=chrome&pbk=%s&sid=6ba85179e30d4fc2&type=tcp&flow=xtls-rprx-vision", uuid, reality, rPub),
		// No pin: the self-signed certificate must be refused, with a reason.
		"unpinned":  fmt.Sprintf("trojan://tpw@127.0.0.1:%d?security=tls&sni=tun.gozar.test&allowInsecure=1", trojan),
		"wrong-pbk": fmt.Sprintf("vless://%s@127.0.0.1:%d?security=reality&sni=www.gozar.test&fp=chrome&pbk=%s&sid=6ba85179e30d4fc2&type=tcp", uuid, reality, rPriv),
	}
	far := fmt.Sprintf("http://api.gozar.invalid:%d", up.Listener.Addr().(*net.TCPAddr).Port)
	// gozar's own check timeout: a Reality server's first connection to a
	// new cover site takes a few seconds while it learns the site.
	m, err := New(Options{ProbeURL: far + "/probe", Every: time.Hour, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	var specs []Spec
	for name, l := range links {
		specs = append(specs, Spec{ID: name, Link: l})
	}
	m.Sync(specs)
	for _, name := range []string{"ws", "grpc", "xhttp", "vision", "trojan", "reality"} {
		got, err := send(t, m.Route([]string{TunnelPrefix + name}), http.MethodPost, far+"/x", "hello "+name)
		if err != nil || got != "POST /x hello "+name {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	m.CheckNow(context.Background())
	h := m.Health()
	for _, name := range []string{"ws", "grpc", "xhttp", "vision", "trojan", "reality"} {
		if h[name].State != Up {
			t.Errorf("%s health: %+v", name, h[name])
		}
	}
	if e := h["unpinned"].Error; h["unpinned"].State != Down || !strings.Contains(e, "not trusted") || !strings.Contains(e, "pcs=") {
		t.Errorf("unpinned health: %+v", h["unpinned"])
	}
	// A wrong Reality key leaves the client facing the cover site's own
	// certificate.
	if e := h["wrong-pbk"].Error; h["wrong-pbk"].State != Down || !strings.Contains(e, "pbk") {
		t.Errorf("wrong-pbk health: %+v", h["wrong-pbk"])
	}
	// The proxy's own error carries the reason too.
	if _, err := send(t, m.Route([]string{TunnelPrefix + "unpinned"}), http.MethodGet, far+"/y", ""); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Errorf("unpinned request: %v", err)
	}
}

// TestWireGuardDualStack: a WireGuard file with IPv4 and IPv6 addresses
// works with a server that has no IPv6 way out (the client must not try
// IPv6 first), and names are looked up through the tunnel.
func TestWireGuardDualStack(t *testing.T) {
	up := upstream(t)
	port := freePort(t)
	serverKey, serverPub := wgKeys(t)
	clientKey, clientPub := wgKeys(t)
	// The server sends IPv4 to the upstream and drops IPv6, like a VPS
	// without IPv6. Its DNS gives names under gozar.test an IPv4 and an IPv6
	// address (not 127.0.0.1: the client's WireGuard keeps that to itself).
	cfg := fmt.Sprintf(`{"log": {"loglevel": "none"},
	  "dns": {"hosts": {"domain:gozar.test": ["192.0.2.10", "2001:db8::10"]}, "servers": ["localhost"]},
	  "inbounds": [{"listen": "127.0.0.1", "port": %d, "protocol": "wireguard", "settings": {"secretKey": %q, "peers": [{"publicKey": %q, "allowedIPs": ["10.9.0.2/32", "fd09::2/128"]}]}}],
	  "outbounds": [
	    {"tag": "v4", "protocol": "freedom", "settings": {"redirect": %q, "firewall": [{"action": "allow", "ip": ["127.0.0.0/8", "192.0.2.0/24"]}]}},
	    {"tag": "dns", "protocol": "dns"},
	    {"tag": "no-v6", "protocol": "blackhole"}],
	  "routing": {"rules": [
	    {"port": "53", "outboundTag": "dns"},
	    {"ip": ["::/0"], "outboundTag": "no-v6"}]}}`, port, serverKey, clientPub, up.Listener.Addr().String())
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

	conf := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.9.0.2/32, fd09::2/128\nDNS = 1.1.1.1, 2606:4700:4700::1111\nMTU = 1280\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0, ::/0\nEndpoint = 127.0.0.1:%d\n", clientKey, serverPub, port)
	m := newManager(t, "http://127.0.0.1:1/")
	m.Sync([]Spec{{ID: "wg", Link: conf}})
	far := fmt.Sprintf("http://api.gozar.test:%d", up.Listener.Addr().(*net.TCPAddr).Port)
	got, err := send(t, m.Route([]string{TunnelPrefix + "wg"}), http.MethodPost, far+"/x", "hello")
	if err != nil || got != "POST /x hello" {
		t.Fatalf("wireguard by name: %q %v", got, err)
	}
}
