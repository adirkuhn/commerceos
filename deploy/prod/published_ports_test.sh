#!/usr/bin/env bash
# Checks no production service publishes a port on the host: Traefik (run
# outside this compose) reaches the web services over the shared network,
# and NATS, Postgres, MinIO and the rest must only be reachable from the
# other containers. A published port is open to the internet (Docker's
# rules bypass ufw), and NATS has no auth on its own. In the dev compose
# a port may be published, but only on 127.0.0.1.
# Usage: deploy/prod/published_ports_test.sh
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
fail=0

# ports_of <compose>: every "- ..." entry under a service's ports:, with
# its service.
ports_of() {
	awk '
		/^  [a-z][a-z0-9_-]*:$/ { svc = substr($1, 1, length($1) - 1) }
		/^    [a-z_]+:/ { inports = ($1 == "ports:") ; next }
		inports && /^      - / { sub(/^      - /, ""); gsub(/"/, ""); print svc " " $0 }
	' "$1"
}

prod=$(ports_of "$HERE/docker-compose.yml")
if [[ -z "$prod" ]]; then
	echo "ok   deploy/prod/docker-compose.yml: no published ports"
else
	while read -r svc port; do echo "FAIL deploy/prod/docker-compose.yml: $svc publishes $port"; done <<<"$prod"
	fail=1
fi

while read -r svc port; do
	[[ -z "$svc" ]] && continue
	if [[ "$port" == 127.0.0.1:* ]]; then
		echo "ok   docker-compose.yml: $svc $port on localhost only"
	else
		echo "FAIL docker-compose.yml: $svc publishes $port on every interface (use 127.0.0.1:$port)"
		fail=1
	fi
done <<<"$(ports_of "$ROOT/docker-compose.yml")"

exit $fail
