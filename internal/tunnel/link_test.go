package tunnel

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

const uuid = "b831381d-6324-4d53-ad4f-8cda48b30811"

// wgPriv and wgPub are two well-formed keys for parsing tests; they are not
// a matching pair.
const (
	wgPriv = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	wgPub  = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
)

func get(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

func TestParse(t *testing.T) {
	vmess := base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"vm one","add":"vm.example.com","port":"443","id":"` + uuid + `","aid":"0","scy":"auto","net":"ws","type":"none","host":"cdn.example.com","path":"/ray","tls":"tls","sni":"vm.example.com","fp":"chrome"}`))
	ssUser := base64.RawURLEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:secret pass"))
	ssOld := base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:pw@1.2.3.4:8388"))
	cases := []struct {
		link                          string
		proto, server, sec, net, name string
		check                         func(t *testing.T, o *Outbound)
	}{
		{
			link:  "vless://" + uuid + "@example.com:443?type=tcp&security=reality&sni=www.microsoft.com&fp=chrome&pbk=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA&sid=ab12&flow=xtls-rprx-vision#My%20Reality",
			proto: VLESS, server: "example.com:443", sec: "reality", net: "tcp", name: "My Reality",
			check: func(t *testing.T, o *Outbound) {
				if get(o.Config, "settings", "flow") != "xtls-rprx-vision" || get(o.Config, "streamSettings", "realitySettings", "publicKey") != "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA" ||
					get(o.Config, "streamSettings", "realitySettings", "serverName") != "www.microsoft.com" {
					t.Errorf("config: %v", o.Config)
				}
			},
		},
		{
			link:  "vless://" + uuid + "@[2001:db8::1]:8443?type=grpc&security=tls&serviceName=gun&mode=multi",
			proto: VLESS, server: "[2001:db8::1]:8443", sec: "tls", net: "grpc",
			check: func(t *testing.T, o *Outbound) {
				if get(o.Config, "streamSettings", "grpcSettings", "multiMode") != true {
					t.Errorf("grpc: %v", o.Config)
				}
			},
		},
		{
			link:  "vless://" + uuid + "@x.example.com:443?type=xhttp&security=tls&path=%2Fxh&mode=auto&host=cdn.example.com",
			proto: VLESS, server: "x.example.com:443", sec: "tls", net: "xhttp",
			check: func(t *testing.T, o *Outbound) {
				if get(o.Config, "streamSettings", "tlsSettings", "serverName") != "cdn.example.com" {
					t.Errorf("sni from host: %v", o.Config)
				}
			},
		},
		{link: "vmess://" + vmess, proto: VMess, server: "vm.example.com:443", sec: "tls", net: "ws", name: "vm one"},
		{link: "trojan://pa55@tr.example.com:443?sni=tr.example.com#tr", proto: Trojan, server: "tr.example.com:443", sec: "tls", net: "tcp", name: "tr"},
		{link: "ss://" + ssUser + "@ss.example.com:8388#ss%20one", proto: Shadowsocks, server: "ss.example.com:8388", net: "tcp", name: "ss one",
			check: func(t *testing.T, o *Outbound) {
				if get(o.Config, "settings", "password") != "secret pass" {
					t.Errorf("password: %v", o.Config)
				}
			}},
		{link: "ss://2022-blake3-aes-128-gcm:YctPZ6U7xPPcU%2Bgp3u%2B0tx%2FtRizJN9K8y%2BuKlW2qjlI%3D@1.2.3.4:443", proto: Shadowsocks, server: "1.2.3.4:443", net: "tcp"},
		{link: "ss://" + ssOld + "#old", proto: Shadowsocks, server: "1.2.3.4:8388", net: "tcp", name: "old"},
		{link: "socks5://u:p@10.0.0.1:1080", proto: SOCKS, server: "10.0.0.1:1080", net: "tcp"},
		{link: "socks://" + base64.StdEncoding.EncodeToString([]byte("u:p")) + "@10.0.0.1:1080#n", proto: SOCKS, server: "10.0.0.1:1080", net: "tcp", name: "n",
			check: func(t *testing.T, o *Outbound) {
				if get(o.Config, "settings", "user") != "u" || get(o.Config, "settings", "pass") != "p" {
					t.Errorf("socks user: %v", o.Config)
				}
			}},
		{link: "https://user:pw@proxy.example.com", proto: HTTP, server: "proxy.example.com:443", sec: "tls", net: "tcp"},
		{link: "wireguard://" + strings.ReplaceAll(wgPriv, "+", "%2B") + "@162.159.192.1:2408?publickey=" + strings.ReplaceAll(wgPub, "+", "%2B") + "&address=172.16.0.2/32,2606:4700::2&reserved=1,2,3&mtu=1280#warp",
			proto: WireGuard, server: "162.159.192.1:2408", net: "udp", name: "warp",
			check: func(t *testing.T, o *Outbound) {
				if get(o.Config, "settings", "noKernelTun") != true {
					t.Errorf("wireguard must stay in user space: %v", o.Config)
				}
			}},
		{link: "[Interface]\nPrivateKey = " + wgPriv + "\nAddress = 10.8.0.2/24\nMTU = 1420\n\n[Peer]\nPublicKey = " + wgPub + "\nEndpoint = wg.example.com:51820\nAllowedIPs = 0.0.0.0/0\nPersistentKeepalive = 25\n",
			proto: WireGuard, server: "wg.example.com:51820", net: "udp"},
	}
	for _, c := range cases {
		o, err := Check(c.link)
		if err != nil {
			t.Errorf("%.40s: %v", c.link, err)
			continue
		}
		if o.Protocol != c.proto || o.Server != c.server || o.Security != c.sec || o.Network != c.net || o.Name != c.name {
			t.Errorf("%.40s: got %s %s %q %s %q", c.link, o.Protocol, o.Server, o.Security, o.Network, o.Name)
		}
		if c.check != nil {
			c.check(t, o)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	for _, link := range []string{
		"",
		"hello",
		"ftp://x:1",
		"vless://@example.com:443",
		"vless://" + uuid + "@example.com:99999",
		"vless://" + uuid + "@example.com:443?security=reality",
		"vless://" + uuid + "@example.com:443?type=quic",
		"vmess://notbase64!!",
		"ss://" + base64.StdEncoding.EncodeToString([]byte("rc4-md5:pw")) + "@1.2.3.4:1",
		"ss://" + base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:pw")) + "@1.2.3.4:1/?plugin=obfs-local",
		"wireguard://short@1.2.3.4:1?publickey=" + wgPub + "&address=10.0.0.2",
		"wireguard://" + wgPriv + "@1.2.3.4:1?publickey=" + wgPub,
		"http://proxy.example.com:8080/path",
		"vless://" + uuid + "@" + strings.Repeat("a", MaxLink) + ":443",
	} {
		if _, err := Check(link); !errors.Is(err, ErrLink) {
			t.Errorf("%.50q accepted (%v)", link, err)
		}
	}
}

func TestParseList(t *testing.T) {
	list := "vless://" + uuid + "@a.example.com:443?security=tls#a\n\n# comment\nnonsense\ntrojan://pw@b.example.com:443#b\n"
	for _, body := range []string{list, base64.StdEncoding.EncodeToString([]byte(list))} {
		outs, skipped := ParseList(body)
		if len(outs) != 2 || skipped != 1 || outs[1].Name != "b" {
			t.Fatalf("got %d, skipped %d", len(outs), skipped)
		}
	}
}

func TestBuildIsValidJSON(t *testing.T) {
	o, err := Parse("vless://" + uuid + "@a.example.com:443?security=tls&alpn=h2,http/1.1&fp=chrome")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(o.Config); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(o, "x"); err != nil {
		t.Fatal(err)
	}
}

// TestWireGuardLinks covers what generators actually write: keys with raw
// "+" and "/", IPv4 and IPv6 addresses, reserved in base64, a DNS line.
func TestWireGuardLinks(t *testing.T) {
	addrs := func(o *Outbound) []string { return get(o.Config, "settings", "address").([]string) }
	// Raw base64 keys: "/" in the user part, "+" in the query.
	o, err := Parse("wireguard://" + wgPriv + "@engage.cloudflareclient.com:2408?publickey=" + wgPub + "&address=172.16.0.2/32,2606:4700:110:8a36::2/128&reserved=AQID&mtu=1280#warp")
	if err != nil {
		t.Fatal(err)
	}
	if get(o.Config, "settings", "secretKey") != wgPriv || get(o.Config, "settings", "peers").([]any)[0].(map[string]any)["publicKey"] != wgPub {
		t.Errorf("keys: %v", o.Config)
	}
	if o.Server != "engage.cloudflareclient.com:2408" || o.Name != "warp" {
		t.Errorf("server %q name %q", o.Server, o.Name)
	}
	// Both families given: the tunnel keeps IPv4 only.
	if a := addrs(o); len(a) != 1 || a[0] != "172.16.0.2/32" {
		t.Errorf("addresses: %v", a)
	}
	if r := get(o.Config, "settings", "reserved"); fmt.Sprint(r) != "[1 2 3]" {
		t.Errorf("reserved: %v", r)
	}
	// IPv6 only stays IPv6.
	o, err = Parse("wireguard://" + url.QueryEscape(wgPriv) + "@[2001:db8::1]:51820?publickey=" + url.QueryEscape(wgPub) + "&address=fd00::2/128")
	if err != nil {
		t.Fatal(err)
	}
	if a := addrs(o); len(a) != 1 || a[0] != "fd00::2/128" {
		t.Errorf("v6 addresses: %v", a)
	}
	// A .conf: its DNS servers are used inside the tunnel, IPv4 first.
	o, err = Parse("[Interface]\nPrivateKey = " + wgPriv + "\nAddress = 10.0.0.2/32, fd00::2/128\nDNS = 2606:4700:4700::1111, 1.1.1.1, corp.example\n\n[Peer]\nPublicKey = " + wgPub + "\nAllowedIPs = 0.0.0.0/0\nEndpoint = 203.0.113.7:51820\n")
	if err != nil {
		t.Fatal(err)
	}
	if d := get(o.Config, "settings", "remoteDNS"); fmt.Sprint(d) != "[1.1.1.1 2606:4700:4700::1111]" {
		t.Errorf("dns: %v", d)
	}
	if a := addrs(o); len(a) != 1 || a[0] != "10.0.0.2/32" {
		t.Errorf("conf addresses: %v", a)
	}
	for _, o := range []string{"reserved=AQ", "mtu=5"} {
		if _, err := Parse("wireguard://" + url.QueryEscape(wgPriv) + "@1.2.3.4:51820?publickey=" + url.QueryEscape(wgPub) + "&address=10.0.0.2&" + o); err == nil {
			t.Errorf("%s: want an error", o)
		}
	}
}

func TestExplain(t *testing.T) {
	cases := map[string]string{
		"app/proxyman/outbound: failed to process outbound traffic > proxy/trojan: failed to find an available destination > common/retry: [tls: failed to verify certificate: x509: certificate signed by unknown authority] > common/retry: all retry attempts failed": "not trusted",
		"proxy/vless/outbound: failed to find an available destination > common/retry: [dial tcp 127.0.0.1:9: connect: connection refused] > common/retry: all retry attempts failed":                                                                                    "refused the connection",
		"proxy/vless/outbound: something new > transport/internet: odd thing happened": "odd thing happened",
	}
	for in, want := range cases {
		if got := explain(in); !strings.Contains(got, want) {
			t.Errorf("explain(%q) = %q, want %q in it", in, got, want)
		}
	}
}
