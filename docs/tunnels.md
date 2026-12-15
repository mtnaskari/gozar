---
title: Tunnels
description: Send a gozar proxy's requests through a VLESS, VMess, Trojan, Shadowsocks, Reality, WireGuard, SOCKS or HTTP server when your server can't reach a service directly, with fallback, health checks and subscriptions.
---

# Tunnels

Usually gozar runs on a server abroad and reaches services directly. Sometimes it can't: for example, gozar runs on a server in Iran, next to the code that uses it, and `api.telegram.org` is filtered there. A **tunnel** solves this. gozar sends the proxy's requests to a server outside, and that server reaches the service.

```text
your code ──▶ gozar (your server) ──▶ tunnel server outside ──▶ api.telegram.org
```

Tunnels are optional. Without any, proxies go out directly, as before.

You choose how much to route:

- **One tunnel for every service.** Set the [default route](#one-route-for-every-proxy) once, and every proxy follows it.
- **A tunnel for each service.** Give a proxy [a route of its own](#a-route-of-its-own-for-one-proxy): Telegram through one tunnel, GitLab through another, OpenAI through a third.
- **Both.** Most proxies follow the default, and the few that need something else have their own.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/tunnels-dark.webp">
  <img alt="The Tunnels page: the default route, subscriptions, and tunnels with their health" src="assets/screenshots/tunnels.webp" width="100%">
</picture>

Only the super admin sees the **Tunnels** page and the route of each proxy.

## Supported links

Paste the links your provider gave you, or ones from your own server:

| Protocol | Link | Notes |
|---|---|---|
| VLESS | `vless://…` | TCP, WebSocket, HTTPUpgrade, XHTTP, gRPC and mKCP; TLS or **Reality** |
| VMess | `vmess://…` | The usual base64 form |
| Trojan | `trojan://…` | |
| Shadowsocks | `ss://…` | Including the 2022 methods |
| WireGuard | `wireguard://…` or the text of a `.conf` file | Runs inside gozar: no kernel module, no root, nothing changes on the server's network |
| SOCKS5 | `socks5://user:pass@host:port` | |
| HTTP proxy | `http://…` or `https://…` | |

OpenVPN is not supported.

**Certificates are always checked.** A TLS tunnel whose server has a self-signed certificate needs the certificate's SHA-256 in the link, as `pcs=` (most panels add it). gozar doesn't follow `allowInsecure=1`: Xray-core removed it, because a tunnel that trusts any certificate can be read by anyone in the middle.

**WireGuard uses IPv4 when it can.** When a WireGuard config lists both an IPv4 and an IPv6 address, as WARP-style files do, gozar keeps the IPv4 one. Otherwise the tunnel tries IPv6 first, and a server without IPv6 drops every connection. Names are looked up inside the tunnel, at the servers on the file's `DNS` line, or `1.1.1.1` if there is none.

gozar reads these links with [Xray-core](https://github.com/XTLS/Xray-core), built into the binary. There is no separate program to install or keep running.

## Add a tunnel

1. Open **Tunnels**, then **Add tunnel**.
2. Paste one link, several links (one per line), or the whole text of a WireGuard config file.
3. Choose **Add**.

gozar tells you which lines it couldn't use and why, such as a missing port or an unknown protocol. The rest are added.

**A link holds a password.** gozar stores links encrypted and never shows them again, not even to the super admin. The panel shows only the protocol, the server and port, and the transport.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/tunnels-list-dark.webp">
  <img alt="Subscriptions and tunnels: each tunnel's status, latency, where it came from and which proxies use it" src="assets/screenshots/tunnels-list.webp" width="100%">
</picture>

## Subscriptions

Many providers give a **subscription link** that lists their servers and changes over time.

1. Open **Tunnels**, then **Add subscription**.
2. Paste the link, and choose how often to update it: every 1 to 168 hours, 12 by default.

gozar downloads the list at once. If that fails, nothing is added and the panel says why. After that, gozar updates it on schedule, and you can choose **Update now** at any time:

- New servers are added.
- Servers no longer in the list are removed.
- A server whose link didn't change keeps its name, history and on/off state.

gozar downloads a subscription directly first. If that fails, for example because the provider's site is filtered too, it tries again through a working tunnel. If an update fails, gozar tries again every 30 minutes and shows the error. A list can have up to 300 servers.

The subscription link is a secret too. The panel shows only its host.

## Routes

A **route** is the list of ways out that gozar tries, in order. Each step is one of:

- **This server's own internet (direct)**
- **A tunnel**
- **The best working tunnel from a subscription:** gozar picks the fastest tunnel in that subscription that works right now.

A route has at most 8 steps.

### One route for every proxy

On the **Tunnels** page, **Default route for all proxies** is the route of every proxy that has none of its own. Add steps, order them, and choose **Save**. Below it, the panel lists the proxies that follow it.

To send everything through one tunnel, make that tunnel the only step, or the first step with a backup after it.

Until you set one, the default route is direct, so nothing changes for a server that needs no tunnel.

### A route of its own for one proxy

Open a proxy. Under **How requests leave this server**, choose:

- **Same as all proxies**: the proxy follows the default route, and changes with it. New proxies start here.
- **Its own route**: a route for this proxy only. List its steps, and choose **Save**.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/route-own-dark.webp">
  <img alt="A proxy with its own route: a tunnel, then a backup tunnel" src="assets/screenshots/route-own.webp" width="100%">
</picture>

For example, with the default route set to a subscription, give **telegram** its own route through your own server, and **gitlab** its own route through another tunnel. Every other proxy keeps following the default.

A proxy with its own route set to **direct** alone goes out directly, whatever the default is. Choosing **Same as all proxies** again drops its own route.

If a tunnel or subscription is deleted, gozar takes it out of every route. A proxy whose own route is left empty follows the default again.

### Fallback

If a step doesn't work, gozar moves on to the next one, at most 4 per request. Tunnels that failed their last check go to the end. A failure also makes gozar check that tunnel again soon.

gozar sends a request on to the next step only if that can't make the service act on it twice:

- Never once part of the request's body has gone out.
- `GET`, `HEAD` and `OPTIONS` can always move on: repeating them changes nothing.
- Any other request, such as a `POST`, moves on only for an HTTPS service, and only if the connection never got through the TLS handshake. A tunnel that doesn't work fails there, before any of the request can reach the service.
- Over plain HTTP there's no such sign, so a `POST` is never sent twice.

A useful route for a server in Iran: a tunnel you trust, then a subscription as a backup. Leave **direct** last for services that aren't filtered, or out entirely.

## Health checks

Every 3 minutes, and when you choose **Check all**, gozar checks each tunnel. It asks for `https://www.gstatic.com/generate_204` through the tunnel and waits up to 10 seconds. Each tunnel shows:

- **Working**, with the time the check took.
- **Not working**, with the reason the tunnel gave, such as *the tunnel server's certificate is not trusted*, *the tunnel server refused the connection* or *timed out*. A proxy request that fails in the tunnel carries the same reason.
- **Not checked yet**.

A tunnel that's turned off isn't checked or used, and stays in the list until you turn it back on.

## Delete

Deleting a tunnel removes it from every route. A proxy whose own route is left with no steps follows the default route; a default route left with none is direct. A subscription's tunnels can only be turned off; deleting the subscription deletes all of them.

## Privacy and trust

- **The tunnel server sees where you connect.** It sees the service's name, such as `api.telegram.org`, the time and the amount of data. For HTTPS services, which are almost all of them, it can't read the requests or responses: TLS runs from gozar to the service, through the tunnel.
- **Plain-HTTP services** are readable by the tunnel server. Prefer HTTPS.
- **DNS** is resolved at the far end, by the tunnel server, so your server's resolver doesn't see the names.
- **Use tunnels you trust,** such as your own server or a provider you know. Anyone can run a server in a free list.
- **Health checks** contact `www.gstatic.com` through each tunnel. That reveals nothing about your proxies.

See also the [security model](security.md).
