#!/usr/bin/env bash
# Checks JetStream keeps its streams and consumer positions on the
# nats_data volume, and that move-nats-store.sh moves an old store (in
# /tmp, inside the container) there without losing any (#403). Runs the
# production compose's nats service in throwaway projects.
# Usage: deploy/prod/nats_store_test.sh (needs docker compose)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
NATS_BOX=natsio/nats-box:0.20.2
fail=0
projects=()
tmpdirs=()
# shellcheck disable=SC2329 # run by the EXIT trap
cleanup() {
	local p
	for p in "${projects[@]}"; do docker compose -p "$p" --project-directory "${p#*:}" down -v --remove-orphans >/dev/null 2>&1; done
	rm -rf "${tmpdirs[@]}"
}
trap cleanup EXIT
check() { if [[ "$2" == "$3" ]]; then echo "ok   $1"; else echo "FAIL $1: expected '$2' got '$3'"; fail=1; return 1; fi; }

# setup <name>: a deploy folder with the production compose, nats.conf,
# move-nats-store.sh and placeholder settings; P is its compose project.
setup() {
	T=$(mktemp -d)
	tmpdirs+=("$T")
	cp "$HERE/docker-compose.yml" "$HERE/move-nats-store.sh" "$T/"
	cp -L "$HERE/nats.conf" "$T/nats.conf"
	cat >"$T/.env" <<-ENV
		COMPOSE_PROJECT_NAME=natsstore$1$$
		COMMERCEOS_VERSION=0.0.0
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
	P=natsstore$1$$
	projects+=("$P:$T")
}
dc() { (cd "$T" && docker compose "$@"); }
box() { docker run --rm --network "${P}_commerceos" "$NATS_BOX" nats -s nats://nats:4222 "$@" >/dev/null 2>&1; }
store_dir() { dc exec -T nats wget -qO- http://localhost:8222/jsz | docker run --rm -i "$NATS_BOX" jq -r .config.store_dir; }
positions() {
	dc exec -T nats wget -qO- "http://localhost:8222/jsz?accounts=true&streams=true&consumers=true" |
		docker run --rm -i "$NATS_BOX" jq -c '[.account_details[]?.stream_detail[]? | {stream: .name, messages: .state.messages,
			consumers: [.consumer_detail[]? | {name, delivered: .delivered.stream_seq, acked: .ack_floor.stream_seq}]}]'
}
# seed: a stream with 5 messages and a durable consumer that took and
# acknowledged 2 of them.
seed() {
	box stream add EVENTS --subjects 'test.>' --storage file --defaults
	local i
	for i in 1 2 3 4 5; do box pub test.made "event $i"; done
	box consumer add EVENTS worker --pull --ack explicit --deliver all --defaults
	box consumer next EVENTS worker --count 2 --ack
}
SEEDED='[{"stream":"EVENTS","messages":5,"consumers":[{"name":"worker","delivered":2,"acked":2}]}]'

docker pull -q "$NATS_BOX" >/dev/null

# --- the config keeps the store on the volume ---
setup keep
dc up -d --wait nats >/dev/null 2>&1
seed
check "store on the volume" "/data/jetstream" "$(store_dir)"
check "seeded" "$SEEDED" "$(positions)"
dc up -d --force-recreate --wait nats >/dev/null 2>&1
check "recreating NATS keeps streams, messages and consumer positions" "$SEEDED" "$(positions)"

# --- an old store (in the container) moves without losing anything ---
setup move
printf 'jetstream: true\nhttp_port: 8222\nmax_payload: 8388608\n' >"$T/nats.conf"
dc up -d --wait nats >/dev/null 2>&1
seed
check "old config stores in the container" "/tmp/nats/jetstream" "$(store_dir)"
cp -L "$HERE/nats.conf" "$T/nats.conf"
"$T/move-nats-store.sh" >"$T/out" 2>&1
check "move-nats-store.sh succeeds" "0" "$?" || cat "$T/out"
check "after the move NATS stores on the volume" "/data/jetstream" "$(store_dir)"
check "after the move nothing is lost" "$SEEDED" "$(positions)"
check "the old store is kept as a backup" "1" "$(find "$T" -maxdepth 1 -name 'nats-store-backup-*' -type d | wc -l)"
dc up -d --force-recreate --wait nats >/dev/null 2>&1
check "after the move recreating NATS keeps everything" "$SEEDED" "$(positions)"
"$T/move-nats-store.sh" >"$T/out" 2>&1
check "running it again changes nothing" "0" "$?"
check "running it again says there is nothing to move" "1" "$(grep -c 'nothing to move' "$T/out")"

# --- it refuses to start before the new nats.conf is in place ---
setup refuse
printf 'jetstream: true\n' >"$T/nats.conf"
"$T/move-nats-store.sh" >"$T/out" 2>&1
check "refuses without the new nats.conf" "2" "$?"

exit $fail
