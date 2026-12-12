# Contributing

Thank you for considering a contribution. To report a vulnerability, follow [SECURITY.md](SECURITY.md) and don't open a public issue.

## Before you change anything

- **Keep it small.** gozar should stay one static binary that anyone can read in an afternoon. A new dependency needs a written reason.
- **Privacy is a feature.** A change must not log request paths, queries, headers or bodies, or forward client address headers.
- **A new built-in service** needs a stable public API host. Add it to `internal/config/catalog.go`, the table in `docs/services.md`, and, if it has a well-known SDK, samples in `internal/samples`.

## Checks

```bash
make check
```

That runs `gofmt`, `go vet`, golangci-lint, `govulncheck` and `go test -race`. `make shellcheck` checks the shell scripts. CI also runs `scripts/test-install.sh` and `scripts/test-docker.sh`.

## Documentation

The guides live in `docs/` as Markdown. The site at [mtnaskari.github.io/gozar](https://mtnaskari.github.io/gozar/) is built from them by a small Node.js script in `site/`:

```bash
cd site && npm ci && npm run build   # writes _site/
```

A new page must be added to the navigation in `site/build.mjs`.

## Commits

- **Atomic commits.** One clear purpose per commit.
- **Conventional messages:** `feat(proxy):`, `fix(config):`, `test(server):`, `docs(usage):`, `chore(deps):`, `ci(release):`. A short imperative subject, and a body that explains why.

## Licensing

Contributions are accepted under the Apache-2.0 license. Sign off each commit with `git commit -s` to certify the [Developer Certificate of Origin](https://developercertificate.org/).
