package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testVault(t *testing.T) *Vault {
	t.Helper()
	v, err := New(NewKey())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSealOpen(t *testing.T) {
	v := testVault(t)
	sealed := v.Seal("state", []byte("hello"))
	if bytes.Contains(sealed, []byte("hello")) {
		t.Fatal("sealed data contains the plaintext")
	}
	got, err := v.Open("state", sealed)
	if err != nil || string(got) != "hello" {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if again := v.Seal("state", []byte("hello")); bytes.Equal(again, sealed) {
		t.Fatal("two seals of the same data are equal; the nonce is not random")
	}
}

func TestOpenRefuses(t *testing.T) {
	v := testVault(t)
	sealed := v.Seal("state", []byte("hello"))
	if _, err := v.Open("certs", sealed); !errors.Is(err, ErrOpen) {
		t.Fatalf("another purpose: %v", err)
	}
	if _, err := testVault(t).Open("state", sealed); !errors.Is(err, ErrOpen) {
		t.Fatalf("another key: %v", err)
	}
	for i := range sealed {
		bad := bytes.Clone(sealed)
		bad[i] ^= 1
		if _, err := v.Open("state", bad); !errors.Is(err, ErrOpen) {
			t.Fatalf("flipped byte %d: %v", i, err)
		}
	}
	if _, err := v.Open("state", sealed[:10]); !errors.Is(err, ErrOpen) {
		t.Fatalf("short: %v", err)
	}
}

func TestHash(t *testing.T) {
	v := testVault(t)
	a := v.Hash("key", []byte("gz_x"))
	if !bytes.Equal(a, v.Hash("key", []byte("gz_x"))) {
		t.Fatal("hash is not stable")
	}
	if bytes.Equal(a, v.Hash("session", []byte("gz_x"))) || bytes.Equal(a, testVault(t).Hash("key", []byte("gz_x"))) {
		t.Fatal("hash does not depend on purpose and key")
	}
}

func TestCreateLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "etc", "master.key")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	if err := Create(path); err == nil {
		t.Fatal("Create replaced an existing key")
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	v1, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	v2, _ := Load(path)
	if !bytes.Equal(v1.Hash("x", nil), v2.Hash("x", nil)) {
		t.Fatal("loading twice gave different keys")
	}

	// A systemd credential wins over the path.
	credDir := t.TempDir()
	if err := Create(filepath.Join(credDir, CredentialName)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	v3, err := Load(filepath.Join(dir, "missing"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(v1.Hash("x", nil), v3.Hash("x", nil)) {
		t.Fatal("the credential was not used")
	}

	if err := os.WriteFile(filepath.Join(dir, "bad"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	if _, err := Load(filepath.Join(dir, "bad")); err == nil {
		t.Fatal("loaded a bad key")
	}
}

func TestFiles(t *testing.T) {
	v := testVault(t)
	path := filepath.Join(t.TempDir(), "data", "state.gzr")
	if err := v.WriteFile(path, "state", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte(`"a"`)) {
		t.Fatal("file is not encrypted")
	}
	got, err := v.ReadFile(path, "state")
	if err != nil || string(got) != `{"a":1}` {
		t.Fatalf("ReadFile = %q, %v", got, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}
