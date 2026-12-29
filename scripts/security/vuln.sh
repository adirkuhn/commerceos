#!/usr/bin/env bash
# make vuln: known vulnerabilities in the dependencies. govulncheck on the
# backend (with the toolchain go.mod names, so the standard library is the
# one built with) and npm audit on each web project's production
# dependencies.
needs=(govulncheck)
. "$(dirname "$0")/common.sh"
status=0
(cd "$root/backend" && GOTOOLCHAIN=auto "$tools/govulncheck" -format json ./... > "$reports/govulncheck.json")
check govulncheck "$reports/govulncheck.json" || status=1
for p in frontend storefront docs-site; do
  # npm audit exits 1 when it finds anything; check.py decides.
  (cd "$root/$p" && npm audit --omit=dev --json > "$reports/npm-audit-$p.json") || true
  check npm-audit "$reports/npm-audit-$p.json" --project "$p" || status=1
done
exit $status
