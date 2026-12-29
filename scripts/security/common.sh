# Shared by the security check scripts (#348): paths, the pinned tools and
# the report folder. Sourced, not run: set needs to the tools to install
# first.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
tools="$root/.tools/bin"
reports="$root/.security-reports"
mkdir -p "$reports"
"$root/scripts/security/install-tools.sh" "${needs[@]}"
check() { python3 "$root/scripts/security/check.py" "$@"; }
