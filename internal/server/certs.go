package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/vault"
)

// DirectoryURL is the ACME server. Tests point it at a local one.
var DirectoryURL = acme.LetsEncryptURL

// sealedCache is an autocert cache whose files are sealed with the master
// key, so certificate private keys and the ACME account key aren't readable
// from a copy of the disk.
type sealedCache struct {
	dir string
	v   *vault.Vault
}

func (c sealedCache) file(name string) (string, error) {
	// Named by a keyed hash: the names are domains, and a copy of the data
	// must not show which domains this server has.
	if name == "" {
		return "", errors.New("empty cache name")
	}
	return filepath.Join(c.dir, hex.EncodeToString(c.v.Hash("acme name", []byte(name))[:16])+".gzr"), nil
}

func (c sealedCache) Get(_ context.Context, name string) ([]byte, error) {
	path, err := c.file(name)
	if err != nil {
		return nil, err
	}
	data, err := c.v.ReadFile(path, "acme "+name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, autocert.ErrCacheMiss
	}
	return data, err
}

func (c sealedCache) Put(_ context.Context, name string, data []byte) error {
	path, err := c.file(name)
	if err != nil {
		return err
	}
	return c.v.WriteFile(path, "acme "+name, data)
}

func (c sealedCache) Delete(_ context.Context, name string) error {
	path, err := c.file(name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// certs serves Let's Encrypt certificates for the panel and proxy domains,
// and a temporary self-signed one for anything else, such as the IP address.
type certs struct {
	mode  string
	store *store.Store
	cache autocert.Cache
	temp  *tls.Certificate
	fp    string

	// The ACME manager is made when the first domain needs a certificate, so
	// it registers with the email the operator set in the panel by then.
	mu      sync.Mutex
	manager *autocert.Manager
	http01  http.Handler
}

func newCerts(mode, dataDir string, st *store.Store) (*certs, error) {
	c := &certs{mode: mode, store: st}
	if mode == "off" {
		return c, nil
	}
	v := st.Vault()
	temp, err := loadTempCert(filepath.Join(dataDir, "temp-cert.gzr"), v)
	if err != nil {
		return nil, err
	}
	c.temp = temp
	sum := sha256.Sum256(temp.Certificate[0])
	hexes := make([]string, len(sum))
	for i, b := range sum {
		hexes[i] = fmt.Sprintf("%02X", b)
	}
	c.fp = strings.Join(hexes, ":")
	c.cache = sealedCache{dir: filepath.Join(dataDir, "certs"), v: v}
	return c, nil
}

// acme returns the ACME manager, making it on first use.
func (c *certs) acme() *autocert.Manager {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.manager == nil {
		st := c.store
		c.manager = &autocert.Manager{
			Prompt: autocert.AcceptTOS,
			Cache:  c.cache,
			Email:  st.Snapshot().Email,
			Client: &acme.Client{DirectoryURL: DirectoryURL},
			HostPolicy: func(_ context.Context, host string) error {
				if st.Snapshot().AllowsHost(host) {
					return nil
				}
				return fmt.Errorf("gozar: %q is not the panel's or a proxy's domain", host)
			},
		}
		// Asking for the HTTP handler also turns on HTTP-01 challenges, which
		// work where port 443 is filtered for Let's Encrypt but 80 isn't.
		c.http01 = c.manager.HTTPHandler(http.NotFoundHandler())
	}
	return c.manager
}

// httpHandler answers ACME HTTP-01 challenges on port 80 and passes
// everything else to next.
func (c *certs) httpHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.mode == "off" || !strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			next.ServeHTTP(w, r)
			return
		}
		c.acme()
		c.mu.Lock()
		h := c.http01
		c.mu.Unlock()
		h.ServeHTTP(w, r)
	})
}

func (c *certs) Mode() string        { return c.mode }
func (c *certs) Fingerprint() string { return c.fp }

// getCertificate picks the certificate for a TLS handshake.
func (c *certs) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	name := strings.TrimSuffix(strings.ToLower(hello.ServerName), ".")
	if name == "" || net.ParseIP(name) != nil || !c.store.Snapshot().AllowsHost(name) {
		return c.temp, nil
	}
	// ACME TLS-ALPN challenges come with a special protocol; autocert handles them.
	cert, err := c.acme().GetCertificate(hello)
	if err != nil {
		// No certificate yet (DNS not ready, rate limit): don't fail the
		// handshake; the temporary one at least lets the panel open.
		return c.temp, nil //nolint:nilerr // falling back on purpose
	}
	return cert, nil
}

func (c *certs) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: c.getCertificate,
		NextProtos:     []string{"h2", "http/1.1", acme.ALPNProto},
	}
}

// Ensure gets the certificate for host now, and returns when it expires.
func (c *certs) Ensure(ctx context.Context, host string) (time.Time, error) {
	if c.mode == "off" {
		return time.Time{}, errors.New("certificates are handled outside gozar (tls: off)")
	}
	m := c.acme()
	type result struct {
		cert *tls.Certificate
		err  error
	}
	done := make(chan result, 1)
	go func() {
		cert, err := m.GetCertificate(&tls.ClientHelloInfo{
			ServerName:        host,
			SignatureSchemes:  []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
			SupportedCurves:   []tls.CurveID{tls.CurveP256},
			CipherSuites:      []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
			SupportedVersions: []uint16{tls.VersionTLS13, tls.VersionTLS12},
		})
		done <- result{cert, err}
	}()
	select {
	case <-ctx.Done():
		return time.Time{}, errors.New("still waiting for Let's Encrypt; check again in a minute")
	case r := <-done:
		if r.err != nil {
			return time.Time{}, r.err
		}
		leaf := r.cert.Leaf
		if leaf == nil {
			if leaf, r.err = x509.ParseCertificate(r.cert.Certificate[0]); r.err != nil {
				return time.Time{}, r.err
			}
		}
		return leaf.NotAfter, nil
	}
}

// loadTempCert reads the temporary certificate, or makes one. It is kept, so
// its fingerprint stays the same and people can check it once.
func loadTempCert(path string, v *vault.Vault) (*tls.Certificate, error) {
	if data, err := v.ReadFile(path, "temp cert"); err == nil {
		certPEM, rest := pem.Decode(data)
		keyPEM, _ := pem.Decode(rest)
		if certPEM != nil && keyPEM != nil {
			c, err := tls.X509KeyPair(pem.EncodeToMemory(certPEM), pem.EncodeToMemory(keyPEM))
			if err == nil {
				return &c, nil
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "gozar temporary certificate"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := v.WriteFile(path, "temp cert", append(certPEM, keyPEM...)); err != nil {
		return nil, err
	}
	c, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	return &c, nil
}
