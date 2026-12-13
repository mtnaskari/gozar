package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaults(t *testing.T) {
	c, err := Parse([]byte(""))
	if err != nil {
		t.Fatal(err)
	}
	if c.TLS != TLSAuto || c.Listen != ":443" || c.HTTPListen != ":80" || c.DataDir != DefaultDataDir || c.MasterKey != DefaultMasterKey {
		t.Fatalf("defaults: %+v", c)
	}
	if c.MaxBody() != 100<<20 {
		t.Fatalf("max body %d", c.MaxBody())
	}
	off, err := Parse([]byte("tls: \"off\"\nhttp_listen: \":80\"\nmax_body_mb: -1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if off.Listen != ":8080" || off.HTTPListen != "" || off.MaxBody() != 0 {
		t.Fatalf("off: %+v", off)
	}
}

func TestInvalid(t *testing.T) {
	for _, y := range []string{
		"tls: files\n",
		"data_dir: relative\n",
		"master_key: /var/lib/gozar/master.key\n",
		"max_body_mb: -2\n",
		"trusted_proxies: [nginx]\n",
		"unknown: 1\n",
	} {
		if _, err := Parse([]byte(y)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", y, err)
		}
	}
}

func TestTrusted(t *testing.T) {
	c, err := Parse([]byte("trusted_proxies: [127.0.0.1, 173.245.48.0/20, \"::1\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Trusted(); len(got) != 3 || got[0].String() != "127.0.0.1/32" || got[1].String() != "173.245.48.0/20" {
		t.Fatalf("trusted: %v", got)
	}
}

func TestLegacy(t *testing.T) {
	if _, err := Parse([]byte("domain: x.com\nkeys:\n  - {name: a, key: b}\nservices: [{name: telegram}]\n")); !errors.Is(err, ErrLegacy) {
		t.Fatalf("legacy: %v", err)
	}
}

func TestSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "etc", "gozar.yaml")
	c := &Config{TLS: TLSOff, Listen: "127.0.0.1:9000", DataDir: "/tmp/g", MasterKey: "/etc/g/master.key"}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Listen != "127.0.0.1:9000" || got.DataDir != "/tmp/g" {
		t.Fatalf("loaded %+v", got)
	}
}
