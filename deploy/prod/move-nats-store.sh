#!/usr/bin/env bash
# Moves the JetStream store onto the nats_data volume, once (#403).
#
# Before nats.conf set store_dir, JetStream kept its streams and consumer
# positions in /tmp/nats/jetstream inside the NATS container: recreating
# the container (a changed compose file does) lost every pending event.
# Run this after copying the new docker-compose.yml and nats.conf to the
# server, and before anything recreates NATS (docker compose up, deploy.sh):
#
#   cd /var/www/commerceos && ./move-nats-store.sh
#
# 1. Stops the running services other than NATS, so nothing changes the
#    store while it is copied, and notes every stream's messages and every
#    consumer's position.
# 2. Stops NATS (the container, and the store in it, stay) and copies the
#    store out of it into nats-store-backup-<time>/ next to this script.
# 3. Puts the copy on the volume, starts NATS with the new nats.conf, and
#    compares the streams and positions with the ones from step 1.
# 4. Same: starts the services it stopped. Different: leaves them stopped
#    and says so; the backup keeps the old store.
#
# Nothing to do when NATS already stores on the volume. Safe to run again.
# Exit codes: 0 moved or nothing to move, 1 failed, 2 setup.
set -euo pipefail

NATS_BOX=${NATS_BOX:-natsio/nats-box:0.20.2}
STORE=/data/jetstream

main() {
	local dir
	dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
	cd "$dir"
	if ! grep -Eq '^[[:space:]]*store_dir:[[:space:]]*/data[[:space:]]*$' nats.conf 2>/dev/null; then
		echo "move-nats-store: $dir/nats.conf does not set store_dir: /data; copy the new deploy files first" >&2
		return 2
	fi

	local current
	if ! current=$(store_dir); then
		echo "move-nats-store: NATS is not running here (docker compose ps nats); nothing to read the store from" >&2
		return 2
	fi
	if [[ $current == "$STORE" ]]; then
		log "NATS already stores on the volume ($STORE); nothing to move"
		return 0
	fi
	log "NATS stores in $current, inside its container; moving it to the volume"

	local running=()
	mapfile -t running < <(docker compose ps --services --status running | grep -vx nats || true)
	if ((${#running[@]})); then
		log "stopping ${running[*]}"
		docker compose stop "${running[@]}"
	fi

	local before
	before=$(positions)
	log "before: $(summary <<<"$before")"

	local container backup
	container=$(docker compose ps -q nats)
	backup=$dir/nats-store-backup-$(date -u +%Y%m%dT%H%M%SZ)
	log "stopping NATS"
	docker compose stop nats
	log "copying $current out of the container to $backup"
	docker cp "$container:$current" "$backup"

	log "putting it on the volume"
	# The nats service's own volume (nats_data at /data), in a one-off
	# container of its image; refuses a store that is already there.
	docker compose run --rm --no-deps -v "$backup:/from:ro" --entrypoint sh nats -c \
		"if [ -n \"\$(ls -A $STORE 2>/dev/null)\" ]; then echo '$STORE on the volume is not empty' >&2; exit 1; fi
		mkdir -p $STORE && cp -a /from/. $STORE/"

	log "starting NATS on the volume"
	docker compose up -d --no-deps --force-recreate --wait --wait-timeout 120 nats
	local after moved
	moved=$(store_dir)
	after=$(positions)
	log "after:  $(summary <<<"$after")"

	if [[ $moved != "$STORE" || $after != "$before" ]]; then
		log "FAILED: NATS stores in $moved, or its streams/positions differ from before"
		diff <(jq_box . <<<"$before") <(jq_box . <<<"$after") || true
		log "${running[*]:-no services} left stopped; the old store is in $backup"
		return 1
	fi
	if ((${#running[@]})); then
		log "starting ${running[*]}"
		docker compose start "${running[@]}"
	fi
	log "done: NATS stores on the volume, nothing lost; keep $backup until you are sure, then delete it"
}

jsz() {
	docker compose exec -T nats wget -qO- "http://localhost:8222/jsz$1"
}

# store_dir: where the running NATS keeps its JetStream store.
store_dir() {
	local out
	out=$(jsz "" 2>/dev/null) || return 1
	jq_box -r '.config.store_dir' <<<"$out"
}

# positions: every stream with its message count and last sequence, and
# each consumer's delivered and acknowledged positions, sorted.
positions() {
	jsz "?accounts=true&streams=true&consumers=true" | jq_box -c '
		[.account_details[]?.stream_detail[]? | {
			stream: .name, messages: .state.messages, last: .state.last_seq,
			consumers: ([.consumer_detail[]? | {name, delivered: .delivered.stream_seq, acked: .ack_floor.stream_seq}] | sort_by(.name))
		}] | sort_by(.stream)'
}

summary() {
	jq_box -r '"\(length) streams, \(map(.messages) | add // 0) messages, \(map(.consumers | length) | add // 0) consumers"'
}

jq_box() { docker run --rm -i "$NATS_BOX" jq "$@"; }

log() { echo "$(date -u +%FT%TZ) move-nats-store: $*"; }

main "$@"
