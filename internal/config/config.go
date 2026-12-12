// Package config reads, checks and writes the gozar configuration file.
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// DefaultPath is where gozar looks for its configuration when no path is given.
const DefaultPath = "/etc/gozar/gozar.yaml"

// TLS modes.
const (
	TLSAuto  = "auto"  // certificates from Let's Encrypt
	TLSOff   = "off"   // plain HTTP, for local use or behind another TLS proxy
	TLSFiles = "files" // certificate and key from files
)

// DefaultMaxBodyMB limits request bodies unless max_body_mb says otherwise.
const DefaultMaxBodyMB = 100

// maxConfigSize keeps a wrong path from reading a huge file.
const maxConfigSize = 1 << 20

// ErrInvalid wraps every validation error, so callers can tell a bad file from an unreadable one.
var ErrInvalid = errors.New("invalid configuration")

// Config is the content of gozar.yaml.
type Config struct {
	// Domain is the base domain. Each service is served at <service>.<domain>,
	// and at <domain>/<key>/<service>/ as well.
	Domain string `yaml:"domain,omitempty"`
	// TLS is auto, off or files.
	TLS        string `yaml:"tls"`
	Email      string `yaml:"email,omitempty"`
	Listen     string `yaml:"listen,omitempty"`
	HTTPListen string `yaml:"http_listen,omitempty"`
	CertFile   string `yaml:"cert_file,omitempty"`
	KeyFile    string `yaml:"key_file,omitempty"`
	CacheDir   string `yaml:"cache_dir,omitempty"`
	// MaxBodyMB limits request bodies. 0 means the default, -1 means no limit.
	MaxBodyMB   int       `yaml:"max_body_mb,omitempty"`
	LogRequests bool      `yaml:"log_requests,omitempty"`
	Keys        []Key     `yaml:"keys"`
	Services    []Service `yaml:"services"`

	byName map[string]*Service
	byHost map[string]*Service
}

// Key is one access key. Each person or app should get its own.
type Key struct {
	Name string `yaml:"name"`
	Key  string `yaml:"key"`
}

// Service maps a name to an upstream base URL.
type Service struct {
	Name string `yaml:"name"`
	// Upstream may be left out for a built-in service.
	Upstream string `yaml:"upstream,omitempty"`

	url  *url.URL
	kind Kind
}

// URL returns the parsed upstream, with no trailing slash in its path.
func (s *Service) URL() *url.URL { u := *s.url; return &u }

// Kind returns which samples the usage page shows for the service.
func (s *Service) Kind() Kind { return s.kind }

var (
	nameRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	keyRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	labelRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	keyChars = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
)

// NewKey returns a random access key with 160 bits of entropy.
func NewKey() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b) // crypto/rand.Read never fails on supported platforms
	return "gz_" + keyChars.EncodeToString(b)
}

// Load reads and checks a configuration file.
func Load(path string) (*Config, error) {
	f, err := os.Open(path) //nolint:gosec // the path is the operator's choice
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxConfigSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxConfigSize {
		return nil, fmt.Errorf("%w: %s is larger than 1 MiB", ErrInvalid, path)
	}
	return Parse(data)
}

// Parse decodes and checks configuration data.
func Parse(data []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: the file is empty", ErrInvalid)
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err) //nolint:errorlint // yaml errors are only text
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Validate checks the configuration, fills in defaults and builds the lookup tables.
func (c *Config) Validate() error {
	c.Domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(c.Domain)), ".")
	if c.Domain != "" && !validDomain(c.Domain) {
		return invalid("domain %q is not a valid domain name; write it without https:// or a path, like gozar.example.com", c.Domain)
	}
	if c.TLS == "" {
		c.TLS = TLSOff
		if c.Domain != "" {
			c.TLS = TLSAuto
		}
	}
	switch c.TLS {
	case TLSAuto:
		if c.Domain == "" {
			return invalid("tls: auto needs a domain")
		}
		if ip := net.ParseIP(c.Domain); ip != nil {
			return invalid("tls: auto needs a domain name, not an IP address")
		}
		if c.Listen == "" {
			c.Listen = ":443"
		}
		if c.HTTPListen == "" {
			c.HTTPListen = ":80"
		}
		if c.CacheDir == "" {
			c.CacheDir = "/var/lib/gozar/certs"
		}
	case TLSFiles:
		if c.CertFile == "" || c.KeyFile == "" {
			return invalid("tls: files needs cert_file and key_file")
		}
		if c.Listen == "" {
			c.Listen = ":443"
		}
	case TLSOff:
		if c.Listen == "" {
			c.Listen = ":8080"
		}
	default:
		return invalid("tls must be auto, off or files, not %q", c.TLS)
	}
	if c.MaxBodyMB < -1 {
		return invalid("max_body_mb must be -1 (no limit), 0 (default) or more")
	}

	if len(c.Keys) == 0 {
		return invalid("add at least one access key under keys (gozar key add <name>)")
	}
	seenKey := map[string]string{}
	seenKeyName := map[string]bool{}
	for _, k := range c.Keys {
		if !nameRe.MatchString(k.Name) {
			return invalid("key name %q must be 1 to 32 lowercase letters, digits or dashes", k.Name)
		}
		if seenKeyName[k.Name] {
			return invalid("two keys are named %q", k.Name)
		}
		seenKeyName[k.Name] = true
		if !keyRe.MatchString(k.Key) {
			return invalid("key %q must be 16 to 128 characters of letters, digits, _ or -", k.Name)
		}
		if other, ok := seenKey[k.Key]; ok {
			return invalid("keys %q and %q have the same value", other, k.Name)
		}
		seenKey[k.Key] = k.Name
	}

	if len(c.Services) == 0 {
		return invalid("enable at least one service (gozar add telegram)")
	}
	c.byName = map[string]*Service{}
	c.byHost = map[string]*Service{}
	for i := range c.Services {
		s := &c.Services[i]
		if !nameRe.MatchString(s.Name) {
			return invalid("service name %q must be 1 to 32 lowercase letters, digits or dashes", s.Name)
		}
		if _, dup := c.byName[s.Name]; dup {
			return invalid("service %q is listed twice", s.Name)
		}
		raw := s.Upstream
		s.kind = KindGeneric
		if known, ok := Catalog[s.Name]; ok {
			s.kind = known.Kind
			if raw == "" {
				raw = known.Upstream
			}
		}
		if raw == "" {
			return invalid("service %q is not built in, so it needs an upstream URL", s.Name)
		}
		u, err := parseUpstream(raw)
		if err != nil {
			return invalid("service %q: %v", s.Name, err)
		}
		s.url = u
		c.byName[s.Name] = s
		if c.Domain != "" {
			c.byHost[s.Name+"."+c.Domain] = s
		}
	}
	return nil
}

func parseUpstream(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("upstream %q is not a URL", raw)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("upstream %q must start with https://", raw)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("upstream %q must be a plain base URL, like https://api.example.com or https://example.com/api", raw)
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	u.RawPath = strings.TrimSuffix(u.RawPath, "/")
	return u, nil
}

func validDomain(d string) bool {
	if len(d) > 253 {
		return false
	}
	if net.ParseIP(d) != nil {
		return true
	}
	parts := strings.Split(d, ".")
	for _, p := range parts {
		if !labelRe.MatchString(p) {
			return false
		}
	}
	return len(parts) >= 1
}

// ServiceByName returns the service with this name, or nil.
func (c *Config) ServiceByName(name string) *Service { return c.byName[name] }

// ServiceByHost returns the service served at host (<service>.<domain>), or nil.
func (c *Config) ServiceByHost(host string) *Service { return c.byHost[host] }

// ServiceForUpstream returns the service whose upstream contains u, and the path
// below the upstream's own path, or nil when no service matches.
func (c *Config) ServiceForUpstream(u *url.URL) (*Service, string) {
	var best *Service
	var rest string
	for i := range c.Services {
		s := &c.Services[i]
		if !strings.EqualFold(s.url.Host, u.Host) || s.url.Scheme != u.Scheme {
			continue
		}
		p := u.EscapedPath()
		base := s.url.EscapedPath()
		if base != "" && p != base && !strings.HasPrefix(p, base+"/") {
			continue
		}
		if best == nil || len(base) > len(best.url.EscapedPath()) {
			best, rest = s, strings.TrimPrefix(p, base)
		}
	}
	return best, rest
}

// KeyName returns the name of a key value, or "" when it is not a known key.
// The comparison takes the same time for every key of a given length.
func (c *Config) KeyName(presented string) string {
	return matchKey(c.Keys, presented)
}

// AddService enables a service. Upstream may be empty for a built-in service.
func (c *Config) AddService(name, upstream string) error {
	if c.ServiceByName(name) != nil {
		return fmt.Errorf("service %q is already enabled", name)
	}
	c.Services = append(c.Services, Service{Name: name, Upstream: upstream})
	return c.Validate()
}

// RemoveService disables a service.
func (c *Config) RemoveService(name string) error {
	for i, s := range c.Services {
		if s.Name == name {
			c.Services = append(c.Services[:i], c.Services[i+1:]...)
			return c.Validate()
		}
	}
	return fmt.Errorf("service %q is not enabled", name)
}

// AddKey creates a key with a random value and returns the value.
func (c *Config) AddKey(name string) (string, error) {
	for _, k := range c.Keys {
		if k.Name == name {
			return "", fmt.Errorf("a key named %q already exists", name)
		}
	}
	value := NewKey()
	c.Keys = append(c.Keys, Key{Name: name, Key: value})
	return value, c.Validate()
}

// RemoveKey deletes a key.
func (c *Config) RemoveKey(name string) error {
	for i, k := range c.Keys {
		if k.Name == name {
			if len(c.Keys) == 1 {
				return errors.New("this is the last key; add another before removing it")
			}
			c.Keys = append(c.Keys[:i], c.Keys[i+1:]...)
			return c.Validate()
		}
	}
	return fmt.Errorf("no key is named %q", name)
}

// Key returns the key with this name, or the first key when name is empty.
func (c *Config) Key(name string) (Key, error) {
	if name == "" {
		return c.Keys[0], nil
	}
	for _, k := range c.Keys {
		if k.Name == name {
			return k, nil
		}
	}
	return Key{}, fmt.Errorf("no key is named %q", name)
}

const header = `# gozar configuration: https://mtnaskari.github.io/gozar/configuration.html
# A running gozar applies changes to keys and services within two seconds.
# This file holds access keys: keep it readable only by gozar (chmod 600).
`

// Marshal encodes the configuration with a short header comment.
func (c *Config) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Save writes the configuration atomically with mode 0600. An existing file
// keeps its owner, so a root shell editing it doesn't lock the service out.
func (c *Config) Save(path string) error {
	data, err := c.Marshal()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gozar-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close() //nolint:gosec // the write error matters more
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close() //nolint:gosec // the chmod error matters more
		return err
	}
	keepOwner(tmp, path)
	if err := tmp.Sync(); err != nil {
		tmp.Close() //nolint:gosec // the sync error matters more
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
