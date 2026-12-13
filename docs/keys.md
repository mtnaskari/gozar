---
title: Access keys
description: Give each person or app its own gozar key, see how often each one is used, and revoke a key that has leaked, from the panel and without a restart.
---

# Access keys

Every request through gozar needs an access key. Without a valid key, gozar answers `404 page not found`, exactly as if nothing were there, so scanners can't even tell it's a proxy.

A key belongs to one proxy. It opens that proxy only, at any of gozar's addresses: the IP, the panel's domain, or the proxy's own domain. A proxy's domain refuses keys of other proxies.

## Make a key

On a proxy's page, press **New key** and give it a name that says who or what uses it, like `sales bot` or `Sara's laptop`. gozar shows:

- the key, like `gz_q3xn5w…`, and
- a ready-to-use base URL with the key in it.

**Copy them now.** gozar stores only a keyed hash of the key (HMAC-SHA256 with a subkey of the master key) and its last four characters, so it can never show the key again. If a key is lost, make a new one and revoke the old one.

Keys are 160-bit random values, so they can't be guessed.

## One key per person or app

Make a separate key for each teammate, bot or project. Then you can:

- **Revoke one** without breaking everyone else.
- **See who uses what.** The key list shows how many times each key was used and when it was last used. The failure log names the key of each failed request.

People you invite with **Can manage keys** on a proxy can make and revoke its keys themselves. See [People and access](panel.md#people-and-access).

## Revoke a key

Press **Revoke** next to it. It stops working at once, for every request that comes after. A revoked key stays in the list, greyed out, with who revoked it and when. It can't be turned back on: make a new key instead.

## When a key leaks

1. Revoke it.
2. Make a new key and update the code that used the old one.
3. Look at the proxy's counters and failure log for traffic you don't expect.

A leaked gozar key lets someone use your server to reach that one proxy's service. It does not reveal your API tokens: those travel inside each request, from your code to the upstream, and gozar never stores them.

## Where the key goes

In the path, right after the host:

```text
https://tg.example.com/gz_q3xn5w…/bot<TOKEN>/getMe
```

Or in the `X-Gozar-Key` header, with nothing in the path:

```bash
curl https://gh-api.example.com/zen -H "X-Gozar-Key: gz_q3xn5w…"
```

gozar removes the key from the path and the header before forwarding, so the upstream never sees it.
