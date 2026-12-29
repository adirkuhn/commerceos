#!/usr/bin/env bash
# make sast: gosec over the backend. Exceptions are a `#nosec <rule> --
# reason` on the line, or an entry of security/allowlist.json.
needs=(gosec)
. "$(dirname "$0")/common.sh"
# gosec exits 1 when it finds anything; check.py decides.
(cd "$root/backend" && GOTOOLCHAIN=auto "$tools/gosec" -quiet -fmt json -out "$reports/gosec.json" -exclude-generated ./...) || true
check gosec "$reports/gosec.json"
