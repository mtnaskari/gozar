package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/mtnaskari/gozar/internal/vault"
)

// StateFile is the name of the sealed state inside the data directory.
const StateFile = "state.gzr"

// Purposes for the vault, one per kind of sealed data or hash.
const (
	PurposeState   = "state"
	PurposeKey     = "proxy key"
	PurposeSession = "session"
	PurposeInvite  = "invite"
)

const stateVersion = 1

// Store holds the state. Changes go through Update, which writes the sealed
// file before they take effect; readers on the request path use Snapshot.
type Store struct {
	mu    sync.Mutex
	st    *State
	v     *vault.Vault
	path  string
	snap  atomic.Pointer[Snapshot]
	hooks []func(*Snapshot)
}

// Open loads the state from dir, or starts an empty one.
func Open(dir string, v *vault.Vault) (*Store, error) {
	s := &Store{v: v, path: filepath.Join(dir, StateFile), st: &State{Version: stateVersion}}
	data, err := v.ReadFile(s.path, PurposeState)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		var st State
		if err := json.Unmarshal(data, &st); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
		if st.Version > stateVersion {
			return nil, fmt.Errorf("%s was written by a newer gozar; upgrade gozar", s.path)
		}
		st.Version = stateVersion
		s.st = &st
	}
	s.snap.Store(s.build(s.st))
	return s, nil
}

// Vault returns the vault the store seals with.
func (s *Store) Vault() *vault.Vault { return s.v }

// OnChange registers a function called with each new snapshot.
func (s *Store) OnChange(fn func(*Snapshot)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = append(s.hooks, fn)
}

// Snapshot returns the current read-only view.
func (s *Store) Snapshot() *Snapshot { return s.snap.Load() }

// View calls fn with a copy of the state.
func (s *Store) View(fn func(st *State)) {
	s.mu.Lock()
	cp := clone(s.st)
	s.mu.Unlock()
	fn(cp)
}

// Read calls fn with the live state under the lock. fn must not keep or
// change anything it is given; copy what it needs.
func (s *Store) Read(fn func(st *State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s.st)
}

// Update applies fn to a copy of the state, checks it, writes it and only then
// makes it current. If fn or the check fails, nothing changes.
func (s *Store) Update(fn func(st *State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.st)
	if err := fn(next); err != nil {
		return err
	}
	if err := next.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := s.v.WriteFile(s.path, PurposeState, data); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	s.st = next
	snap := s.build(next)
	s.snap.Store(snap)
	for _, h := range s.hooks {
		h(snap)
	}
	return nil
}

func clone(st *State) *State {
	data, err := json.Marshal(st)
	if err != nil {
		panic(err) // the state is plain data
	}
	var out State
	if err := json.Unmarshal(data, &out); err != nil {
		panic(err)
	}
	return &out
}

// Snapshot is an immutable view of what the request path needs.
type Snapshot struct {
	PanelDomain   string
	HidePanelByIP bool
	Email         string
	// Tunnels are the enabled tunnels.
	Tunnels  []Tunnel
	proxies  map[string]*LiveProxy // by ID
	byDomain map[string]*LiveProxy
	keys     map[string]*LiveKey // by hash
}

// LiveProxy is a proxy as the request path sees it.
type LiveProxy struct {
	Proxy
	URL      *url.URL
	Redirect map[string]bool
}

// LiveKey is an active key and its proxy.
type LiveKey struct {
	ID, Name string
	Proxy    *LiveProxy
}

func (s *Store) build(st *State) *Snapshot {
	snap := &Snapshot{
		PanelDomain:   st.Settings.PanelDomain,
		HidePanelByIP: st.Settings.HidePanelByIP,
		Email:         st.Settings.Email,
		proxies:       map[string]*LiveProxy{},
		byDomain:      map[string]*LiveProxy{},
		keys:          map[string]*LiveKey{},
	}
	for _, p := range st.Proxies {
		u, err := url.Parse(p.Upstream)
		if err != nil {
			continue // checked when saved
		}
		lp := &LiveProxy{Proxy: p, URL: u, Redirect: map[string]bool{}}
		// The live proxy carries the route it actually takes.
		lp.Route = st.RouteOf(&p)
		for _, h := range p.RedirectHosts {
			lp.Redirect[h] = true
		}
		snap.proxies[p.ID] = lp
		if p.Domain != "" {
			snap.byDomain[p.Domain] = lp
		}
	}
	for _, t := range st.Tunnels {
		if !t.Disabled {
			snap.Tunnels = append(snap.Tunnels, t)
		}
	}
	for _, k := range st.Keys {
		lp := snap.proxies[k.ProxyID]
		if k.Revoked != nil || lp == nil {
			continue
		}
		snap.keys[string(k.Hash)] = &LiveKey{ID: k.ID, Name: k.Name, Proxy: lp}
	}
	return snap
}

// Proxy returns a proxy by ID, or nil.
func (s *Snapshot) Proxy(id string) *LiveProxy { return s.proxies[id] }

// ProxyByDomain returns the proxy served at host, or nil.
func (s *Snapshot) ProxyByDomain(host string) *LiveProxy { return s.byDomain[host] }

// KeyByHash returns the active key with this hash, or nil.
func (s *Snapshot) KeyByHash(hash []byte) *LiveKey { return s.keys[string(hash)] }

// Hosts returns every host name gozar may get a certificate for.
func (s *Snapshot) Hosts() []string {
	var out []string
	if s.PanelDomain != "" {
		out = append(out, s.PanelDomain)
	}
	for d := range s.byDomain {
		out = append(out, d)
	}
	return out
}

// AllowsHost reports whether gozar serves host by name.
func (s *Snapshot) AllowsHost(host string) bool {
	return host != "" && (host == s.PanelDomain || s.byDomain[host] != nil)
}

// Remove deletes the state file, for tests and for gozar reset.
func Remove(dir string) error { return os.Remove(filepath.Join(dir, StateFile)) }
