package panel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mtnaskari/gozar/internal/vault"
)

// SetupCodeFile holds the one-time setup code until the first admin signs up.
const SetupCodeFile = "setup-code"

// Setup guards the first sign-up with a one-time code that only someone with
// shell access to the server can read, so a stranger who finds the panel
// first can't take it over.
type Setup struct {
	mu   sync.Mutex
	path string
	code string
}

var codeChars = base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)

// NewSetup prepares the setup code when needed is true, reusing one already
// written to dataDir. When needed is false, any old code is removed.
func NewSetup(dataDir string, needed bool) (*Setup, error) {
	s := &Setup{path: filepath.Join(dataDir, SetupCodeFile)}
	if !needed {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return s, nil
	}
	if b, err := os.ReadFile(s.path); err == nil && len(normalizeCode(string(b))) == 16 {
		s.code = normalizeCode(string(b))
		return s, nil
	}
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	s.code = codeChars.EncodeToString(b) // 16 characters, 80 bits
	if err := vault.WriteAtomic(s.path, []byte(FormatCode(s.code)+"\n"), 0o600); err != nil {
		return nil, fmt.Errorf("write setup code: %w", err)
	}
	return s, nil
}

// FormatCode groups a code in fours, as people read it.
func FormatCode(c string) string {
	var parts []string
	for len(c) > 4 {
		parts = append(parts, c[:4])
		c = c[4:]
	}
	return strings.Join(append(parts, c), "-")
}

func normalizeCode(c string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '2' && r <= '9':
			return r
		}
		return -1
	}, c)
}

// Needed reports whether the first admin still has to sign up.
func (s *Setup) Needed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code != ""
}

// Code returns the code, formatted, or "" once setup is done.
func (s *Setup) Code() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == "" {
		return ""
	}
	return FormatCode(s.code)
}

// Check compares a code in constant time.
func (s *Setup) Check(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.code != "" && subtle.ConstantTimeCompare([]byte(normalizeCode(code)), []byte(s.code)) == 1
}

// Done ends setup and deletes the code file.
func (s *Setup) Done() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = ""
	_ = os.Remove(s.path)
}

// CheckPrefix is the path the domain check fetches over plain HTTP.
const CheckPrefix = "/.well-known/gozar-check/"

// Checks proves that a domain reaches this server: it serves a fresh token
// under CheckPrefix and fetches it back through the domain.
type Checks struct {
	mu     sync.Mutex
	tokens map[string]time.Time
	// Client fetches the token. Tests replace it.
	Client *http.Client
}

// NewChecks returns a checker with a direct HTTP client that follows no redirects.
func NewChecks() *Checks {
	d := &net.Dialer{Timeout: 5 * time.Second}
	return &Checks{
		tokens: map[string]time.Time{},
		Client: &http.Client{
			Timeout:       10 * time.Second,
			Transport:     &http.Transport{DialContext: d.DialContext, Proxy: nil},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// ServeHTTP answers with the token if it is one gozar is waiting for.
func (c *Checks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, CheckPrefix)
	c.mu.Lock()
	exp, ok := c.tokens[token]
	c.mu.Unlock()
	if !ok || time.Now().After(exp) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, token) //nolint:gosec // a hex token this server made, served as plain text
}

// Reach fetches a fresh token from http://domain and reports whether it came
// back, which means the domain's DNS points here and port 80 is open.
func (c *Checks) Reach(ctx context.Context, domain string) error {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	c.mu.Lock()
	now := time.Now()
	for t, exp := range c.tokens {
		if now.After(exp) {
			delete(c.tokens, t)
		}
	}
	c.tokens[token] = now.Add(time.Minute)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.tokens, token)
		c.mu.Unlock()
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+domain+CheckPrefix+token, nil)
	if err != nil {
		return err
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if resp.StatusCode != http.StatusOK || string(body) != token {
		return fmt.Errorf("http://%s answered, but not from this gozar (status %d)", domain, resp.StatusCode)
	}
	return nil
}
