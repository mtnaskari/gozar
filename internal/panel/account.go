package panel

import (
	"bytes"
	"crypto/subtle"
	"encoding/base32"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mtnaskari/gozar/internal/auth"
	"github.com/mtnaskari/gozar/internal/proxy"
	"github.com/mtnaskari/gozar/internal/store"
)

// The proxy removes both from forwarded requests (proxy.PanelCookies).
var (
	cookieSecure   = proxy.PanelCookies[0] // __Host-: only over HTTPS, for this host, at path /
	cookieInsecure = proxy.PanelCookies[1]
)

// userView is a user as the panel sees themselves.
type userView struct {
	ID       string                `json:"id"`
	Username string                `json:"username"`
	Role     store.Role            `json:"role"`
	TOTP     bool                  `json:"totp"`
	Grants   map[string]store.Perm `json:"grants,omitempty"`
}

func viewOf(u *store.User) userView {
	return userView{ID: u.ID, Username: u.Username, Role: u.Role, TOTP: len(u.TOTPSecret) > 0, Grants: u.Grants}
}

// secure reports whether the browser reached the panel over HTTPS.
func (s *Server) secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return s.o.Insecure && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) cookieName(r *http.Request) string {
	if s.secure(r) {
		return cookieSecure
	}
	return cookieInsecure
}

// current returns the signed-in user and the session hash, or nil.
func (s *Server) current(r *http.Request) (*store.User, []byte) {
	c, err := r.Cookie(s.cookieName(r))
	if err != nil || len(c.Value) < 20 || len(c.Value) > 100 {
		return nil, nil
	}
	hash := s.o.Store.Vault().Hash(store.PurposeSession, []byte(c.Value))
	now := s.o.Now()
	if last, ok := s.lastSeen(hash); ok && now.Sub(last) > sessionIdle {
		return nil, nil
	}
	var user *store.User
	s.o.Store.Read(func(st *store.State) {
		for _, sess := range st.Sessions {
			if subtle.ConstantTimeCompare(sess.Hash, hash) == 1 && now.Before(sess.Expires) {
				if u := st.User(sess.UserID); u != nil && !u.Disabled && u.PassHash != "" {
					cp := *u
					cp.Grants = cloneGrants(u.Grants)
					user = &cp
				}
				return
			}
		}
	})
	if user == nil {
		s.seen.Delete(string(hash))
		return nil, nil
	}
	if last, ok := s.lastSeen(hash); !ok {
		// After a restart nothing is remembered: count idle time from now.
		s.seen.Store(string(hash), now)
	} else if now.Sub(last) > time.Minute {
		s.seen.Store(string(hash), now)
	}
	return user, hash
}

// pruneSeen forgets the last-use times of sessions that no longer exist.
func (s *Server) pruneSeen() {
	live := map[string]bool{}
	s.o.Store.Read(func(st *store.State) {
		for _, x := range st.Sessions {
			live[string(x.Hash)] = true
		}
	})
	s.seen.Range(func(k, _ any) bool {
		if h, ok := k.(string); ok && !live[h] {
			s.seen.Delete(k)
		}
		return true
	})
}

func (s *Server) lastSeen(hash []byte) (time.Time, bool) {
	v, ok := s.seen.Load(string(hash))
	if !ok {
		return time.Time{}, false
	}
	t, ok := v.(time.Time)
	return t, ok
}

func cloneGrants(g map[string]store.Perm) map[string]store.Perm {
	if g == nil {
		return nil
	}
	return maps.Clone(g)
}

type handler func(w http.ResponseWriter, r *http.Request, u *store.User)

func (s *Server) authed(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := s.current(r)
		if u == nil {
			writeErr(w, http.StatusUnauthorized, "signed_out", "sign in first")
			return
		}
		h(w, r, u)
	}
}

func (s *Server) super(h handler) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		if u.Role != store.RoleSuper {
			s.fail(w, errForbidden())
			return
		}
		h(w, r, u)
	})
}

// limit is one rate limit an attempt counts against.
type limit struct {
	l   *auth.Limiter
	key string
}

// attempt counts an attempt against every limit, before it is checked, and
// answers 429 when any of them must wait. On success, call s.passed.
func (s *Server) attempt(w http.ResponseWriter, limits ...limit) bool {
	var wait time.Duration
	for _, x := range limits {
		wait = max(wait, x.l.Attempt(x.key))
	}
	if wait <= 0 {
		return false
	}
	tooMany(w, wait)
	return true
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	writeJSON(w, http.StatusTooManyRequests, map[string]apiError{"error": {
		Code: "rate_limited", Message: "too many attempts; wait and try again", Retry: int(math.Ceil(wait.Seconds())),
	}})
}

func (s *Server) passed(limits ...limit) {
	for _, x := range limits {
		x.l.Succeed(x.key)
	}
}

// checkPassword runs a password check, answering 503 when too many are
// already waiting.
func (s *Server) checkPassword(w http.ResponseWriter, hash, pw string) (ok, answered bool) {
	ok, err := auth.VerifyPassword(hash, pw)
	if err != nil {
		w.Header().Set("Retry-After", "2")
		writeJSON(w, http.StatusServiceUnavailable, map[string]apiError{"error": {Code: "busy", Message: err.Error(), Retry: 2}})
		return false, true
	}
	return ok, false
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"setup_needed": s.o.Setup.Needed(),
		"version":      s.o.Version,
		"tls":          s.o.Certs.Mode(),
		"secure":       s.secure(r),
	}
	if s.o.Setup.Needed() {
		out["fingerprint"] = s.o.Certs.Fingerprint()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Username, Password string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	// The code has 80 random bits: a per-address limit is enough, and a
	// stranger can't block the real owner's sign-up.
	byIP := limit{s.ipLimit, s.clientIP(r)}
	if s.attempt(w, byIP) {
		return
	}
	if !s.o.Setup.Needed() {
		writeErr(w, http.StatusConflict, "setup_done", "setup is already done; sign in instead")
		return
	}
	if !s.o.Setup.Check(in.Code) {
		writeErr(w, http.StatusUnauthorized, "setup_code_invalid", "the setup code is wrong; run gozar setup-code on the server to see it")
		return
	}
	name, err := store.CleanUsername(in.Username)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := auth.CheckPassword(in.Password, name); err != nil {
		s.fail(w, err)
		return
	}
	hash := auth.HashPassword(in.Password)
	var id string
	err = s.o.Store.Update(func(st *store.State) error {
		for i := range st.Users {
			if u := &st.Users[i]; u.Role == store.RoleSuper && u.PassHash == "" {
				// A reset with gozar reset-admin: give the super admin a new password.
				u.Username, u.PassHash, u.TOTPSecret, u.TOTPLast, u.Disabled = name, hash, nil, 0, false
				id = u.ID
				st.Log(name, "reset super admin password", "")
				return nil
			}
		}
		id = store.NewID()
		st.Users = append(st.Users, store.User{ID: id, Username: name, PassHash: hash, Role: store.RoleSuper, Created: s.o.Now().UTC()})
		st.Log(name, "created the super admin", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.o.Setup.Done()
	s.passed(byIP)
	s.o.Log.Info("the super admin signed up; the setup code no longer works", "user", name)
	s.startSession(w, r, id)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password, TOTP string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	ip := s.clientIP(r)
	byIP := limit{s.ipLimit, ip}
	name, err := store.CleanUsername(in.Username)
	if err != nil {
		// Not a username gozar could have: no hashing, and no limiter key
		// made from what the client sent.
		if !s.attempt(w, byIP) {
			writeErr(w, http.StatusUnauthorized, "bad_credentials", "wrong username or password")
		}
		return
	}
	// Three limits: this address; this username from this address; and this
	// username from anywhere, looser, so guessing spread over many addresses
	// is slow too while one stranger can't lock the owner out for long.
	limits := []limit{byIP, {s.usLimit, name + "|" + ip}, {s.acctLimit, name}}
	if s.attempt(w, limits...) {
		return
	}
	var u *store.User
	s.o.Store.Read(func(st *store.State) {
		if found := st.UserByName(name); found != nil {
			cp := *found
			u = &cp
		}
	})
	hash := ""
	if u != nil {
		hash = u.PassHash
	}
	ok, answered := s.checkPassword(w, hash, in.Password)
	if answered {
		return
	}
	if !ok || u == nil || u.Disabled {
		writeErr(w, http.StatusUnauthorized, "bad_credentials", "wrong username or password")
		return
	}
	if len(u.TOTPSecret) > 0 {
		if strings.TrimSpace(in.TOTP) == "" {
			writeErr(w, http.StatusUnauthorized, "totp_required", "enter the code from your authenticator app")
			return
		}
		step, ok := auth.CheckTOTP(u.TOTPSecret, in.TOTP, u.TOTPLast, s.o.Now())
		if !ok {
			writeErr(w, http.StatusUnauthorized, "totp_invalid", "the code is wrong or was already used")
			return
		}
		err := s.o.Store.Update(func(st *store.State) error {
			if cur := st.User(u.ID); cur != nil {
				if step <= cur.TOTPLast {
					return &httpError{http.StatusUnauthorized, "totp_invalid", "the code was already used"}
				}
				cur.TOTPLast = step
			}
			return nil
		})
		if err != nil {
			s.fail(w, err)
			return
		}
	}
	s.passed(limits...)
	s.startSession(w, r, u.ID)
}

// startSession signs the browser in as the user and answers with the user.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID string) {
	token := store.NewSecret("")
	hash := s.o.Store.Vault().Hash(store.PurposeSession, []byte(token))
	now := s.o.Now().UTC()
	var view userView
	err := s.o.Store.Update(func(st *store.State) error {
		kept := st.Sessions[:0]
		var mine []int
		for _, sess := range st.Sessions {
			if now.After(sess.Expires) {
				continue
			}
			if sess.UserID == userID {
				mine = append(mine, len(kept))
			}
			kept = append(kept, sess)
		}
		if over := len(mine) - (maxSessions - 1); over > 0 {
			// Drop the oldest of this user's sessions.
			drop := map[int]bool{}
			for _, i := range mine[:over] {
				drop[i] = true
			}
			var trimmed []store.Session
			for i, sess := range kept {
				if !drop[i] {
					trimmed = append(trimmed, sess)
				}
			}
			kept = trimmed
		}
		st.Sessions = append(kept, store.Session{Hash: hash, UserID: userID, Created: now, Expires: now.Add(sessionLifetime)})
		u := st.User(userID)
		if u == nil {
			return errNotFound()
		}
		view = viewOf(u)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.seen.Store(string(hash), now)
	s.pruneSeen()
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is set whenever the panel is reached over HTTPS
		Name: s.cookieName(r), Value: token, Path: "/", MaxAge: int(sessionLifetime.Seconds()),
		HttpOnly: true, Secure: s.secure(r), SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": view})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, _ *store.User) {
	_, hash := s.current(r)
	_ = s.o.Store.Update(func(st *store.State) error {
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x store.Session) bool { return bytes.Equal(x.Hash, hash) })
		return nil
	})
	s.seen.Delete(string(hash))
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // clears the cookie; Secure as when it was set
		Name: s.cookieName(r), Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secure(r), SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, u *store.User) {
	writeJSON(w, http.StatusOK, map[string]any{"user": viewOf(u)})
}

// reauth checks a signed-in user's password again before a sensitive change.
func (s *Server) reauth(w http.ResponseWriter, r *http.Request, u *store.User, pw string) bool {
	limits := []limit{{s.ipLimit, s.clientIP(r)}, {s.usLimit, "reauth|" + u.ID}}
	if s.attempt(w, limits...) {
		return false
	}
	ok, answered := s.checkPassword(w, u.PassHash, pw)
	if answered {
		return false
	}
	if !ok {
		writeErr(w, http.StatusUnauthorized, "bad_credentials", "the password is wrong")
		return false
	}
	s.passed(limits...)
	return true
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Current, New string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !s.reauth(w, r, u, in.Current) {
		return
	}
	if err := auth.CheckPassword(in.New, u.Username); err != nil {
		s.fail(w, err)
		return
	}
	hash := auth.HashPassword(in.New)
	_, current := s.current(r)
	err := s.o.Store.Update(func(st *store.State) error {
		st.User(u.ID).PassHash = hash
		// Sign out everywhere else: whoever knew the old password is out.
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x store.Session) bool {
			return x.UserID == u.ID && !bytes.Equal(x.Hash, current)
		})
		st.Log(u.Username, "changed their password", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) revokeOtherSessions(w http.ResponseWriter, r *http.Request, u *store.User) {
	_, current := s.current(r)
	err := s.o.Store.Update(func(st *store.State) error {
		st.Sessions = slices.DeleteFunc(st.Sessions, func(x store.Session) bool {
			return x.UserID == u.ID && !bytes.Equal(x.Hash, current)
		})
		st.Log(u.Username, "signed out other sessions", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) totpStart(w http.ResponseWriter, _ *http.Request, u *store.User) {
	secret := auth.NewTOTPSecret()
	writeJSON(w, http.StatusOK, map[string]string{
		"secret": auth.TOTPText(secret),
		"url":    auth.TOTPURL(secret, u.Username, "gozar"),
	})
}

func (s *Server) totpConfirm(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Secret, Code, Password string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	// A stolen session alone must not be able to lock the owner out.
	if !s.reauth(w, r, u, in.Password) {
		return
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(in.Secret)))
	if err != nil || len(secret) != 20 {
		s.fail(w, errBad("bad_request", "the secret is not valid; start again"))
		return
	}
	step, ok := auth.CheckTOTP(secret, in.Code, 0, s.o.Now())
	if !ok {
		writeErr(w, http.StatusBadRequest, "totp_invalid", "the code is wrong; check the time on your phone")
		return
	}
	err = s.o.Store.Update(func(st *store.State) error {
		cur := st.User(u.ID)
		cur.TOTPSecret, cur.TOTPLast = secret, step
		st.Log(u.Username, "turned on two-step sign-in", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) totpDisable(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Password string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	if !s.reauth(w, r, u, in.Password) {
		return
	}
	err := s.o.Store.Update(func(st *store.State) error {
		cur := st.User(u.ID)
		cur.TOTPSecret, cur.TOTPLast = nil, 0
		st.Log(u.Username, "turned off two-step sign-in", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// findInvite returns a copy of the live invite for a token, or nil.
func (s *Server) findInvite(token string) *store.Invite {
	if len(token) < 20 || len(token) > 100 {
		return nil
	}
	hash := s.o.Store.Vault().Hash(store.PurposeInvite, []byte(token))
	var out *store.Invite
	now := s.o.Now()
	s.o.Store.Read(func(st *store.State) {
		for _, inv := range st.Invites {
			if subtle.ConstantTimeCompare(inv.TokenHash, hash) == 1 && now.Before(inv.Expires) {
				cp := inv
				out = &cp
				return
			}
		}
	})
	return out
}

func (s *Server) inviteInfo(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	byIP := limit{s.ipLimit, s.clientIP(r)}
	if s.attempt(w, byIP) {
		return
	}
	inv := s.findInvite(in.Token)
	if inv == nil {
		writeErr(w, http.StatusNotFound, "invite_invalid", "this link is wrong, used or expired; ask for a new one")
		return
	}
	s.passed(byIP)
	writeJSON(w, http.StatusOK, map[string]any{"username": inv.Username, "expires": inv.Expires, "reset": inv.UserID != ""})
}

func (s *Server) inviteAccept(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Password string }
	if err := readJSON(r, &in); err != nil {
		s.fail(w, err)
		return
	}
	byIP := limit{s.ipLimit, s.clientIP(r)}
	if s.attempt(w, byIP) {
		return
	}
	inv := s.findInvite(in.Token)
	if inv == nil {
		writeErr(w, http.StatusNotFound, "invite_invalid", "this link is wrong, used or expired; ask for a new one")
		return
	}
	s.passed(byIP)
	if err := auth.CheckPassword(in.Password, inv.Username); err != nil {
		s.fail(w, err)
		return
	}
	hash := auth.HashPassword(in.Password)
	userID := inv.UserID
	err := s.o.Store.Update(func(st *store.State) error {
		found := false
		st.Invites = slices.DeleteFunc(st.Invites, func(x store.Invite) bool {
			if x.ID == inv.ID {
				found = true
				return true
			}
			return false
		})
		if !found {
			return &httpError{http.StatusNotFound, "invite_invalid", "this link was already used"}
		}
		if userID != "" {
			u := st.User(userID)
			if u == nil {
				return errNotFound()
			}
			u.PassHash, u.TOTPSecret, u.TOTPLast = hash, nil, 0
			st.Log(u.Username, "set a new password with a reset link", "")
			return nil
		}
		userID = store.NewID()
		st.Users = append(st.Users, store.User{
			ID: userID, Username: inv.Username, PassHash: hash, Role: store.RoleMember,
			Grants: inv.Grants, Created: s.o.Now().UTC(),
		})
		st.Log(inv.Username, "joined with an invite", "")
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.startSession(w, r, userID)
}
