package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mtnaskari/gozar/internal/config"
)

func gozar(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "etc", "gozar.yaml")
	cf := "--config=" + path

	code, out, errOut := gozar(t, "init", cf, "--domain", "gozar.example.com", "--services", "telegram, openai")
	if code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}
	for _, want := range []string{"*.gozar.example.com", "https://telegram.gozar.example.com/gz_", "https://openai.gozar.example.com/gz_", "Usage page"} {
		if !strings.Contains(out, want) {
			t.Errorf("init output lacks %q:\n%s", want, out)
		}
	}
	if code, _, errOut := gozar(t, "init", cf); code != 1 || !strings.Contains(errOut, "already exists") {
		t.Fatalf("second init: %d %s", code, errOut)
	}

	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.TLS != config.TLSAuto || len(c.Services) != 2 || c.Keys[0].Name != "admin" {
		t.Fatalf("config: %+v", c)
	}
	admin := c.Keys[0].Key

	// Flags may come after the positional argument.
	if code, out, errOut := gozar(t, "add", "my-api", "--upstream", "https://api.example.org/v1", cf); code != 0 || !strings.Contains(out, "https://my-api.gozar.example.com/"+admin) {
		t.Fatalf("add custom: %d %s %s", code, out, errOut)
	}
	if code, _, _ := gozar(t, "add", "github", cf); code != 0 {
		t.Fatal("add built-in")
	}
	if code, _, errOut := gozar(t, "add", "github", cf); code != 1 || !strings.Contains(errOut, "already enabled") {
		t.Fatalf("add twice: %d %s", code, errOut)
	}
	if code, _, errOut := gozar(t, "add", "nonsense", cf); code != 1 || !strings.Contains(errOut, "needs an upstream") {
		t.Fatalf("add unknown: %d %s", code, errOut)
	}

	code, out, _ = gozar(t, "services", cf)
	if code != 0 || !regexp.MustCompile(`(?m)^telegram\s+https://api.telegram.org\s+yes`).MatchString(out) || !strings.Contains(out, "my-api") {
		t.Fatalf("services:\n%s", out)
	}

	code, out, _ = gozar(t, "key", "add", "bob", cf)
	if code != 0 {
		t.Fatal("key add")
	}
	bob := regexp.MustCompile(`gz_[a-z2-7]{32}`).FindString(out)
	if bob == "" || bob == admin {
		t.Fatalf("key add output: %s", out)
	}
	code, out, _ = gozar(t, "key", "list", cf)
	if code != 0 || !strings.Contains(out, "bob") || strings.Contains(out, bob) {
		t.Fatalf("key list must show names, not whole keys:\n%s", out)
	}
	code, out, _ = gozar(t, "urls", "--key", "bob", cf)
	if code != 0 || !strings.Contains(out, "https://telegram.gozar.example.com/"+bob) {
		t.Fatalf("urls --key bob:\n%s", out)
	}
	code, out, _ = gozar(t, "urls", "--origin", "http://203.0.113.5:8080/", cf)
	if code != 0 || !strings.Contains(out, "http://203.0.113.5:8080/"+admin+"/telegram") {
		t.Fatalf("urls --origin:\n%s", out)
	}
	if code, _, _ := gozar(t, "key", "remove", "admin", cf); code != 0 {
		t.Fatal("key remove admin")
	}
	if code, _, errOut := gozar(t, "key", "remove", "bob", cf); code != 1 || !strings.Contains(errOut, "last key") {
		t.Fatalf("removing the last key: %d %s", code, errOut)
	}
	if code, _, _ := gozar(t, "remove", "my-api", cf); code != 0 {
		t.Fatal("remove")
	}

	c, err = config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.KeyName(bob) != "bob" || c.KeyName(admin) != "" || c.ServiceByName("my-api") != nil || c.ServiceByName("github") == nil {
		t.Fatal("edits not saved")
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

func TestUsageErrors(t *testing.T) {
	cf := "--config=" + filepath.Join(t.TempDir(), "none.yaml")
	cases := [][]string{
		{},
		{"frobnicate"},
		{"run", "extra"},
		{"add", cf},
		{"key", cf},
		{"key", "rotate", cf},
		{"init", "--bogus"},
		{"init", "--services", "nope", cf},
	}
	for _, args := range cases {
		if code, _, _ := gozar(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if code, _, errOut := gozar(t, "urls", cf); code != 1 || !strings.Contains(errOut, "gozar init") {
		t.Errorf("missing config: %d %s", code, errOut)
	}
}

func TestInitLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gozar.yaml")
	code, out, errOut := gozar(t, "init", "--config", path, "--listen", "127.0.0.1:9999")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "http://127.0.0.1:9999/gz_") || strings.Contains(out, "DNS") {
		t.Fatalf("local init output:\n%s", out)
	}
	c, _ := config.Load(path)
	if c.TLS != config.TLSOff || len(c.Services) != len(config.DefaultServices) {
		t.Fatalf("%+v", c)
	}
}

func TestHelpAndVersion(t *testing.T) {
	if code, out, _ := gozar(t, "help"); code != 0 || !strings.Contains(out, "gozar init") {
		t.Fatal("help")
	}
	if code, out, _ := gozar(t, "version"); code != 0 || !strings.HasPrefix(out, "gozar ") {
		t.Fatal("version")
	}
}
