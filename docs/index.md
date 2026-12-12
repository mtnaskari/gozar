---
title: gozar documentation
description: Run your own reverse proxy abroad, so your code reaches Telegram, GitHub and other APIs by changing one URL. Start from what you need to do.
---

# gozar documentation

gozar is a small, open-source reverse proxy that you run on your own server outside a filtered network. Your code keeps calling Telegram, GitHub or any other HTTP API as before. Only its base URL changes.

New here? **[Get started](getting-started.md)**. It takes about ten minutes from a fresh server to your first request.

## Set it up

- [Get started](getting-started.md): DNS, the one-command installer, your first request, and a manual install.
- [Use it from your code](usage.md): Telegram bots, GitHub and git, OpenAI-compatible SDKs, and plain HTTP in many languages.
- [Services](services.md): the built-in services, and how to add any HTTP API of your own.

## Run it

- [Access keys](keys.md): one key per person or app, and what to do when one leaks.
- [Configuration](configuration.md): every setting in `gozar.yaml`.
- [Docker](docker.md): run gozar with Docker Compose instead of systemd.
- [Troubleshooting](troubleshooting.md): what to check when something doesn't work.

## Reference

- [Command reference](cli-reference.md): every command and flag.
- [Security model](security.md): what gozar protects, and what it doesn't.
- [Development](development.md): build, test and release gozar.
