# Security policy

## Status

gozar is an early release with one maintainer, and it has not had an independent security review. Read the [security model](docs/security.md) for what it protects and what it doesn't.

## Reporting a vulnerability

Please report privately through [GitHub security advisories](https://github.com/mtnaskari/gozar/security/advisories/new). Please don't open a public issue.

Include what you found, how to reproduce it, and the versions affected. Please don't include real access keys or API tokens.

This is a personal project, so response times are a good-faith effort:

- An initial response within 14 days.
- For a confirmed issue of medium severity or above, a fix within 60 days, or an honest statement of why that isn't possible.
- Credit in the advisory, if you want it.

## Supported versions

Before version 1.0, only the latest release gets security fixes.

## In scope

Anything that breaks a claim in the [security model](docs/security.md), for example:

- A request reaching an upstream without a valid access key.
- A response or timing difference that reveals whether a key, or gozar itself, exists.
- An access key, API token, request path or body reaching a log.
- A client address header reaching the upstream.
- A redirect or the usage page sending a key or a client somewhere unintended.
- The installer installing a binary that doesn't match the release checksums.

## Verifying what you run

Install only from `github.com/mtnaskari/gozar`. Check a release binary with its `SHA256SUMS`, or its attestation:

```bash
gh attestation verify gozar_linux_amd64 --repo mtnaskari/gozar
```

Or build it yourself:

```bash
CGO_ENABLED=0 go build -trimpath ./cmd/gozar
```
