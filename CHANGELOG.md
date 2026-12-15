# Changelog

All notable changes to gozar are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). Before version 1, a minor release may change the configuration file or command-line flags, and every such change is listed.

## [Unreleased]

## [0.4.1] - 2026-12-15

gozar 0.4.1 fixes WireGuard tunnels and says why a tunnel fails.

### Fixed

- **WireGuard tunnels didn't work** with configs that list an IPv6 address next to the IPv4 one, as WARP-style files and most providers' do: the tunnel tried IPv6 first, and a server without IPv6 dropped every connection. gozar now keeps the IPv4 address when there is one.
- WireGuard links whose keys hold an unescaped `+` or `/`, as many generators write them, were refused as having a bad key. `reserved` in base64 is now read too, and a config's `DNS` servers are used inside the tunnel.
- When a tunnel failed, the panel only said *the tunnel closed the connection*. It now shows the tunnel's own reason, such as an untrusted certificate, a refused connection or a wrong Reality key, and says what to check in the link. Proxy errors carry the same reason.
- The screenshots in the README and the documentation were stretched on GitHub. They now keep their shape, share one size, and the README shows them as a gallery.

## [0.4.0] - 2026-12-14

gozar 0.4 lets every proxy share one route: send all services through one tunnel at once, and still give a single service a tunnel of its own.

### Added

- A **default route for all proxies**, on the Tunnels page: send every service through one tunnel at once. Each proxy can still have **its own route**, so Telegram can go through one tunnel and GitLab through another. Proxies without a route of their own follow the default, which is direct until you set it, so nothing changes on upgrade.
- Screenshots of the panel, in light and dark, in the README and the documentation. The docs site shows the ones that match its theme.

### Fixed

- The documentation site wasn't rebuilt after a release, so its top bar kept showing the previous version. The release workflow now starts the docs build once the release is published.
- The panel docs explain that at the server's IP address the panel uses a temporary self-signed certificate, since no public certificate authority vouches for a bare IP, and that a domain gets a real one.
- Lists of proxy names in the Tunnels page use the separator of the panel's language.

## [0.3.0] - 2026-12-14

gozar 0.3 adds tunnels, for servers that can't reach a service directly: the super admin can send each proxy's requests through VLESS, VMess, Trojan, Shadowsocks, Reality, WireGuard, SOCKS or HTTP servers, in order, with fallback. Nothing changes for proxies without a route.

### Added

- A **Tunnels** page for the super admin. Add tunnels from `vless://`, `vmess://`, `trojan://`, `ss://`, `wireguard://`, `socks5://` and `http(s)://` links, several at a time, or from the text of a WireGuard config file. Lines that can't be used are listed with the reason.
- Subscriptions: a provider's subscription link, downloaded at once and then every 1 to 168 hours (12 by default) or on demand. New servers are added, removed ones go away, and unchanged ones keep their name and on/off state. If the provider can't be reached directly, gozar fetches the list through a working tunnel.
- A route per proxy, under **How requests leave this server**: up to 8 steps, each this server's own internet, a tunnel, or the best working tunnel from a subscription. If one step fails, gozar tries the next, at most 4 per request, and only when the service can't receive the request twice.
- Health checks every 3 minutes and on demand, through each tunnel, shown as working (with latency), not working (with the reason) or not checked yet. Tunnels that failed go to the end of each route.
- Failure reasons for tunnels in the failure log, in English and Persian.
- Tunnels run inside gozar with [Xray-core](https://github.com/XTLS/Xray-core) (MPL-2.0), with no other program to install. WireGuard runs in user space: no kernel module, no TUN device, no change to the server's network.
- A [Tunnels](docs/tunnels.md) page in the documentation.

### Changed

- The panel on phones and tablets: tables become cards, the menu becomes a bar at the bottom on phones and an icon rail on tablets, dialogs open as sheets from the bottom, and buttons are large enough to tap. The phone's bottom bar holds at most five items, with the rest under **More**.
- Accessibility: field edges have at least 3:1 contrast, every control shows a focus ring, buttons respond when pressed, the sign-out button has a name for screen readers, and a focused field never hides under the bottom bar.
- The panel's styles use one scale each for corners, text sizes and shadows, with stronger shadows in the dark theme.
- The binary is larger, about 32 MB instead of 12 MB, because it includes Xray-core.
- Building from source needs Go 1.27.5 or later. Releases are built with it.

### Security

- Tunnel and subscription links are stored only inside the encrypted state, and the panel never shows or sends them back once added. The panel shows the protocol, server and transport, and a subscription's host.
- Xray's own logging is off, so destinations are never written to the log.
- gozar uses an Xray-core build from after the fix for GO-2026-6651, and current versions of gRPC, brotli and klauspost/compress, so `govulncheck` reports no vulnerabilities.

## [0.2.1] - 2026-12-14

### Fixed

- The build on amd64: `go.sum` was missing `golang.org/x/sys`, so the 0.2.0 release produced no binaries or image. Use 0.2.1 instead of 0.2.0.

## [0.2.0] - 2026-12-14

**Not built:** the release failed on amd64 and has no binaries or image. Use 0.2.1.

gozar 0.2 adds a web panel and moves proxies, keys and people out of `gozar.yaml` into encrypted storage. A 0.1 configuration is not imported: see **Removed** and **Changed**.

### Added

- A web panel in English and Persian, at the server's address or its own domain, using the bundled Estedad font (SIL Open Font License).
- First sign-up with a one-time setup code printed on the server. The first person becomes the super admin.
- Two-step sign-in with an authenticator app (TOTP).
- Proxies added from a catalog of 15 services or any HTTP API, each of which can be turned off or deleted.
- Many keys per proxy, each with a name, a use count and last use, shown once and revocable at once.
- A dashboard with requests per proxy, success rate, an hourly chart of the last 24 hours (hourly counts are kept for 7 days), and a log of the last 500 failures with a reason.
- People invited by one-time links, with access per proxy: can see, or can manage keys. Password links to reset a member's password. Disabling and deleting people.
- An activity log of the last 1,000 changes.
- Domains for the panel and for each proxy, set in the panel and checked in three steps: DNS, reaching the server on port 80 through `/.well-known/gozar-check/`, and a Let's Encrypt certificate.
- A temporary self-signed certificate for the IP address, with its SHA-256 fingerprint printed by the installer and logged at start.
- An option to stop showing the panel at the IP address.
- Commands `gozar setup-code` and `gozar reset-admin`.
- Settings `data_dir`, `master_key` and `trusted_proxies` in `gozar.yaml`. `trusted_proxies` lists front proxies, such as nginx or Cloudflare, whose `X-Forwarded-For` is believed for sign-in rate limits.

### Changed

- **Breaking:** `gozar.yaml` now holds only `tls`, `listen`, `http_listen`, `data_dir`, `master_key`, `max_body_mb`, `log_requests` and `trusted_proxies`. gozar refuses a 0.1 file and says how to replace it.
- **Breaking:** routing. A key belongs to one proxy and is used as `/<key>/…` at the panel's address, the IP address, or the proxy's optional own domain. A proxy's domain accepts only its own keys.
- **Breaking:** 0.1 keys don't carry over. The installer moves an old configuration to `/etc/gozar/gozar.yaml.0.1.bak` and writes a new one.
- `tls` is `auto` or `off`; `auto` is the default even without a domain.
- Plain HTTP on port 80 redirects only `GET` and `HEAD`, and refuses other methods with `400`.
- `github-codeload`, `github-assets` and `github-objects` are now extra hosts of the `github` service, reached through `/<key>/_gozar/<host>/…`.
- The installer asks no questions, prints the panel's address, the setup code and the certificate fingerprint, and gives the master key to the service with systemd credentials where available.

### Removed

- **Breaking:** settings `domain`, `email`, `services`, `keys`, `cert_file`, `key_file` and `cache_dir`, and `tls: files`.
- **Breaking:** commands `urls`, `services`, `add`, `remove`, `key` and `check`. The panel replaces them.
- **Breaking:** `<service>.<domain>` subdomains and `/<key>/<service>/…` paths.
- The usage page at `/<key>/`.
- Reloading the configuration while running, and `SIGHUP` (`systemctl reload gozar`).

### Security

- Everything gozar stores (`state.gzr`, `stats.gzr`, the ACME account key, certificate keys and the temporary certificate) is encrypted with XChaCha20-Poly1305 under HKDF subkeys of a master key kept outside the data directory.
- Keys, session tokens and invite links are stored only as HMAC-SHA256 hashes, with a 4-character hint for keys. Passwords are hashed with Argon2id.
- The master key is readable only by root, and handed to the service by systemd `LoadCredential`. Where that isn't available, it is readable by the `gozar` group.
- The panel uses a strict Content Security Policy, cross-site request checks, `__Host-` cookies with `SameSite=Strict`, and session limits of 12 hours idle and 7 days in total.
- Sign-in limits per address (5 free tries), per username and address (5 free tries), and per username from anywhere (30 free tries, waits capped at 5 minutes). Each attempt is counted before the password is checked. Invalid usernames are refused without hashing. At most 2 password hashes run at once and 32 wait; past that, sign-in answers `503` busy.
- Turning on two-step sign-in asks for the current password.
- Proxied responses get `Content-Security-Policy: sandbox` and `X-Content-Type-Options: nosniff`. The panel's session cookies are removed from forwarded requests, and upstream `Set-Cookie` headers with those names are dropped, so a proxy URL at the panel's address can't read or misuse a panel session.
- Certificate cache files are named by a keyed hash, so a copy of `/var/lib/gozar` doesn't reveal domain names.
- Failure reasons and request logs never contain paths or queries, and gozar stores no client IP addresses.

## [0.1.0] - 2026-12-12

The first release.

### Added

- `gozar run`: a reverse proxy that forwards `<service>.<domain>/<key>/…` and `<domain>/<key>/<service>/…` to each service's upstream, with streaming, WebSockets, uploads up to `max_body_mb`, and redirects between enabled services rewritten back through gozar.
- Access keys in the path or the `X-Gozar-Key` header. Requests without a valid key get a plain `404`.
- Client address headers (`X-Forwarded-For`, `CF-*`, `Forwarded` and others) are removed before forwarding. Paths, queries and bodies are never logged.
- Automatic HTTPS from Let's Encrypt, certificates from files that reload on change, or plain HTTP behind another proxy.
- A usage page at `/<key>/` with each base URL and code samples.
- Configuration changes apply within two seconds, or at once on `SIGHUP`, and a broken file keeps the previous configuration.
- Commands: `init`, `run`, `urls`, `services`, `add`, `remove`, `key add|list|remove`, `check` and `version`.
- 18 built-in services, including Telegram, GitHub, OpenAI, Anthropic and Gemini, and any HTTP API of your own.
- `install.sh`: a one-command installer with checksum verification, a dedicated user and a hardened systemd service. It also upgrades and uninstalls.
- A Docker image and Compose file, and a documentation site.

### Security

- Requires Go 1.26.12, which fixes `net/http` and `net/http/httputil` vulnerabilities that a proxy reaches.

[Unreleased]: https://github.com/mtnaskari/gozar/compare/v0.4.1...HEAD
[0.4.1]: https://github.com/mtnaskari/gozar/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/mtnaskari/gozar/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/mtnaskari/gozar/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/mtnaskari/gozar/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/mtnaskari/gozar/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/mtnaskari/gozar/releases/tag/v0.1.0
