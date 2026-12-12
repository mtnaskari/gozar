package config

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodKey = "gz_abcdefghijklmnopqrstuvwxyz234567"

func mustParse(t *testing.T, y string) *Config {
	t.Helper()
	c, err := Parse([]byte(y))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return c
}

func TestDefaults(t *testing.T) {
	c := mustParse(t, `
domain: Gozar.Example.com.
keys: [{name: admin, key: `+goodKey+`}]
services: [{name: telegram}]
`)
	if c.Domain != "gozar.example.com" || c.TLS != TLSAuto || c.Listen != ":443" || c.HTTPListen != ":80" || c.CacheDir != "/var/lib/gozar/certs" {
		t.Fatalf("defaults with a domain: %+v", c)
	}
	if got := c.ServiceByName("telegram").URL().String(); got != "https://api.telegram.org" {
		t.Fatalf("catalog upstream = %q", got)
	}
	if c.ServiceByHost("telegram.gozar.example.com") == nil {
		t.Fatal("service not found by host")
	}
	if c.ServiceByName("telegram").Kind() != KindTelegram {
		t.Fatal("kind not set from catalog")
	}

	c = mustParse(t, `
keys: [{name: admin, key: `+goodKey+`}]
services: [{name: my-api, upstream: "https://example.com/api/"}]
`)
	if c.TLS != TLSOff || c.Listen != ":8080" {
		t.Fatalf("defaults without a domain: %+v", c)
	}
	if got := c.ServiceByName("my-api").URL().String(); got != "https://example.com/api" {
		t.Fatalf("trailing slash not trimmed: %q", got)
	}
}

func TestValidationErrors(t *testing.T) {
	keys := "keys: [{name: admin, key: " + goodKey + "}]\n"
	svc := "services: [{name: telegram}]\n"
	cases := map[string]string{
		"empty file":            "",
		"unknown field":         keys + svc + "colour: red\n",
		"bad tls":               keys + svc + "tls: maybe\n",
		"auto without domain":   keys + svc + "tls: auto\n",
		"auto with IP":          keys + svc + "tls: auto\ndomain: 203.0.113.5\n",
		"files without paths":   keys + svc + "tls: files\n",
		"domain with scheme":    keys + svc + "domain: https://x.com\n",
		"no keys":               svc,
		"short key":             svc + "keys: [{name: a, key: short}]\n",
		"key with slash":        svc + "keys: [{name: a, key: 'abcdefghijklmnop/q'}]\n",
		"bad key name":          svc + "keys: [{name: Admin, key: " + goodKey + "}]\n",
		"duplicate key name":    svc + "keys: [{name: a, key: " + goodKey + "}, {name: a, key: " + goodKey + "x}]\n",
		"duplicate key value":   svc + "keys: [{name: a, key: " + goodKey + "}, {name: b, key: " + goodKey + "}]\n",
		"no services":           keys,
		"unknown service":       keys + "services: [{name: nope}]\n",
		"bad service name":      keys + "services: [{name: Bad_Name, upstream: 'https://x.com'}]\n",
		"duplicate service":     keys + "services: [{name: telegram}, {name: telegram}]\n",
		"ftp upstream":          keys + "services: [{name: x, upstream: 'ftp://x.com'}]\n",
		"upstream with query":   keys + "services: [{name: x, upstream: 'https://x.com/?a=1'}]\n",
		"upstream with user":    keys + "services: [{name: x, upstream: 'https://u:p@x.com'}]\n",
		"upstream without host": keys + "services: [{name: x, upstream: 'https:///path'}]\n",
		"max body too small":    keys + svc + "max_body_mb: -2\n",
	}
	for name, y := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(y))
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
		})
	}
}

func TestNewKey(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		k := NewKey()
		if !keyRe.MatchString(k) || !strings.HasPrefix(k, "gz_") || len(k) != 35 {
			t.Fatalf("bad key %q", k)
		}
		if seen[k] {
			t.Fatal("repeated key")
		}
		seen[k] = true
	}
}

func TestKeyName(t *testing.T) {
	c := mustParse(t, `
keys: [{name: a, key: `+goodKey+`}, {name: b, key: `+goodKey+`b}]
services: [{name: telegram}]
`)
	for in, want := range map[string]string{goodKey: "a", goodKey + "b": "b", "": "", goodKey + "c": "", goodKey[:20]: ""} {
		if got := c.KeyName(in); got != want {
			t.Errorf("KeyName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestServiceForUpstream(t *testing.T) {
	c := mustParse(t, `
keys: [{name: a, key: `+goodKey+`}]
services:
  - name: root
    upstream: https://example.com
  - name: api
    upstream: https://example.com/api
  - name: github
`)
	cases := []struct{ in, svc, rest string }{
		{"https://example.com/x", "root", "/x"},
		{"https://example.com/api", "api", ""},
		{"https://example.com/api/v1", "api", "/v1"},
		{"https://example.com/apix", "root", "/apix"},
		{"https://EXAMPLE.com/", "root", "/"},
		{"http://example.com/x", "", ""},
		{"https://github.com/a/b", "github", "/a/b"},
		{"https://other.com/", "", ""},
	}
	for _, tc := range cases {
		u, _ := url.Parse(tc.in)
		s, rest := c.ServiceForUpstream(u)
		got := ""
		if s != nil {
			got = s.Name
		}
		if got != tc.svc || (s != nil && rest != tc.rest) {
			t.Errorf("%s: got %q %q, want %q %q", tc.in, got, rest, tc.svc, tc.rest)
		}
	}
}

func TestEditAndSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "gozar.yaml")
	c := &Config{Keys: []Key{{"admin", NewKey()}}, Services: []Service{{Name: "telegram"}}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.AddService("telegram", ""); err == nil {
		t.Fatal("adding a service twice should fail")
	}
	if err := c.AddService("mine", "https://example.com/v2"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddKey("admin"); err == nil {
		t.Fatal("adding a key name twice should fail")
	}
	bob, err := c.AddKey("bob")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", fi.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# gozar configuration") {
		t.Fatal("header comment missing")
	}
	back, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if back.KeyName(bob) != "bob" || back.ServiceByName("mine").URL().String() != "https://example.com/v2" {
		t.Fatal("round trip lost data")
	}
	if err := back.RemoveKey("admin"); err != nil {
		t.Fatal(err)
	}
	if err := back.RemoveKey("bob"); err == nil {
		t.Fatal("removing the last key should fail")
	}
	if err := back.RemoveService("mine"); err != nil {
		t.Fatal(err)
	}
	if err := back.RemoveService("mine"); err == nil {
		t.Fatal("removing a missing service should fail")
	}
	if err := back.RemoveService("telegram"); err == nil {
		t.Fatal("removing the last service should fail")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestLoadTooLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.yaml")
	if err := os.WriteFile(path, make([]byte, maxConfigSize+10), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
}

func TestCatalogIsValid(t *testing.T) {
	for _, name := range CatalogNames() {
		k := Catalog[name]
		if k.Name != name || !nameRe.MatchString(name) {
			t.Errorf("catalog entry %q has a bad name", name)
		}
		if _, err := parseUpstream(k.Upstream); err != nil {
			t.Errorf("catalog entry %q: %v", name, err)
		}
	}
	for _, name := range DefaultServices {
		if _, ok := Catalog[name]; !ok {
			t.Errorf("default service %q is not in the catalog", name)
		}
	}
}
