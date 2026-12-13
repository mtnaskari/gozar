---
title: Command reference
description: Every gozar command and flag, with exit codes. Proxies, keys and people are managed in the panel.
---

# Command reference

The command line only starts gozar and recovers it. Proxies, keys, domains and people are managed in the [panel](panel.md).

Every command takes `--config PATH`. Without it, gozar uses `$GOZAR_CONFIG`, or `/etc/gozar/gozar.yaml`. On a server, run them with `sudo`.

## gozar init

Writes a configuration and a new master key.

```bash
gozar init [--tls auto|off] [--listen ADDR] [--data-dir DIR] [--master-key FILE] [--force]
```

| Flag | Default | Meaning |
|---|---|---|
| `--tls` | `auto` | `auto`: gozar gets HTTPS certificates itself. `off`: plain HTTP, behind another TLS proxy. |
| `--listen` | `:443`, or `:8080` with `--tls off` | Address for the main listener. |
| `--data-dir` | `/var/lib/gozar` | Where the encrypted data is kept. |
| `--master-key` | `/etc/gozar/master.key` | The master key file. Must be outside the data directory. |
| `--force` | off | Replace an existing configuration file. |

An existing configuration is kept unless you pass `--force`. An existing master key is **always** kept, even with `--force`, since replacing it would make the data unreadable.

## gozar run

Starts gozar and its panel, and serves until it gets `SIGINT` or `SIGTERM`. The installer runs it from systemd. Set `GOZAR_LOG=debug` for more detail in the log.

At start, gozar logs the temporary certificate's fingerprint, and a reminder when nobody has signed up yet. Only one gozar can use a data directory at a time.

## gozar setup-code

Prints the one-time code for the first sign-up in the panel, like `7K3M-QX9P-2WRT-HV4C`. It exists from the first start until the super admin signs up, or after `reset-admin`. The file is readable only by root and the `gozar` user.

## gozar reset-admin

Lets the super admin choose a new password, when it's lost.

```bash
sudo systemctl stop gozar
sudo gozar reset-admin
sudo systemctl start gozar
```

It clears the super admin's password and two-step sign-in, signs them out everywhere, and prints a new setup code. Sign up with it to choose a new password: the username, proxies, keys and people stay. It refuses to run while gozar is running.

## gozar version

Prints the version.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success. |
| 1 | The command failed, for example an invalid configuration. |
| 2 | Wrong usage: an unknown command or flag, or arguments where none are taken. |

The 0.1 commands `urls`, `services`, `add`, `remove`, `key` and `check` were removed in 0.2. Running one prints a note pointing to the panel.
