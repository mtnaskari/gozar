# Changelog

All notable changes to gozar are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). Before version 1, a minor release may change the configuration file or command-line flags, and every such change is listed.

## [Unreleased]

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

[Unreleased]: https://github.com/mtnaskari/gozar/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/mtnaskari/gozar/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/mtnaskari/gozar/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/mtnaskari/gozar/releases/tag/v0.1.0
