package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/config"
)

const key = "gz_servertestservertestserver"

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func init() {
	ReloadInterval = 50 * time.Millisecond
	Prewarm = false
}

// start runs gozar with the given YAML and returns its addresses.
func start(t *testing.T, yaml string) (path string, addrs []string, logs *logBuf) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "gozar.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	logs = &logBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan []string, 1)
	done := make(chan error, 1)
	cfgPath, logger := path, slog.New(slog.NewTextHandler(logs, nil))
	go func() {
		done <- Run(ctx, cfgPath, logger, func(a []string) { ready <- a })
	}()
	select {
	case addrs = <-ready:
	case err := <-done:
		t.Fatalf("Run: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("not ready")
	}
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("Run did not stop")
		}
	})
	return path, addrs, logs
}

func upstream(t *testing.T) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "upstream "+r.URL.Path)
	}))
	t.Cleanup(up.Close)
	return up
}

func status(t *testing.T, c *http.Client, url string) (int, string) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestRunPlainAndReload(t *testing.T) {
	up := upstream(t)
	path, addrs, logs := start(t, "tls: \"off\"\nlisten: 127.0.0.1:0\nkeys: [{name: admin, key: "+key+"}]\nservices: [{name: svc, upstream: \""+up.URL+"\"}]\n")
	base := "http://" + addrs[0]
	if code, body := status(t, http.DefaultClient, base+"/"+key+"/svc/hello"); code != 200 || body != "upstream /hello" {
		t.Fatalf("%d %q", code, body)
	}

	// Add a key the way the CLI does, and wait for it to work.
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	newKey, err := c.AddKey("bob")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { code, _ := status(t, http.DefaultClient, base+"/"+newKey+"/svc/x"); return code == 200 })

	// A broken file is reported and the running configuration is kept.
	if err := os.WriteFile(path, []byte("tls: maybe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(logs.String(), "configuration not reloaded") })
	if code, _ := status(t, http.DefaultClient, base+"/"+newKey+"/svc/x"); code != 200 {
		t.Fatalf("lost the configuration after a bad reload: %d", code)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// selfSigned writes a certificate for localhost and returns a pool that trusts it.
func selfSigned(t *testing.T, dir string) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o600)
	cert, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	return certFile, keyFile, pool
}

func TestRunTLSFiles(t *testing.T) {
	up := upstream(t)
	certFile, keyFile, pool := selfSigned(t, t.TempDir())
	_, addrs, _ := start(t, "tls: files\nlisten: 127.0.0.1:0\ncert_file: "+certFile+"\nkey_file: "+keyFile+
		"\nkeys: [{name: admin, key: "+key+"}]\nservices: [{name: svc, upstream: \""+up.URL+"\"}]\n")
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}, ForceAttemptHTTP2: true}}
	resp, err := client.Get("https://" + addrs[0] + "/" + key + "/svc/secure")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(b) != "upstream /secure" {
		t.Fatalf("%d %q", resp.StatusCode, b)
	}
	if resp.ProtoMajor != 2 {
		t.Fatalf("protocol %s, want HTTP/2", resp.Proto)
	}
}

func TestRunTLSFilesMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gozar.yaml")
	os.WriteFile(path, []byte("tls: files\nlisten: 127.0.0.1:0\ncert_file: /nope.pem\nkey_file: /nope.key\nkeys: [{name: a, key: "+key+"}]\nservices: [{name: telegram}]\n"), 0o600)
	err := Run(context.Background(), path, slog.New(slog.DiscardHandler), nil)
	if err == nil || !strings.Contains(err.Error(), "load certificate") {
		t.Fatalf("got %v", err)
	}
}

func TestRunAutoTLS(t *testing.T) {
	dir := t.TempDir()
	_, addrs, _ := start(t, "domain: gozar.test\ntls: auto\nlisten: 127.0.0.1:0\nhttp_listen: 127.0.0.1:0\ncache_dir: "+dir+
		"\nkeys: [{name: admin, key: "+key+"}]\nservices: [{name: telegram}]\n")
	if len(addrs) != 2 {
		t.Fatalf("want HTTPS and HTTP listeners, got %v", addrs)
	}
	// Plain HTTP redirects to HTTPS (ACME challenges are served there too).
	req, _ := http.NewRequest(http.MethodGet, "http://"+addrs[1]+"/"+key+"/", nil)
	req.Host = "gozar.test"
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, "https://gozar.test/") {
		t.Fatalf("%d %q", resp.StatusCode, loc)
	}
	// A name that isn't ours gets no certificate, without asking Let's Encrypt.
	conn, err := tls.Dial("tcp", addrs[0], &tls.Config{ServerName: "evil.test", InsecureSkipVerify: true})
	if err == nil {
		conn.Close()
		t.Fatal("handshake for an unknown name succeeded")
	}
}

func TestRunListenError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	path := filepath.Join(t.TempDir(), "gozar.yaml")
	os.WriteFile(path, []byte("tls: \"off\"\nlisten: "+ln.Addr().String()+"\nkeys: [{name: a, key: "+key+"}]\nservices: [{name: telegram}]\n"), 0o600)
	if err := Run(context.Background(), path, slog.New(slog.DiscardHandler), nil); err == nil || !strings.Contains(err.Error(), "listen on") {
		t.Fatalf("got %v", err)
	}
}
