#!/usr/bin/env bash
# Tests install.sh on a real Linux machine with systemd, as root:
#   sudo bash scripts/test-install.sh ./gozar
# It installs, signs up in the panel, sends traffic through a proxy, resets
# the admin, upgrades from 0.1 and uninstalls.
set -euo pipefail

bin=$(realpath "$1")
cd "$(dirname "$0")/.."
fail() { echo "FAIL: $*" >&2; journalctl -u gozar -n 30 --no-pager >&2 || true; exit 1; }
ok() { echo "ok: $*"; }
base=http://127.0.0.1:8080
jar=$(mktemp)

# api METHOD PATH [JSON]: calls the panel API as the browser does.
api() {
	curl -sS -b "$jar" -c "$jar" -X "$1" -H 'X-Gozar: 1' -H 'Content-Type: application/json' ${3:+--data "$3"} "$base/api$2"
}
json() { python3 -c "import json,sys; print(json.load(sys.stdin)$1)"; }
wait_up() { for _ in $(seq 1 30); do curl -fsS "$base/healthz" >/dev/null 2>&1 && return; sleep 0.5; done; fail "gozar did not come up"; }
status() { curl -s -o /dev/null -w '%{http_code}' "$@"; }

# 1. Download path: checksums are checked, and a tampered file is refused.
case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; *) fail "arch" ;; esac
dist=$(mktemp -d)
cp "$bin" "$dist/gozar_linux_$arch"
(cd "$dist" && sha256sum "gozar_linux_$arch" >SHA256SUMS)
python3 -m http.server 18090 --directory "$dist" >/dev/null 2>&1 &
srv=$!
trap 'kill $srv 2>/dev/null || true; rm -f "$jar"' EXIT
sleep 1
GOZAR_BASE_URL=http://127.0.0.1:18090 GOZAR_SKIP_SERVICE=1 GOZAR_TLS=off bash install.sh >/dev/null
[[ -x /usr/local/bin/gozar ]] || fail "binary not installed from download"
ok "download with checksum"
echo "tampered" >>"$dist/gozar_linux_$arch"
if GOZAR_BASE_URL=http://127.0.0.1:18090 GOZAR_SKIP_SERVICE=1 bash install.sh >/dev/null 2>&1; then
	fail "a tampered binary was installed"
fi
ok "tampered download refused"
bash install.sh --uninstall --purge >/dev/null

# 2. A gozar 0.1 configuration is moved aside.
mkdir -p /etc/gozar
printf 'domain: old.example.com\nkeys:\n  - name: admin\n    key: gz_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n' >/etc/gozar/gozar.yaml

# 3. Full install with systemd.
out=$(GOZAR_BINARY="$bin" GOZAR_TLS=off bash install.sh 2>&1)
echo "$out"
[[ -f /etc/gozar/gozar.yaml.0.1.bak ]] || fail "0.1 configuration not kept aside"
systemctl is-active --quiet gozar || fail "service not active"
[[ "$(systemctl show -p User --value gozar)" == gozar ]] || fail "service does not run as the gozar user"
if grep -q '^LoadCredential=' /etc/systemd/system/gozar.service; then
	[[ "$(stat -c '%U %a' /etc/gozar/master.key)" == "root 600" ]] || fail "master key owner or mode: $(stat -c '%U %a' /etc/gozar/master.key)"
	if runuser -u gozar -- cat /etc/gozar/master.key >/dev/null 2>&1; then fail "the gozar user can read the master key"; fi
else
	# No systemd credentials (old systemd, or systemd in a container).
	[[ "$(stat -c '%U %G %a' /etc/gozar/master.key)" == "root gozar 640" ]] || fail "master key owner or mode: $(stat -c '%U %G %a' /etc/gozar/master.key)"
	echo "note: systemd credentials unavailable; checked the group-readable fallback"
fi
code=$(grep -o 'Setup code: *[A-Z0-9-]*' <<<"$out" | awk '{print $3}')
[[ ${#code} == 19 ]] || fail "no setup code printed"
ok "installed, running as gozar, master key protected"

# 4. Sign up, make a proxy and a key, send traffic.
wait_up
grep -q '"role":"super"' <<<"$(api POST /setup "{\"code\":\"$code\",\"username\":\"admin\",\"password\":\"install test passphrase\"}")" || fail "setup"
id=$(api POST /proxies '{"service":"github-api"}' | json "['id']")
key=$(api POST "/proxies/$id/keys" '{"name":"ci"}' | json "['value']")
[[ "$(status "$base/zen")" == 404 ]] || fail "a request without a key reached something"
[[ "$(status "$base/$key/zen")" == 200 ]] || fail "request through github-api failed"
[[ "$(status -H "X-Gozar-Key: $key" "$base/zen")" == 200 ]] || fail "header key failed"
for f in /var/lib/gozar/state.gzr /var/lib/gozar/temp-cert.gzr; do
	[[ ! -e "$f" ]] || ! grep -q -e admin -e github -e "${key:3:12}" "$f" || fail "$f is readable"
done
ok "signed up, proxied, state encrypted"

# 5. Upgrade keeps the data.
GOZAR_BINARY="$bin" GOZAR_TLS=off bash install.sh >/dev/null
wait_up
[[ "$(status "$base/$key/zen")" == 200 ]] || fail "key lost in the upgrade"
ok "upgrade"

# 6. reset-admin: the service is stopped, a new code works, and files stay readable by the service.
if gozar reset-admin >/dev/null 2>&1; then fail "reset-admin ran while gozar was running"; fi
systemctl stop gozar
newcode=$(gozar reset-admin | grep -oE '[A-Z0-9]{4}(-[A-Z0-9]{4}){3}')
systemctl start gozar
wait_up
[[ "$(stat -c %U /var/lib/gozar/state.gzr)" == gozar ]] || fail "reset-admin left state.gzr owned by $(stat -c %U /var/lib/gozar/state.gzr)"
rm -f "$jar"
grep -q '"role":"super"' <<<"$(api POST /setup "{\"code\":\"$newcode\",\"username\":\"admin\",\"password\":\"a brand new passphrase\"}")" || fail "setup after reset"
[[ "$(status "$base/$key/zen")" == 200 ]] || fail "key lost in the reset"
ok "reset-admin"

# 7. Uninstall keeps the data; purge removes it.
bash install.sh --uninstall >/dev/null
[[ ! -e /usr/local/bin/gozar && -f /etc/gozar/master.key && -f /var/lib/gozar/state.gzr ]] || fail "uninstall"
bash install.sh --uninstall --purge >/dev/null
[[ ! -e /etc/gozar && ! -e /var/lib/gozar ]] || fail "purge"
ok "uninstall"
echo "All install tests passed."
