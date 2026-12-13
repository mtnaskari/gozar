// Package server runs gozar: it opens the encrypted state, gets TLS
// certificates and serves the proxies and the panel.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/panel"
	"github.com/mtnaskari/gozar/internal/proxy"
	"github.com/mtnaskari/gozar/internal/stats"
	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/tunnel"
	"github.com/mtnaskari/gozar/internal/vault"
)

// Prewarm asks for the certificates of known domains at start. Tests turn it off.
var Prewarm = true

// TunnelProbeURL is fetched through each tunnel to check it. Empty uses
// tunnel.DefaultProbeURL; tests point it at a local server.
var TunnelProbeURL string

// SaveInterval is how often counters are written to disk.
var SaveInterval = time.Minute

// Options configure Run.
type Options struct {
	Config  *config.Config
	Log     *slog.Logger
	Version string
	// Ready, if not nil, receives the bound addresses once every listener is open.
	Ready func(addrs []string)
}

// Run serves until ctx is done.
func Run(ctx context.Context, o Options) error {
	cfg, log := o.Config, o.Log
	lock, err := store.Lock(cfg.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()

	v, err := vault.Load(cfg.MasterKey)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir, v)
	if err != nil {
		return err
	}
	rec, err := stats.Open(cfg.DataDir, v)
	if err != nil {
		return err
	}
	var needed bool
	st.Read(func(s *store.State) { needed = !s.HasSuper() })
	setup, err := panel.NewSetup(cfg.DataDir, needed)
	if err != nil {
		return err
	}
	certs, err := newCerts(cfg.TLS, cfg.DataDir, st)
	if err != nil {
		return fmt.Errorf("certificates: %w", err)
	}
	tm, err := tunnel.New(tunnel.Options{Log: log, Direct: proxy.NewTransport(), ProbeURL: TunnelProbeURL})
	if err != nil {
		return err
	}
	defer tm.Close()
	syncTunnels := func(snap *store.Snapshot) {
		specs := make([]tunnel.Spec, 0, len(snap.Tunnels))
		for _, t := range snap.Tunnels {
			specs = append(specs, tunnel.Spec{ID: t.ID, SubID: t.SubID, Link: t.Link})
		}
		tm.Sync(specs)
	}
	st.OnChange(syncTunnels)
	syncTunnels(st.Snapshot())

	checks := panel.NewChecks()
	pn := panel.New(panel.Options{
		Store: st, Stats: rec, Log: log, Certs: certs, Setup: setup, Checks: checks, Tunnels: tm,
		Version: o.Version, Insecure: cfg.TLS == config.TLSOff, TrustedProxies: cfg.Trusted(),
	})
	h := proxy.New(proxy.Options{
		Store: st, Stats: rec, Log: log, Panel: pn,
		MaxBody: cfg.MaxBody(), LogRequests: cfg.LogRequests,
		Transport: func(p *store.LiveProxy) http.RoundTripper { return tm.Route(p.Route) },
	})
	// The domain check fetches /.well-known/gozar-check/ over plain HTTP: on
	// port 80 with tls: auto, on the one listener with tls: off.
	main := withChecks(checks, h)

	var servers []*http.Server
	var listeners []net.Listener
	var lc net.ListenConfig
	listen := func(addr string) (net.Listener, error) {
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			for _, l := range listeners {
				l.Close() //nolint:gosec // already failing
			}
			return nil, fmt.Errorf("listen on %s: %w", addr, err)
		}
		listeners = append(listeners, ln)
		return ln, nil
	}
	newServer := func(handler http.Handler) *http.Server {
		srv := &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    1 << 20,
			// TLS handshake errors from scanners are noise.
			ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelDebug),
		}
		servers = append(servers, srv)
		return srv
	}

	ln, err := listen(cfg.Listen)
	if err != nil {
		return err
	}
	srv := newServer(main)
	if cfg.TLS == config.TLSAuto {
		lnHTTP, err := listen(cfg.HTTPListen)
		if err != nil {
			return err
		}
		srv.TLSConfig = certs.tlsConfig()
		go serve(log, srv, ln, true)
		go serve(log, newServer(certs.httpHandler(withChecks(checks, http.HandlerFunc(toHTTPS)))), lnHTTP, false)
	} else {
		go serve(log, srv, ln, false)
	}

	addrs := make([]string, 0, len(listeners))
	for _, l := range listeners {
		addrs = append(addrs, l.Addr().String())
	}
	snap := st.Snapshot()
	log.Info("gozar is running", "version", o.Version, "tls", cfg.TLS, "listen", addrs, "panel_domain", snap.PanelDomain)
	if certs.Fingerprint() != "" {
		log.Info("temporary certificate for the IP address; check the fingerprint when the browser warns", "sha256", certs.Fingerprint())
	}
	if setup.Needed() {
		log.Warn("no admin yet: open the panel and sign up with the setup code; run 'sudo gozar setup-code' to see it")
	}
	if o.Ready != nil {
		o.Ready(addrs)
	}
	if cfg.TLS == config.TLSAuto && Prewarm {
		go prewarm(ctx, log, certs, snap.Hosts())
	}

	var wg sync.WaitGroup
	wg.Go(func() { saveStats(ctx, log, rec) })
	wg.Go(func() { pn.RunSubscriptions(ctx, 5*time.Minute) })

	<-ctx.Done()
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, s := range servers {
		wg.Go(func() {
			if err := s.Shutdown(sctx); err != nil {
				s.Close() //nolint:gosec // forcing open streams closed
			}
		})
	}
	wg.Wait()
	if err := rec.Save(); err != nil {
		log.Error("counters not saved", "error", err.Error())
	}
	return nil
}

func withChecks(checks *panel.Checks, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, panel.CheckPrefix) {
			checks.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// toHTTPS sends plain HTTP requests to HTTPS. Only GET and HEAD are
// redirected, so a key in a request body never goes out in the clear twice.
func toHTTPS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "use https", http.StatusBadRequest)
		return
	}
	host := proxy.HostOnly(r.Host)
	if host == "" {
		http.Error(w, "use https", http.StatusBadRequest)
		return
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently) //nolint:gosec // same host, only the scheme changes
}

func serve(log *slog.Logger, srv *http.Server, ln net.Listener, tls bool) {
	var err error
	if tls {
		err = srv.ServeTLS(ln, "", "")
	} else {
		err = srv.Serve(ln)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server stopped", "error", err)
	}
}

func saveStats(ctx context.Context, log *slog.Logger, rec *stats.Recorder) {
	t := time.NewTicker(SaveInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := rec.Save(); err != nil {
				log.Error("counters not saved", "error", err.Error())
			}
		}
	}
}

// prewarm gets the certificates of known domains right away, so the first
// real request isn't slow and a DNS mistake shows up in the log at once.
func prewarm(ctx context.Context, log *slog.Logger, c *certs, hosts []string) {
	for _, host := range hosts {
		if ctx.Err() != nil {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		exp, err := c.Ensure(cctx, host)
		cancel()
		if err != nil {
			log.Warn("no certificate yet; check that DNS for this name points at this server and ports 80 and 443 are open",
				"host", host, "error", err.Error())
			continue
		}
		log.Info("certificate ready", "host", host, "expires", exp.Format(time.DateOnly))
	}
}

// SetupCode returns the current setup code, or "" when an admin exists.
func SetupCode(dataDir string) (string, error) {
	b, err := os.ReadFile(dataDir + "/" + panel.SetupCodeFile) //nolint:gosec // inside the data directory
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}
