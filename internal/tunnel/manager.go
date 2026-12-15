package tunnel

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
	"github.com/xtls/xray-core/infra/conf/serial"
)

// Route elements. A proxy's route is a list of them, tried in order.
const (
	// Direct uses this server's own internet connection.
	Direct = "direct"
	// AnyTunnel is every tunnel, best first. Subscriptions are fetched this
	// way after a direct attempt.
	AnyTunnel = "*"
	// TunnelPrefix and SubPrefix name one tunnel ("t:<id>"), or the best
	// working tunnel of a subscription ("s:<id>").
	TunnelPrefix = "t:"
	SubPrefix    = "s:"
)

// DefaultProbeURL answers 204 and is reachable from most networks.
const DefaultProbeURL = "https://www.gstatic.com/generate_204"

// Spec is a tunnel as the manager needs it.
type Spec struct {
	ID    string
	SubID string
	Link  string
}

// State is a tunnel's health.
type State string

// Health states.
const (
	Unknown State = "unknown"
	Up      State = "up"
	Down    State = "down"
)

// Health is the last check of one tunnel.
type Health struct {
	State   State     `json:"state"`
	Latency int64     `json:"latency_ms,omitempty"`
	Checked time.Time `json:"checked,omitzero"`
	Error   string    `json:"error,omitempty"`
}

type live struct {
	spec   Spec
	sig    string
	tr     *http.Transport
	health Health
	// checking is closed when the running check ends; nil when none runs.
	// Checks of one tunnel don't pile up: a second caller waits for the first.
	checking chan struct{}
}

// Options configure a Manager.
type Options struct {
	Log *slog.Logger
	// Direct is the transport for the "direct" route element.
	Direct http.RoundTripper
	// ProbeURL is fetched through each tunnel to check it.
	ProbeURL string
	// Every is how often all tunnels are checked. Zero means 3 minutes.
	Every time.Duration
	// Timeout bounds one check. Zero means 10 seconds.
	Timeout time.Duration
}

// Manager runs one Xray instance with an outbound per tunnel.
type Manager struct {
	o    Options
	inst *core.Instance
	om   interface {
		RemoveHandler(ctx context.Context, tag string) error
	}

	// tlsConfig is for tests, which trust their own certificate. Nil means
	// the system's roots.
	tlsConfig *tls.Config

	mu      sync.Mutex
	tunnels map[string]*live
	wake    chan struct{}
	stop    chan struct{}
	done    chan struct{}
}

// New starts the Xray instance. Call Close when done.
func New(o Options) (*Manager, error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ProbeURL == "" {
		o.ProbeURL = DefaultProbeURL
	}
	if o.Every == 0 {
		o.Every = 3 * time.Minute
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.Direct == nil {
		o.Direct = http.DefaultTransport
	}
	// No inbounds and no logs: Xray here only dials out, and its access log
	// would record every destination.
	cfg, err := serial.DecodeJSONConfig(strings.NewReader(`{"log":{"loglevel":"none","access":"none","dnsLog":false}}`))
	if err != nil {
		return nil, err
	}
	pb, err := cfg.Build()
	if err != nil {
		return nil, err
	}
	inst, err := core.New(pb)
	if err != nil {
		return nil, fmt.Errorf("start xray: %w", err)
	}
	if err := inst.Start(); err != nil {
		return nil, fmt.Errorf("start xray: %w", err)
	}
	om := inst.OutboundManager()
	if om == nil {
		_ = inst.Close()
		return nil, errors.New("start xray: no outbound manager")
	}
	m := &Manager{
		o: o, inst: inst, om: om,
		tunnels: map[string]*live{},
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go m.loop()
	return m, nil
}

// Close stops health checks and the Xray instance.
func (m *Manager) Close() error {
	close(m.stop)
	<-m.done
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tunnels {
		t.tr.CloseIdleConnections()
	}
	return m.inst.Close()
}

// Build turns a parsed link into an Xray outbound handler config.
func Build(o *Outbound, tag string) (*core.OutboundHandlerConfig, error) {
	obj := maps.Clone(o.Config)
	obj["tag"] = tag
	data, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var det conf.OutboundDetourConfig
	if err := json.Unmarshal(data, &det); err != nil {
		return nil, linkErr("%v", err)
	}
	hc, err := det.Build()
	if err != nil {
		return nil, linkErr("%v", err)
	}
	return hc, nil
}

// Check parses a link and builds its Xray config without starting it.
func Check(link string) (*Outbound, error) {
	o, err := Parse(link)
	if err != nil {
		return nil, err
	}
	if _, err := Build(o, "check"); err != nil {
		return nil, err
	}
	return o, nil
}

func sig(s Spec) string {
	h := sha256.Sum256([]byte(s.SubID + "\x00" + s.Link))
	return string(h[:])
}

// Sync makes the running outbounds match specs: new tunnels are added,
// changed ones replaced and missing ones removed. Tunnels that didn't change
// keep their connections.
func (m *Manager) Sync(specs []Spec) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	added := false
	for _, s := range specs {
		want[s.ID] = true
		cur := m.tunnels[s.ID]
		sg := sig(s)
		if cur != nil && cur.sig == sg {
			continue
		}
		if cur != nil {
			m.remove(s.ID)
		}
		o, err := Parse(s.Link)
		var hc *core.OutboundHandlerConfig
		if err == nil {
			hc, err = Build(o, s.ID)
		}
		if err == nil {
			err = core.AddOutboundHandler(m.inst, hc)
		}
		t := &live{spec: s, sig: sg, tr: m.transport(s.ID), health: Health{State: Unknown}}
		if err != nil {
			// Saved links were checked; this is a bug or an Xray change.
			m.o.Log.Error("tunnel not started", "tunnel", s.ID, "error", err)
			t.health = Health{State: Down, Error: "can't start: " + err.Error()}
		}
		m.tunnels[s.ID] = t
		added = true
	}
	for id := range m.tunnels {
		if !want[id] {
			m.remove(id)
		}
	}
	if added {
		m.kick()
	}
}

func (m *Manager) remove(id string) {
	t := m.tunnels[id]
	if t == nil {
		return
	}
	t.tr.CloseIdleConnections()
	_ = m.om.RemoveHandler(context.Background(), id)
	delete(m.tunnels, id)
}

func (m *Manager) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// transport dials through the outbound tagged tag. The destination's name is
// resolved at the far end, so this server's DNS never sees it.
func (m *Manager) transport(tag string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return m.Dial(ctx, tag, network, addr)
		},
		TLSClientConfig:       m.tlsConfig.Clone(), // nil stays nil
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
		ExpectContinueTimeout: time.Second,
	}
}

// Dial opens a TCP connection to addr through one tunnel.
func (m *Manager) Dial(ctx context.Context, tag, network, addr string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, fmt.Errorf("tunnel: %s is not supported", network)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return nil, fmt.Errorf("tunnel: bad port %q", port)
	}
	dest := xnet.TCPDestination(xnet.ParseAddress(host), xnet.Port(uint16(p)))
	ctx = session.SetForcedOutboundTagToContext(ctx, tag)
	// Xray hands back a pipe at once and works behind it; when the tunnel
	// fails, the pipe just closes. The tracker catches Xray's reason, so the
	// caller sees "certificate not trusted" rather than "connection closed".
	tr := &farTracker{}
	ctx = session.TrackedConnectionError(ctx, tr)
	c, err := core.Dial(ctx, m.inst, dest)
	if err != nil {
		return nil, err
	}
	return &trackedConn{Conn: c, tr: tr}, nil
}

// FarError is why a tunnel failed a connection, as Xray reported it.
type FarError struct{ Cause error }

func (e *FarError) Error() string { return "tunnel: " + explain(e.Cause.Error()) }
func (e *FarError) Unwrap() error { return e.Cause }

type farTracker struct {
	mu  sync.Mutex
	err error
}

func (t *farTracker) SubmitError(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err == nil {
		t.err = err
	}
}

func (t *farTracker) get() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

// trackedConn swaps the bare "closed pipe" for the tunnel's reason.
type trackedConn struct {
	net.Conn
	tr *farTracker
}

func (c *trackedConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	return n, c.why(err)
}

func (c *trackedConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	return n, c.why(err)
}

func (c *trackedConn) why(err error) error {
	if err == nil {
		return nil
	}
	if far := c.tr.get(); far != nil {
		return &FarError{Cause: far}
	}
	return err
}

// explain turns Xray's error chain ("a > b > [c] > retry: all failed") into
// its deepest real cause, in words a person can act on.
func explain(chain string) string {
	cause := ""
	for part := range strings.SplitSeq(chain, " > ") {
		part = strings.Trim(strings.TrimSpace(part), "[]")
		part = strings.TrimSpace(part)
		if part == "" || strings.Contains(part, "retry attempts") || strings.HasSuffix(part, ":") {
			continue
		}
		cause = part
	}
	if cause == "" {
		cause = chain
	}
	// Drop Xray's package prefixes ("transport/internet/websocket: ").
	for {
		head, rest, ok := strings.Cut(cause, ": ")
		if !ok || !strings.Contains(head, "/") || strings.Contains(head, " ") {
			break
		}
		cause = rest
	}
	hints := []struct{ has, say string }{
		{"certificate signed by unknown authority", "the tunnel server's certificate is not trusted: for TLS with a self-signed certificate, use a link with pcs=<its SHA-256> (gozar doesn't skip the check, allowInsecure); for Reality, check pbk, sni and sid"},
		{"certificate is valid for", "the tunnel server's certificate is for another name: check sni in the link (for Reality, also pbk and sid)"},
		{"certificate has expired", "the tunnel server's certificate has expired"},
		{"connection refused", "the tunnel server refused the connection: check its address and port"},
		{"no such host", "the tunnel server's name could not be resolved"},
		{"i/o timeout", "the tunnel server did not answer in time"},
		{"REALITY", "the Reality handshake failed: check pbk, sni and sid in the link"},
		{"invalid user", "the tunnel server refused the user ID or password"},
	}
	for _, h := range hints {
		if strings.Contains(cause, h.has) {
			return h.say
		}
	}
	if len(cause) > 200 {
		cause = cause[:200]
	}
	return cause
}

// Health returns the last check of every tunnel.
func (m *Manager) Health() map[string]Health {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]Health, len(m.tunnels))
	for id, t := range m.tunnels {
		out[id] = t.health
	}
	return out
}

// CheckNow checks the given tunnels (all when ids is empty) and waits.
func (m *Manager) CheckNow(ctx context.Context, ids ...string) {
	m.mu.Lock()
	var list []*live
	for id, t := range m.tunnels {
		if len(ids) == 0 || slices.Contains(ids, id) {
			list = append(list, t)
		}
	}
	m.mu.Unlock()
	m.checkAll(ctx, list)
}

func (m *Manager) loop() {
	defer close(m.done)
	tick := time.NewTicker(m.o.Every)
	defer tick.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-m.stop
		cancel()
	}()
	for {
		select {
		case <-m.stop:
			return
		case <-tick.C:
			m.CheckNow(ctx)
		case <-m.wake:
			// New tunnels: check the ones never checked.
			m.mu.Lock()
			var list []*live
			for _, t := range m.tunnels {
				if t.health.Checked.IsZero() && t.health.State == Unknown {
					list = append(list, t)
				}
			}
			m.mu.Unlock()
			m.checkAll(ctx, list)
		}
	}
}

func (m *Manager) checkAll(ctx context.Context, list []*live) {
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, t := range list {
		m.mu.Lock()
		running := t.checking
		if running == nil {
			t.checking = make(chan struct{})
		}
		m.mu.Unlock()
		if running != nil {
			wg.Go(func() {
				select {
				case <-running:
				case <-ctx.Done():
				}
			})
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			h := m.probe(ctx, t.tr)
			m.mu.Lock()
			if ctx.Err() == nil {
				t.health = h
			}
			close(t.checking)
			t.checking = nil
			m.mu.Unlock()
		})
	}
	wg.Wait()
}

// probe fetches the probe URL through rt.
func (m *Manager) probe(ctx context.Context, rt http.RoundTripper) Health {
	ctx, cancel := context.WithTimeout(ctx, m.o.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.o.ProbeURL, nil)
	if err != nil {
		return Health{State: Down, Checked: time.Now(), Error: err.Error()}
	}
	req.Header.Set("User-Agent", "gozar")
	start := time.Now()
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return Health{State: Down, Checked: time.Now(), Error: shortErr(err)}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 {
		return Health{State: Down, Checked: time.Now(), Error: "probe answered " + resp.Status}
	}
	return Health{State: Up, Checked: time.Now(), Latency: max(1, time.Since(start).Milliseconds())}
}

func shortErr(err error) string {
	var far *FarError
	switch {
	case errors.As(err, &far):
		return explain(far.Cause.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.ErrClosedPipe):
		return "the tunnel closed the connection"
	}
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

type candidate struct {
	tag string // "" for direct
	rt  http.RoundTripper
	h   Health
}

// candidates resolves a route into an ordered list: the route's order, with
// a subscription's tunnels by latency, and tunnels known to be down moved to
// the end so they are tried only when nothing else works.
func (m *Manager) candidates(route []string) []candidate {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []candidate
	seen := map[string]bool{}
	add := func(id string) {
		t := m.tunnels[id]
		if t == nil || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, candidate{tag: id, rt: t.tr, h: t.health})
	}
	group := func(match func(*live) bool) {
		var ids []string
		for id, t := range m.tunnels {
			if match(t) {
				ids = append(ids, id)
			}
		}
		slices.SortFunc(ids, func(a, b string) int {
			ha, hb := m.tunnels[a].health, m.tunnels[b].health
			if ra, rb := rank(ha), rank(hb); ra != rb {
				return ra - rb
			}
			if ha.Latency != hb.Latency {
				return int(ha.Latency - hb.Latency)
			}
			return strings.Compare(a, b)
		})
		for _, id := range ids {
			add(id)
		}
	}
	for _, el := range route {
		switch {
		case el == Direct:
			if !seen[Direct] {
				seen[Direct] = true
				out = append(out, candidate{rt: m.o.Direct, h: Health{State: Up}})
			}
		case el == AnyTunnel:
			group(func(*live) bool { return true })
		case strings.HasPrefix(el, TunnelPrefix):
			add(strings.TrimPrefix(el, TunnelPrefix))
		case strings.HasPrefix(el, SubPrefix):
			sub := strings.TrimPrefix(el, SubPrefix)
			group(func(t *live) bool { return t.spec.SubID == sub })
		}
	}
	slices.SortStableFunc(out, func(a, b candidate) int {
		return boolInt(a.h.State == Down) - boolInt(b.h.State == Down)
	})
	return out
}

func rank(h Health) int {
	switch h.State {
	case Up:
		return 0
	case Unknown:
		return 1
	}
	return 2
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// MaxTries bounds how many routes one request tries.
const MaxTries = 4

// ErrNoRoute is returned when a route names nothing that exists.
var ErrNoRoute = errors.New("no working route: every tunnel of this proxy was deleted")

// Route returns a RoundTripper that sends requests along route, falling back
// to the next element when one fails before the request was sent.
func (m *Manager) Route(route []string) http.RoundTripper {
	if len(route) == 0 {
		return m.o.Direct
	}
	return &chain{m: m, route: slices.Clone(route)}
}

type chain struct {
	m     *Manager
	route []string
}

func (c *chain) RoundTrip(r *http.Request) (*http.Response, error) {
	cands := c.m.candidates(c.route)
	if len(cands) == 0 {
		return nil, ErrNoRoute
	}
	var body *guard
	if r.Body != nil && r.Body != http.NoBody {
		body = &guard{rc: r.Body}
	}
	var lastErr error
	for i, cand := range cands {
		if i == MaxTries {
			break
		}
		var sent atomic.Bool
		req := r.WithContext(httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{
			// A reused connection, or a finished TLS handshake, means the
			// way to the service works: the request may have reached it.
			GotConn: func(info httptrace.GotConnInfo) {
				if info.Reused {
					sent.Store(true)
				}
			},
			TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
				if err == nil {
					sent.Store(true)
				}
			},
		}))
		if body != nil {
			req.Body = body
		}
		resp, err := cand.rt.RoundTrip(req)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if cand.tag != "" {
			c.m.suspect(cand.tag)
		}
		if r.Context().Err() != nil || !retryable(r, body, sent.Load()) {
			break
		}
	}
	return nil, lastErr
}

// retryable reports whether a failed request can go to the next route. Never
// once any of its body was read. A method that is safe to repeat can always
// go on. Any other only when the service is HTTPS and the attempt never got
// a working connection (sent is false): a tunnel that doesn't work fails the
// TLS handshake, before anything of the request can reach the service. Over
// plain HTTP there is no such sign, so a POST is never sent twice.
func retryable(r *http.Request, body *guard, sent bool) bool {
	if body != nil && body.read.Load() {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return r.URL.Scheme == "https" && !sent
}

// guard notes whether a request body was read. Close does nothing: the
// server that received the request closes it.
type guard struct {
	rc   io.ReadCloser
	read atomic.Bool
}

func (g *guard) Read(p []byte) (int, error) {
	n, err := g.rc.Read(p)
	if n > 0 {
		g.read.Store(true)
	}
	return n, err
}

func (g *guard) Close() error { return nil }

// suspect checks a tunnel again soon after a request through it failed.
func (m *Manager) suspect(id string) {
	m.mu.Lock()
	t := m.tunnels[id]
	recent := t != nil && time.Since(t.health.Checked) < 30*time.Second
	m.mu.Unlock()
	if t == nil || recent {
		return
	}
	go m.checkAll(context.Background(), []*live{t})
}

// MaxList is the largest subscription body read.
const MaxList = 2 << 20

// Fetch gets a subscription: directly first, then through any tunnel, since
// subscription servers are often blocked where gozar runs.
func (m *Manager) Fetch(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gozar")
	req.Header.Set("Accept", "text/plain, */*")
	resp, err := m.Route([]string{Direct, AnyTunnel}).RoundTrip(req)
	if err != nil {
		return nil, errors.New(shortErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxList+1))
	if err != nil {
		return nil, errors.New(shortErr(err))
	}
	if len(body) > MaxList {
		return nil, errors.New("the list is larger than 2 MB")
	}
	return body, nil
}
