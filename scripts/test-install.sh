#!/usr/bin/env bash
# Tests install.sh on a real Linux machine with systemd, as root:
#   sudo bash scripts/test-install.sh ./gozar
# It installs, sends traffic through, edits keys, upgrades and uninstalls.
set -euo pipefail

bin=$(realpath "$1")
cd "$(dirname "$0")/.."
fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

# 1. Download path: checksums are checked, and a tampered file is refused.
case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; *) fail "arch" ;; esac
dist=$(mktemp -d)
cp "$bin" "$dist/gozar_linux_$arch"
(cd "$dist" && sha256sum "gozar_linux_$arch" >SHA256SUMS)
python3 -m http.server 18090 --directory "$dist" >/dev/null 2>&1 &
srv=$!
trap 'kill $srv 2>/dev/null || true' EXIT
sleep 1
GOZAR_BASE_URL=http://127.0.0.1:18090 GOZAR_SKIP_SERVICE=1 GOZAR_DOMAIN="" GOZAR_YES=1 bash install.sh >/dev/null
[[ -x /usr/local/bin/gozar ]] || fail "binary not installed from download"
ok "download with checksum"
echo "tampered" >>"$dist/gozar_linux_$arch"
if GOZAR_BASE_URL=http://127.0.0.1:18090 GOZAR_SKIP_SERVICE=1 GOZAR_YES=1 bash install.sh >/dev/null 2>&1; then
	fail "a tampered binary was installed"
fi
ok "tampered download refused"
bash install.sh --uninstall --purge >/dev/null

# 2. Full install with systemd.
GOZAR_BINARY="$bin" GOZAR_DOMAIN="" GOZAR_YES=1 bash install.sh
systemctl is-active --quiet gozar || fail "service not active"
[[ "$(systemctl show -p User --value gozar)" == gozar ]] || fail "service does not run as the gozar user"
[[ "$(stat -c '%U %a' /etc/gozar/gozar.yaml)" == "gozar 600" ]] || fail "config owner or mode: $(stat -c '%U %a' /etc/gozar/gozar.yaml)"
ok "installed and running as gozar"

key=$(grep -m1 'key:' /etc/gozar/gozar.yaml | awk '{print $2}')
for _ in $(seq 1 20); do curl -fsS localhost:8080/healthz >/dev/null 2>&1 && break; sleep 0.5; done
[[ "$(curl -s -o /dev/null -w '%{http_code}' localhost:8080/github-api/zen)" == 404 ]] || fail "no-key request was not 404"
curl -fsS "localhost:8080/$key/github-api/zen" >/dev/null || fail "request through github-api failed"
grep -q "Your gozar URLs" <<<"$(curl -fsS "localhost:8080/$key/")" || fail "usage page"
ok "traffic through gozar"

# 3. Keys edited by root apply without a restart, and the file keeps its owner.
newkey=$(gozar key add ci | grep -o 'gz_[a-z2-7]*' | head -1)
for _ in $(seq 1 20); do
	code=$(curl -s -o /dev/null -w '%{http_code}' "localhost:8080/$newkey/github-api/zen")
	[[ "$code" == 200 ]] && break
	sleep 0.5
done
[[ "$code" == 200 ]] || fail "new key not accepted: $code"
[[ "$(stat -c '%U %a' /etc/gozar/gozar.yaml)" == "gozar 600" ]] || fail "editing changed the owner"
gozar key remove ci >/dev/null
systemctl reload gozar
sleep 1
[[ "$(curl -s -o /dev/null -w '%{http_code}' "localhost:8080/$newkey/github-api/zen")" == 404 ]] || fail "removed key still works"
ok "keys added and removed live"

# 4. Upgrade keeps the configuration.
GOZAR_BINARY="$bin" GOZAR_YES=1 bash install.sh >/dev/null
grep -q "$key" /etc/gozar/gozar.yaml || fail "upgrade replaced the configuration"
systemctl is-active --quiet gozar || fail "not running after upgrade"
ok "upgrade"

# 5. Uninstall keeps the configuration; purge removes it.
bash install.sh --uninstall >/dev/null
[[ ! -e /usr/local/bin/gozar && -f /etc/gozar/gozar.yaml ]] || fail "uninstall"
bash install.sh --uninstall --purge >/dev/null
[[ ! -e /etc/gozar ]] || fail "purge"
ok "uninstall"
echo "All install tests passed."
