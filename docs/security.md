---
title: Security model
description: gozar's threat model - what is encrypted at rest, what is never stored, how the panel is protected, and what gozar can't protect against.
---

# Security model

gozar is a relay with a web panel. This page says what each party can see, what gozar keeps on disk and how, and where its protection ends.

## Who can see what

| Party | Sees |
|---|---|
| **The network between you and gozar** (your ISP, a filter) | With HTTPS: that you connect to your gozar's address, when, and how much data moves. Not the URLs, keys, tokens or content. |
| **Your gozar server, while it runs** | Everything in each request and response: URLs, headers, API tokens and bodies, in memory. It's your server, so this is you, and your hosting provider. |
| **The upstream service** (Telegram, GitHub…) | Your server's IP address, and everything your code sends it, as always. Not your own IP address. |

This is the reason to run your own gozar rather than use someone else's: the party that sees your tokens should be you.

## What gozar keeps, and how

gozar's goal is that **a copy of its data, without the master key, reveals nothing**: a stolen disk image without `/etc/gozar`, a backup of `/var/lib/gozar`, or a leaked snapshot.

### Encrypted at rest

Everything gozar writes to `/var/lib/gozar` is sealed with XChaCha20-Poly1305:

| File | Holds |
|---|---|
| `state.gzr` | People, password hashes, two-step secrets, session and invite hashes, proxies, key hashes, tunnel and subscription links, settings, the activity log |
| `stats.gzr` | Counters, per-key use, the failure log |
| `certs/*.gzr` | Let's Encrypt certificate private keys and the ACME account key, in files named by a keyed hash so a copy doesn't reveal your domains |
| `temp-cert.gzr` | The temporary certificate and its private key |

Each kind of data uses its own 256-bit subkey, derived from the master key with HKDF-SHA256, and the kind is bound into each file as associated data. A file can't be read with the wrong key, swapped in for another kind, or changed without the change being detected. Files are written to a temporary file, synced and renamed, so a crash never leaves half a file.

The one-time setup code is the only plain file, and it is deleted as soon as the super admin signs up.

### Never stored

- **Access keys.** gozar stores an HMAC-SHA256 of each key under a subkey of the master key, and its last four characters as a hint. The key is shown once, when it's made. Keys are 160-bit random values.
- **Session tokens and invite links.** Stored only as HMAC-SHA256 hashes, like keys.
- **Passwords.** Stored as Argon2id hashes (64 MiB, 2 passes, 1 lane, a random salt each).
- **Requests.** gozar never stores or logs request paths, query strings, headers or bodies. Telegram puts the bot token in the path, so this matters. Failure reasons are short descriptions with no URL in them.
- **Client addresses.** gozar keeps no IP addresses. Rate limits hold them in memory only, briefly.
- **Your API tokens.** They travel inside each request, from your code to the upstream, and stay in gozar's memory only for that request.

Tunnel and subscription links hold passwords, so they're kept only inside `state.gzr`. The panel never shows or sends them back once added, not even to the super admin: it shows the protocol, server and transport, and a subscription's host.

### The master key

A random 32-byte key at `/etc/gozar/master.key`, outside the data directory. gozar never writes it anywhere else.

- **With the installer,** the file belongs to root with mode `0600`. systemd hands a copy to the service at start (`LoadCredential`), in a private in-memory directory. The `gozar` user, and anything that takes over the gozar process, can't read the file itself.
- **Where systemd credentials aren't available** (systemd before 247, or systemd in a container), the installer makes the file readable by the `gozar` group instead, and says so.
- **With Docker,** the key is in the config volume, readable by the container's user.

Back the master key up somewhere safe, apart from the data. Without it, nobody can read the data, including you.

## The panel

- **First sign-up needs a setup code**, printed only on the server, so nobody who finds the server first can claim it. The code is 80 random bits, compared in constant time, and stops working once used.
- **Sign-in is rate-limited** with growing waits after free tries, counted per address (5 tries; an IPv6 /64 counts as one address), per username from that address (5 tries), and per username from anywhere (30 tries, with waits capped at 5 minutes, so a stranger can't lock the owner out for long). Each attempt is counted before the password is checked, so parallel guesses can't slip through. A name that can't be a username is refused without hashing; an unknown username takes as long to check as a real one.
- **Password checks are bounded.** At most 2 Argon2id hashes run at once and 32 wait. Past that, gozar answers `503` *busy*, so a flood of sign-ins can't exhaust memory.
- **Client addresses behind a proxy.** gozar believes `X-Forwarded-For` only from the addresses in [`trusted_proxies`](configuration.md#behind-another-proxy), and uses it only for sign-in limits.
- **Two-step sign-in** with TOTP (RFC 6238). Each code works once. Turning it on or off asks for the current password.
- **Sessions** are 160-bit random tokens in a `__Host-` cookie that is `HttpOnly`, `Secure` and `SameSite=Strict`. They end after 12 hours without use and after 7 days in any case, and at most 10 are kept per person. Changing a password ends the person's other sessions.
- **Cross-site requests are refused.** Every change needs an `X-Gozar` header, which another site can't send without a CORS preflight that gozar never allows, and is refused when `Sec-Fetch-Site` or `Origin` names another site.
- **Content Security Policy** `script-src 'self'`, with no inline scripts and no third-party code or fonts. The panel builds pages with text nodes, never with HTML from data. It also sends `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `noindex`, and HSTS on real domains.
- **Least access.** People see only the proxies they've been given, and get *not found* for the rest. Only the super admin changes proxies, domains and people. Every change is in the activity log.
- **Host checks.** The panel answers only at its own domain, and at the IP address unless hidden. A proxy's domain never serves the panel.
- **`gozar reset-admin`** works only on the server, as root, and only while gozar is stopped.

## The proxy

- **A key on every request.** Requests without a valid key get a plain `404`, the same as an empty web server. A scanner can't tell gozar is there, or use it as an open proxy.
- **Your address stays with gozar.** Before forwarding, gozar removes `Forwarded`, `X-Real-IP`, `True-Client-IP`, `Via`, every `CF-*` and `X-Forwarded-*` header, and its own `X-Gozar-Key`.
- **HTTPS** with TLS 1.2 or later. Upstreams are reached over HTTPS, and their certificates are verified.
- **Redirects** are followed back through gozar only to the upstream and its listed extra hosts.
- **Upstream content can't act as the panel.** Every proxied response gets `Content-Security-Policy: sandbox` and `X-Content-Type-Options: nosniff`, so a page served through a proxy at the panel's address runs in an isolated origin and can't use or read the panel's session. The panel's session cookies are removed from forwarded requests, and an upstream `Set-Cookie` with those names is dropped.

## The server

- The installer runs gozar as its own user with no shell, in a systemd sandbox: a read-only system, no access to home folders, private `/tmp`, and only the right to use ports below 1024.
- The Docker image runs as a non-root user, on a distroless base with no shell.
- One static Go binary. Its dependencies are the Go standard library, `golang.org/x/crypto`, a YAML parser, and [Xray-core](https://github.com/XTLS/Xray-core) for [tunnels](tunnels.md). Xray runs inside gozar with only the outbound protocols gozar uses, no inbound listeners, and its own logging off, so it never writes destinations to the log.
- Releases are checked with `govulncheck` against the Go vulnerability database.
- The installer checks the binary against the release's `SHA256SUMS`, and each release has a GitHub build provenance attestation.

## What gozar doesn't protect against

- **Root on the running server.** Anyone who is root, can read gozar's memory, or has the master key, can read everything gozar holds, and see traffic as it passes. Encryption at rest protects copies of the data, not a server that's taken over while running. Keep the server updated, and use SSH keys, not passwords.
- **The operator.** Whoever runs gozar can see every request through it. Use your own.
- **Someone with an access key** can send requests through that proxy, from your server's IP. Give each person their own key, and [revoke a leaked one](keys.md#when-a-key-leaks).
- **Plain HTTP.** With `tls: off` and no TLS proxy in front, keys, tokens and panel passwords cross the network unencrypted.
- **A TLS proxy in front of gozar,** such as Cloudflare, sees everything in plain text.
- **The temporary certificate,** if you skip checking its fingerprint. Someone in the middle could then see the setup code and your password. Check it, or set a domain first.
- **Traffic analysis.** Someone watching your network can see that you connect to your gozar, when, and how much. gozar is not an anonymity tool.
- **A tunnel server.** It sees which services you reach, when, and how much, and can read plain-HTTP traffic. HTTPS stays encrypted from gozar to the service. Use tunnels you trust; see [Tunnels](tunnels.md#privacy-and-trust).
- **The upstream's own rules.** gozar changes the network path, not your identity to the upstream. Follow the terms of each service.
- **Blocking of your gozar itself.** A filter can block your domain or your server's IP address.

## Reporting a vulnerability

Please report privately through [GitHub security advisories](https://github.com/mtnaskari/gozar/security/advisories/new), not in a public issue. See [SECURITY.md](../SECURITY.md).
