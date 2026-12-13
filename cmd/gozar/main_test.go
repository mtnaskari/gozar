package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/panel"
	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/vault"
)

func gozar(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestInit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "etc", "gozar.yaml")
	key := filepath.Join(dir, "etc", "master.key")
	args := []string{"init", "--config", path, "--data-dir", filepath.Join(dir, "data"), "--master-key", key}
	code, out, errOut := gozar(t, args...)
	if code != 0 || !strings.Contains(out, "new master key") {
		t.Fatalf("init: %d %s %s", code, out, errOut)
	}
	fi, err := os.Stat(key)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("master key: %v %v", err, fi)
	}
	first, _ := os.ReadFile(key)
	// A second init keeps both files.
	code, out, _ = gozar(t, args...)
	if code != 0 || !strings.Contains(out, "kept it") || !strings.Contains(out, "Kept the master key") {
		t.Fatalf("second init: %s", out)
	}
	if again, _ := os.ReadFile(key); !bytes.Equal(first, again) {
		t.Fatal("the master key changed")
	}
	c, err := config.Load(path)
	if err != nil || c.TLS != config.TLSAuto || c.MasterKey != key {
		t.Fatalf("config: %v %+v", err, c)
	}
	if code, _, errOut := gozar(t, "init", "--config", path, "--data-dir", dir, "--master-key", filepath.Join(dir, "master.key")); code != 1 || !strings.Contains(errOut, "outside data_dir") {
		t.Fatalf("key inside data: %d %s", code, errOut)
	}
}

func TestSetupCodeAndReset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gozar.yaml")
	data := filepath.Join(dir, "data")
	key := filepath.Join(dir, "keys", "master.key")
	gozar(t, "init", "--config", path, "--data-dir", data, "--master-key", key)

	if code, _, errOut := gozar(t, "setup-code", "--config", path); code != 1 || !strings.Contains(errOut, "no setup code") {
		t.Fatalf("before start: %d %s", code, errOut)
	}
	if code, _, errOut := gozar(t, "reset-admin", "--config", path); code != 1 || !strings.Contains(errOut, "no super admin") {
		t.Fatalf("reset without admin: %d %s", code, errOut)
	}
	// What gozar run does at start, then a sign-up.
	s, err := panel.NewSetup(data, true)
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ := gozar(t, "setup-code", "--config", path)
	if code != 0 || strings.TrimSpace(out) != s.Code() || !regexp.MustCompile(`^[A-Z2-9]{4}(-[A-Z2-9]{4}){3}$`).MatchString(strings.TrimSpace(out)) {
		t.Fatalf("setup-code: %q", out)
	}
	v, _ := vault.Load(key)
	st, _ := store.Open(data, v)
	_ = st.Update(func(x *store.State) error {
		x.Users = append(x.Users, store.User{ID: "u1", Username: "admin", PassHash: "x", Role: store.RoleSuper, TOTPSecret: []byte("s")})
		x.Sessions = append(x.Sessions, store.Session{Hash: []byte("h"), UserID: "u1"})
		return nil
	})
	s.Done()

	lock, _ := store.Lock(data)
	if code, _, errOut := gozar(t, "reset-admin", "--config", path); code != 1 || !strings.Contains(errOut, "another gozar") {
		t.Fatalf("reset while running: %d %s", code, errOut)
	}
	lock.Close()
	code, out, errOut := gozar(t, "reset-admin", "--config", path)
	if code != 0 || !strings.Contains(out, `"admin"`) {
		t.Fatalf("reset: %d %s %s", code, out, errOut)
	}
	st, _ = store.Open(data, v)
	st.Read(func(x *store.State) {
		u := x.UserByName("admin")
		if u.PassHash != "" || u.TOTPSecret != nil || len(x.Sessions) != 0 || x.HasSuper() {
			t.Fatalf("after reset: %+v %d", u, len(x.Sessions))
		}
	})
	if code, out, _ := gozar(t, "setup-code", "--config", path); code != 0 || len(strings.TrimSpace(out)) != 19 {
		t.Fatalf("setup-code after reset: %q", out)
	}
}

func TestCommands(t *testing.T) {
	if code, out, _ := gozar(t, "version"); code != 0 || !strings.HasPrefix(out, "gozar ") {
		t.Fatalf("version: %q", out)
	}
	if code, _, errOut := gozar(t, "key", "add", "x"); code != 2 || !strings.Contains(errOut, "removed in 0.2") {
		t.Fatalf("old command: %d %s", code, errOut)
	}
	if code, _, _ := gozar(t, "nonsense"); code != 2 {
		t.Fatal("unknown command")
	}
	if code, _, errOut := gozar(t, "run", "--config", filepath.Join(t.TempDir(), "none.yaml")); code != 1 || !strings.Contains(errOut, "gozar init") {
		t.Fatalf("run without config: %d %s", code, errOut)
	}
	old := filepath.Join(t.TempDir(), "old.yaml")
	_ = os.WriteFile(old, []byte("domain: x.example.com\nkeys:\n  - name: a\n    key: gz_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"), 0o600)
	if code, _, errOut := gozar(t, "run", "--config", old); code != 1 || !strings.Contains(errOut, "0.1 configuration") {
		t.Fatalf("0.1 config: %d %s", code, errOut)
	}
}
