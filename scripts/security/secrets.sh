#!/usr/bin/env bash
# make secrets: gitleaks over every commit of the history, and over what
# could be committed next: changes to tracked files (staged or not) and new
# files git does not ignore. Findings are redacted: no secret reaches the
# log or a report.
needs=(gitleaks)
. "$(dirname "$0")/common.sh"
cd "$root"
leaks() { "$tools/gitleaks" "$@" --no-banner --redact --log-level error -f json || true; } # exits 1 on a leak; check.py decides
status=0

leaks git -r "$reports/gitleaks-history.json" .
check gitleaks "$reports/gitleaks-history.json" || status=1

parts=()
leaks git --pre-commit -r "$reports/.gl-unstaged.json" . && parts+=("$reports/.gl-unstaged.json")
leaks git --pre-commit --staged -r "$reports/.gl-staged.json" . && parts+=("$reports/.gl-staged.json")
n=0
while IFS= read -r -d '' f; do
  n=$((n + 1))
  leaks dir -r "$reports/.gl-new-$n.json" "$f" && parts+=("$reports/.gl-new-$n.json")
done < <(git ls-files --others --exclude-standard -z)
python3 - "$reports/gitleaks-uncommitted.json" "${parts[@]}" <<'PY'
import json, sys
out = []
for p in sys.argv[2:]:
    try:
        out += json.load(open(p)) or []
    except (OSError, ValueError):
        pass
json.dump(out, open(sys.argv[1], "w"))
PY
rm -f "$reports"/.gl-*.json
check gitleaks "$reports/gitleaks-uncommitted.json" || status=1
exit $status
