// Package tunnel sends gozar's outbound traffic through VLESS, VMess, Trojan,
// Shadowsocks, WireGuard, SOCKS and HTTP tunnels, using Xray-core as a
// library, with fallback between them and health checks.
package tunnel

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Protocols gozar understands.
const (
	VLESS       = "vless"
	VMess       = "vmess"
	Trojan      = "trojan"
	Shadowsocks = "shadowsocks"
	WireGuard   = "wireguard"
	SOCKS       = "socks"
	HTTP        = "http"
)

// MaxLink is the longest link accepted.
const MaxLink = 8192

// ErrLink is returned for a link gozar can't use.
var ErrLink = errors.New("unusable tunnel link")

func linkErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrLink, fmt.Sprintf(format, args...))
}

// Outbound is a parsed link: what to show, and the Xray outbound to build.
type Outbound struct {
	Protocol string
	// Name is the link's own label (the part after #), if any.
	Name string
	// Server is host:port, for display.
	Server string
	// Security is tls, reality or "" for display.
	Security string
	// Network is tcp, ws, grpc, … for display.
	Network string
	// Config is the Xray outbound object without its tag.
	Config map[string]any
	// Link is the link as given, trimmed.
	Link string
}

// Parse reads one share link: vless://, vmess://, trojan://, ss://,
// wireguard:// (or wg://), socks://, socks5://, http://, https://, or the
// text of a WireGuard configuration file.
func Parse(link string) (*Outbound, error) {
	o, err := parse(strings.TrimSpace(link))
	if err != nil {
		return nil, err
	}
	o.Link = strings.TrimSpace(link)
	return o, nil
}

func parse(link string) (*Outbound, error) {
	if link == "" {
		return nil, linkErr("empty")
	}
	if len(link) > MaxLink {
		return nil, linkErr("longer than %d characters", MaxLink)
	}
	if strings.Contains(link, "[Interface]") {
		return parseWGConf(link)
	}
	scheme, _, ok := strings.Cut(link, "://")
	if !ok {
		return nil, linkErr("not a link: it should start with vless://, vmess://, trojan://, ss://, wireguard://, socks:// or http://")
	}
	switch strings.ToLower(scheme) {
	case "vless":
		return parseVLESS(link)
	case "vmess":
		return parseVMess(link)
	case "trojan":
		return parseTrojan(link)
	case "ss":
		return parseSS(link)
	case "wireguard", "wg":
		return parseWG(link)
	case "socks", "socks5", "socks5h":
		return parseSOCKS(link)
	case "http", "https":
		return parseHTTP(link)
	}
	return nil, linkErr("protocol %q is not supported", scheme)
}

// ParseList reads a subscription body: links one per line, optionally the
// whole list in base64. It returns what it could parse and how many lines it
// skipped.
func ParseList(body string) (outs []*Outbound, skipped int) {
	text := strings.TrimSpace(body)
	if !strings.Contains(text, "://") && !strings.Contains(text, "[Interface]") {
		if dec, err := decodeB64(text); err == nil {
			text = string(dec)
		}
	}
	if strings.Contains(text, "[Interface]") && !strings.Contains(text, "://") {
		if o, err := parseWGConf(text); err == nil {
			return []*Outbound{o}, 0
		}
		return nil, 1
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		o, err := Parse(line)
		if err != nil {
			skipped++
			continue
		}
		outs = append(outs, o)
	}
	return outs, skipped
}

func decodeB64(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("not base64")
}

// hostPort checks a server address and port.
func hostPort(host, port string) (string, int, error) {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if host == "" {
		return "", 0, linkErr("no server address")
	}
	if strings.ContainsAny(host, " /\\?#@") {
		return "", 0, linkErr("bad server address %q", host)
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return "", 0, linkErr("bad port %q", port)
	}
	return host, p, nil
}

func server(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func label(u *url.URL) string {
	name := u.Fragment
	if len(name) > 100 {
		name = name[:100]
	}
	return strings.TrimSpace(name)
}

// stream builds Xray streamSettings from the common query parameters of
// vless:// and trojan:// links (and the fields of vmess:// JSON).
func stream(q url.Values, defSecurity, host string) (map[string]any, string, string, error) {
	network := strings.ToLower(q.Get("type"))
	if network == "" || network == "raw" {
		network = "tcp"
	}
	if network == "splithttp" {
		network = "xhttp"
	}
	security := strings.ToLower(q.Get("security"))
	if security == "" {
		security = defSecurity
	}
	st := map[string]any{"network": network}
	switch network {
	case "tcp":
		if strings.EqualFold(q.Get("headerType"), "http") {
			req := map[string]any{}
			if p := q.Get("path"); p != "" {
				req["path"] = strings.Split(p, ",")
			}
			if h := q.Get("host"); h != "" {
				req["headers"] = map[string]any{"Host": strings.Split(h, ",")}
			}
			st["tcpSettings"] = map[string]any{"header": map[string]any{"type": "http", "request": req}}
		}
	case "ws":
		st["wsSettings"] = map[string]any{"path": orSlash(q.Get("path")), "host": q.Get("host")}
	case "httpupgrade":
		st["httpupgradeSettings"] = map[string]any{"path": orSlash(q.Get("path")), "host": q.Get("host")}
	case "xhttp":
		x := map[string]any{"path": orSlash(q.Get("path")), "host": q.Get("host")}
		if m := q.Get("mode"); m != "" {
			x["mode"] = m
		}
		if extra := q.Get("extra"); extra != "" {
			var e map[string]any
			if json.Unmarshal([]byte(extra), &e) == nil {
				x["extra"] = e
			}
		}
		st["xhttpSettings"] = x
	case "grpc":
		g := map[string]any{"serviceName": q.Get("serviceName")}
		if q.Get("mode") == "multi" {
			g["multiMode"] = true
		}
		if a := q.Get("authority"); a != "" {
			g["authority"] = a
		}
		st["grpcSettings"] = g
	case "kcp":
		k := map[string]any{}
		if s := q.Get("seed"); s != "" {
			k["seed"] = s
		}
		if t := q.Get("headerType"); t != "" && t != "none" {
			k["header"] = map[string]any{"type": t}
		}
		st["kcpSettings"] = k
	default:
		return nil, "", "", linkErr("transport %q is not supported", network)
	}
	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("peer")
	}
	if sni == "" && q.Get("host") != "" && network != "grpc" {
		sni = strings.Split(q.Get("host"), ",")[0]
	}
	if sni == "" {
		if _, err := netip.ParseAddr(host); err != nil {
			sni = host
		}
	}
	fp := q.Get("fp")
	switch security {
	case "none", "":
		security = ""
	case "tls", "xtls":
		security = "tls"
		t := map[string]any{"serverName": sni}
		if fp != "" {
			t["fingerprint"] = fp
		}
		if a := q.Get("alpn"); a != "" {
			t["alpn"] = strings.Split(a, ",")
		}
		if pcs := q.Get("pcs"); pcs != "" {
			t["pinnedPeerCertSha256"] = pcs
		}
		if vcn := q.Get("vcn"); vcn != "" {
			t["verifyPeerCertByName"] = vcn
		}
		if ech := q.Get("ech"); ech != "" {
			t["echConfigList"] = ech
		}
		st["tlsSettings"] = t
	case "reality":
		pbk := q.Get("pbk")
		if pbk == "" {
			return nil, "", "", linkErr("a reality link needs pbk (the public key)")
		}
		if fp == "" {
			fp = "chrome"
		}
		r := map[string]any{"serverName": sni, "fingerprint": fp, "publicKey": pbk, "shortId": q.Get("sid"), "spiderX": q.Get("spx")}
		if pqv := q.Get("pqv"); pqv != "" {
			r["mldsa65Verify"] = pqv
		}
		st["realitySettings"] = r
	default:
		return nil, "", "", linkErr("security %q is not supported", security)
	}
	st["security"] = orNone(security)
	return st, network, security, nil
}

func orSlash(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func parseVLESS(link string) (*Outbound, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, linkErr("%v", err)
	}
	id := u.User.Username()
	if id == "" {
		return nil, linkErr("no user ID")
	}
	host, port, err := hostPort(u.Hostname(), u.Port())
	if err != nil {
		return nil, err
	}
	q := u.Query()
	st, network, security, err := stream(q, "none", host)
	if err != nil {
		return nil, err
	}
	enc := q.Get("encryption")
	if enc == "" {
		enc = "none"
	}
	settings := map[string]any{"address": host, "port": port, "id": id, "encryption": enc}
	if flow := q.Get("flow"); flow != "" {
		settings["flow"] = flow
	}
	return &Outbound{
		Protocol: VLESS, Name: label(u), Server: server(host, port), Security: security, Network: network,
		Config: map[string]any{"protocol": "vless", "settings": settings, "streamSettings": st},
	}, nil
}

func parseTrojan(link string) (*Outbound, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, linkErr("%v", err)
	}
	pw := u.User.Username()
	if pw == "" {
		return nil, linkErr("no password")
	}
	host, port, err := hostPort(u.Hostname(), u.Port())
	if err != nil {
		return nil, err
	}
	q := u.Query()
	st, network, security, err := stream(q, "tls", host)
	if err != nil {
		return nil, err
	}
	settings := map[string]any{"address": host, "port": port, "password": pw}
	return &Outbound{
		Protocol: Trojan, Name: label(u), Server: server(host, port), Security: security, Network: network,
		Config: map[string]any{"protocol": "trojan", "settings": settings, "streamSettings": st},
	}, nil
}

// parseVMess reads the v2rayN format: vmess:// and base64 of a JSON object.
func parseVMess(link string) (*Outbound, error) {
	raw := strings.TrimPrefix(link[strings.Index(link, "://")+3:], "")
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	dec, err := decodeB64(raw)
	if err != nil {
		return nil, linkErr("a vmess link holds base64 JSON")
	}
	var v map[string]any
	if err := json.Unmarshal(dec, &v); err != nil {
		return nil, linkErr("a vmess link holds base64 JSON")
	}
	str := func(k string) string {
		switch x := v[k].(type) {
		case string:
			return x
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
		return ""
	}
	host, port, err := hostPort(str("add"), str("port"))
	if err != nil {
		return nil, err
	}
	if str("id") == "" {
		return nil, linkErr("no user ID")
	}
	q := url.Values{}
	q.Set("type", str("net"))
	q.Set("headerType", str("type"))
	q.Set("host", str("host"))
	q.Set("path", str("path"))
	q.Set("sni", str("sni"))
	q.Set("alpn", str("alpn"))
	q.Set("fp", str("fp"))
	q.Set("security", str("tls"))
	if str("net") == "grpc" {
		q.Set("serviceName", str("path"))
		q.Set("mode", str("type"))
	}
	if str("net") == "kcp" {
		q.Set("seed", str("path"))
	}
	st, network, security, err := stream(q, "none", host)
	if err != nil {
		return nil, err
	}
	sec := str("scy")
	if sec == "" {
		sec = "auto"
	}
	name := str("ps")
	if len(name) > 100 {
		name = name[:100]
	}
	settings := map[string]any{"address": host, "port": port, "id": str("id"), "security": sec}
	return &Outbound{
		Protocol: VMess, Name: strings.TrimSpace(name), Server: server(host, port), Security: security, Network: network,
		Config: map[string]any{"protocol": "vmess", "settings": settings, "streamSettings": st},
	}, nil
}

var ssMethods = map[string]bool{
	"aes-128-gcm": true, "aes-256-gcm": true, "chacha20-poly1305": true, "chacha20-ietf-poly1305": true,
	"xchacha20-poly1305": true, "xchacha20-ietf-poly1305": true,
	"2022-blake3-aes-128-gcm": true, "2022-blake3-aes-256-gcm": true, "2022-blake3-chacha20-poly1305": true,
}

// parseSS reads SIP002 (ss://base64(method:password)@host:port) and the older
// ss://base64(method:password@host:port) form.
func parseSS(link string) (*Outbound, error) {
	rest := link[strings.Index(link, "://")+3:]
	name := ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		name, _ = url.PathUnescape(rest[i+1:])
		rest = rest[:i]
	}
	if i := strings.IndexAny(rest, "?/"); i >= 0 && !strings.Contains(rest[:i], "@") {
		// Old form with a query; nothing in it is used.
		rest = rest[:i]
	}
	var userinfo, hostport string
	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		userinfo, hostport = rest[:at], rest[at+1:]
		if i := strings.IndexAny(hostport, "/?"); i >= 0 {
			if strings.Contains(hostport[i:], "plugin=") {
				return nil, linkErr("shadowsocks plugins are not supported")
			}
			hostport = hostport[:i]
		}
		if dec, err := decodeB64(userinfo); err == nil && strings.Contains(string(dec), ":") {
			userinfo = string(dec)
		} else if un, err := url.PathUnescape(userinfo); err == nil {
			userinfo = un
		}
	} else {
		dec, err := decodeB64(rest)
		if err != nil {
			return nil, linkErr("can't read this ss:// link")
		}
		at := strings.LastIndexByte(string(dec), '@')
		if at < 0 {
			return nil, linkErr("can't read this ss:// link")
		}
		userinfo, hostport = string(dec[:at]), string(dec[at+1:])
	}
	method, pw, ok := strings.Cut(userinfo, ":")
	method = strings.ToLower(method)
	if !ok || pw == "" {
		return nil, linkErr("no method or password")
	}
	if !ssMethods[method] {
		return nil, linkErr("shadowsocks method %q is not supported", method)
	}
	h, p, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, linkErr("bad server address")
	}
	host, port, err := hostPort(h, p)
	if err != nil {
		return nil, err
	}
	if len(name) > 100 {
		name = name[:100]
	}
	settings := map[string]any{"address": host, "port": port, "method": method, "password": pw}
	return &Outbound{
		Protocol: Shadowsocks, Name: strings.TrimSpace(name), Server: server(host, port), Network: "tcp",
		Config: map[string]any{"protocol": "shadowsocks", "settings": settings},
	}, nil
}

func parseSOCKS(link string) (*Outbound, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, linkErr("%v", err)
	}
	host, port, err := hostPort(u.Hostname(), u.Port())
	if err != nil {
		return nil, err
	}
	settings := map[string]any{"address": host, "port": port}
	user, pass := u.User.Username(), ""
	if p, ok := u.User.Password(); ok {
		pass = p
	} else if dec, err := decodeB64(user); err == nil && strings.Contains(string(dec), ":") {
		// v2rayN writes socks://base64(user:pass)@host:port.
		user, pass, _ = strings.Cut(string(dec), ":")
	}
	if user != "" {
		settings["user"], settings["pass"] = user, pass
	}
	return &Outbound{
		Protocol: SOCKS, Name: label(u), Server: server(host, port), Network: "tcp",
		Config: map[string]any{"protocol": "socks", "settings": settings},
	}, nil
}

func parseHTTP(link string) (*Outbound, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, linkErr("%v", err)
	}
	p := u.Port()
	if p == "" {
		p = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	host, port, err := hostPort(u.Hostname(), p)
	if err != nil {
		return nil, err
	}
	if u.Path != "" && u.Path != "/" {
		return nil, linkErr("an HTTP proxy link has no path")
	}
	settings := map[string]any{"address": host, "port": port}
	if user := u.User.Username(); user != "" {
		pass, _ := u.User.Password()
		settings["user"], settings["pass"] = user, pass
	}
	cfg := map[string]any{"protocol": "http", "settings": settings}
	security := ""
	if u.Scheme == "https" {
		security = "tls"
		cfg["streamSettings"] = map[string]any{"security": "tls", "tlsSettings": map[string]any{"serverName": host}}
	}
	return &Outbound{Protocol: HTTP, Name: label(u), Server: server(host, port), Security: security, Network: "tcp", Config: cfg}, nil
}

// wgKey checks a WireGuard key: 32 bytes in base64.
func wgKey(what, k string) (string, error) {
	// An unescaped "+" in a link's query reads as a space.
	k = strings.ReplaceAll(strings.TrimSpace(k), " ", "+")
	b, err := base64.StdEncoding.DecodeString(k)
	if err != nil || len(b) != 32 {
		return "", linkErr("bad WireGuard %s", what)
	}
	return k, nil
}

func wgAddresses(list string) ([]string, error) {
	var out []string
	for a := range strings.SplitSeq(list, ",") {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if !strings.Contains(a, "/") {
			ip, err := netip.ParseAddr(a)
			if err != nil {
				return nil, linkErr("bad WireGuard address %q", a)
			}
			a = netip.PrefixFrom(ip, ip.BitLen()).String()
		} else if _, err := netip.ParsePrefix(a); err != nil {
			return nil, linkErr("bad WireGuard address %q", a)
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, linkErr("a WireGuard tunnel needs an address, such as 10.0.0.2/32")
	}
	// With an IPv6 address on the interface, Xray's WireGuard looks names up
	// as IPv6 first and connects there; a server without IPv6 then drops
	// every connection (many do, and WARP-style files always list both). So
	// when there is an IPv4 address, the tunnel is IPv4 only.
	var v4 []string
	for _, a := range out {
		if netip.MustParsePrefix(a).Addr().Is4() {
			v4 = append(v4, a)
		}
	}
	if len(v4) > 0 {
		return v4, nil
	}
	return out, nil
}

// wgDNS keeps the IP addresses of a DNS list, IPv4 first (a .conf may also
// list search domains).
func wgDNS(list string) []string {
	var v4, v6 []string
	for a := range strings.SplitSeq(list, ",") {
		ip, err := netip.ParseAddr(strings.TrimSpace(a))
		switch {
		case err != nil:
		case ip.Is4():
			v4 = append(v4, ip.String())
		default:
			v6 = append(v6, ip.String())
		}
	}
	return append(v4, v6...)
}

func wgReserved(s string) ([]int, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) == 1 {
		// Some generators write the three bytes in base64.
		if b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(s, " ", "+")); err == nil && len(b) == 3 {
			return []int{int(b[0]), int(b[1]), int(b[2])}, nil
		}
	}
	if len(parts) != 3 {
		return nil, linkErr("WireGuard reserved needs three numbers")
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 || n > 255 {
			return nil, linkErr("WireGuard reserved needs three numbers from 0 to 255")
		}
		out[i] = n
	}
	return out, nil
}

type wgParts struct {
	secret, public, psk, endpoint, address, dns, reserved, mtu, keepalive, name string
}

func (w wgParts) build() (*Outbound, error) {
	secret, err := wgKey("private key", w.secret)
	if err != nil {
		return nil, err
	}
	public, err := wgKey("public key", w.public)
	if err != nil {
		return nil, err
	}
	h, p, err := net.SplitHostPort(w.endpoint)
	if err != nil {
		return nil, linkErr("bad WireGuard endpoint %q", w.endpoint)
	}
	host, port, err := hostPort(h, p)
	if err != nil {
		return nil, err
	}
	addrs, err := wgAddresses(w.address)
	if err != nil {
		return nil, err
	}
	peer := map[string]any{"publicKey": public, "endpoint": server(host, port), "allowedIPs": []string{"0.0.0.0/0", "::/0"}}
	if w.psk != "" {
		psk, err := wgKey("preshared key", w.psk)
		if err != nil {
			return nil, err
		}
		peer["preSharedKey"] = psk
	}
	if w.keepalive != "" {
		if n, err := strconv.Atoi(w.keepalive); err == nil && n > 0 && n < 3600 {
			peer["keepAlive"] = n
		}
	}
	// noKernelTun: a userspace device, so gozar needs no root and doesn't
	// touch the server's own network.
	settings := map[string]any{"secretKey": secret, "address": addrs, "peers": []any{peer}, "noKernelTun": true}
	// Names are looked up inside the tunnel, at these servers (Xray's
	// default is 1.1.1.1).
	if dns := wgDNS(w.dns); len(dns) > 0 {
		settings["remoteDNS"] = dns
	}
	if w.mtu != "" {
		n, err := strconv.Atoi(w.mtu)
		if err != nil || n < 576 || n > 9000 {
			return nil, linkErr("bad WireGuard MTU %q", w.mtu)
		}
		settings["mtu"] = n
	}
	res, err := wgReserved(w.reserved)
	if err != nil {
		return nil, err
	}
	if res != nil {
		settings["reserved"] = res
	}
	name := w.name
	if len(name) > 100 {
		name = name[:100]
	}
	return &Outbound{
		Protocol: WireGuard, Name: strings.TrimSpace(name), Server: server(host, port), Network: "udp",
		Config: map[string]any{"protocol": "wireguard", "settings": settings},
	}, nil
}

// parseWG reads wireguard://<private key>@host:port?publickey=…&address=…
// It splits the link by hand: keys are base64, and generators often leave
// their "/" and "+" unescaped, which url.Parse reads as a path and a space.
func parseWG(link string) (*Outbound, error) {
	rest := link[strings.Index(link, "://")+3:]
	name := ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		name, _ = url.PathUnescape(rest[i+1:])
		rest = rest[:i]
	}
	rawQuery := ""
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		rest, rawQuery = rest[:i], rest[i+1:]
	}
	q := url.Values{}
	for kv := range strings.SplitSeq(rawQuery, "&") {
		k, v, _ := strings.Cut(kv, "=")
		k, _ = url.PathUnescape(k)
		v, err := url.PathUnescape(v)
		if err != nil {
			return nil, linkErr("bad WireGuard link")
		}
		if k != "" && !q.Has(strings.ToLower(k)) {
			q.Set(strings.ToLower(k), v)
		}
	}
	secret, hostport := "", rest
	if at := strings.LastIndexByte(rest, '@'); at >= 0 {
		secret, hostport = rest[:at], rest[at+1:]
		secret, _ = url.PathUnescape(secret)
	}
	hostport = strings.TrimSuffix(hostport, "/")
	if secret == "" {
		secret = firstOf(q, "privatekey", "private_key", "secretkey")
	}
	if len(name) > 100 {
		name = name[:100]
	}
	return wgParts{
		secret: secret, public: firstOf(q, "publickey", "public_key", "peer_public_key"),
		psk:      firstOf(q, "presharedkey", "pre_shared_key", "psk"),
		endpoint: hostport, address: firstOf(q, "address", "ip"), dns: q.Get("dns"), reserved: q.Get("reserved"),
		mtu: q.Get("mtu"), keepalive: firstOf(q, "keepalive", "persistentkeepalive"), name: name,
	}.build()
}

func firstOf(q url.Values, keys ...string) string {
	for _, k := range keys {
		if v := q.Get(k); v != "" {
			return v
		}
	}
	return ""
}

// parseWGConf reads a WireGuard configuration file ([Interface] and [Peer]).
func parseWGConf(text string) (*Outbound, error) {
	var w wgParts
	section := ""
	peers := 0
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Trim(line, "[]"))
			if section == "peer" {
				peers++
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch section + "." + k {
		case "interface.privatekey":
			w.secret = v
		case "interface.address":
			w.address = joinComma(w.address, v)
		case "interface.mtu":
			w.mtu = v
		case "interface.dns":
			w.dns = joinComma(w.dns, v)
		case "peer.publickey":
			w.public = v
		case "peer.presharedkey":
			w.psk = v
		case "peer.endpoint":
			w.endpoint = v
		case "peer.persistentkeepalive":
			w.keepalive = v
		}
	}
	if peers != 1 {
		return nil, linkErr("a WireGuard file for gozar needs exactly one [Peer]")
	}
	return w.build()
}

func joinComma(a, b string) string {
	if a == "" {
		return b
	}
	return a + "," + b
}
