// Command gozar runs a private reverse proxy to APIs your code can't reach.
// Proxies, keys, domains and users are managed in its web panel.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"syscall"

	"github.com/mtnaskari/gozar/internal/config"
	"github.com/mtnaskari/gozar/internal/panel"
	"github.com/mtnaskari/gozar/internal/server"
	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/vault"
)

// version is set at build time with -ldflags "-X main.version=v0.2.0".
var version = ""

const usage = `gozar: your own gateway to the APIs your code can't reach

Usage:
  gozar init [--tls auto|off] [--listen ADDR]   write a configuration and a master key
  gozar run                                    start gozar and its panel
  gozar setup-code                             print the code for the first sign-up in the panel
  gozar reset-admin                            let the super admin set a new password (stop gozar first)
  gozar version                                print the version

Proxies, keys, domains and users are set up in the panel: open https://<server IP>/
after 'gozar run'.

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
	if err == nil || errors.Is(err, flag.ErrHelp) {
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

// removed lists the 0.1 commands, which the panel replaces.
var removed = []string{"urls", "services", "add", "remove", "key", "check"}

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
	case "setup-code":
		return cmdSetupCode(rest, stdout)
	case "reset-admin":
		return cmdResetAdmin(rest, stdout)
	}
	if slices.Contains(removed, cmd) {
		return usageErr("'gozar %s' was removed in 0.2: proxies and keys are now managed in the panel", cmd)
	}
	return usageErr("unknown command %q", cmd)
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

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageErr("%s: %v", fs.Name(), err)
	}
	if fs.NArg() > 0 {
		return usageErr("%s takes no arguments", fs.Name())
	}
	return nil
}

func load(path string) (*config.Config, error) {
	c, err := config.Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no configuration at %s; create one with 'gozar init' or pass --config", path)
	}
	return c, err
}

func cmdInit(args []string, out io.Writer) error {
	set, path := flags("init")
	tlsMode := set.String("tls", config.TLSAuto, "auto (gozar gets certificates) or off (plain HTTP, behind another TLS proxy)")
	listen := set.String("listen", "", "address to listen on (default :443, or :8080 with --tls off)")
	dataDir := set.String("data-dir", config.DefaultDataDir, "where the encrypted state is kept")
	masterKey := set.String("master-key", config.DefaultMasterKey, "the master key file; keep it out of backups of the data")
	force := set.Bool("force", false, "replace an existing configuration (the master key and data are kept)")
	if err := parse(set, args); err != nil {
		return err
	}
	c := &config.Config{TLS: *tlsMode, Listen: *listen, DataDir: *dataDir, MasterKey: *masterKey}
	if err := c.Validate(); err != nil {
		return err
	}
	if _, err := os.Stat(*path); err == nil && !*force {
		fmt.Fprintf(out, "%s already exists; kept it (use --force to replace it).\n", *path)
	} else {
		if err := c.Save(*path); err != nil {
			return err
		}
		fmt.Fprintf(out, "Wrote %s.\n", *path)
	}
	switch err := vault.Create(c.MasterKey); {
	case err == nil:
		fmt.Fprintf(out, "Made a new master key at %s. Everything gozar stores is encrypted with it:\n", c.MasterKey)
		fmt.Fprintf(out, "back it up somewhere safe and apart from %s; without it the data can't be read.\n", c.DataDir)
	case errors.Is(err, fs.ErrExist):
		fmt.Fprintf(out, "Kept the master key at %s.\n", c.MasterKey)
	default:
		return err
	}
	fmt.Fprintf(out, "\nStart gozar with:  gozar run --config %s\n", *path)
	fmt.Fprintf(out, "Then open the panel at its IP address and sign up with the code from 'gozar setup-code'.\n")
	return nil
}

func cmdRun(args []string, stderr io.Writer) error {
	set, path := flags("run")
	if err := parse(set, args); err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if os.Getenv("GOZAR_LOG") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, server.Options{Config: c, Log: log, Version: currentVersion()})
}

func cmdSetupCode(args []string, out io.Writer) error {
	set, path := flags("setup-code")
	if err := parse(set, args); err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	code, err := server.SetupCode(c.DataDir)
	if errors.Is(err, fs.ErrPermission) {
		return errors.New("can't read the setup code: run this as root (sudo gozar setup-code)")
	}
	if err != nil {
		return err
	}
	if code == "" {
		return errors.New("there is no setup code: the super admin already signed up (or gozar hasn't started yet); to set a new password, use 'gozar reset-admin'")
	}
	fmt.Fprintln(out, code)
	return nil
}

func cmdResetAdmin(args []string, out io.Writer) error {
	set, path := flags("reset-admin")
	if err := parse(set, args); err != nil {
		return err
	}
	c, err := load(*path)
	if err != nil {
		return err
	}
	lock, err := store.Lock(c.DataDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	defer giveBack(c.DataDir)
	v, err := vault.Load(c.MasterKey)
	if err != nil {
		return err
	}
	st, err := store.Open(c.DataDir, v)
	if err != nil {
		return err
	}
	var name string
	err = st.Update(func(s *store.State) error {
		for i := range s.Users {
			u := &s.Users[i]
			if u.Role != store.RoleSuper {
				continue
			}
			// Without a password the account can't sign in; the next
			// sign-up with the setup code sets a new one.
			u.PassHash, u.TOTPSecret, u.TOTPLast, u.Disabled = "", nil, 0, false
			s.Sessions = slices.DeleteFunc(s.Sessions, func(x store.Session) bool { return x.UserID == u.ID })
			name = u.Username
			s.Log("(server)", "reset the super admin", u.Username)
			return nil
		}
		return errors.New("there is no super admin yet: start gozar and sign up with 'gozar setup-code'")
	})
	if err != nil {
		return err
	}
	setup, err := panel.NewSetup(c.DataDir, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The super admin %q is signed out everywhere and two-step sign-in is off.\n", name)
	fmt.Fprintf(out, "Start gozar again, open the panel and sign up with this code to choose a new password:\n\n  %s\n", setup.Code())
	return nil
}
