---
title: Command reference
description: Every gozar command and flag, with exit codes.
---

# Command reference

Every command takes `--config PATH`. Without it, gozar uses `$GOZAR_CONFIG`, or `/etc/gozar/gozar.yaml`. Flags can come before or after other arguments.

Commands that change the configuration need write access to the file, so run them with `sudo` on a server.

## gozar init

Writes a new configuration with a random access key named `admin`, then prints the DNS records you need and your base URLs.

```bash
gozar init [--domain DOMAIN] [--services LIST] [--tls MODE] [--email EMAIL] [--listen ADDR] [--force]
```

| Flag | Default | Meaning |
|---|---|---|
| `--domain` | none | Base domain, like `gozar.example.com`. |
| `--services` | `telegram,github,github-api,github-raw,github-codeload` | Comma-separated built-in services. |
| `--tls` | `auto` with a domain, otherwise `off` | `auto`, `files` or `off`. |
| `--email` | none | For Let's Encrypt expiry notices. |
| `--listen` | `:443`, or `:8080` with `--tls off` | Listening address. |
| `--force` | off | Replace an existing file. Its keys stop working. |

## gozar run

Starts the proxy in the foreground, and stops cleanly on `SIGINT` or `SIGTERM`. It reloads the configuration when the file changes, and on `SIGHUP`. Set `GOZAR_LOG=debug` for more detail.

## gozar urls

Prints the base URL of each enabled service, and the usage page.

| Flag | Meaning |
|---|---|
| `--key NAME` | Show URLs for this key. Default: the first key. |
| `--origin URL` | How clients reach the server, for setups without a domain, like `http://203.0.113.5:8080`. |

## gozar services

Lists the built-in services, marks the enabled ones, and lists services of your own.

## gozar add

```bash
gozar add NAME [--upstream URL]
```

Enables a built-in service, or adds your own with `--upstream`. See [services](services.md#add-your-own).

## gozar remove

```bash
gozar remove NAME
```

Disables a service. The last service can't be removed.

## gozar key

```bash
gozar key add NAME
gozar key list
gozar key remove NAME
```

`add` prints the new key and its usage page. `list` shows names and the start of each key. The last key can't be removed. See [access keys](keys.md).

## gozar check

Checks that the configuration is valid, that the domain and every service subdomain resolve (and to the same addresses), and that each upstream answers from this machine. Exits with status 1 if any check fails.

## gozar version

Prints the version.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success. |
| 1 | The command failed, for example an invalid configuration or a failed check. |
| 2 | Wrong usage: an unknown command or flag, or the wrong number of arguments. |
