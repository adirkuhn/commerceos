#!/usr/bin/env bash
# Checks that a locally loaded CommerceOS image is built for the given
# platform and that its programs actually run there (each prints its own
# output, not "exec format error"). A foreign platform needs QEMU binfmt
# (docker/setup-qemu-action in CI).
# Usage: scripts/check-image-platform.sh backend|frontend|storefront|ocrd|ocr-rapid <image:tag> linux/arm64
set -u
NAME=$1
IMAGE=$2
PLATFORM=$3
fail=0
check() { if [[ "$3" == *"$2"* ]]; then echo "ok   $1"; else echo "FAIL $1: expected '$2' in '$3'"; fail=1; fi; }
# run prints the program's first 3 lines -- check exact paths, not listings.
run() { docker run --rm --pull never --platform "$PLATFORM" --entrypoint "$1" "$IMAGE" "${@:2}" 2>&1 | head -3; }

check "$NAME image platform" "$PLATFORM" "$(docker image inspect "$IMAGE" --format '{{.Os}}/{{.Architecture}}' 2>&1)"
case $NAME in
backend)
	for bin in /api /relay /scheduler /webhook-processor /webhook-forwarder; do
		check "$bin runs" "required env var" "$(run "$bin")"
	done
	check "goose runs"       "goose version" "$(run /goose --version)"
	check "psql runs"        "psql (PostgreSQL)" "$(run psql --version)"
	check "has migrations"   "/migrations/001_outbox.sql" "$(run ls /migrations/001_outbox.sql)"
	;;
frontend)
	check "nginx config ok"  "successful" "$(run nginx -t)"
	check "writes config at start" "/docker-entrypoint.d/40-commerceos-config.sh" "$(run ls /docker-entrypoint.d/40-commerceos-config.sh)"
	;;
storefront)
	check "node runs"        "v24" "$(run node --version)"
	check "has SSR bundle"   "/app/dist/server" "$(run ls -d /app/dist/server)"
	;;
ocrd)
	check "ocrd runs"        "-healthcheck" "$(run /usr/local/bin/ocrd -h)"
	check "tesseract runs"   "tesseract" "$(run tesseract --version)"
	check "has Portuguese"   "por.traineddata" "$(run ls /usr/share/tesseract-ocr/5/tessdata/por.traineddata)"
	check "poppler runs"     "pdftotext version" "$(run pdftotext -v)"
	;;
ocr-rapid)
	check "has models"       "/models/latin_PP-OCRv5_rec_mobile.onnx" "$(run ls /models/latin_PP-OCRv5_rec_mobile.onnx)"
	check "python runs"      "Python 3.13" "$(run python --version)"
	;;
*)
	echo "unknown image $NAME" >&2
	exit 2
	;;
esac
exit $fail
