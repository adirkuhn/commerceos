#!/usr/bin/env bash
# Checks both compose files keep the local driver's files on volumes the
# backend and the scheduler share: what one saves (an upload, a private
# document) the other must be able to read, and a restart keeps them.
# Usage: deploy/prod/storage_volumes_test.sh
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
fail=0
check() { if [[ "$2" == "$3" ]]; then echo "ok   $1"; else echo "FAIL $1: expected '$2' got '$3'"; fail=1; fi; }

# service_block <compose> <service>: the service's lines, up to the next service.
service_block() {
	awk -v svc="  $2:" '
		$0 == svc { on = 1; next }
		on && /^  [a-z]/ { exit }
		on && /^[a-z]/ { exit }
		on { print }
	' "$1"
}

for compose in "$ROOT/docker-compose.yml" "$HERE/docker-compose.yml"; do
	name=${compose#"$ROOT"/}
	for svc in backend scheduler; do
		block=$(service_block "$compose" "$svc")
		check "$name $svc: public uploads on a volume" "1" "$(grep -c -- '- media_uploads:/data/uploads$' <<<"$block")"
		check "$name $svc: private dir set" "1" "$(grep -c 'MEDIA_PRIVATE_DIR: /data/uploads-private$' <<<"$block")"
		check "$name $svc: private files on a volume" "1" "$(grep -c -- '- media_private:/data/uploads-private$' <<<"$block")"
	done
	check "$name: media_private volume declared" "1" "$(grep -c '^  media_private:' "$compose")"
done

exit $fail
