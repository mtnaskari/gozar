---
title: Domains and HTTPS
description: Give gozar's panel and each proxy a domain from the panel, with free Let's Encrypt certificates, the three-step check, the temporary certificate on the IP address, and hiding the panel at the IP.
---

# Domains and HTTPS

gozar gets its own HTTPS certificates from Let's Encrypt, like Dokploy or Caddy. You set domains in the panel, not in a file, and gozar checks each one step by step.

## Before any domain: the temporary certificate

Right after installing, gozar answers at the server's IP address with a **temporary, self-signed certificate**. Browsers warn about it, and most programs refuse it.

The installer prints the certificate's SHA-256 fingerprint, and gozar logs it at every start:

```bash
journalctl -u gozar | grep sha256
```

When the browser warns, open the certificate details and compare the fingerprint. If it matches, the connection is to your gozar and nobody in between, so it's safe to continue. The certificate is made once and kept, encrypted, so the fingerprint doesn't change.

gozar never sends `Strict-Transport-Security` at an IP address, so you can always click through the warning there.

## The panel's domain

Open **Panel address**. Giving the panel a domain lets you open it at `https://panel.example.com/` with a real certificate.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/domains-dark.webp">
  <img alt="The panel address page, with the panel's domain set" src="assets/screenshots/domains.webp" width="1280" height="860" loading="lazy">
</picture>

## A proxy's domain

On a proxy's page, under **Proxy settings → Domain**. A domain is optional: keys work at the panel's address too. A proxy domain is handy when:

- you want a separate, less known name per service, like `tg.example.com`;
- you want to stop using the panel's address for traffic.

A proxy domain answers only to that proxy's own keys. Every other request there gets `404`, and the panel is never served there.

A domain can belong to only one: the panel or one proxy.

## The three steps

The domain wizard walks you through it:

1. **Type the domain.** A name you own, used only for this, like `tg.example.com`.
2. **Point it at the server.** At your DNS provider, add an `A` record for the name with the server's IPv4 address (the wizard shows it when you opened the panel by IP), or an `AAAA` record for IPv6. With Cloudflare, set the record to **DNS only** (grey cloud).
3. **Save and check.** gozar saves the domain, then checks three things and shows a tick or a cross for each:

| Check | What gozar does | When it fails |
|---|---|---|
| The domain points at a server | Looks up the name in DNS. | No record yet, or it hasn't spread. Wait a few minutes. |
| The domain reaches this server | Makes a one-time token, then fetches `http://<domain>/.well-known/gozar-check/<token>` and expects the same token back. | The record points at another server, or port 80 is closed in a firewall or your provider's panel. |
| HTTPS certificate | Asks Let's Encrypt for a certificate, and shows when it expires. | See [certificates don't arrive](troubleshooting.md#certificates-dont-arrive). |

Press **Check again** at any time. Certificates renew by themselves 30 days before they expire.

For the panel domain, you may also give an **email** for Let's Encrypt's expiry notices. It's optional, and must be set before the first certificate.

Let's Encrypt checks domains over port 80 (HTTP-01) or port 443 (TLS-ALPN-01), so keep both open.

## Hiding the panel at the IP

Once the panel works at its domain, open it there, then turn on **Stop showing the panel at the IP address**. People who only know the server's IP then get `404`. gozar refuses to turn this on unless you opened the panel at its domain, so you can't lock yourself out.

Without a panel domain, the panel answers at the IP address and at any name that isn't a proxy's domain. With one, it answers only at its own domain, and at the IP unless you hid it.

## Without gozar's certificates

With `tls: off` (see [Behind Cloudflare or another TLS proxy](getting-started.md#behind-cloudflare-or-another-tls-proxy)), gozar gets no certificates. The wizard still checks DNS and reach, and marks the certificate step as handled outside gozar.
