// Package store keeps gozar's state: users, proxies, keys and settings. It is
// held in memory and written, sealed with the master key, to one file.
package store

import (
	"crypto/rand"
	"encoding/base32"
	"slices"
	"strings"
	"time"
)

// Role is what a user may do across the whole panel.
type Role string

// Roles.
const (
	// RoleSuper manages everything: proxies, domains, users and every key.
	RoleSuper Role = "super"
	// RoleMember sees only the proxies granted to them.
	RoleMember Role = "member"
)

// Perm is what a member may do on one proxy.
type Perm string

// Permissions, each including the one before.
const (
	// PermView shows the proxy, its usage, its keys (never their values) and its failures.
	PermView Perm = "view"
	// PermKeys also creates and revokes the proxy's keys.
	PermKeys Perm = "keys"
)

// Valid reports whether p is a known permission.
func (p Perm) Valid() bool { return p == PermView || p == PermKeys }

// User is a person who signs in to the panel.
type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	// PassHash is an Argon2id hash in PHC format. Empty means the password is
	// being reset, and the user cannot sign in until it is set again.
	PassHash string `json:"pass_hash"`
	Role     Role   `json:"role"`
	// Grants maps proxy IDs to what a member may do there. Supers ignore it.
	Grants map[string]Perm `json:"grants,omitempty"`
	// TOTPSecret turns on two-step sign-in when set.
	TOTPSecret []byte `json:"totp_secret,omitempty"`
	// TOTPLast is the last accepted time step, so a code can't be used twice.
	TOTPLast int64     `json:"totp_last,omitempty"`
	Created  time.Time `json:"created"`
	Disabled bool      `json:"disabled,omitempty"`
}

// Can reports whether the user may act on a proxy with at least perm.
func (u *User) Can(proxyID string, perm Perm) bool {
	if u == nil || u.Disabled {
		return false
	}
	if u.Role == RoleSuper {
		return true
	}
	g, ok := u.Grants[proxyID]
	if !ok {
		return false
	}
	return perm == PermView || g == PermKeys
}

// Invite lets someone create an account through a one-time link.
type Invite struct {
	ID string `json:"id"`
	// UserID is set when the invite resets an existing user's password.
	UserID    string          `json:"user_id,omitempty"`
	TokenHash []byte          `json:"token_hash"`
	Username  string          `json:"username"`
	Grants    map[string]Perm `json:"grants,omitempty"`
	Created   time.Time       `json:"created"`
	Expires   time.Time       `json:"expires"`
	CreatedBy string          `json:"created_by"`
}

// Session is a signed-in browser. Only a keyed hash of its token is stored.
type Session struct {
	Hash    []byte    `json:"hash"`
	UserID  string    `json:"user_id"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// Proxy forwards requests to one upstream.
type Proxy struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Service is the catalog ID it was made from, or "" for a custom upstream.
	Service  string `json:"service,omitempty"`
	Upstream string `json:"upstream"`
	Kind     string `json:"kind"`
	// Domain is an optional host name of its own, such as tg.example.com.
	Domain string `json:"domain,omitempty"`
	// RedirectHosts are hosts whose redirects come back through this proxy.
	RedirectHosts []string `json:"redirect_hosts,omitempty"`
	// Route is how requests leave this server, tried in order: "direct",
	// "t:<tunnel ID>" or "s:<subscription ID>". Empty means the default
	// route, State.Route.
	Route    []string  `json:"route,omitempty"`
	Disabled bool      `json:"disabled,omitempty"`
	Created  time.Time `json:"created"`
}

// Tunnel is a server outside that gozar can send traffic through.
type Tunnel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Link is the share link. It holds the tunnel's credentials, so the panel
	// never shows it again after it is added.
	Link     string `json:"link"`
	Protocol string `json:"protocol"`
	// Server is host:port, for display.
	Server string `json:"server"`
	// SubID is set for tunnels that come from a subscription.
	SubID    string    `json:"sub_id,omitempty"`
	Disabled bool      `json:"disabled,omitempty"`
	Created  time.Time `json:"created"`
}

// Subscription is a URL that lists tunnels, fetched again on a schedule.
type Subscription struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is secret: anyone with it gets the tunnels.
	URL        string `json:"url"`
	EveryHours int    `json:"every_hours"`
	// Updated is the last good fetch; Tried the last attempt.
	Updated time.Time `json:"updated,omitzero"`
	Tried   time.Time `json:"tried,omitzero"`
	Error   string    `json:"error,omitempty"`
	Created time.Time `json:"created"`
}

// Key opens one proxy. Only a keyed hash of its value is stored.
type Key struct {
	ID      string `json:"id"`
	ProxyID string `json:"proxy_id"`
	Name    string `json:"name"`
	Hash    []byte `json:"hash"`
	// Hint is the last four characters, to tell keys apart.
	Hint      string     `json:"hint"`
	Created   time.Time  `json:"created"`
	CreatedBy string     `json:"created_by"`
	Revoked   *time.Time `json:"revoked,omitempty"`
	RevokedBy string     `json:"revoked_by,omitempty"`
}

// Settings are panel-wide choices.
type Settings struct {
	// PanelDomain is the host name of the panel, such as panel.example.com.
	PanelDomain string `json:"panel_domain,omitempty"`
	// Email is given to Let's Encrypt for expiry notices. It may be empty.
	Email string `json:"email,omitempty"`
	// HidePanelByIP stops serving the panel at the server's IP address once a
	// panel domain works.
	HidePanelByIP bool `json:"hide_panel_by_ip,omitempty"`
}

// AuditEntry records one change made in the panel.
type AuditEntry struct {
	Time   time.Time `json:"time"`
	User   string    `json:"user"`
	Action string    `json:"action"`
	Target string    `json:"target,omitempty"`
}

// MaxAudit is how many audit entries are kept.
const MaxAudit = 1000

// State is everything gozar stores apart from usage numbers.
type State struct {
	Version  int            `json:"version"`
	Users    []User         `json:"users"`
	Invites  []Invite       `json:"invites"`
	Sessions []Session      `json:"sessions"`
	Proxies  []Proxy        `json:"proxies"`
	Keys     []Key          `json:"keys"`
	Tunnels  []Tunnel       `json:"tunnels,omitempty"`
	Subs     []Subscription `json:"subscriptions,omitempty"`
	// Route is the default route, for proxies without one of their own.
	// Empty means direct.
	Route    []string     `json:"route,omitempty"`
	Settings Settings     `json:"settings"`
	Audit    []AuditEntry `json:"audit"`
}

// HasSuper reports whether a super admin with a password exists.
func (s *State) HasSuper() bool {
	for _, u := range s.Users {
		if u.Role == RoleSuper && u.PassHash != "" && !u.Disabled {
			return true
		}
	}
	return false
}

// User returns the user with an ID, or nil.
func (s *State) User(id string) *User {
	for i := range s.Users {
		if s.Users[i].ID == id {
			return &s.Users[i]
		}
	}
	return nil
}

// UserByName returns the user with a username, or nil.
func (s *State) UserByName(name string) *User {
	for i := range s.Users {
		if s.Users[i].Username == name {
			return &s.Users[i]
		}
	}
	return nil
}

// Proxy returns the proxy with an ID, or nil.
func (s *State) Proxy(id string) *Proxy {
	for i := range s.Proxies {
		if s.Proxies[i].ID == id {
			return &s.Proxies[i]
		}
	}
	return nil
}

// Tunnel returns a tunnel by ID, or nil.
func (s *State) Tunnel(id string) *Tunnel {
	for i := range s.Tunnels {
		if s.Tunnels[i].ID == id {
			return &s.Tunnels[i]
		}
	}
	return nil
}

// Sub returns a subscription by ID, or nil.
func (s *State) Sub(id string) *Subscription {
	for i := range s.Subs {
		if s.Subs[i].ID == id {
			return &s.Subs[i]
		}
	}
	return nil
}

// Unroute removes route elements that point at nothing. A proxy left with
// no steps follows the default route; a default left with none is direct.
func (s *State) Unroute() {
	clean := func(route []string) []string {
		route = slices.DeleteFunc(route, func(el string) bool {
			switch {
			case strings.HasPrefix(el, "t:"):
				return s.Tunnel(el[2:]) == nil
			case strings.HasPrefix(el, "s:"):
				return s.Sub(el[2:]) == nil
			}
			return false
		})
		if len(route) == 0 {
			return nil
		}
		return route
	}
	s.Route = clean(s.Route)
	for i := range s.Proxies {
		s.Proxies[i].Route = clean(s.Proxies[i].Route)
	}
}

// RouteOf returns the route a proxy's requests take: its own, or else the
// default.
func (s *State) RouteOf(p *Proxy) []string {
	if len(p.Route) > 0 {
		return p.Route
	}
	return s.Route
}

// Key returns the key with an ID, or nil.
func (s *State) Key(id string) *Key {
	for i := range s.Keys {
		if s.Keys[i].ID == id {
			return &s.Keys[i]
		}
	}
	return nil
}

// Log adds an audit entry and drops the oldest past MaxAudit.
func (s *State) Log(user, action, target string) {
	s.Audit = append(s.Audit, AuditEntry{Time: time.Now().UTC(), User: user, Action: action, Target: target})
	if over := len(s.Audit) - MaxAudit; over > 0 {
		s.Audit = append([]AuditEntry(nil), s.Audit[over:]...)
	}
}

var idChars = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NewID returns a random 80-bit identifier.
func NewID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b) // crypto/rand.Read never fails on supported platforms
	return idChars.EncodeToString(b)
}

// NewSecret returns a random token with 160 bits of entropy and a prefix.
func NewSecret(prefix string) string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return prefix + idChars.EncodeToString(b)
}
