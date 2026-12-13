#!/usr/bin/env bash
# Install or upgrade gozar on a Linux server with systemd.
#
#   curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
#
# Running it again upgrades the binary and keeps your data and master key.
# Uninstall with:  sudo bash install.sh --uninstall   (add --purge to delete
# the data and the master key too)
#
# Settings, all optional, as environment variables:
#   GOZAR_VERSION    release tag to install, like v0.2.0 (default: the latest)
#   GOZAR_TLS        auto (default: gozar gets HTTPS certificates itself) or
#                    off (plain HTTP on port 8080, behind your own TLS proxy)
#
# Domains, proxies, keys and people are set up afterwards in the web panel.
# Read it before you run it: https://github.com/mtnaskari/gozar/blob/main/install.sh

set -euo pipefail

REPO="mtnaskari/gozar"
BIN="/usr/local/bin/gozar"
CONF_DIR="/etc/gozar"
CONF="$CONF_DIR/gozar.yaml"
MASTER_KEY="$CONF_DIR/master.key"
DATA_DIR="/var/lib/gozar"
UNIT="/etc/systemd/system/gozar.service"
TLS_MODE="${GOZAR_TLS:-auto}"

# For testing the script itself: a local binary instead of a download, a
# different download location, and skipping systemd inside containers.
GOZAR_BINARY="${GOZAR_BINARY:-}"
GOZAR_BASE_URL="${GOZAR_BASE_URL:-}"
GOZAR_SKIP_SERVICE="${GOZAR_SKIP_SERVICE:-}"
tmp=""

say() { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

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
		say "Removed gozar, its data and its master key."
	else
		say "Removed gozar. The data is still in $DATA_DIR and the master key in $CONF_DIR; delete them with --uninstall --purge."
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

# credentials_supported reports whether systemd can hand the master key to
# the service (LoadCredential, systemd 247 and later).
credentials_supported() {
	local v
	[[ -z "$GOZAR_SKIP_SERVICE" ]] || return 1
	command -v systemctl >/dev/null 2>&1 || return 1
	v=$(systemctl --version 2>/dev/null | awk 'NR == 1 {print $2}')
	[[ "$v" =~ ^[0-9]+$ ]] && ((v >= 247)) || return 1
	# Some containers run systemd without the mounts credentials need: try it.
	# shellcheck disable=SC2016 # $CREDENTIALS_DIRECTORY is for the inner shell
	systemd-run --wait --quiet --collect -p User=gozar -p "LoadCredential=probe:$MASTER_KEY" \
		/bin/sh -c 'test -r "$CREDENTIALS_DIRECTORY/probe"' >/dev/null 2>&1
}

configure() {
	local args
	if [[ -f "$CONF" ]] && grep -qE '^(keys|services):' "$CONF"; then
		# gozar 0.1 kept proxies and keys in this file; 0.2 keeps them,
		# encrypted, in its data directory and sets them up in the panel.
		mv "$CONF" "$CONF.0.1.bak"
		chmod 0600 "$CONF.0.1.bak"
		warn "moved the gozar 0.1 configuration to $CONF.0.1.bak; set your proxies and keys up again in the panel (the old keys no longer work)"
	fi
	args=(init --config "$CONF" --tls "$TLS_MODE" --data-dir "$DATA_DIR" --master-key "$MASTER_KEY")
	[[ "$TLS_MODE" == off ]] && args+=(--listen :8080)
	# init keeps an existing configuration and never replaces a master key.
	"$BIN" "${args[@]}" >/dev/null
	chown root:gozar "$CONF"
	chmod 0640 "$CONF"
	# The master key stays root's: systemd hands it to the service at start,
	# so the gozar user, and anything that takes it over, can't read the file.
	chown root:root "$MASTER_KEY"
	chmod 0600 "$MASTER_KEY"
	if ! credentials_supported; then
		chgrp gozar "$MASTER_KEY"
		chmod 0640 "$MASTER_KEY"
		[[ -n "$GOZAR_SKIP_SERVICE" ]] || warn "systemd credentials are not available here (systemd older than 247, or a container): the gozar user reads the master key file directly"
	fi
	say "Configuration in $CONF, master key in $MASTER_KEY"
}

unit_file() {
	cat <<'EOF'
[Unit]
Description=gozar reverse proxy
Documentation=https://mtnaskari.github.io/gozar/
After=network-online.target
Wants=network-online.target

[Service]
User=gozar
Group=gozar
ExecStart=/usr/local/bin/gozar run --config /etc/gozar/gozar.yaml
LoadCredential=master.key:/etc/gozar/master.key
Restart=on-failure
RestartSec=2
LimitNOFILE=65536
UMask=0077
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
}

install_service() {
	if [[ -n "$GOZAR_SKIP_SERVICE" ]]; then
		warn "skipping systemd (GOZAR_SKIP_SERVICE is set); start it with: runuser -u gozar -- $BIN run"
		return
	fi
	command -v systemctl >/dev/null 2>&1 || die "systemd was not found; run '$BIN run' under your own service manager, or use Docker"
	if credentials_supported; then
		unit_file >"$UNIT"
	else
		unit_file | grep -v '^LoadCredential=' >"$UNIT"
	fi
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

public_ip() {
	local ip=""
	if command -v ip >/dev/null 2>&1; then
		ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") {print $(i + 1); exit}}')
	fi
	[[ -n "$ip" ]] || ip=$(hostname -I 2>/dev/null | awk '{print $1}')
	echo "${ip:-<server IP>}"
}

show_next() {
	local code="" fp="" url
	if [[ -z "$GOZAR_SKIP_SERVICE" ]]; then
		for _ in $(seq 1 20); do
			code=$("$BIN" setup-code --config "$CONF" 2>/dev/null) && break
			code=""
			sleep 0.5
		done
		fp=$(journalctl -u gozar -n 200 --no-pager 2>/dev/null | grep -o 'sha256=[0-9A-F:]*' | tail -1 | cut -d= -f2 || true)
	fi
	if [[ "$TLS_MODE" == off ]]; then
		url="http://$(public_ip):8080/"
	else
		url="https://$(public_ip)/"
	fi
	echo
	echo "Open the panel:  $url"
	if [[ -n "$code" ]]; then
		echo "Setup code:      $code"
		echo "                 The first person to sign up with it becomes the super admin."
		echo "                 See it again with: sudo gozar setup-code"
	elif [[ -z "$GOZAR_SKIP_SERVICE" ]]; then
		echo "                 Already set up: sign in. Forgot the password? sudo gozar reset-admin"
	fi
	if [[ -n "$fp" ]]; then
		echo
		echo "Until the panel has a domain, the browser warns about a temporary certificate."
		echo "It is safe to continue if it shows this SHA-256 fingerprint:"
		echo "  $fp"
	fi
	echo
	echo "Next:"
	echo "  - Make sure ports 80 and 443 are open in your firewall and your provider's panel."
	echo "  - In the panel: add proxies, give the panel and the proxies domains, make keys."
	echo "  - Back up $MASTER_KEY somewhere safe, apart from $DATA_DIR: without it the data can't be read."
	echo "  - Documentation: https://mtnaskari.github.io/gozar/"
}

main() {
	local mode=install purge=0
	for arg in "$@"; do
		case "$arg" in
		--uninstall) mode=uninstall ;;
		--purge) purge=1 ;;
		-h | --help)
			sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'
			exit 0
			;;
		*) die "unknown option $arg" ;;
		esac
	done
	[[ "$(uname -s)" == Linux ]] || die "this installer is for Linux servers; see https://mtnaskari.github.io/gozar/getting-started.html"
	[[ "$(id -u)" == 0 ]] || die "run it as root, for example with sudo"
	[[ "$TLS_MODE" == auto || "$TLS_MODE" == off ]] || die "GOZAR_TLS must be auto or off"
	if [[ "$mode" == uninstall ]]; then
		uninstall "$purge"
		return
	fi
	install_binary
	create_user
	configure
	install_service
	show_next
}

main "$@"
