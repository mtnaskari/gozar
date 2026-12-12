---
title: Access keys
description: Give each person or app its own gozar access key, share the usage page, and revoke a key that has leaked, all without a restart.
---

# Access keys

Every request through gozar needs an access key. Without a valid key, gozar answers `404 page not found`, exactly as if nothing were there, so scanners can't even tell it's a proxy.

## One key per person or app

`gozar init` creates one key, named `admin`. Create a separate key for each teammate, bot or project:

```bash
sudo gozar key add sara
```

```text
Created key "sara":

  gz_q3xn5w…

Its usage page: https://gozar.example.com/gz_q3xn5w…/
A running gozar accepts it within a few seconds.
```

Send them the usage page link. It shows their base URL for each service, with code samples, and nothing about other keys.

With separate keys you can:

- **Revoke one** without breaking everyone else.
- **See who uses what**, if you turn on [`log_requests`](configuration.md): each line names the key.

```bash
sudo gozar key list
sudo gozar key remove sara
```

`key list` shows only the first characters of each key. The full values are in `/etc/gozar/gozar.yaml`, which only root and the `gozar` user can read.

Changes apply within two seconds, with no restart. To apply them at once, run `sudo systemctl reload gozar`.

## Keys are long and random

A key is `gz_` followed by 32 characters from 20 random bytes, so it can't be guessed. gozar compares keys in constant time.

You can also write your own keys in the configuration file: 16 to 128 letters, digits, `_` or `-`. Prefer the generated ones.

## When a key leaks

A key appears in URLs, so it can end up in shell history, logs or a screenshot.

1. Create a replacement: `sudo gozar key add sara-2`.
2. Update the code or person that used the old key.
3. Remove the old one: `sudo gozar key remove sara`. It stops working within two seconds.

The access key only lets someone use your gozar. It doesn't reveal your API tokens. But anyone with it can send traffic from your server's IP address, so remove leaked keys promptly.

## Your API tokens are separate

The gozar key protects your server. The tokens your code sends to the upstream (a Telegram bot token, a GitHub token, an API key) are passed through untouched, and gozar never stores or logs them. See the [security model](security.md).
