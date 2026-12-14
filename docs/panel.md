---
title: The gozar panel
description: A tour of gozar's web panel in English and Persian - sign-up with the setup code, two-step sign-in, proxies, keys, the dashboard, the failure log, people and their per-proxy access.
---

# The panel

gozar is managed from a web panel. Right after installing, it's at the server's IP address, like `https://203.0.113.5/`. No public certificate authority vouches for a bare IP address, so there gozar uses a temporary self-signed certificate: the browser warns, and it's safe to go on only if the certificate's SHA-256 fingerprint matches the one the installer printed. Give the panel its [own domain](domains.md) and gozar gets it a real certificate from Let's Encrypt, with no warning; then use that address. The panel speaks English and Persian: switch with the language button at the top, and it remembers your choice. It follows your system's light or dark theme, and works on a phone.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/dashboard-fa-dark.webp">
  <img alt="The dashboard in Persian" src="assets/screenshots/dashboard-fa.webp" width="1280" height="900" loading="lazy">
</picture>

## Sign-up and sign-in

The first person to sign up becomes the **super admin**. Sign-up needs the one-time **setup code** the installer printed, so nobody who merely finds the server can take it over. See it with:

```bash
sudo gozar setup-code
```

The code works once. After that, the panel only offers sign-in.

Passwords need at least 10 characters, must not contain the username, and can't be one of the most common passwords. A few words in a row work well.

### Two-step sign-in

Under **My account**, turn on two-step sign-in. Add the key the panel shows to an authenticator app (Aegis, Google Authenticator, 1Password or similar), then type the 6-digit code it shows and your current password. From then on, signing in needs the password and a code. Each code works once.

### Sessions

A session ends after 12 hours without use, and after 7 days in any case. Changing your password signs you out everywhere else. **My account** also has a button to sign out every other device.

### Forgotten super admin password

Stop gozar, reset the super admin, and sign up again with the new code it prints:

```bash
sudo systemctl stop gozar
sudo gozar reset-admin
sudo systemctl start gozar
```

The super admin keeps their username, proxies, keys and people. Their password and two-step sign-in are cleared, and they are signed out everywhere.

## Proxies

A proxy is one upstream API, like the Telegram Bot API, with its own keys and counters. Open **Proxies**, then **Add a proxy**, and pick a [built-in service](services.md), or choose *Another service* and give a name and the API's base address.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/new-proxy-dark.webp">
  <img alt="Adding a proxy: pick a service from the catalog" src="assets/screenshots/new-proxy.webp" width="1280" height="860" loading="lazy">
</picture>

A proxy's page shows:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/proxy-dark.webp">
  <img alt="A proxy's page: counters, a chart, its base URLs and its keys" src="assets/screenshots/proxy.webp" width="1280" height="1000" loading="lazy">
</picture>

- **Its counters**: requests in the last 24 hours, the share that succeeded, failures, requests the service refused (4xx), and the average time, with a chart of requests per hour.
- **How to use it**: the base URL, with `{KEY}` where a key goes, and code samples.
- **Its keys** (below).
- **Its recent failures** (below).
- **Its settings**, for the super admin: how its requests leave the server (the [default route](tunnels.md#one-route-for-every-proxy) that all proxies share, or [one of its own](tunnels.md#a-route-of-its-own-for-one-proxy)), a [domain](domains.md), turning it off and on, and deleting it.

A proxy that's turned off answers every request with `503`, and keeps its keys and counters. Deleting a proxy deletes its keys too. To delete, type the proxy's name.

## Keys

Each proxy can have as many keys as you like: one per person, bot or app. A key works for its own proxy only.

- **New key** asks for a name, like `sales bot` or `Sara's laptop`, then shows the key and a ready-to-use address **once**. gozar keeps only a keyed fingerprint of the key, so it can never show it again. Lost it? Make a new one and revoke the old.
- The list shows each key's name, its last four characters, **how many times it was used**, when it was last used, and who made it.
- **Revoke** stops a key at once. Revoked keys stay in the list, greyed out, with who revoked them and when.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/proxy-keys-dark.webp">
  <img alt="A proxy's keys, with how many times each was used" src="assets/screenshots/proxy-keys.webp" width="1280" height="860" loading="lazy">
</picture>

See [Access keys](keys.md).

## Dashboard and failures

The **Dashboard** adds up every proxy you can see: requests in the last 24 hours, the success rate, failures, refusals, and a chart of requests per hour. Below is a table with the same numbers per proxy, and the latest failures.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/dashboard-dark.webp">
  <img alt="The dashboard" src="assets/screenshots/dashboard.webp" width="1280" height="900" loading="lazy">
</picture>

gozar counts three kinds of answers:

| Kind | What it means |
|---|---|
| Success | The service answered (1xx to 3xx). |
| Refused by the service | The service answered 4xx: usually a wrong token or a bad request, not a problem with gozar. |
| Failure | The service answered 5xx, or gozar couldn't reach it. |

**Activity → Failures** lists the last 500 failures: when, which proxy and key, the status, and a short reason such as *timed out*, *DNS lookup failed*, or *connection reset (often filtering on the way)*. The reasons never contain the request's path or query, since those can hold tokens. Use them to spot an upstream that's blocked from your server, or a key that keeps failing.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/activity-dark.webp">
  <img alt="The failure log, with a reason for each failure" src="assets/screenshots/activity.webp" width="1280" height="860" loading="lazy">
</picture>

Counters are kept for 7 days per hour, and are saved, encrypted, every minute.

## People and access

The super admin can invite others under **People**. For each proxy, choose what the person can do:

| Access | They can |
|---|---|
| No access | Not see the proxy at all. |
| Can see | See its counters, failures, base URL and the list of keys. |
| Can manage keys | All of the above, and make and revoke its keys. |

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/screenshots/people-dark.webp">
  <img alt="People, their access per proxy, and open invites" src="assets/screenshots/people.webp" width="1280" height="860" loading="lazy">
</picture>

Only the super admin can add, change or delete proxies, set domains, and manage people. A person without access to a proxy gets *not found* for it, as if it didn't exist.

**Invite someone** asks for a username and the access, then shows a link. Send it to them privately. It works once, for 3 days, and lets them choose their own password. Open invites are listed until they're used or cancelled.

For each person you can also:

- **Change access**, at any time. It applies at once.
- **New password link**: signs them out, clears their password and two-step sign-in, and makes a one-time link to choose a new password.
- **Disable** or **enable** them. A disabled person is signed out and can't sign in.
- **Delete** them.

## Activity

**Activity → Activity**, for the super admin, lists the last 1,000 changes: who made or revoked a key, created or changed a proxy, set a domain, invited, disabled or deleted someone, and sign-in changes such as two-step sign-in turned on or off.
