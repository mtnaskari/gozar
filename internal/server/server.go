// Package server runs the gozar listeners, gets TLS certificates and reloads
// the configuration while running.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/proxy"
)

// ReloadInterval is how often the configuration file is checked for changes.
var ReloadInterval = 2 * time.Second

// Prewarm asks Let's Encrypt for every certificate at start. Tests turn it off.
var Prewarm = true

// Run serves until ctx is done. Ready, if not nil, receives the bound
// addresses once every listener is open.
func Run(ctx context.Context, path string, log *slog.Logger, ready func(addrs []string)) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	h := proxy.New(cfg, log, nil)

	var servers []*http.Server
	var listeners []net.Listener
	newServer := func(handler http.Handler) *http.Server {
		return &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    1 << 20,
			// TLS handshake errors from scanners are noise.
			ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug),
		}
	}
	var lc net.ListenConfig
	listen := func(addr string) (net.Listener, error) {
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("listen on %s: %w", addr, err)
		}
		listeners = append(listeners, ln)
		return ln, nil
	}
	closeAll := func() {
		for _, ln := range listeners {
			ln.Close() //nolint:gosec // already failing
		}
	}

	var manager *autocert.Manager
	switch cfg.TLS {
	case config.TLSOff:
		ln, err := listen(cfg.Listen)
		if err != nil {
			return err
		}
		srv := newServer(h)
		servers = append(servers, srv)
		go serve(log, srv, ln)
	case config.TLSFiles:
		certs := &fileCert{cert: cfg.CertFile, key: cfg.KeyFile}
		if _, err := certs.get(nil); err != nil {
			return fmt.Errorf("load certificate: %w", err)
		}
		ln, err := listen(cfg.Listen)
		if err != nil {
			return err
		}
		srv := newServer(h)
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certs.get, NextProtos: []string{"h2", "http/1.1"}}
		servers = append(servers, srv)
		go serveTLS(log, srv, ln)
	case config.TLSAuto:
		if err := os.MkdirAll(cfg.CacheDir, 0o700); err != nil {
			return fmt.Errorf("certificate cache: %w", err)
		}
		manager = &autocert.Manager{
			Prompt: autocert.AcceptTOS,
			Cache:  autocert.DirCache(cfg.CacheDir),
			Email:  cfg.Email,
			HostPolicy: func(_ context.Context, host string) error {
				c := h.Config()
				if host == c.Domain || c.ServiceByHost(host) != nil {
					return nil
				}
				return fmt.Errorf("gozar: no certificate for %q", host)
			},
		}
		ln, err := listen(cfg.Listen)
		if err != nil {
			return err
		}
		lnHTTP, err := listen(cfg.HTTPListen)
		if err != nil {
			closeAll()
			return err
		}
		srv := newServer(h)
		srv.TLSConfig = manager.TLSConfig()
		srv.TLSConfig.MinVersion = tls.VersionTLS12
		redirect := newServer(manager.HTTPHandler(nil)) // ACME challenges, and a redirect to HTTPS for the rest
		servers = append(servers, srv, redirect)
		go serveTLS(log, srv, ln)
		go serve(log, redirect, lnHTTP)
	}

	addrs := make([]string, 0, len(listeners))
	for _, ln := range listeners {
		addrs = append(addrs, ln.Addr().String())
	}
	log.Info("gozar is running", "tls", cfg.TLS, "listen", addrs, "domain", cfg.Domain, "services", len(cfg.Services), "keys", len(cfg.Keys))
	log.Info("run 'gozar urls' to see your base URLs")
	if ready != nil {
		ready(addrs)
	}
	if manager != nil && Prewarm {
		go prewarm(ctx, log, manager, cfg)
	}

	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go watch(ctx, log, path, h, hup)

	<-ctx.Done()
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Go(func() {
			if err := srv.Shutdown(sctx); err != nil {
				srv.Close() //nolint:gosec // forcing open streams closed
			}
		})
	}
	wg.Wait()
	return nil
}

func serve(log *slog.Logger, srv *http.Server, ln net.Listener) {
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server stopped", "error", err)
	}
}

// serveTLS serves HTTPS, with HTTP/2, using the certificates in srv.TLSConfig.
func serveTLS(log *slog.Logger, srv *http.Server, ln net.Listener) {
	if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server stopped", "error", err)
	}
}

// prewarm asks for every certificate right away, so the first real request
// isn't slow and a DNS mistake shows up in the log at once.
func prewarm(ctx context.Context, log *slog.Logger, m *autocert.Manager, cfg *config.Config) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Second):
	}
	hosts := []string{cfg.Domain}
	for _, s := range cfg.Services {
		hosts = append(hosts, s.Name+"."+cfg.Domain)
	}
	for _, host := range hosts {
		if ctx.Err() != nil {
			return
		}
		hello := &tls.ClientHelloInfo{
			ServerName:        host,
			SignatureSchemes:  []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
			SupportedCurves:   []tls.CurveID{tls.CurveP256},
			CipherSuites:      []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
			SupportedVersions: []uint16{tls.VersionTLS13, tls.VersionTLS12},
		}
		if _, err := m.GetCertificate(hello); err != nil {
			log.Warn("no certificate yet; check that DNS for this name points at this server and ports 80 and 443 are open",
				"host", host, "error", err.Error())
			continue
		}
		log.Info("certificate ready", "host", host)
	}
}

// watch reloads the configuration when the file changes or on SIGHUP. A file
// that doesn't load is reported and the running configuration is kept.
func watch(ctx context.Context, log *slog.Logger, path string, h *proxy.Handler, hup <-chan os.Signal) {
	last := stamp(path)
	tick := time.NewTicker(ReloadInterval)
	defer tick.Stop()
	for {
		force := false
		select {
		case <-ctx.Done():
			return
		case <-hup:
			force = true
		case <-tick.C:
		}
		now := stamp(path)
		if !force && now == last {
			continue
		}
		last = now
		next, err := config.Load(path)
		if err != nil {
			log.Error("configuration not reloaded; still using the previous one", "error", err.Error())
			continue
		}
		prev := h.Config()
		if listenerChanged(prev, next) {
			log.Warn("tls, listen, certificate or cache settings changed; restart gozar to apply them")
		}
		h.SetConfig(next)
		log.Info("configuration reloaded", "services", len(next.Services), "keys", len(next.Keys))
	}
}

func listenerChanged(a, b *config.Config) bool {
	return a.TLS != b.TLS || a.Listen != b.Listen || a.HTTPListen != b.HTTPListen ||
		a.CertFile != b.CertFile || a.KeyFile != b.KeyFile || a.CacheDir != b.CacheDir
}

type fileStamp struct {
	mod  time.Time
	size int64
}

func stamp(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{fi.ModTime(), fi.Size()}
}

// fileCert serves a certificate from files and reloads it when they change,
// so a renewal by certbot or similar needs no restart.
type fileCert struct {
	cert, key string
	mu        sync.Mutex
	loaded    *tls.Certificate
	stamp     fileStamp
}

func (f *fileCert) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := stamp(f.cert)
	k := stamp(f.key)
	s.size += k.size
	if k.mod.After(s.mod) {
		s.mod = k.mod
	}
	if f.loaded != nil && s == f.stamp {
		return f.loaded, nil
	}
	c, err := tls.LoadX509KeyPair(f.cert, f.key)
	if err != nil {
		if f.loaded != nil {
			return f.loaded, nil // keep serving the old one while files are mid-replace
		}
		return nil, err
	}
	f.loaded, f.stamp = &c, s
	return f.loaded, nil
}
