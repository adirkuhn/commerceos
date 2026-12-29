#!/usr/bin/env bash
# make image-scan: Trivy over the Dockerfiles (misconfigurations) and over
# built images (vulnerabilities with a fix available). Images are the
# arguments, else IMAGES, else the commerceos-*:ci images CI builds, those
# of them that exist here: this script never builds one. SKIP_CONFIG=1
# scans the images only.
needs=(trivy)
. "$(dirname "$0")/common.sh"
export TRIVY_CACHE_DIR="${TRIVY_CACHE_DIR:-$HOME/.cache/trivy}"
status=0
if [ -z "${SKIP_CONFIG:-}" ]; then
  "$tools/trivy" config --quiet --skip-dirs "**/node_modules" --skip-dirs "**/.claude" --skip-dirs .tools \
    --format json -o "$reports/trivy-config.json" "$root"
  check trivy "$reports/trivy-config.json" || status=1
fi

images=("$@")
if [ ${#images[@]} -eq 0 ] && [ -n "${IMAGES:-}" ]; then read -r -a images <<<"$IMAGES"; fi
if [ ${#images[@]} -eq 0 ]; then
  for i in backend frontend storefront ocrd ocr-rapid; do
    if docker image inspect "commerceos-$i:ci" >/dev/null 2>&1; then images+=("commerceos-$i:ci"); fi
  done
fi
if [ ${#images[@]} -eq 0 ]; then
  echo "image-scan: no image to scan (build one, or name it: make image-scan IMAGES=\"name:tag ...\")"
fi
for img in "${images[@]}"; do
  out="$reports/trivy-image-$(echo "$img" | tr '/:' '__').json"
  "$tools/trivy" image --quiet --scanners vuln --format json -o "$out" "$img"
  check trivy "$out" || status=1
done
exit $status
