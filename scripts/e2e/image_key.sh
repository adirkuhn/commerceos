#!/usr/bin/env bash
# The e2e stack image's cache key: a hash of the files the image is built
# from, so an image is built again only when one of them changes. Empty
# for the backend, which changes with almost every pull request: it is
# built on every run. Content hashes from git (the blobs of the checkout),
# so a key is the same on every runner.
set -euo pipefail

image="${1:?usage: image_key.sh <image>}"
case "$image" in
  # cmd/ocrd imports nothing else of the backend (go list -deps).
  ocrd) inputs=(backend/Dockerfile.ocrd backend/go.mod backend/go.sum backend/cmd/ocrd) ;;
  ocr-rapid) inputs=(ocr-rapid) ;;
  backend) exit 0 ;;
  *) echo "image_key.sh: unknown image $image" >&2; exit 1 ;;
esac

cd "$(git rev-parse --show-toplevel)"
files="$(git ls-files -s -- "${inputs[@]}")"
[ -n "$files" ] || { echo "image_key.sh: no files for $image" >&2; exit 1; }
echo "e2e-image-$image-$(printf '%s\n' "$files" | sha256sum | cut -c1-16)"
