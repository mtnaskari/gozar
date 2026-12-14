package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/mtnaskari/gozar/internal/store"
	"github.com/mtnaskari/gozar/internal/tunnel"
)

// Tunnels is what the panel needs from the tunnel manager.
type Tunnels interface {
	Health() map[string]tunnel.Health
	CheckNow(ctx context.Context, ids ...string)
	Fetch(ctx context.Context, url string) ([]byte, error)
}

// Limits for tunnels added from the panel.
const (
	maxLinksAtOnce = 200
	maxPerSub      = 300
	subRetry       = 30 * time.Minute
)

type tunnelView struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Protocol string        `json:"protocol"`
	Server   string        `json:"server"`
	Security string        `json:"security,omitempty"`
	Network  string        `json:"network,omitempty"`
	SubID    string        `json:"sub_id,omitempty"`
	Disabled bool          `json:"disabled"`
	Created  time.Time     `json:"created"`
	Health   tunnel.Health `json:"health"`
	UsedBy   []string      `json:"used_by"`
}

type subView struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Host       string    `json:"host"`
	EveryHours int       `json:"every_hours"`
	Updated    time.Time `json:"updated,omitzero"`
	Tried      time.Time `json:"tried,omitzero"`
	Error      string    `json:"error,omitempty"`
	Count      int       `json:"count"`
	UsedBy     []string  `json:"used_by"`
}

func (s *Server) health() map[string]tunnel.Health {
	if s.o.Tunnels == nil {
		return nil
	}
	return s.o.Tunnels.Health()
}

// usedBy lists the proxies whose route has el, their own or the default
// they follow.
func usedBy(st *store.State, el string) []string {
	out := []string{}
	for i := range st.Proxies {
		p := &st.Proxies[i]
		if slices.Contains(st.RouteOf(p), el) {
			out = append(out, p.Name)
		}
	}
	return out
}

func (s *Server) listTunnels(w http.ResponseWriter, _ *http.Request, _ *store.User) {
	var st *store.State
	s.o.Store.View(func(cp *store.State) { st = cp })
	health := s.health()
	tv := make([]tunnelView, 0, len(st.Tunnels))
	counts := map[string]int{}
	for _, t := range st.Tunnels {
		v := tunnelView{
			ID: t.ID, Name: t.Name, Protocol: t.Protocol, Server: t.Server, SubID: t.SubID,
			Disabled: t.Disabled, Created: t.Created, UsedBy: usedBy(st, tunnel.TunnelPrefix+t.ID),
			Health: tunnel.Health{State: tunnel.Unknown},
		}
		if h, ok := health[t.ID]; ok {
			v.Health = h
		}
		if o, err := tunnel.Parse(t.Link); err == nil {
			v.Security, v.Network = o.Security, o.Network
		}
		tv = append(tv, v)
		counts[t.SubID]++
	}
	sv := make([]subView, 0, len(st.Subs))
	for _, sb := range st.Subs {
		host := ""
		if u, err := url.Parse(sb.URL); err == nil {
			host = u.Host
		}
		sv = append(sv, subView{
			ID: sb.ID, Name: sb.Name, Host: host, EveryHours: sb.EveryHours, Updated: sb.Updated,
			Tried: sb.Tried, Error: sb.Error, Count: counts[sb.ID], UsedBy: usedBy(st, tunnel.SubPrefix+sb.ID),
		})
	}
	route := st.Route
	if route == nil {
		route = []string{}
	}
	followers := []string{}
	for _, p := range st.Proxies {
		if len(p.Route) == 0 {
			followers = append(followers, p.Name)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tunnels": tv, "subscriptions": sv, "route": route, "default_followers": followers})
}

type lineError struct {
	Line  int    `json:"line"`
	Error string `json:"error"`
}

func tunnelName(o *tunnel.Outbound) string {
	if n, err := store.CleanLabel(o.Name); err == nil {
		return n
	}
	return o.Protocol + " " + o.Server
}

// splitLinks splits pasted text into links. A WireGuard file is one link.
func splitLinks(text string) []string {
	if strings.Contains(text, "[Interface]") {
		return []string{text}
	}
	var out []string
	for line := range strings.Lines(text) {
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

func (s *Server) addTunnels(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Links string `json:"links"`
		Name  string `json:"name"`
	}
	if err := readJSONMax(r, &in, 1<<20); err != nil {
		s.fail(w, err)
		return
	}
	var outs []*tunnel.Outbound
	var bad []lineError
	for i, line := range splitLinks(in.Links) {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		o, err := tunnel.Check(line)
		if err != nil {
			bad = append(bad, lineError{Line: i + 1, Error: strings.TrimPrefix(err.Error(), tunnel.ErrLink.Error()+": ")})
			continue
		}
		outs = append(outs, o)
	}
	if len(outs) == 0 && len(bad) == 0 {
		s.fail(w, errBad("links_missing", "paste at least one link"))
		return
	}
	if len(outs) > maxLinksAtOnce {
		s.fail(w, errBad("too_many", fmt.Sprintf("add at most %d links at once", maxLinksAtOnce)))
		return
	}
	name := strings.TrimSpace(in.Name)
	if name != "" {
		n, err := store.CleanLabel(name)
		if err != nil {
			s.fail(w, err)
			return
		}
		name = n
	}
	var ids []string
	err := s.o.Store.Update(func(st *store.State) error {
		have := map[string]bool{}
		for _, t := range st.Tunnels {
			if t.SubID == "" {
				have[t.Link] = true
			}
		}
		now := s.o.Now()
		for _, o := range outs {
			if have[o.Link] {
				continue
			}
			have[o.Link] = true
			t := store.Tunnel{ID: store.NewID(), Name: tunnelName(o), Link: o.Link, Protocol: o.Protocol, Server: o.Server, Created: now}
			if name != "" && len(outs) == 1 {
				t.Name = name
			}
			st.Tunnels = append(st.Tunnels, t)
			ids = append(ids, t.ID)
			st.Log(u.Username, "added tunnel", t.Name)
		}
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if ids == nil {
		ids = []string{}
	}
	if bad == nil {
		bad = []lineError{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": ids, "errors": bad})
}

// setDefaultRoute sets the route of every proxy without one of its own.
func (s *Server) setDefaultRoute(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Route []string `json:"route"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	err := s.o.Store.Update(func(st *store.State) error {
		st.Route = nil
		if len(in.Route) > 0 {
			st.Route = slices.Clone(in.Route)
		}
		st.Log(u.Username, "changed the default route", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) updateTunnel(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Name     *string `json:"name"`
		Disabled *bool   `json:"disabled"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		t := st.Tunnel(id)
		if t == nil {
			return errNotFound()
		}
		if in.Name != nil {
			n, err := store.CleanLabel(*in.Name)
			if err != nil {
				return err
			}
			t.Name = n
		}
		if in.Disabled != nil {
			t.Disabled = *in.Disabled
		}
		st.Log(u.Username, "changed tunnel", t.Name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteTunnel(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		t := st.Tunnel(id)
		if t == nil {
			return errNotFound()
		}
		if t.SubID != "" {
			return errBad("from_subscription", "this tunnel comes from a subscription and would come back; turn it off instead")
		}
		name := t.Name
		st.Tunnels = slices.DeleteFunc(st.Tunnels, func(x store.Tunnel) bool { return x.ID == id })
		st.Unroute()
		st.Log(u.Username, "deleted tunnel", name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) checkTunnels(w http.ResponseWriter, r *http.Request, _ *store.User) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if s.o.Tunnels != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		s.o.Tunnels.CheckNow(ctx, in.IDs...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"health": s.health()})
}

type subInput struct {
	Name       *string `json:"name"`
	URL        *string `json:"url"`
	EveryHours *int    `json:"every_hours"`
}

func cleanSubURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > 2048 {
		return "", errBad("url_invalid", "the subscription link must start with https:// or http://")
	}
	return raw, nil
}

func applySub(sb *store.Subscription, in *subInput) error {
	if in.Name != nil {
		n, err := store.CleanLabel(*in.Name)
		if err != nil {
			return err
		}
		sb.Name = n
	}
	if in.URL != nil {
		u, err := cleanSubURL(*in.URL)
		if err != nil {
			return err
		}
		sb.URL = u
	}
	if in.EveryHours != nil {
		if *in.EveryHours < 1 || *in.EveryHours > 168 {
			return errBad("bad_request", "update every 1 to 168 hours")
		}
		sb.EveryHours = *in.EveryHours
	}
	return nil
}

func (s *Server) addSub(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in subInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if in.URL == nil {
		s.fail(w, errBad("url_invalid", "the subscription link must start with https:// or http://"))
		return
	}
	sb := store.Subscription{ID: store.NewID(), EveryHours: 12, Created: s.o.Now()}
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		host := "subscription"
		if pu, err := url.Parse(strings.TrimSpace(*in.URL)); err == nil && pu.Host != "" {
			host = pu.Hostname()
		}
		in.Name = &host
	}
	if err := applySub(&sb, &in); err != nil {
		s.fail(w, err)
		return
	}
	// Fetch first, so a wrong link is reported now and nothing is saved.
	outs, skipped, err := s.fetchSub(r.Context(), sb.URL)
	if err != nil {
		s.fail(w, errBad("sub_failed", err.Error()))
		return
	}
	err = s.o.Store.Update(func(st *store.State) error {
		st.Subs = append(st.Subs, sb)
		cur := st.Sub(sb.ID)
		mergeSub(st, cur, outs, s.o.Now())
		st.Log(u.Username, "added subscription", sb.Name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": sb.ID, "count": len(outs), "skipped": skipped})
}

func (s *Server) updateSub(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in subInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		sb := st.Sub(id)
		if sb == nil {
			return errNotFound()
		}
		if err := applySub(sb, &in); err != nil {
			return err
		}
		st.Log(u.Username, "changed subscription", sb.Name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteSub(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	err := s.o.Store.Update(func(st *store.State) error {
		sb := st.Sub(id)
		if sb == nil {
			return errNotFound()
		}
		name := sb.Name
		st.Subs = slices.DeleteFunc(st.Subs, func(x store.Subscription) bool { return x.ID == id })
		st.Tunnels = slices.DeleteFunc(st.Tunnels, func(x store.Tunnel) bool { return x.SubID == id })
		st.Unroute()
		st.Log(u.Username, "deleted subscription", name)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) refreshSubHandler(w http.ResponseWriter, r *http.Request, _ *store.User) {
	count, skipped, err := s.RefreshSub(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": count, "skipped": skipped})
}

// fetchSub downloads and parses a subscription.
func (s *Server) fetchSub(ctx context.Context, url string) ([]*tunnel.Outbound, int, error) {
	if s.o.Tunnels == nil {
		return nil, 0, errors.New("tunnels are not available")
	}
	body, err := s.o.Tunnels.Fetch(ctx, url)
	if err != nil {
		return nil, 0, fmt.Errorf("can't download the list: %w", err)
	}
	parsed, skipped := tunnel.ParseList(string(body))
	var outs []*tunnel.Outbound
	for _, o := range parsed {
		if _, err := tunnel.Build(o, "check"); err != nil {
			skipped++
			continue
		}
		outs = append(outs, o)
	}
	if len(outs) == 0 {
		return nil, skipped, errors.New("the list has no link gozar can use")
	}
	if len(outs) > maxPerSub {
		skipped += len(outs) - maxPerSub
		outs = outs[:maxPerSub]
	}
	return outs, skipped, nil
}

// mergeSub replaces a subscription's tunnels with outs. A tunnel whose link
// didn't change keeps its ID, name and on/off state.
func mergeSub(st *store.State, sb *store.Subscription, outs []*tunnel.Outbound, now time.Time) (added, removed int) {
	old := map[string]store.Tunnel{}
	for _, t := range st.Tunnels {
		if t.SubID == sb.ID {
			old[t.Link] = t
		}
	}
	st.Tunnels = slices.DeleteFunc(st.Tunnels, func(x store.Tunnel) bool { return x.SubID == sb.ID })
	seen := map[string]bool{}
	for _, o := range outs {
		if seen[o.Link] {
			continue
		}
		seen[o.Link] = true
		if t, ok := old[o.Link]; ok {
			st.Tunnels = append(st.Tunnels, t)
			continue
		}
		st.Tunnels = append(st.Tunnels, store.Tunnel{
			ID: store.NewID(), Name: tunnelName(o), Link: o.Link, Protocol: o.Protocol, Server: o.Server, SubID: sb.ID, Created: now,
		})
		added++
	}
	for link := range old {
		if !seen[link] {
			removed++
		}
	}
	sb.Updated, sb.Tried, sb.Error = now, now, ""
	st.Unroute()
	return added, removed
}

// RefreshSub fetches one subscription again now.
func (s *Server) RefreshSub(ctx context.Context, id string) (count, skipped int, err error) {
	var link string
	s.o.Store.Read(func(st *store.State) {
		if sb := st.Sub(id); sb != nil {
			link = sb.URL
		}
	})
	if link == "" {
		return 0, 0, errNotFound()
	}
	outs, skipped, ferr := s.fetchSub(ctx, link)
	err = s.o.Store.Update(func(st *store.State) error {
		sb := st.Sub(id)
		if sb == nil || sb.URL != link {
			return nil // deleted or changed meanwhile
		}
		now := s.o.Now()
		if ferr != nil {
			sb.Tried, sb.Error = now, ferr.Error()
			return nil
		}
		added, removed := mergeSub(st, sb, outs, now)
		if added+removed > 0 {
			st.Log("gozar", "updated subscription", fmt.Sprintf("%s (+%d −%d)", sb.Name, added, removed))
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if ferr != nil {
		return 0, skipped, errBad("sub_failed", ferr.Error())
	}
	return len(outs), skipped, nil
}

// RunSubscriptions fetches subscriptions when they are due, until ctx ends.
func (s *Server) RunSubscriptions(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		var due []string
		now := s.o.Now()
		s.o.Store.Read(func(st *store.State) {
			for _, sb := range st.Subs {
				next := sb.Updated.Add(time.Duration(sb.EveryHours) * time.Hour)
				if sb.Error != "" {
					next = sb.Tried.Add(subRetry)
				}
				if !now.Before(next) {
					due = append(due, sb.ID)
				}
			}
		})
		for _, id := range due {
			if _, _, err := s.RefreshSub(ctx, id); err != nil && ctx.Err() == nil {
				s.o.Log.Warn("subscription not updated", "subscription", id, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
