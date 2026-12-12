#!/usr/bin/env bash
# Install or upgrade gozar on a Linux server with systemd.
#
#   curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
#
# Running it again upgrades the binary and keeps your configuration and keys.
# Uninstall with:  sudo bash install.sh --uninstall   (add --purge to delete
# the configuration, keys and certificates too)
#
# Settings, all optional, as environment variables:
#   GOZAR_VERSION    release tag to install, like v0.1.0 (default: the latest)
#   GOZAR_DOMAIN     base domain, like gozar.example.com (asked if not set)
#   GOZAR_SERVICES   comma-separated services (default: telegram,github,github-api,github-raw,github-codeload)
#   GOZAR_EMAIL      email for Let's Encrypt expiry notices
#   GOZAR_YES=1      don't ask anything; use the values above
#
# Read it before you run it: https://github.com/mtnaskari/gozar/blob/main/install.sh

set -euo pipefail

REPO="mtnaskari/gozar"
BIN="/usr/local/bin/gozar"
CONF_DIR="/etc/gozar"
CONF="$CONF_DIR/gozar.yaml"
DATA_DIR="/var/lib/gozar"
UNIT="/etc/systemd/system/gozar.service"
DEFAULT_SERVICES="telegram,github,github-api,github-raw,github-codeload"

# For testing the script itself: a local binary instead of a download, a
# different download location, and skipping systemd inside containers.
GOZAR_BINARY="${GOZAR_BINARY:-}"
GOZAR_BASE_URL="${GOZAR_BASE_URL:-}"
GOZAR_SKIP_SERVICE="${GOZAR_SKIP_SERVICE:-}"
tmp=""

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

ask() {
	# ask VAR "question" "default": reads from the terminal even under curl | bash.
	local __var=$1 question=$2 default=${3:-} answer=""
	if [[ -n "${GOZAR_YES:-}" ]] || ! { : </dev/tty; } 2>/dev/null; then
		printf -v "$__var" '%s' "$default"
		return
	fi
	if [[ -n "$default" ]]; then
		read -r -p "$question [$default]: " answer </dev/tty || true
	else
		read -r -p "$question: " answer </dev/tty || true
	fi
	printf -v "$__var" '%s' "${answer:-$default}"
}

fetch() {
	# fetch URL FILE
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 3 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		die "install curl or wget first"
	fi
}

uninstall() {
	local purge=$1
	say "Uninstalling gozar"
	if command -v systemctl >/dev/null 2>&1 && [[ -f "$UNIT" ]]; then
		systemctl disable --now gozar >/dev/null 2>&1 || true
		rm -f "$UNIT"
		systemctl daemon-reload
	fi
	rm -f "$BIN"
	if [[ "$purge" == 1 ]]; then
		rm -rf "$CONF_DIR" "$DATA_DIR"
		userdel gozar >/dev/null 2>&1 || true
		say "Removed gozar, its configuration, keys and certificates."
	else
		say "Removed gozar. Your configuration is still in $CONF_DIR; delete it with --uninstall --purge."
	fi
}

install_binary() {
	local arch asset base
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "unsupported CPU $(uname -m); build from source: https://github.com/$REPO" ;;
	esac
	tmp=$(mktemp -d)
	trap 'rm -rf "${tmp:-}"' EXIT

	if [[ -n "$GOZAR_BINARY" ]]; then
		say "Using the local binary $GOZAR_BINARY"
		cp "$GOZAR_BINARY" "$tmp/gozar"
	else
		asset="gozar_linux_${arch}"
		if [[ -n "$GOZAR_BASE_URL" ]]; then
			base="$GOZAR_BASE_URL"
		elif [[ -n "${GOZAR_VERSION:-}" ]]; then
			base="https://github.com/$REPO/releases/download/$GOZAR_VERSION"
		else
			base="https://github.com/$REPO/releases/latest/download"
		fi
		say "Downloading $asset from $base"
		fetch "$base/$asset" "$tmp/$asset" || die "download failed; check the version, or that this server can reach GitHub"
		fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS" || die "could not download SHA256SUMS"
		(cd "$tmp" && grep -E " \*?${asset}\$" SHA256SUMS | sha256sum -c --status) ||
			die "checksum mismatch for $asset; the download is corrupt or was tampered with"
		say "Checksum verified"
		mv "$tmp/$asset" "$tmp/gozar"
	fi
	install -m 0755 "$tmp/gozar" "$BIN"
	say "Installed $("$BIN" version)"
}

create_user() {
	if ! id gozar >/dev/null 2>&1; then
		useradd --system --home-dir "$DATA_DIR" --no-create-home --shell /usr/sbin/nologin gozar
	fi
	install -d -m 0750 -o root -g gozar "$CONF_DIR"
	install -d -m 0700 -o gozar -g gozar "$DATA_DIR"
}

configure() {
	if [[ -f "$CONF" ]]; then
		say "Keeping the existing configuration in $CONF"
		return
	fi
	local domain services email args
	domain="${GOZAR_DOMAIN-}"
	if [[ -z "${GOZAR_DOMAIN+set}" ]]; then
		echo
		echo "gozar serves each service at <service>.<your domain>, with free HTTPS certificates."
		echo "Point <domain> and *.<domain> at this server's IP address first."
		ask domain "Domain (leave empty for plain HTTP on port 8080)" ""
	fi
	services="${GOZAR_SERVICES:-}"
	if [[ -z "$services" ]]; then
		ask services "Services (see 'gozar services')" "$DEFAULT_SERVICES"
	fi
	email="${GOZAR_EMAIL:-}"
	if [[ -z "$email" && -n "$domain" && -z "${GOZAR_EMAIL+set}" ]]; then
		ask email "Email for certificate expiry notices (optional)" ""
	fi
	args=(init --config "$CONF" --services "$services")
	[[ -n "$domain" ]] && args+=(--domain "$domain")
	[[ -n "$email" ]] && args+=(--email "$email")
	"$BIN" "${args[@]}" >/dev/null
	chown gozar:gozar "$CONF"
	chmod 0600 "$CONF"
	say "Wrote $CONF with a new access key"
}

install_service() {
	if [[ -n "$GOZAR_SKIP_SERVICE" ]]; then
		warn "skipping systemd (GOZAR_SKIP_SERVICE is set); start it with: runuser -u gozar -- $BIN run"
		return
	fi
	command -v systemctl >/dev/null 2>&1 || die "systemd was not found; run '$BIN run' under your own service manager, or use Docker"
	cat >"$UNIT" <<'EOF'
[Unit]
Description=gozar reverse proxy
Documentation=https://mtnaskari.github.io/gozar/
After=network-online.target
Wants=network-online.target

[Service]
User=gozar
Group=gozar
ExecStart=/usr/local/bin/gozar run --config /etc/gozar/gozar.yaml
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=2
LimitNOFILE=65536
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/gozar
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=true
RestrictRealtime=true
RestrictSUIDSGID=true
LockPersonality=true
MemoryDenyWriteExecute=true
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
	systemctl enable gozar >/dev/null 2>&1
	systemctl restart gozar
	sleep 1
	if ! systemctl is-active --quiet gozar; then
		journalctl -u gozar -n 20 --no-pager >&2 || true
		die "gozar did not start; see the log above"
	fi
	say "gozar is running (systemctl status gozar, journalctl -u gozar -f)"
}

main() {
	local mode=install purge=0
	for arg in "$@"; do
		case "$arg" in
		--uninstall) mode=uninstall ;;
		--purge) purge=1 ;;
		-h | --help)
			sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'
			exit 0
			;;
		*) die "unknown option $arg" ;;
		esac
	done
	[[ "$(uname -s)" == Linux ]] || die "this installer is for Linux servers; see https://mtnaskari.github.io/gozar/getting-started.html"
	[[ "$(id -u)" == 0 ]] || die "run it as root, for example with sudo"
	if [[ "$mode" == uninstall ]]; then
		uninstall "$purge"
		return
	fi
	install_binary
	create_user
	configure
	install_service
	echo
	"$BIN" urls --config "$CONF"
	echo
	echo "Next:"
	echo "  - Make sure ports 80 and 443 are open in your firewall and your provider's panel."
	echo "  - Run 'gozar check' to test DNS and that each service is reachable from here."
	echo "  - Give each person or app its own key: gozar key add <name>"
	echo "  - Documentation: https://mtnaskari.github.io/gozar/"
}

main "$@"
