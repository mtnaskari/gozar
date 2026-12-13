---
title: gozar documentation
description: Run your own reverse proxy abroad, so your code reaches Telegram, GitHub and other APIs by changing one URL. Manage it from a web panel in English or Persian.
---

# gozar documentation

gozar is a small, open-source reverse proxy that you run on your own server outside a filtered network. Your code keeps calling Telegram, GitHub or any other HTTP API as before. Only its base URL changes.

You manage it from a web panel, in English or Persian: add proxies, make and revoke keys, give the panel and each proxy a domain with free HTTPS, send a proxy through a tunnel when the server itself is filtered, invite people, and watch how many requests succeed.

New here? **[Get started](getting-started.md)**. It takes about ten minutes from a fresh server to your first request.

## Set it up

- [Get started](getting-started.md): the one-command installer, the first sign-up, and your first request.
- [The panel](panel.md): proxies, keys, the dashboard, people and their access.
- [Domains and HTTPS](domains.md): a domain for the panel and for each proxy, with certificates from Let's Encrypt.
- [Tunnels](tunnels.md): when your server can't reach a service itself, send a proxy through VLESS, VMess, Trojan, Shadowsocks, Reality, WireGuard, SOCKS or HTTP, with fallback and subscriptions.
- [Use it from your code](usage.md): Telegram bots, GitHub and git, OpenAI-compatible SDKs, and plain HTTP.
- [Services](services.md): the built-in services, and any HTTP API of your own.

## Run it

- [Access keys](keys.md): one key per person or app, and what to do when one leaks.
- [Configuration](configuration.md): every setting in `gozar.yaml`.
- [Docker](docker.md): run gozar with Docker Compose instead of systemd.
- [Troubleshooting](troubleshooting.md): what to check when something doesn't work.

## Reference

- [Command reference](cli-reference.md): every command and flag.
- [Security model](security.md): what gozar protects, and what it doesn't.
- [Development](development.md): build, test and release gozar.
