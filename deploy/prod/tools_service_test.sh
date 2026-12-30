#!/usr/bin/env bash
# Checks one-off commands never get API traffic (#399). They run in the
# tools service: the backend's image, settings, networks and volumes, but
# no Traefik labels and not on traefik-public. `docker compose run backend`
# would copy the backend's labels, and Traefik would send part of the
# API's requests to a container that does not answer them (502).
# Usage: deploy/prod/tools_service_test.sh (needs docker compose and jq)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
fail=0
check() { if [[ "$2" == "$3" ]]; then echo "ok   $1"; else echo "FAIL $1: expected '$2' got '$3'"; fail=1; fi; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# Placeholder settings, enough for compose to resolve the files.
cat > "$tmp/.env" <<'ENV'
COMMERCEOS_VERSION=0.0.0
POSTGRES_PASSWORD=x
APP_DB_PASSWORD=x
JWT_SECRET=x
INTEGRATIONS_ENCRYPTION_SECRET=x
API_PUBLIC_BASE_URL=https://api.example.test
FRONTEND_BASE_URL=https://example.test
S3_ENDPOINT=minio:9000
S3_ACCESS_KEY_ID=x
S3_SECRET_ACCESS_KEY=x
S3_PUBLIC_BASE_URL=https://media.example.test
API_DOMAIN=api.example.test
FRONTEND_DOMAIN=example.test
VITE_API_BASE_URL=https://api.example.test/api/v1
ENV
# The production compose reads .env from its own folder.
cp "$HERE/docker-compose.yml" "$HERE/nats.conf" "$tmp/"

for compose in "$ROOT/docker-compose.yml" "$tmp/docker-compose.yml"; do
	case "$compose" in "$tmp"/*) name=deploy/prod/docker-compose.yml ;; *) name=docker-compose.yml ;; esac
	# The project folder is the one with the placeholder .env, for the
	# services that read it (env_file); a checkout has none.
	dir=$tmp
	cfg=$(docker compose --project-directory "$dir" -f "$compose" --env-file "$tmp/.env" --profile tools config --format json 2>/dev/null) || {
		echo "FAIL $name: compose config failed:"
		docker compose --project-directory "$dir" -f "$compose" --env-file "$tmp/.env" --profile tools config --quiet 2>&1 | tail -3
		fail=1; continue; }
	services=$(docker compose --project-directory "$dir" -f "$compose" --env-file "$tmp/.env" config --services 2>/dev/null)
	tools() { jq -c ".services.tools$1" <<<"$cfg"; }
	backend() { jq -c ".services.backend$1" <<<"$cfg"; }

	check "$name: tools only runs by name (profile tools)" '["tools"]' "$(tools .profiles)"
	check "$name: up does not start tools" "0" "$(grep -cx tools <<<"$services")"
	check "$name: tools has no labels" "null" "$(tools .labels)"
	check "$name: tools is not on traefik-public" "false" "$(tools '.networks | has("traefik-public")')"
	check "$name: tools needs nothing started" "null" "$(tools .depends_on)"
	check "$name: tools has the backend's settings" "$(backend .environment)" "$(tools .environment)"
	check "$name: tools has the backend's volumes" "$(backend .volumes)" "$(tools .volumes)"
	check "$name: tools is on the backend's other networks" \
		"$(backend '.networks | keys - ["traefik-public"]')" "$(tools '.networks | keys')"
	if [[ "$name" == deploy/* ]]; then
		check "$name: tools runs the backend's image" "$(backend .image)" "$(tools .image)"
	fi
done

# No command line in the docs sends a one-off command to the backend
# service (prose that warns against it may name it).
hits=$(grep -rnE '^\s*docker compose run [^#]*\bbackend\b' "$ROOT/docs" "$ROOT"/README*.md 2>/dev/null | grep -v '/node_modules/')
check "docs: one-off commands use the tools service" "" "$hits"

exit $fail
