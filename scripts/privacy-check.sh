#!/usr/bin/env bash
# Fails when tracked files contain known private data. See privacy_check.py.
set -euo pipefail
cd "$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
exec python3 -I scripts/privacy_check.py "$@"
