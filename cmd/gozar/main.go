// Command gozar runs a private reverse proxy to APIs your code can't reach,
// and manages its configuration.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/server"
)

// version is set at build time with -ldflags "-X main.version=v0.1.0".
var version = ""

const usage = `gozar: your own gateway to the APIs your code can't reach

Usage:
  gozar init [--domain gozar.example.com] [--services telegram,github]   write a new configuration
  gozar run                                start the proxy
  gozar urls [--key name] [--origin URL]   print your base URLs
  gozar services                           list the built-in services
  gozar add <service> [--upstream URL]     enable a service, or add your own
  gozar remove <service>                   disable a service
  gozar key add <name>                     create an access key
  gozar key list                           list access keys
  gozar key remove <name>                  delete an access key
  gozar check                              check configuration, DNS and upstreams
  gozar version                            print the version

Every command takes --config PATH (default /etc/gozar/gozar.yaml, or $GOZAR_CONFIG).
Documentation: https://mtnaskari.github.io/gozar/
`

type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func usageErr(format string, args ...any) error {
	return &exitError{2, fmt.Sprintf(format, args...)}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	err := dispatch(args, stdout, stderr)
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	fmt.Fprintln(stderr, "gozar:", err)
	if ee, ok := errors.AsType[*exitError](err); ok {
		if ee.code == 2 {
			fmt.Fprintln(stderr, "Run 'gozar help' for usage.")
		}
		return ee.code
	}
	return 1
}

func dispatch(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return &exitError{2, "no command given"}
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	case "version", "--version":
		fmt.Fprintln(stdout, "gozar", currentVersion())
		return nil
	case "init":
		return cmdInit(rest, stdout)
	case "run":
		return cmdRun(rest, stderr)
	case "urls":
		return cmdURLs(rest, stdout)
	case "services":
		return cmdServices(rest, stdout)
	case "add":
		return cmdAdd(rest, stdout)
	case "remove":
		return cmdRemove(rest, stdout)
	case "key":
		return cmdKey(rest, stdout)
	case "check":
		return cmdCheck(rest, stdout)
	default:
		return usageErr("unknown command %q", cmd)
	}
}

func currentVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

// flags returns a flag set with --config already defined.
func flags(name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet("gozar "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	def := os.Getenv("GOZAR_CONFIG")
	if def == "" {
		def = config.DefaultPath
	}
	path := fs.String("config", def, "configuration file")
	return fs, path
}

// parse accepts flags before and after positional arguments, and checks
// how many positional arguments there are.
func parse(fs *flag.FlagSet, args []string, minArgs, maxArgs int) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usageErr("%s: %v", fs.Name(), err)
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		if args[0] == "--" {
			pos = append(pos, args[1:]...)
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	if len(pos) < minArgs || len(pos) > maxArgs {
		switch {
		case maxArgs == 0:
			return nil, usageErr("%s takes no arguments", fs.Name())
		case minArgs == maxArgs:
			return nil, usageErr("%s takes %d argument(s)", fs.Name(), minArgs)
		default:
			return nil, usageErr("%s takes %d to %d arguments", fs.Name(), minArgs, maxArgs)
		}
	}
	return pos, nil
}

func load(path string) (*config.Config, error) {
	c, err := config.Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no configuration at %s; create one with 'gozar init' or pass --config", path)
	}
	return c, err
}

func cmdInit(args []string, out io.Writer) error {
	fs, path := flags("init")
	domain := fs.String("domain", "", "base domain; services are served at <service>.<domain>")
	services := fs.String("services", strings.Join(config.DefaultServices, ","), "comma-separated services to enable")
	tlsMode := fs.String("tls", "", "auto (Let's Encrypt), off (plain HTTP) or files; default auto with a domain, off without")
	email := fs.String("email", "", "email for Let's Encrypt expiry notices (optional)")
	listen := fs.String("listen", "", "address to listen on (default :443, or :8080 with --tls off)")
	force := fs.Bool("force", false, "overwrite an existing configuration")
	if _, err := parse(fs, args, 0, 0); err != nil {
		return err
	}
	if _, err := os.Stat(*path); err == nil && !*force {
		return fmt.Errorf("%s already exists; use --force to replace it (its keys stop working)", *path)
	}
	c := &config.Config{Domain: *domain, TLS: *tlsMode, Email: *email, Listen: *listen}
	c.Keys = []config.Key{{Name: "admin", Key: config.NewKey()}}
	for name := range strings.SplitSeq(*services, ",") {
		if name = strings.TrimSpace(name); name != "" {
			if _, ok := config.Catalog[name]; !ok {
				return usageErr("%q is not a built-in service; see 'gozar services', or add your own later with 'gozar add NAME --upstream URL'", name)
			}
			c.Services = append(c.Services, config.Service{Name: name})
		}
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if err := c.Save(*path); err != nil {
		return err
	}
	fmt.Fprintf(out, "Wrote %s with a new access key named \"admin\".\n\n", *path)
	if c.Domain != "" && c.TLS != config.TLSOff {
		fmt.Fprintf(out, "Point these DNS records at this server, and open ports 80 and 443:\n\n")
		fmt.Fprintf(out, "  A  %s      <server IP>\n", c.Domain)
		fmt.Fprintf(out, "  A  *.%s    <server IP>\n\n", c.Domain)
	}
	fmt.Fprintf(out, "Start it with:  gozar run --config %s\n\n", *path)
	return printURLs(out, c, c.Keys[0], "")
}

func cmdRun(args []string, stderr io.Writer) error {
	fs, path := flags("run")
	if _, err := parse(fs, args, 0, 0); err != nil {
		return err
	}
	level := slog.LevelInfo
	if os.Getenv("GOZAR_LOG") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if _, err := os.Stat(*path); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no configuration at %s; create one with 'gozar init' or pass --config", *path)
	}
	return server.Run(ctx, *path, log, nil)
}

func cmdURLs(args []string, out io.Writer) error {
	fs, path := flags("urls")
	keyName := fs.String("key", "", "show URLs for this key (default: the first key)")
	origin := fs.String("origin", "", "how clients reach this server without a domain, like http://203.0.113.5:8080")
	if _, err := parse(fs, args, 0, 0); err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	k, err := c.Key(*keyName)
	if err != nil {
		return err
	}
	return printURLs(out, c, k, *origin)
}

// bases returns the usage page URL and a function giving each service's base URL.
func bases(c *config.Config, key, origin string) (string, func(svc string) string) {
	if origin == "" && c.Domain != "" {
		// With tls: off and a domain, gozar sits behind a TLS proxy such as Cloudflare.
		scheme := "https"
		return scheme + "://" + c.Domain + "/" + key + "/", func(svc string) string {
			return scheme + "://" + svc + "." + c.Domain + "/" + key
		}
	}
	if origin == "" {
		host, port, err := net.SplitHostPort(c.Listen)
		if err != nil || host == "" || host == "0.0.0.0" || host == "::" {
			host = "localhost"
		}
		scheme := "http"
		if c.TLS != config.TLSOff {
			scheme = "https"
		}
		origin = scheme + "://" + net.JoinHostPort(host, port)
	}
	origin = strings.TrimSuffix(origin, "/")
	return origin + "/" + key + "/", func(svc string) string { return origin + "/" + key + "/" + svc }
}

func printURLs(out io.Writer, c *config.Config, k config.Key, origin string) error {
	page, base := bases(c, k.Key, origin)
	fmt.Fprintf(out, "Base URLs for key %q. They contain the key: keep them private.\n\n", k.Name)
	tw := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(tw, "SERVICE\tINSTEAD OF\tUSE")
	for _, s := range c.Services {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", s.Name, s.URL(), base(s.Name))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nUsage page with code samples: %s\n", page)
	return nil
}

func cmdServices(args []string, out io.Writer) error {
	fs, path := flags("services")
	if _, err := parse(fs, args, 0, 0); err != nil {
		return err
	}
	var c *config.Config
	if loaded, err := config.Load(*path); err == nil {
		c = loaded
	}
	tw := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	fmt.Fprintln(tw, "SERVICE\tUPSTREAM\tENABLED\tDESCRIPTION")
	for _, name := range config.CatalogNames() {
		k := config.Catalog[name]
		on := ""
		if c != nil && c.ServiceByName(name) != nil {
			on = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, k.Upstream, on, k.Description)
	}
	if c != nil {
		for _, s := range c.Services {
			if _, builtIn := config.Catalog[s.Name]; !builtIn {
				fmt.Fprintf(tw, "%s\t%s\tyes\t(your own)\n", s.Name, s.URL())
			}
		}
	}
	return tw.Flush()
}

func cmdAdd(args []string, out io.Writer) error {
	fs, path := flags("add")
	upstream := fs.String("upstream", "", "upstream base URL, for a service that isn't built in")
	pos, err := parse(fs, args, 1, 1)
	if err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	if err := c.AddService(pos[0], *upstream); err != nil {
		return err
	}
	if err := c.Save(*path); err != nil {
		return err
	}
	_, base := bases(c, c.Keys[0].Key, "")
	fmt.Fprintf(out, "Enabled %s: %s → %s\n", pos[0], c.ServiceByName(pos[0]).URL(), base(pos[0]))
	if c.Domain != "" && c.TLS == config.TLSAuto {
		fmt.Fprintf(out, "A running gozar picks this up within a few seconds and gets a certificate for %s.%s.\n", pos[0], c.Domain)
	}
	return nil
}

func cmdRemove(args []string, out io.Writer) error {
	fs, path := flags("remove")
	pos, err := parse(fs, args, 1, 1)
	if err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	if err := c.RemoveService(pos[0]); err != nil {
		return err
	}
	if err := c.Save(*path); err != nil {
		return err
	}
	fmt.Fprintf(out, "Disabled %s.\n", pos[0])
	return nil
}

func cmdKey(args []string, out io.Writer) error {
	if len(args) == 0 {
		return usageErr("key needs a subcommand: add, list or remove")
	}
	sub, rest := args[0], args[1:]
	fs, path := flags("key " + sub)
	switch sub {
	case "add":
		pos, err := parse(fs, rest, 1, 1)
		if err != nil {
			return err
		}
		c, err := load(*path)
		if err != nil {
			return err
		}
		value, err := c.AddKey(pos[0])
		if err != nil {
			return err
		}
		if err := c.Save(*path); err != nil {
			return err
		}
		page, _ := bases(c, value, "")
		fmt.Fprintf(out, "Created key %q:\n\n  %s\n\nIts usage page: %s\nA running gozar accepts it within a few seconds.\n", pos[0], value, page)
		return nil
	case "list":
		if _, err := parse(fs, rest, 0, 0); err != nil {
			return err
		}
		c, err := load(*path)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
		fmt.Fprintln(tw, "NAME\tKEY")
		for _, k := range c.Keys {
			shown := k.Key
			if len(shown) > 8 {
				shown = shown[:8] + "…"
			}
			fmt.Fprintf(tw, "%s\t%s\n", k.Name, shown)
		}
		return tw.Flush()
	case "remove":
		pos, err := parse(fs, rest, 1, 1)
		if err != nil {
			return err
		}
		c, err := load(*path)
		if err != nil {
			return err
		}
		if err := c.RemoveKey(pos[0]); err != nil {
			return err
		}
		if err := c.Save(*path); err != nil {
			return err
		}
		fmt.Fprintf(out, "Removed key %q. A running gozar stops accepting it within a few seconds.\n", pos[0])
		return nil
	default:
		return usageErr("unknown key subcommand %q; use add, list or remove", sub)
	}
}

func cmdCheck(args []string, out io.Writer) error {
	fs, path := flags("check")
	if _, err := parse(fs, args, 0, 0); err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Configuration: ok (%d services, %d keys, tls %s, listen %s)\n", len(c.Services), len(c.Keys), c.TLS, c.Listen)
	failed := 0
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if c.Domain != "" {
		fmt.Fprintln(out, "\nDNS:")
		names := []string{c.Domain}
		for _, s := range c.Services {
			names = append(names, s.Name+"."+c.Domain)
		}
		var first []string
		for _, name := range names {
			addrs, err := net.DefaultResolver.LookupHost(ctx, name)
			switch {
			case err != nil:
				failed++
				fmt.Fprintf(out, "  FAIL  %s: does not resolve\n", name)
			case first != nil && !sameSet(first, addrs):
				fmt.Fprintf(out, "  WARN  %s → %s (differs from %s)\n", name, strings.Join(addrs, ", "), c.Domain)
			default:
				if first == nil {
					first = addrs
				}
				fmt.Fprintf(out, "  ok    %s → %s\n", name, strings.Join(addrs, ", "))
			}
		}
	}

	fmt.Fprintln(out, "\nUpstreams, reached from this machine:")
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, s := range c.Services {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL().String()+"/", nil)
		if err != nil {
			return err
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			failed++
			var ue interface{ Unwrap() error }
			if errors.As(err, &ue) {
				err = ue.Unwrap()
			}
			fmt.Fprintf(out, "  FAIL  %-16s %s: %v\n", s.Name, s.URL(), err)
			continue
		}
		resp.Body.Close() //nolint:gosec // only the status matters
		note := ""
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnavailableForLegalReasons {
			note = "  (the service may be refusing this server's location)"
		}
		fmt.Fprintf(out, "  ok    %-16s %s: HTTP %d in %d ms%s\n", s.Name, s.URL(), resp.StatusCode, time.Since(start).Milliseconds(), note)
	}
	if failed > 0 {
		return &exitError{1, fmt.Sprintf("%d check(s) failed", failed)}
	}
	fmt.Fprintln(out, "\nAll checks passed.")
	return nil
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}
