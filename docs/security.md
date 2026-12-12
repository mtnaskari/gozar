---
title: Security model
description: What gozar protects, what it can see, and what it doesn't protect against.
---

# Security model

gozar is a relay. Understanding what each party can see is the best way to use it safely.

## Who can see what

| Party | Sees |
|---|---|
| **The network between you and gozar** (your ISP, a filter) | With HTTPS: that you connect to your gozar's domain and how much data moves. Not the URLs, keys, tokens or content. |
| **Your gozar server** | Everything in each request and response: URLs, headers, API tokens and bodies. It's your server, so this is you, and your hosting provider. |
| **The upstream service** (Telegram, GitHub…) | Your server's IP address, and everything your code sends it, as always. Not your own IP address. |

This is the reason to run your own gozar rather than use someone else's: the party that sees your tokens should be you.

## What gozar does to protect you

- **A key on every request.** Requests without a valid key get a plain `404`, the same as an empty web server. A scanner can't tell gozar is there, or use it as an open proxy. Keys are compared in constant time.
- **No sensitive logs.** gozar never logs request paths, query strings, headers or bodies. Telegram puts the bot token in the path, so this matters. Upstream connection errors are logged without their URL. The optional request log records only the service, method, status, time and key name.
- **Your address stays with gozar.** Before forwarding, gozar removes `X-Forwarded-For`, `Forwarded`, `X-Real-IP`, `True-Client-IP`, `Via`, every `CF-*` and `X-Forwarded-*` header, and its own `X-Gozar-Key`. It doesn't add any of its own.
- **HTTPS by default,** with certificates from Let's Encrypt and TLS 1.2 or later. Every built-in upstream is reached over HTTPS, and its certificate is verified.
- **A private usage page.** The page at `/<key>/` is served only with a valid key, with `Referrer-Policy: no-referrer` so the key isn't sent to other sites, a strict Content Security Policy, and `noindex`.
- **Least privilege.** The installer runs gozar as its own user with no shell, in a systemd sandbox: a read-only system, no access to home folders, and only the right to use ports below 1024. The Docker image runs as a non-root user with no shell.
- **Small surface.** One static Go binary. Its dependencies are the Go standard library, `golang.org/x/crypto` for Let's Encrypt, and a YAML parser.
- **Verified downloads.** The installer checks the binary against the release's `SHA256SUMS`, and each release has a GitHub build provenance attestation.

## What it doesn't protect against

- **Someone with your access key** can send any request through your server, from its IP address. Give each person their own key, and [remove a leaked one](keys.md#when-a-key-leaks).
- **Someone who controls your server** sees everything that passes through it. Keep it updated, and use SSH keys, not passwords.
- **Plain HTTP.** With `tls: off` and no TLS proxy in front, keys and tokens cross the network unencrypted. Use it only on your own machine.
- **A TLS proxy in front of gozar,** such as Cloudflare, sees everything in plain text.
- **Traffic analysis.** Someone watching your network can see that you connect to your gozar's domain, when, and how much. gozar is not an anonymity tool.
- **The upstream's own rules.** gozar changes the network path, not your identity to the upstream. A service that refuses users from a region can still close accounts by other means. Follow the terms of each service.
- **Blocking of your gozar itself.** A filter can block your domain or server's IP address. gozar can't prevent that.

## Reporting a vulnerability

Please report privately through [GitHub security advisories](https://github.com/mtnaskari/gozar/security/advisories/new), not in a public issue. See [SECURITY.md](../SECURITY.md).
