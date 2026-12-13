#!/usr/bin/env bash
# Builds the image, configures it the documented way, signs up in the panel
# and sends traffic through a proxy.
set -euo pipefail
cd "$(dirname "$0")/.."
fail() { echo "FAIL: $*" >&2; docker logs "$name" 2>&1 | tail -20 >&2 || true; exit 1; }

tag=gozar:test
name=gozar-test-$$
port=${GOZAR_TEST_PORT:-18181}
base=http://127.0.0.1:$port
jar=$(mktemp)
cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm "$name-config" "$name-data" >/dev/null 2>&1 || true
	rm -f "$jar"
}
trap cleanup EXIT
api() {
	curl -sS -b "$jar" -c "$jar" -X "$1" -H 'X-Gozar: 1' -H 'Content-Type: application/json' ${3:+--data "$3"} "$base/api$2"
}
json() { python3 -c "import json,sys; print(json.load(sys.stdin)$1)"; }

docker build -q -t "$tag" . >/dev/null
docker run --rm -v "$name-config:/etc/gozar" "$tag" init --tls off >/dev/null
docker run -d --name "$name" -p "127.0.0.1:$port:8080" -v "$name-config:/etc/gozar" -v "$name-data:/var/lib/gozar" "$tag" >/dev/null
for _ in $(seq 1 30); do curl -fsS "$base/healthz" >/dev/null 2>&1 && break; sleep 0.5; done
code=$(docker exec "$name" gozar setup-code)
[[ ${#code} == 19 ]] || fail "no setup code"
grep -q '"role":"super"' <<<"$(api POST /setup "{\"code\":\"$code\",\"username\":\"admin\",\"password\":\"docker test passphrase\"}")" || fail "setup"
id=$(api POST /proxies '{"service":"github-api"}' | json "['id']")
key=$(api POST "/proxies/$id/keys" '{"name":"ci"}' | json "['value']")
[[ "$(curl -s -o /dev/null -w '%{http_code}' "$base/zen")" == 404 ]] || fail "no-key request was not 404"
curl -fsS "$base/$key/zen" >/dev/null || fail "request through the container failed"
docker restart "$name" >/dev/null
for _ in $(seq 1 30); do curl -fsS "$base/healthz" >/dev/null 2>&1 && break; sleep 0.5; done
curl -fsS "$base/$key/zen" >/dev/null || fail "key lost after a restart"
[[ "$(docker inspect -f '{{.Config.User}}' "$tag")" == "nonroot:nonroot" ]] || fail "image runs as root"
echo "All Docker tests passed."
