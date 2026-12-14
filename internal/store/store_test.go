package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mtnaskari/gozar/internal/vault"
)

func newStore(t *testing.T) (*Store, string, *vault.Vault) {
	t.Helper()
	v, _ := vault.New(vault.NewKey())
	dir := t.TempDir()
	s, err := Open(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir, v
}

func TestUpdatePersistsSealed(t *testing.T) {
	s, dir, v := newStore(t)
	hash := v.Hash(PurposeKey, []byte("gz_secret"))
	err := s.Update(func(st *State) error {
		st.Proxies = append(st.Proxies, Proxy{ID: "p1", Name: "telegram", Upstream: "https://api.telegram.org", Domain: "tg.example.com"})
		st.Keys = append(st.Keys, Key{ID: "k1", ProxyID: "p1", Name: "my bot", Hash: hash})
		st.Users = append(st.Users, User{ID: "u1", Username: "admin", PassHash: "$argon2id$x", Role: RoleSuper})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, StateFile))
	for _, plain := range []string{"telegram", "admin", "tg.example.com", "my bot"} {
		if bytes.Contains(raw, []byte(plain)) {
			t.Fatalf("state file shows %q in plain text", plain)
		}
	}
	s2, err := Open(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	snap := s2.Snapshot()
	k := snap.KeyByHash(hash)
	if k == nil || k.Proxy.Name != "telegram" || snap.ProxyByDomain("tg.example.com") == nil {
		t.Fatalf("reloaded snapshot is wrong: %+v", k)
	}
	other, _ := vault.New(vault.NewKey())
	if _, err := Open(dir, other); !errors.Is(err, vault.ErrOpen) {
		t.Fatalf("opened with the wrong key: %v", err)
	}
}

func TestUpdateRollsBack(t *testing.T) {
	s, _, _ := newStore(t)
	add := func(name, domain string) error {
		return s.Update(func(st *State) error {
			st.Proxies = append(st.Proxies, Proxy{ID: NewID(), Name: name, Upstream: "https://x.example", Domain: domain})
			return nil
		})
	}
	if err := add("a", "a.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := add("a", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate name: %v", err)
	}
	if err := add("b", "a.example.com"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate domain: %v", err)
	}
	if err := s.Update(func(st *State) error { st.Settings.PanelDomain = "a.example.com"; return nil }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("panel on a proxy domain: %v", err)
	}
	s.View(func(st *State) {
		if len(st.Proxies) != 1 {
			t.Fatalf("failed updates changed the state: %d proxies", len(st.Proxies))
		}
	})
	boom := errors.New("boom")
	if err := s.Update(func(st *State) error { st.Proxies = nil; return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if s.Snapshot().ProxyByDomain("a.example.com") == nil {
		t.Fatal("a failed update changed the snapshot")
	}
}

func TestRevokedKeysAreGone(t *testing.T) {
	s, _, v := newStore(t)
	hash := v.Hash(PurposeKey, []byte("k"))
	_ = s.Update(func(st *State) error {
		st.Proxies = []Proxy{{ID: "p", Name: "p", Upstream: "https://x.example"}}
		st.Keys = []Key{{ID: "k", ProxyID: "p", Name: "k", Hash: hash}}
		return nil
	})
	if s.Snapshot().KeyByHash(hash) == nil {
		t.Fatal("active key missing")
	}
	now := time.Now()
	_ = s.Update(func(st *State) error { st.Key("k").Revoked = &now; return nil })
	if s.Snapshot().KeyByHash(hash) != nil {
		t.Fatal("revoked key still opens the proxy")
	}
}

func TestCan(t *testing.T) {
	super := &User{Role: RoleSuper}
	viewer := &User{Role: RoleMember, Grants: map[string]Perm{"p": PermView}}
	keeper := &User{Role: RoleMember, Grants: map[string]Perm{"p": PermKeys}}
	cases := []struct {
		u    *User
		id   string
		perm Perm
		want bool
	}{
		{super, "any", PermKeys, true},
		{viewer, "p", PermView, true},
		{viewer, "p", PermKeys, false},
		{viewer, "q", PermView, false},
		{keeper, "p", PermKeys, true},
		{&User{Role: RoleSuper, Disabled: true}, "p", PermView, false},
		{nil, "p", PermView, false},
	}
	for i, c := range cases {
		if got := c.u.Can(c.id, c.perm); got != c.want {
			t.Errorf("case %d: Can = %v", i, got)
		}
	}
}

func TestClean(t *testing.T) {
	if d, err := CleanDomain(" https://TG.Example.com/ "); err != nil || d != "tg.example.com" {
		t.Fatalf("CleanDomain = %q, %v", d, err)
	}
	for _, bad := range []string{"1.2.3.4", "localhost", "a..b", "-a.com", "a_b.com"} {
		if _, err := CleanDomain(bad); err == nil {
			t.Errorf("CleanDomain accepted %q", bad)
		}
	}
	if u, err := CleanUpstream("https://API.example.com/v1/"); err != nil || u != "https://api.example.com/v1" {
		t.Fatalf("CleanUpstream = %q, %v", u, err)
	}
	for _, bad := range []string{"ftp://x", "https://u:p@x.com", "https://x.com/?a=1", "x.com"} {
		if _, err := CleanUpstream(bad); err == nil {
			t.Errorf("CleanUpstream accepted %q", bad)
		}
	}
	if _, err := CleanLabel("bad\u202ename"); err == nil {
		t.Error("CleanLabel accepted a direction override")
	}
	if l, err := CleanLabel(" ربات فروش "); err != nil || l != "ربات فروش" {
		t.Errorf("CleanLabel = %q, %v", l, err)
	}
}

func TestAuditCap(t *testing.T) {
	var st State
	for range MaxAudit + 10 {
		st.Log("u", "a", "")
	}
	if len(st.Audit) != MaxAudit {
		t.Fatalf("audit has %d entries", len(st.Audit))
	}
}

func TestLock(t *testing.T) {
	dir := t.TempDir()
	f, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); err == nil {
		t.Fatal("a second lock succeeded")
	}
	f.Close()
	f2, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	f2.Close()
}

func TestRouteOf(t *testing.T) {
	st := &State{Route: []string{"t:a"}, Proxies: []Proxy{{Name: "tg"}, {Name: "gh", Route: []string{"t:b", "direct"}}}}
	if got := st.RouteOf(&st.Proxies[0]); !slices.Equal(got, []string{"t:a"}) {
		t.Errorf("follower: %v", got)
	}
	if got := st.RouteOf(&st.Proxies[1]); !slices.Equal(got, []string{"t:b", "direct"}) {
		t.Errorf("own route: %v", got)
	}
	st.Unroute() // tunnels a and b don't exist
	if st.Route != nil || st.Proxies[1].Route[0] != "direct" || len(st.Proxies[1].Route) != 1 {
		t.Errorf("after unroute: %v %v", st.Route, st.Proxies[1].Route)
	}
}
