#!/usr/bin/env bash
# Tests for scripts/privacy-check.sh. Uses made-up terms only.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fails=0

expect() { # expect <0|1> <name> <args...>
  local want="$1" name="$2"; shift 2
  set +e; out="$("$here/privacy-check.sh" "$@" 2>&1)"; got=$?; set -e
  if [ "$got" != "$want" ]; then echo "FAIL $name: exit $got, want $want"; echo "$out"; fails=$((fails + 1)); else echo "ok   $name"; fi
}

# A denylist and allowlist of made-up values.
export PRIVACY_DENYLIST="$tmp/deny.txt" PRIVACY_ALLOWLIST="$tmp/allow.txt"
printf 'salt: test-salt\n' > "$PRIVACY_DENYLIST"
"$here/privacy-check.sh" --hash "Zorblax Quux" >> "$PRIVACY_DENYLIST"
"$here/privacy-check.sh" --hash "Plimbo" >> "$PRIVACY_DENYLIST"
printf '%s\n' NL91ABNA0417164300 ann@gmail.com > "$PRIVACY_ALLOWLIST"

mkdir -p "$tmp/clean" "$tmp/term" "$tmp/accent" "$tmp/iban" "$tmp/mail"
printf 'Example Shop B.V., NL91ABNA0417164300, ann@gmail.com\n' > "$tmp/clean/a.txt"
printf 'line one\nsold by ZORBLAX-quux today\n' > "$tmp/term/a.go"
printf 'const x = "Plímbo"\n' > "$tmp/accent/a.ts"
printf 'iban: GB82 WEST 1234 5698 7654 32\n' > "$tmp/iban/a.md"
printf 'mail me at someone.real@hotmail.com\n' > "$tmp/mail/a.yml"

expect 0 "clean files pass" --root "$tmp/clean"
expect 1 "a denied two-word term fails, whatever its case and separator" --root "$tmp/term"
expect 1 "a denied term fails with accents" --root "$tmp/accent"
expect 1 "a valid IBAN not on the allowlist fails" --root "$tmp/iban"
expect 1 "a free-mail address not on the allowlist fails" --root "$tmp/mail"
case "$("$here/privacy-check.sh" --root "$tmp/term" || true)" in
  *"a.go:2: private term"*) echo "ok   reports file and line" ;;
  *) echo "FAIL reports file and line"; fails=$((fails + 1)) ;;
esac
case "$("$here/privacy-check.sh" --root "$tmp/term" || true)" in
  *orblax*) echo "FAIL never prints the term"; fails=$((fails + 1)) ;;
  *) echo "ok   never prints the term" ;;
esac

# The real lists against the repository's tracked files.
unset PRIVACY_DENYLIST PRIVACY_ALLOWLIST
expect 0 "the repository passes"

[ "$fails" -eq 0 ] || { echo "$fails failure(s)"; exit 1; }
echo "all privacy-check tests passed"
