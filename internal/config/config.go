// Package config reads gozar.yaml, which holds only what gozar needs before
// the panel is up: where to listen, whether to handle TLS, and where the data
// and the master key are. Everything else is set in the panel.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Default locations.
const (
	DefaultPath      = "/etc/gozar/gozar.yaml"
	DefaultDataDir   = "/var/lib/gozar"
	DefaultMasterKey = "/etc/gozar/master.key"
)

// TLS modes.
const (
	TLSAuto = "auto" // gozar gets certificates from Let's Encrypt, and a temporary one for the IP address
	TLSOff  = "off"  // plain HTTP, behind another TLS proxy or on localhost
)

// DefaultMaxBodyMB limits request bodies unless max_body_mb says otherwise.
const DefaultMaxBodyMB = 100

const maxConfigSize = 1 << 20

// ErrInvalid wraps every validation error.
var ErrInvalid = errors.New("invalid configuration")

// ErrLegacy means the file was written by gozar 0.1.
var ErrLegacy = errors.New("this is a gozar 0.1 configuration; gozar 0.2 sets proxies and keys up in the panel, so run 'gozar init --force' to write a new file, then set them up again")

// Config is the content of gozar.yaml.
type Config struct {
	// TLS is auto or off.
	TLS        string `yaml:"tls"`
	Listen     string `yaml:"listen,omitempty"`
	HTTPListen string `yaml:"http_listen,omitempty"`
	DataDir    string `yaml:"data_dir,omitempty"`
	MasterKey  string `yaml:"master_key,omitempty"`
	// MaxBodyMB limits request bodies. 0 means the default, -1 means no limit.
	MaxBodyMB   int  `yaml:"max_body_mb,omitempty"`
	LogRequests bool `yaml:"log_requests,omitempty"`
	// TrustedProxies lists addresses or CIDR ranges of front proxies (nginx, a
	// CDN) whose X-Forwarded-For header is believed for sign-in rate limits.
	TrustedProxies []string `yaml:"trusted_proxies,omitempty"`

	trusted []netip.Prefix
}

// Trusted returns TrustedProxies as parsed prefixes.
func (c *Config) Trusted() []netip.Prefix { return c.trusted }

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
	var probe map[string]any
	if err := yaml.Unmarshal(data, &probe); err == nil {
		if _, ok := probe["keys"]; ok {
			return nil, ErrLegacy
		}
		if _, ok := probe["services"]; ok {
			return nil, ErrLegacy
		}
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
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

// Validate checks the configuration and fills in defaults.
func (c *Config) Validate() error {
	if c.TLS == "" {
		c.TLS = TLSAuto
	}
	switch c.TLS {
	case TLSAuto:
		if c.Listen == "" {
			c.Listen = ":443"
		}
		if c.HTTPListen == "" {
			c.HTTPListen = ":80"
		}
	case TLSOff:
		if c.Listen == "" {
			c.Listen = ":8080"
		}
		c.HTTPListen = ""
	default:
		return invalid("tls must be auto or off, not %q", c.TLS)
	}
	if c.DataDir == "" {
		c.DataDir = DefaultDataDir
	}
	if c.MasterKey == "" {
		c.MasterKey = DefaultMasterKey
	}
	if !filepath.IsAbs(c.DataDir) || !filepath.IsAbs(c.MasterKey) {
		return invalid("data_dir and master_key must be absolute paths")
	}
	if filepath.Dir(c.MasterKey) == filepath.Clean(c.DataDir) {
		return invalid("keep master_key outside data_dir, so a copy of the data is useless without it")
	}
	c.trusted = nil
	for _, t := range c.TrustedProxies {
		p, err := netip.ParsePrefix(t)
		if err != nil {
			a, aerr := netip.ParseAddr(t)
			if aerr != nil {
				return invalid("trusted_proxies: %q is not an address or a CIDR range", t)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		c.trusted = append(c.trusted, p.Masked())
	}
	if c.MaxBodyMB < -1 {
		return invalid("max_body_mb must be -1 (no limit), 0 (default) or more")
	}
	return nil
}

// MaxBody returns the request body limit in bytes, or 0 for none.
func (c *Config) MaxBody() int64 {
	switch {
	case c.MaxBodyMB < 0:
		return 0
	case c.MaxBodyMB == 0:
		return DefaultMaxBodyMB << 20
	default:
		return int64(c.MaxBodyMB) << 20
	}
}

const header = `# gozar configuration: https://mtnaskari.github.io/gozar/configuration.html
# Proxies, keys, domains and users are set in the panel, not here.
# Restart gozar after changing this file (systemctl restart gozar).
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

// Save writes the configuration atomically with mode 0640. An existing file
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
	if err := tmp.Chmod(0o640); err != nil {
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
