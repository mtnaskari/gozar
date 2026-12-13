// Package vault holds gozar's master key and seals data at rest with it.
//
// The master key is 32 random bytes kept apart from the data directory (in
// /etc/gozar, or a systemd credential). Each use gets its own subkey through
// HKDF-SHA-256, and data is sealed with XChaCha20-Poly1305. A copy of the data
// directory or a backup of it is useless without the key.
package vault

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

// KeySize is the length of the master key in bytes.
const KeySize = 32

// CredentialName is the name of the master key as a systemd credential.
const CredentialName = "master.key"

// magic starts every sealed file, so a wrong or damaged file is reported clearly.
var magic = []byte("GZR1")

// ErrOpen means sealed data could not be opened: a wrong key, a damaged file,
// or data sealed for another purpose.
var ErrOpen = errors.New("cannot decrypt: wrong master key or damaged data")

// Vault seals and opens data, and computes keyed hashes.
type Vault struct {
	master [KeySize]byte
}

// New returns a vault for a master key.
func New(key []byte) (*Vault, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("master key must be %d bytes, not %d", KeySize, len(key))
	}
	v := &Vault{}
	copy(v.master[:], key)
	return v, nil
}

// NewKey returns a new random master key.
func NewKey() []byte {
	k := make([]byte, KeySize)
	_, _ = rand.Read(k) // crypto/rand.Read never fails on supported platforms
	return k
}

// Encode writes a master key as one line of base64, the way it is stored on disk.
func Encode(key []byte) []byte {
	return []byte(base64.StdEncoding.EncodeToString(key) + "\n")
}

// Decode reads a master key written by Encode.
func Decode(data []byte) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(k) != KeySize {
		return nil, errors.New("the master key file is not a gozar master key")
	}
	return k, nil
}

// Load reads the master key. A systemd credential (in $CREDENTIALS_DIRECTORY)
// wins over path, so the service can read a key that only root can.
func Load(path string) (*Vault, error) {
	if dir := os.Getenv("CREDENTIALS_DIRECTORY"); dir != "" {
		cred := filepath.Join(dir, CredentialName)
		if _, err := os.Stat(cred); err == nil { //nolint:gosec // set by systemd for this service
			path = cred
		}
	}
	data, err := os.ReadFile(path) //nolint:gosec // the operator's path, or systemd's credential directory
	if err != nil {
		return nil, fmt.Errorf("read master key: %w", err)
	}
	k, err := Decode(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return New(k)
}

// Create writes a new master key to path with mode 0600. It refuses to replace
// an existing key, since that would make all sealed data unreadable.
func Create(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the path is the operator's choice
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists; gozar never replaces a master key: %w", path, fs.ErrExist)
		}
		return err
	}
	if _, err := f.Write(Encode(NewKey())); err != nil {
		f.Close() //nolint:gosec // the write error matters more
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() //nolint:gosec // the sync error matters more
		return err
	}
	return f.Close()
}

// Subkey derives a 32-byte key for one purpose.
func (v *Vault) Subkey(purpose string) []byte {
	r := hkdf.New(sha256.New, v.master[:], []byte("gozar"), []byte("gozar v1 "+purpose))
	k := make([]byte, 32)
	_, _ = io.ReadFull(r, k) // HKDF can produce 32 bytes from SHA-256
	return k
}

// Seal encrypts and authenticates data for one purpose. The purpose is bound
// to the result, so data sealed for one use cannot be passed off as another.
func (v *Vault) Seal(purpose string, plaintext []byte) []byte {
	aead, _ := chacha20poly1305.NewX(v.Subkey("seal " + purpose)) // the key is always 32 bytes
	out := make([]byte, 0, len(magic)+aead.NonceSize()+len(plaintext)+aead.Overhead())
	out = append(out, magic...)
	nonce := make([]byte, aead.NonceSize())
	_, _ = rand.Read(nonce) // 192-bit random nonces never collide in practice
	out = append(out, nonce...)
	return aead.Seal(out, nonce, plaintext, []byte(purpose))
}

// Open reverses Seal.
func (v *Vault) Open(purpose string, sealed []byte) ([]byte, error) {
	aead, _ := chacha20poly1305.NewX(v.Subkey("seal " + purpose))
	if len(sealed) < len(magic)+aead.NonceSize()+aead.Overhead() || !bytes.Equal(sealed[:len(magic)], magic) {
		return nil, ErrOpen
	}
	rest := sealed[len(magic):]
	pt, err := aead.Open(nil, rest[:aead.NonceSize()], rest[aead.NonceSize():], []byte(purpose))
	if err != nil {
		return nil, ErrOpen
	}
	return pt, nil
}

// Hash returns a keyed hash (HMAC-SHA-256) of a secret for one purpose. Stored
// hashes can't be checked against guesses without the master key.
func (v *Vault) Hash(purpose string, secret []byte) []byte {
	m := hmac.New(sha256.New, v.Subkey("hash "+purpose))
	m.Write(secret)
	return m.Sum(nil)
}

// WriteFile seals data and writes it atomically with mode 0600.
func (v *Vault) WriteFile(path, purpose string, data []byte) error {
	return WriteAtomic(path, v.Seal(purpose, data), 0o600)
}

// ReadFile reads and opens a file written by WriteFile.
func (v *Vault) ReadFile(path, purpose string) ([]byte, error) {
	sealed, err := os.ReadFile(path) //nolint:gosec // paths are under the data directory
	if err != nil {
		return nil, err
	}
	data, err := v.Open(purpose, sealed)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

// WriteAtomic writes data to a temporary file in the same directory, syncs it
// and renames it over path, so a crash never leaves a half-written file.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close() //nolint:gosec // the write error matters more
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close() //nolint:gosec // the chmod error matters more
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close() //nolint:gosec // the sync error matters more
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil { //nolint:gosec // the directory just written to
		_ = d.Sync() // make the rename itself durable
		d.Close()    //nolint:gosec // read-only handle
	}
	return nil
}
