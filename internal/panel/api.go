package panel

import (
	"context"
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mtnaskari/gozar/internal/catalog"
	"github.com/mtnaskari/gozar/internal/proxy"
	"github.com/mtnaskari/gozar/internal/samples"
	"github.com/mtnaskari/gozar/internal/stats"
	"github.com/mtnaskari/gozar/internal/store"
)

// KeyPlaceholder stands for a key in base URLs and samples. The panel puts
// the real key in its place only right after the key is made.
const KeyPlaceholder = "{KEY}"

// maxKeysPerProxy keeps one proxy's key list usable.
const maxKeysPerProxy = 500

type summary struct {
	OK          int64     `json:"ok"`
	ClientError int64     `json:"client_error"`
	Failure     int64     `json:"failure"`
	Last        time.Time `json:"last,omitzero"`
	DayOK       int64     `json:"day_ok"`
	DayClient   int64     `json:"day_client_error"`
	DayFailure  int64     `json:"day_failure"`
	DayMs       int64     `json:"day_avg_ms"`
	// Hours are request totals for the last 24 hours, oldest first.
	Hours []int64 `json:"hours"`
}

func summarize(ps stats.ProxyStats, now time.Time) summary {
	out := summary{OK: ps.OK, ClientError: ps.ClientError, Failure: ps.Failure, Last: ps.Last, Hours: make([]int64, 24)}
	cur := now.UTC().Unix() / 3600
	var n, ms int64
	for _, b := range ps.History {
		age := cur - b.Hour
		if age < 0 || age >= 24 {
			continue
		}
		out.Hours[23-age] = b.Total()
		out.DayOK += b.OK
		out.DayClient += b.ClientError
		out.DayFailure += b.Failure
		n += b.Total()
		ms += b.MsSum
	}
	if n > 0 {
		out.DayMs = ms / n
	}
	return out
}

type proxyView struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Service       string     `json:"service,omitempty"`
	Upstream      string     `json:"upstream"`
	Kind          string     `json:"kind"`
	Domain        string     `json:"domain,omitempty"`
	RedirectHosts []string   `json:"redirect_hosts,omitempty"`
	Disabled      bool       `json:"disabled"`
	Created       time.Time  `json:"created"`
	Perm          store.Perm `json:"perm"`
	// Route is shown to super admins only: it names tunnels. Empty means
	// the proxy follows the default route.
	Route      []string `json:"route,omitempty"`
	ActiveKeys int      `json:"active_keys"`
	Stats      summary  `json:"stats"`
}

func (s *Server) proxyView(st *store.State, p *store.Proxy, u *store.User, now time.Time) proxyView {
	perm := store.PermView
	if u.Can(p.ID, store.PermKeys) {
		perm = store.PermKeys
	}
	active := 0
	for _, k := range st.Keys {
		if k.ProxyID == p.ID && k.Revoked == nil {
			active++
		}
	}
	return proxyView{
		ID: p.ID, Name: p.Name, Service: p.Service, Upstream: p.Upstream, Kind: p.Kind, Domain: p.Domain,
		RedirectHosts: p.RedirectHosts, Disabled: p.Disabled, Created: p.Created, Perm: perm, ActiveKeys: active,
		Stats: summarize(s.o.Stats.Proxy(p.ID, now), now), Route: routeFor(u, p),
	}
}

func routeFor(u *store.User, p *store.Proxy) []string {
	if u.Role != store.RoleSuper {
		return nil
	}
	return p.Route
}

// visible returns copies of the proxies the user may see, by name.
func (s *Server) visible(u *store.User) (*store.State, []store.Proxy) {
	var st *store.State
	s.o.Store.View(func(cp *store.State) { st = cp })
	var out []store.Proxy
	for _, p := range st.Proxies {
		if u.Can(p.ID, store.PermView) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return st, out
}

func (s *Server) overview(w http.ResponseWriter, _ *http.Request, u *store.User) {
	now := s.o.Now()
	st, ps := s.visible(u)
	views := make([]proxyView, 0, len(ps))
	var total summary
	total.Hours = make([]int64, 24)
	for i := range ps {
		v := s.proxyView(st, &ps[i], u, now)
		views = append(views, v)
		total.OK += v.Stats.OK
		total.ClientError += v.Stats.ClientError
		total.Failure += v.Stats.Failure
		total.DayOK += v.Stats.DayOK
		total.DayClient += v.Stats.DayClient
		total.DayFailure += v.Stats.DayFailure
		for h, n := range v.Stats.Hours {
			total.Hours[h] += n
		}
		if v.Stats.Last.After(total.Last) {
			total.Last = v.Stats.Last
		}
	}
	out := map[string]any{"proxies": views, "total": total}
	if u.Role == store.RoleSuper {
		out["panel_domain"] = st.Settings.PanelDomain
		out["users"] = len(st.Users)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) catalog(w http.ResponseWriter, _ *http.Request, _ *store.User) {
	writeJSON(w, http.StatusOK, map[string]any{"services": catalog.List()})
}

func (s *Server) listProxies(w http.ResponseWriter, _ *http.Request, u *store.User) {
	now := s.o.Now()
	st, ps := s.visible(u)
	views := make([]proxyView, 0, len(ps))
	for i := range ps {
		views = append(views, s.proxyView(st, &ps[i], u, now))
	}
	writeJSON(w, http.StatusOK, map[string]any{"proxies": views})
}

type keyView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Hint      string     `json:"hint"`
	Created   time.Time  `json:"created"`
	CreatedBy string     `json:"created_by"`
	Revoked   *time.Time `json:"revoked,omitempty"`
	RevokedBy string     `json:"revoked_by,omitempty"`
	Count     int64      `json:"count"`
	Last      time.Time  `json:"last,omitzero"`
}

func (s *Server) keyView(st *store.State, k *store.Key) keyView {
	ks := s.o.Stats.Key(k.ID)
	return keyView{
		ID: k.ID, Name: k.Name, Hint: k.Hint, Created: k.Created, CreatedBy: userName(st, k.CreatedBy),
		Revoked: k.Revoked, RevokedBy: userName(st, k.RevokedBy), Count: ks.Count, Last: ks.Last,
	}
}

func userName(st *store.State, id string) string {
	if u := st.User(id); u != nil {
		return u.Username
	}
	return ""
}

type baseURL struct {
	URL string `json:"url"`
	// Temporary is true for the IP address, whose certificate clients won't trust.
	Temporary bool `json:"temporary,omitempty"`
}

// bases lists the URLs that reach a proxy, best first, with KeyPlaceholder for the key.
func (s *Server) bases(r *http.Request, st *store.State, p *store.Proxy) []baseURL {
	scheme := "https"
	if s.o.Certs.Mode() == "off" && !s.secure(r) {
		scheme = "http"
	}
	var out []baseURL
	if p.Domain != "" {
		out = append(out, baseURL{URL: scheme + "://" + p.Domain + "/" + KeyPlaceholder})
	}
	if d := st.Settings.PanelDomain; d != "" {
		out = append(out, baseURL{URL: scheme + "://" + d + "/" + KeyPlaceholder})
	}
	// The address the panel was opened at works too, as a fallback while a
	// domain is not ready.
	host := proxy.HostOnly(r.Host)
	if host != p.Domain && host != st.Settings.PanelDomain {
		out = append(out, baseURL{URL: scheme + "://" + r.Host + "/" + KeyPlaceholder, Temporary: net.ParseIP(host) != nil && scheme == "https"})
	}
	return out
}

func (s *Server) getProxy(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	if !u.Can(id, store.PermView) {
		s.fail(w, errNotFound()) // don't tell members which IDs exist
		return
	}
	var st *store.State
	s.o.Store.View(func(cp *store.State) { st = cp })
	p := st.Proxy(id)
	if p == nil {
		s.fail(w, errNotFound())
		return
	}
	now := s.o.Now()
	keys := []keyView{}
	for i := range st.Keys {
		if st.Keys[i].ProxyID == id {
			keys = append(keys, s.keyView(st, &st.Keys[i]))
		}
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if (keys[i].Revoked == nil) != (keys[j].Revoked == nil) {
			return keys[i].Revoked == nil
		}
		return keys[i].Created.After(keys[j].Created)
	})
	bases := s.bases(r, st, p)
	ps := s.o.Stats.Proxy(id, now)
	fails := s.o.Stats.Failures(func(pid string) bool { return pid == id }, 50)
	writeJSON(w, http.StatusOK, map[string]any{
		"proxy":    s.proxyView(st, p, u, now),
		"keys":     keys,
		"bases":    bases,
		"samples":  samples.For(catalog.Kind(p.Kind), bases[0].URL, p.Upstream),
		"history":  ps.History,
		"failures": s.failureViews(st, fails),
	})
}

type proxyInput struct {
	Service       string   `json:"service"`
	Name          *string  `json:"name"`
	Upstream      *string  `json:"upstream"`
	Domain        *string  `json:"domain"`
	Disabled      *bool    `json:"disabled"`
	RedirectHosts []string `json:"redirect_hosts"`
	Route         []string `json:"route"`
}

func cleanHosts(hosts []string) ([]string, error) {
	var out []string
	for _, h := range hosts {
		d, err := store.CleanDomain(h)
		if err != nil {
			return nil, err
		}
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (s *Server) createProxy(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in proxyInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	p := store.Proxy{ID: store.NewID(), Kind: string(catalog.Generic), Created: s.o.Now().UTC()}
	if in.Service != "" {
		svc, ok := catalog.Services[in.Service]
		if !ok {
			s.fail(w, errBad("service_unknown", "unknown service"))
			return
		}
		p.Service, p.Name, p.Upstream, p.Kind = svc.ID, svc.ID, svc.Upstream, string(svc.Kind)
		p.RedirectHosts = slices.Clone(svc.RedirectHosts)
	}
	if err := applyProxyInput(&p, &in); err != nil {
		s.fail(w, err)
		return
	}
	if p.Name == "" || p.Upstream == "" {
		s.fail(w, errBad("upstream_invalid", "pick a service, or give a name and an upstream URL"))
		return
	}
	err := s.o.Store.Update(func(st *store.State) error {
		st.Proxies = append(st.Proxies, p)
		st.Log(u.Username, "created proxy", p.Name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": p.ID})
}

func applyProxyInput(p *store.Proxy, in *proxyInput) error {
	if in.Name != nil {
		n, err := store.CleanName(*in.Name)
		if err != nil {
			return err
		}
		p.Name = n
	}
	if in.Upstream != nil {
		up, err := store.CleanUpstream(*in.Upstream)
		if err != nil {
			return err
		}
		p.Upstream = up
	}
	if in.Domain != nil {
		d, err := store.CleanDomain(*in.Domain)
		if err != nil {
			return err
		}
		p.Domain = d
	}
	if in.Disabled != nil {
		p.Disabled = *in.Disabled
	}
	if in.RedirectHosts != nil {
		hosts, err := cleanHosts(in.RedirectHosts)
		if err != nil {
			return err
		}
		p.RedirectHosts = hosts
	}
	if in.Route != nil {
		// Checked against the tunnels that exist by State.Validate. An empty
		// route means the default; ["direct"] means direct, whatever the
		// default is.
		p.Route = nil
		if len(in.Route) > 0 {
			p.Route = slices.Clone(in.Route)
		}
	}
	return nil
}

func (s *Server) updateProxy(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in proxyInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.Service != "" {
		s.fail(w, errBad("bad_request", "the service of a proxy can't change; make a new proxy"))
		return
	}
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		p := st.Proxy(id)
		if p == nil {
			return errNotFound()
		}
		if err := applyProxyInput(p, &in); err != nil {
			return err
		}
		st.Log(u.Username, "changed proxy", p.Name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteProxy(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	confirm := r.URL.Query().Get("confirm")
	err := s.o.Store.Update(func(st *store.State) error {
		p := st.Proxy(id)
		if p == nil {
			return errNotFound()
		}
		if confirm != p.Name {
			return errBad("confirm_mismatch", "type the proxy's name to delete it")
		}
		st.Proxies = slices.DeleteFunc(st.Proxies, func(x store.Proxy) bool { return x.ID == id })
		st.Keys = slices.DeleteFunc(st.Keys, func(x store.Key) bool { return x.ProxyID == id })
		for i := range st.Users {
			delete(st.Users[i].Grants, id)
		}
		for i := range st.Invites {
			delete(st.Invites[i].Grants, id)
		}
		st.Log(u.Username, "deleted proxy", p.Name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.forgetStats()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) forgetStats() {
	var st *store.State
	s.o.Store.View(func(cp *store.State) { st = cp })
	s.o.Stats.Forget(func(id string) bool { return st.Proxy(id) != nil }, func(id string) bool { return st.Key(id) != nil })
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	if !u.Can(id, store.PermKeys) {
		if u.Can(id, store.PermView) {
			s.fail(w, errForbidden())
		} else {
			s.fail(w, errNotFound())
		}
		return
	}
	var in struct{ Name string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	name, err := store.CleanLabel(in.Name)
	if err != nil {
		s.fail(w, err)
		return
	}
	value := store.NewSecret("gz_")
	k := store.Key{
		ID: store.NewID(), ProxyID: id, Name: name, Hint: value[len(value)-4:],
		Hash: s.o.Store.Vault().Hash(store.PurposeKey, []byte(value)), Created: s.o.Now().UTC(), CreatedBy: u.ID,
	}
	var view keyView
	err = s.o.Store.Update(func(st *store.State) error {
		p := st.Proxy(id)
		if p == nil {
			return errNotFound()
		}
		n := 0
		for _, x := range st.Keys {
			if x.ProxyID == id {
				n++
			}
		}
		if n >= maxKeysPerProxy {
			return errBad("too_many_keys", "this proxy has too many keys; delete the proxy's old ones or make another proxy")
		}
		st.Keys = append(st.Keys, k)
		st.Log(u.Username, "created key", p.Name+" / "+name)
		view = s.keyView(st, &k)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	// The only time the key is ever shown: gozar keeps just its keyed hash.
	writeJSON(w, http.StatusCreated, map[string]any{"key": view, "value": value})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request, u *store.User) {
	id, kid := r.PathValue("id"), r.PathValue("kid")
	if !u.Can(id, store.PermKeys) {
		if u.Can(id, store.PermView) {
			s.fail(w, errForbidden())
		} else {
			s.fail(w, errNotFound())
		}
		return
	}
	now := s.o.Now().UTC()
	err := s.o.Store.Update(func(st *store.State) error {
		k := st.Key(kid)
		if k == nil || k.ProxyID != id {
			return errNotFound()
		}
		if k.Revoked == nil {
			k.Revoked, k.RevokedBy = &now, u.ID
			st.Log(u.Username, "revoked key", st.Proxy(id).Name+" / "+k.Name)
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type failureView struct {
	stats.FailureEntry
	Proxy string `json:"proxy"`
	Key   string `json:"key"`
}

func (s *Server) failureViews(st *store.State, fs []stats.FailureEntry) []failureView {
	out := make([]failureView, 0, len(fs))
	for _, f := range fs {
		v := failureView{FailureEntry: f}
		if p := st.Proxy(f.ProxyID); p != nil {
			v.Proxy = p.Name
		}
		if k := st.Key(f.KeyID); k != nil {
			v.Key = k.Name
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) failures(w http.ResponseWriter, r *http.Request, u *store.User) {
	only := r.URL.Query().Get("proxy")
	var st *store.State
	s.o.Store.View(func(cp *store.State) { st = cp })
	fs := s.o.Stats.Failures(func(id string) bool {
		return (only == "" || id == only) && u.Can(id, store.PermView)
	}, 200)
	writeJSON(w, http.StatusOK, map[string]any{"failures": s.failureViews(st, fs)})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request, _ *store.User) {
	var set store.Settings
	s.o.Store.Read(func(st *store.State) { set = st.Settings })
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":       set,
		"tls":            s.o.Certs.Mode(),
		"fingerprint":    s.o.Certs.Fingerprint(),
		"via_panel_host": set.PanelDomain != "" && proxy.HostOnly(r.Host) == set.PanelDomain,
	})
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		PanelDomain   *string `json:"panel_domain"`
		Email         *string `json:"email"`
		HidePanelByIP *bool   `json:"hide_panel_by_ip"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	host := proxy.HostOnly(r.Host)
	err := s.o.Store.Update(func(st *store.State) error {
		set := &st.Settings
		if in.PanelDomain != nil {
			d, err := store.CleanDomain(*in.PanelDomain)
			if err != nil {
				return err
			}
			if d != set.PanelDomain {
				set.PanelDomain = d
				set.HidePanelByIP = false // never lock anyone out with a domain that may not work yet
				st.Log(u.Username, "set the panel domain", d)
			}
		}
		if in.Email != nil {
			e, err := store.CleanEmail(*in.Email)
			if err != nil {
				return err
			}
			set.Email = e
		}
		if in.HidePanelByIP != nil && *in.HidePanelByIP != set.HidePanelByIP {
			if *in.HidePanelByIP && (set.PanelDomain == "" || host != set.PanelDomain) {
				return errBad("panel_domain_first", "open the panel at its domain first, then hide it at the IP address")
			}
			set.HidePanelByIP = *in.HidePanelByIP
			st.Log(u.Username, "changed panel access by IP", "")
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type stepResult struct {
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	IPs     []string  `json:"ips,omitempty"`
	Expires time.Time `json:"expires,omitzero"`
	Skipped bool      `json:"skipped,omitempty"`
}

// checkDomain walks through what a domain needs: DNS, reaching this server on
// port 80, and a certificate.
func (s *Server) checkDomain(w http.ResponseWriter, r *http.Request, _ *store.User) {
	var in struct{ Domain string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	d, err := store.CleanDomain(in.Domain)
	if err != nil || d == "" {
		if err == nil {
			err = errBad("domain_invalid", "enter a domain")
		}
		s.fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	var dns, reach, cert stepResult
	lctx, lcancel := context.WithTimeout(ctx, 5*time.Second)
	ips, err := net.DefaultResolver.LookupHost(lctx, d)
	lcancel()
	if err != nil {
		dns.Error = "no DNS record; add an A record for " + d + " pointing to this server's IP address"
	} else {
		dns.OK, dns.IPs = true, ips
	}
	if dns.OK {
		if err := s.o.Checks.Reach(ctx, d); err != nil {
			reach.Error = strings.TrimPrefix(err.Error(), "Get ")
		} else {
			reach.OK = true
		}
	}
	switch {
	case s.o.Certs.Mode() != "auto":
		cert.Skipped = true
	case !s.o.Store.Snapshot().AllowsHost(d):
		cert.Skipped = true
		cert.Error = "save the domain on the panel or a proxy first"
	case reach.OK:
		exp, err := s.o.Certs.Ensure(ctx, d)
		if err != nil {
			cert.Error = err.Error()
		} else {
			cert.OK, cert.Expires = true, exp
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"domain": d, "dns": dns, "reach": reach, "cert": cert})
}

type memberView struct {
	ID       string                `json:"id"`
	Username string                `json:"username"`
	Role     store.Role            `json:"role"`
	Grants   map[string]store.Perm `json:"grants"`
	TOTP     bool                  `json:"totp"`
	Disabled bool                  `json:"disabled"`
	Pending  bool                  `json:"pending"` // waiting for a reset link to be used
	Created  time.Time             `json:"created"`
}

type inviteView struct {
	ID       string                `json:"id"`
	Username string                `json:"username"`
	Grants   map[string]store.Perm `json:"grants"`
	Expires  time.Time             `json:"expires"`
	Reset    bool                  `json:"reset"`
}

func (s *Server) listUsers(w http.ResponseWriter, _ *http.Request, _ *store.User) {
	var users []memberView
	var invites []inviteView
	type proxyName struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	var proxies []proxyName
	now := s.o.Now()
	s.o.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			users = append(users, memberView{u.ID, u.Username, u.Role, cloneGrants(u.Grants), len(u.TOTPSecret) > 0, u.Disabled, u.PassHash == "", u.Created})
		}
		for _, inv := range st.Invites {
			if now.Before(inv.Expires) {
				invites = append(invites, inviteView{inv.ID, inv.Username, cloneGrants(inv.Grants), inv.Expires, inv.UserID != ""})
			}
		}
		for _, p := range st.Proxies {
			proxies = append(proxies, proxyName{p.ID, p.Name})
		}
	})
	writeJSON(w, http.StatusOK, map[string]any{"users": users, "invites": invites, "proxies": proxies})
}

func checkGrants(st *store.State, g map[string]store.Perm) error {
	for id, perm := range g {
		if !perm.Valid() {
			return errBad("grant_invalid", "access must be view or keys")
		}
		if st.Proxy(id) == nil {
			return errBad("grant_invalid", "one of the proxies no longer exists; reload the page")
		}
	}
	return nil
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Username string                `json:"username"`
		Grants   map[string]store.Perm `json:"grants"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	name, err := store.CleanUsername(in.Username)
	if err != nil {
		s.fail(w, err)
		return
	}
	token := store.NewSecret("gzi_")
	now := s.o.Now().UTC()
	inv := store.Invite{
		ID: store.NewID(), TokenHash: s.o.Store.Vault().Hash(store.PurposeInvite, []byte(token)), Username: name,
		Grants: in.Grants, Created: now, Expires: now.Add(inviteLifetime), CreatedBy: u.ID,
	}
	err = s.o.Store.Update(func(st *store.State) error {
		if err := checkGrants(st, in.Grants); err != nil {
			return err
		}
		st.Invites = slices.DeleteFunc(st.Invites, func(x store.Invite) bool { return now.After(x.Expires) || x.Username == name })
		st.Invites = append(st.Invites, inv)
		st.Log(u.Username, "invited", name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": inv.ID, "token": token, "expires": inv.Expires})
}

func (s *Server) deleteInvite(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		n := len(st.Invites)
		st.Invites = slices.DeleteFunc(st.Invites, func(x store.Invite) bool { return x.ID == id })
		if len(st.Invites) == n {
			return errNotFound()
		}
		st.Log(u.Username, "cancelled an invite", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// member returns the member with id, refusing the super admin and oneself.
func member(st *store.State, id string, self *store.User) (*store.User, error) {
	m := st.User(id)
	switch {
	case m == nil:
		return nil, errNotFound()
	case m.ID == self.ID || m.Role == store.RoleSuper:
		return nil, errBad("not_member", "the super admin is changed with gozar reset-admin on the server")
	}
	return m, nil
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Grants   map[string]store.Perm `json:"grants"`
		Disabled *bool                 `json:"disabled"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		m, err := member(st, id, u)
		if err != nil {
			return err
		}
		if in.Grants != nil {
			if err := checkGrants(st, in.Grants); err != nil {
				return err
			}
			m.Grants = in.Grants
			st.Log(u.Username, "changed access of", m.Username)
		}
		if in.Disabled != nil && *in.Disabled != m.Disabled {
			m.Disabled = *in.Disabled
			if m.Disabled {
				st.Sessions = slices.DeleteFunc(st.Sessions, func(x store.Session) bool { return x.UserID == id })
				st.Log(u.Username, "disabled", m.Username)
			} else {
				st.Log(u.Username, "enabled", m.Username)
			}
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		m, err := member(st, id, u)
		if err != nil {
			return err
		}
		st.Users = slices.DeleteFunc(st.Users, func(x store.User) bool { return x.ID == id })
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x store.Session) bool { return x.UserID == id })
		st.Invites = slices.DeleteFunc(st.Invites, func(x store.Invite) bool { return x.UserID == id })
		st.Log(u.Username, "deleted user", m.Username)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// resetUser locks a member out and makes a link to set a new password.
func (s *Server) resetUser(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	token := store.NewSecret("gzi_")
	now := s.o.Now().UTC()
	var exp time.Time
	err := s.o.Store.Update(func(st *store.State) error {
		m, err := member(st, id, u)
		if err != nil {
			return err
		}
		m.PassHash, m.TOTPSecret, m.TOTPLast = "", nil, 0
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x store.Session) bool { return x.UserID == id })
		st.Invites = slices.DeleteFunc(st.Invites, func(x store.Invite) bool { return x.UserID == id })
		exp = now.Add(inviteLifetime)
		st.Invites = append(st.Invites, store.Invite{
			ID: store.NewID(), UserID: id, Username: m.Username, TokenHash: s.o.Store.Vault().Hash(store.PurposeInvite, []byte(token)),
			Created: now, Expires: exp, CreatedBy: u.ID,
		})
		st.Log(u.Username, "reset the password of", m.Username)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "expires": exp})
}

func (s *Server) audit(w http.ResponseWriter, _ *http.Request, _ *store.User) {
	var out []store.AuditEntry
	s.o.Store.Read(func(st *store.State) {
		for i := len(st.Audit) - 1; i >= 0 && len(out) < 300; i-- {
			out = append(out, st.Audit[i])
		}
	})
	writeJSON(w, http.StatusOK, map[string]any{"audit": out})
}
