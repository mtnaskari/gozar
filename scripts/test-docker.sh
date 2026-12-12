#!/usr/bin/env bash
# Builds the image, configures it the documented way and sends traffic through it.
set -euo pipefail
cd "$(dirname "$0")/.."
fail() { echo "FAIL: $*" >&2; exit 1; }

tag=gozar:test
name=gozar-test-$$
port=${GOZAR_TEST_PORT:-18181}
cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm "$name-config" "$name-data" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker build -q -t "$tag" . >/dev/null
docker run --rm -v "$name-config:/etc/gozar" "$tag" init --services telegram,github-api >/dev/null
docker run -d --name "$name" -p "127.0.0.1:$port:8080" -v "$name-config:/etc/gozar" -v "$name-data:/var/lib/gozar" "$tag" >/dev/null
for _ in $(seq 1 30); do curl -fsS "localhost:$port/healthz" >/dev/null 2>&1 && break; sleep 0.5; done
key=$(docker exec "$name" gozar urls | grep -o 'gz_[a-z2-7]*' | head -1)
[[ -n "$key" ]] || fail "no key from gozar urls"
[[ "$(curl -s -o /dev/null -w '%{http_code}' "localhost:$port/github-api/zen")" == 404 ]] || fail "no-key request was not 404"
curl -fsS "localhost:$port/$key/github-api/zen" >/dev/null || fail "request through the container failed"
newkey=$(docker exec "$name" gozar key add ci | grep -o 'gz_[a-z2-7]*' | head -1)
for _ in $(seq 1 20); do
	code=$(curl -s -o /dev/null -w '%{http_code}' "localhost:$port/$newkey/github-api/zen")
	[[ "$code" == 200 ]] && break
	sleep 0.5
done
[[ "$code" == 200 ]] || fail "new key not accepted: $code"
[[ "$(docker inspect -f '{{.Config.User}}' "$tag")" == "nonroot:nonroot" ]] || fail "image runs as root"
echo "All Docker tests passed."
