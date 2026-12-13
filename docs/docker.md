---
title: Run gozar with Docker
description: Run gozar with Docker Compose, with the configuration and master key in one volume and the encrypted data in another, then set it up in the panel.
---

# Docker

The image `ghcr.io/mtnaskari/gozar` holds only the static gozar binary, on a distroless base, and runs as a non-root user. It's built for amd64 and arm64.

## With Docker Compose

Save this as `compose.yaml`, or take it [from the repository](../compose.yaml):

```yaml
services:
  gozar:
    image: ghcr.io/mtnaskari/gozar:latest
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - gozar-config:/etc/gozar
      - gozar-data:/var/lib/gozar

volumes:
  gozar-config:
  gozar-data:
```

Write the configuration and a master key into the config volume, start gozar, and print the setup code:

```bash
docker compose run --rm gozar init
docker compose up -d
docker compose exec gozar gozar setup-code
```

Open `https://<server IP>/` and sign up with the code. The temporary certificate's fingerprint is in the log:

```bash
docker compose logs gozar | grep sha256
```

Then continue in the [panel](panel.md).

## Two volumes, on purpose

- `gozar-config` (`/etc/gozar`) holds `gozar.yaml` and `master.key`.
- `gozar-data` (`/var/lib/gozar`) holds the encrypted state, counters and certificates.

Back up the master key on its own. A copy of the data volume without it reveals nothing, and can't be restored either.

> [!NOTE]
> Inside a container there's no systemd to hand the key over, so the gozar process reads `master.key` from the volume. Anyone who can read the config volume on the host can read the key.

## Behind another TLS proxy

Write the configuration with `--tls off`, so gozar serves plain HTTP on port 8080:

```bash
docker compose run --rm gozar init --tls off --force
```

Change the ports in `compose.yaml` to `"8080:8080"`, and point your proxy at it. Add the proxy's addresses to [`trusted_proxies`](configuration.md#behind-another-proxy) in `gozar.yaml`, so sign-in limits see your users' addresses. With Docker, the proxy's address as gozar sees it is often the Docker network's gateway, like `172.17.0.1`.

## With a folder instead of a volume

The container runs as user 65532. A folder you mount from the host must belong to that user:

```bash
mkdir -p gozar/config gozar/data
sudo chown -R 65532:65532 gozar
sudo chmod 700 gozar/config gozar/data
```

```yaml
    volumes:
      - ./gozar/config:/etc/gozar
      - ./gozar/data:/var/lib/gozar
```

## Forgotten password

```bash
docker compose stop gozar
docker compose run --rm gozar reset-admin
docker compose up -d
```

Sign up again with the code `reset-admin` prints.

## Upgrade

```bash
docker compose pull
docker compose up -d
```

The configuration, key and data live in the volumes, so they're kept. Pin a version with `image: ghcr.io/mtnaskari/gozar:v0.2.0`.
