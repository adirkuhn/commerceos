#!/usr/bin/env bash
# Tests the createbuckets command of both compose files with a fake `mc` on
# PATH: the media bucket may be read by anyone, one object at a time, but
# never listed (MinIO's "download" preset also allows s3:ListBucket); the
# private documents bucket is created and given no anonymous access at all.
# Usage: deploy/prod/bucket_policy_test.sh
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
fail=0
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
check() { if [[ "$2" == "$3" ]]; then echo "ok   $1"; else echo "FAIL $1: expected '$2' got '$3'"; fail=1; fi; }

mkdir "$T/bin"
cat >"$T/bin/mc" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$CALLS"
# Keep a copy of every policy file mc is given.
if [[ "$1 $2" == "anonymous set-json" ]]; then cp "$3" "$KEEP_POLICY"; fi
exit 0
FAKE
chmod +x "$T/bin/mc"

# createbuckets' command: the block scalar under `command: - |`, dedented,
# with compose's $$ escape undone.
script_of() {
	awk '
		/^  createbuckets:/ { on = 1; next }
		on && /^  [a-z]/ { exit }
		on && /^      - \|$/ { body = 1; next }
		body && /^        / { print substr($0, 9); next }
		body && /^[[:space:]]*$/ { print ""; next }
		body { exit }
	' "$1" | sed -e 's/\$\$/$/g'
}

for compose in "$ROOT/docker-compose.yml" "$HERE/docker-compose.yml"; do
	name=${compose#"$ROOT"/}
	: >"$T/calls"
	rm -f "$T/policy"
	script=$(script_of "$compose")
	if [[ -z "$script" ]]; then
		echo "FAIL $name: no createbuckets command found"
		fail=1
		continue
	fi
	CALLS=$T/calls KEEP_POLICY=$T/policy PATH="$T/bin:$PATH" \
		S3_ENDPOINT=minio:9000 S3_ACCESS_KEY_ID=k S3_SECRET_ACCESS_KEY=s S3_BUCKET=product-media \
		S3_PRIVATE_BUCKET=commerceos-documents S3_USE_SSL=false \
		sh -c "$script"
	check "$name: exits 0" 0 $?
	check "$name: never uses a download or public preset" "" "$(grep -E 'anonymous set (download|public|upload)' "$T/calls")"
	check "$name: sets a policy on the media bucket" "anonymous set-json" "$(grep 'target/product-media' "$T/calls" | grep -oE 'anonymous set-json' | head -1)"
	actions=$(tr -d ' \n' <"$T/policy" 2>/dev/null | grep -oE '"Action":\[[^]]*\]')
	check "$name: media policy allows only s3:GetObject" '"Action":["s3:GetObject"]' "$actions"
	check "$name: media policy covers objects, not the bucket" '"Resource":["arn:aws:s3:::product-media/*"]' "$(tr -d ' \n' <"$T/policy" 2>/dev/null | grep -oE '"Resource":\[[^]]*\]')"
	check "$name: creates the private bucket" "mb -p target/commerceos-documents" "$(grep -oE 'mb -p target/commerceos-documents' "$T/calls")"
	private=$(grep 'target/commerceos-documents' "$T/calls" | grep anonymous)
	check "$name: private bucket gets no anonymous access" "anonymous set none target/commerceos-documents" "$private"
done

exit $fail
