package store

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// ErrInvalid matches every validation error, so the panel can show it as the user's mistake.
var ErrInvalid = errors.New("invalid")

// ValidationError is a mistake in what the user entered. Code lets the panel
// show it in the user's language; Message is the English text.
type ValidationError struct {
	Code    string
	Message string
}

func (e *ValidationError) Error() string { return "invalid: " + e.Message }

// Is makes errors.Is(err, ErrInvalid) true.
func (e *ValidationError) Is(target error) bool { return target == ErrInvalid }

func invalid(code, format string, args ...any) error {
	return &ValidationError{Code: code, Message: fmt.Sprintf(format, args...)}
}

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	usernameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{1,30}[a-z0-9])$`)
	labelRe    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// CleanName normalises and checks a proxy name.
func CleanName(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !nameRe.MatchString(s) {
		return "", invalid("name_invalid", "name must be 1 to 32 lowercase English letters, digits or dashes")
	}
	return s, nil
}

// CleanLabel checks a free-text label such as a key name.
func CleanLabel(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > 60 {
		return "", invalid("label_invalid", "name must be 1 to 60 characters")
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return "", invalid("label_invalid", "name has a control character")
		}
	}
	return s, nil
}

// CleanUsername normalises and checks a username.
func CleanUsername(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !usernameRe.MatchString(s) {
		return "", invalid("username_invalid", "username must be 3 to 32 lowercase English letters, digits, dots, dashes or underscores")
	}
	return s, nil
}

// CleanDomain normalises and checks a host name. Empty stays empty.
func CleanDomain(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".")
	if s == "" {
		return "", nil
	}
	if net.ParseIP(s) != nil {
		return "", invalid("domain_ip", "use a domain name, not an IP address")
	}
	parts := strings.Split(s, ".")
	if len(s) > 253 || len(parts) < 2 {
		return "", invalid("domain_invalid", "%q is not a domain name; write it like proxy.example.com", s)
	}
	for _, p := range parts {
		if !labelRe.MatchString(p) {
			return "", invalid("domain_invalid", "%q is not a domain name; write it like proxy.example.com", s)
		}
	}
	return s, nil
}

// CleanUpstream checks a base URL and drops a trailing slash.
func CleanUpstream(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", invalid("upstream_invalid", "upstream must be a URL starting with https://, like https://api.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", invalid("upstream_invalid", "upstream must be a plain base URL, without a user name, query or #")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	u.RawPath = strings.TrimSuffix(u.RawPath, "/")
	return u.String(), nil
}

// CleanEmail loosely checks an email address. Empty stays empty.
func CleanEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	at := strings.LastIndexByte(s, '@')
	if at < 1 || at == len(s)-1 || len(s) > 254 || strings.ContainsAny(s, " <>\"\r\n") {
		return "", invalid("email_invalid", "%q is not an email address", s)
	}
	return s, nil
}

// Limits on what the state holds.
const (
	MaxTunnels = 1000
	MaxSubs    = 50
	MaxRoute   = 8
)

// Validate checks the whole state for things that must never be true at once.
func (s *State) Validate() error {
	hosts := map[string]string{}
	claim := func(host, owner string) error {
		if host == "" {
			return nil
		}
		if other, ok := hosts[host]; ok {
			return invalid("domain_taken", "%s is already used by %s", host, other)
		}
		hosts[host] = owner
		return nil
	}
	if err := claim(s.Settings.PanelDomain, "the panel"); err != nil {
		return err
	}
	names := map[string]bool{}
	ids := map[string]bool{}
	for _, p := range s.Proxies {
		if names[p.Name] {
			return invalid("name_taken", "a proxy named %q already exists", p.Name)
		}
		names[p.Name], ids[p.ID] = true, true
		if err := claim(p.Domain, "proxy "+p.Name); err != nil {
			return err
		}
	}
	users := map[string]bool{}
	for _, u := range s.Users {
		if users[u.Username] {
			return invalid("username_taken", "the username %q is taken", u.Username)
		}
		users[u.Username] = true
		for id := range u.Grants {
			if !ids[id] {
				return invalid("grant_invalid", "user %q has access to a proxy that does not exist", u.Username)
			}
		}
	}
	for _, inv := range s.Invites {
		if inv.UserID == "" && users[inv.Username] {
			return invalid("username_taken", "the username %q is taken", inv.Username)
		}
	}
	if len(s.Tunnels) > MaxTunnels {
		return invalid("too_many", "at most %d tunnels", MaxTunnels)
	}
	if len(s.Subs) > MaxSubs {
		return invalid("too_many", "at most %d subscriptions", MaxSubs)
	}
	subs := map[string]bool{}
	for _, sb := range s.Subs {
		subs[sb.ID] = true
		if sb.URL == "" {
			return invalid("bad_request", "subscription %q has no URL", sb.Name)
		}
	}
	tunnels := map[string]bool{}
	for _, t := range s.Tunnels {
		tunnels[t.ID] = true
		if t.Link == "" {
			return invalid("bad_request", "tunnel %q has no link", t.Name)
		}
		if t.SubID != "" && !subs[t.SubID] {
			return invalid("bad_request", "tunnel %q belongs to a subscription that does not exist", t.Name)
		}
	}
	checkRoute := func(what string, route []string) error {
		if len(route) > MaxRoute {
			return invalid("route_invalid", "a route has at most %d steps", MaxRoute)
		}
		seen := map[string]bool{}
		for _, el := range route {
			ok := el == "direct" ||
				(strings.HasPrefix(el, "t:") && tunnels[el[2:]]) ||
				(strings.HasPrefix(el, "s:") && subs[el[2:]])
			if !ok {
				return invalid("route_invalid", "%s is routed through a tunnel that does not exist", what)
			}
			if seen[el] {
				return invalid("route_invalid", "%s has the same step twice in its route", what)
			}
			seen[el] = true
		}
		return nil
	}
	if err := checkRoute("the default route", s.Route); err != nil {
		return err
	}
	for _, p := range s.Proxies {
		if err := checkRoute(fmt.Sprintf("proxy %q", p.Name), p.Route); err != nil {
			return err
		}
	}
	hashes := map[string]bool{}
	for _, k := range s.Keys {
		if !ids[k.ProxyID] {
			return invalid("key_invalid", "key %q belongs to a proxy that does not exist", k.Name)
		}
		if hashes[string(k.Hash)] {
			return invalid("key_invalid", "two keys have the same value")
		}
		hashes[string(k.Hash)] = true
	}
	return nil
}
