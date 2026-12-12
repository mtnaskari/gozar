---
title: Run gozar with Docker
description: Run gozar with Docker Compose, configure it inside a volume, and manage keys and services with docker compose exec.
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

Point your DNS at the server as in [Get started](getting-started.md#1-point-your-domain-at-the-server), then write the configuration into the volume and start it:

```bash
docker compose run --rm gozar init --domain gozar.example.com
docker compose up -d
docker compose exec gozar gozar urls
```

Every command works the same way inside the container:

```bash
docker compose exec gozar gozar key add sara
docker compose exec gozar gozar add openai
docker compose exec gozar gozar check
docker compose logs -f gozar
```

Changes apply within two seconds, as on a server.

## Without a domain

Without `--domain`, gozar serves plain HTTP on port 8080 inside the container:

```bash
docker compose run --rm gozar init
```

Change the ports in `compose.yaml` to `"8080:8080"`. Then print URLs with your server's address:

```bash
docker compose exec gozar gozar urls --origin http://203.0.113.5:8080
```

## With a folder instead of a volume

The container runs as user 65532. A folder you mount from the host must belong to that user:

```bash
mkdir -p gozar/config gozar/data
sudo chown -R 65532:65532 gozar
```

```yaml
    volumes:
      - ./gozar/config:/etc/gozar
      - ./gozar/data:/var/lib/gozar
```

## Upgrade

```bash
docker compose pull
docker compose up -d
```

The configuration and certificates live in the volumes, so they're kept. Pin a version with `image: ghcr.io/mtnaskari/gozar:v0.1.0`.
