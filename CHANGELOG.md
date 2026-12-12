# Changelog

All notable changes to gozar are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). Before version 1, a minor release may change the configuration file or command-line flags, and every such change is listed.

## [Unreleased]

## [0.1.0] - 2026-12-12

The first release.

### Added

- `gozar run`: a reverse proxy that forwards `<service>.<domain>/<key>/…` and `<domain>/<key>/<service>/…` to each service's upstream, with streaming, WebSockets, uploads up to `max_body_mb`, and redirects between enabled services rewritten back through gozar.
- Access keys in the path or the `X-Gozar-Key` header. Requests without a valid key get a plain `404`.
- Client address headers (`X-Forwarded-For`, `CF-*`, `Forwarded` and others) are removed before forwarding. Paths, queries and bodies are never logged.
- Automatic HTTPS from Let's Encrypt, certificates from files that reload on change, or plain HTTP behind another proxy.
- A usage page at `/<key>/` with each base URL and code samples.
- Configuration changes apply within two seconds, or at once on `SIGHUP`, and a broken file keeps the previous configuration.
- Commands: `init`, `run`, `urls`, `services`, `add`, `remove`, `key add|list|remove`, `check` and `version`.
- 18 built-in services, including Telegram, GitHub, OpenAI, Anthropic and Gemini, and any HTTP API of your own.
- `install.sh`: a one-command installer with checksum verification, a dedicated user and a hardened systemd service. It also upgrades and uninstalls.
- A Docker image and Compose file, and a documentation site.

### Security

- Requires Go 1.26.12, which fixes `net/http` and `net/http/httputil` vulnerabilities that a proxy reaches.

[Unreleased]: https://github.com/mtnaskari/gozar/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/mtnaskari/gozar/releases/tag/v0.1.0
