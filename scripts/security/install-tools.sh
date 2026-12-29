#!/usr/bin/env bash
# Installs the pinned security scanners into .tools/bin (git-ignored):
# govulncheck, gosec and gitleaks with `go install`, Trivy from its release
# tarball, checked against the release's checksums. Already installed
# versions are kept. With arguments, only those tools.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
# shellcheck source=versions.env
. "$root/scripts/security/versions.env"
bin="$root/.tools/bin"
mkdir -p "$bin"
export GOBIN="$bin"

want() { [ ${#only[@]} -eq 0 ] || [[ " ${only[*]} " == *" $1 "* ]]; }
only=("$@")
stamp() { [ -x "$bin/$1" ] && [ "$(cat "$bin/.$1.version" 2>/dev/null)" = "$2" ]; }
goinstall() { # name, module path, version
  if want "$1" && ! stamp "$1" "$3"; then
    (cd "$root/backend" && go install "$2@$3")
    echo "$3" > "$bin/.$1.version"
  fi
}
goinstall govulncheck golang.org/x/vuln/cmd/govulncheck "$GOVULNCHECK_VERSION"
goinstall gosec github.com/securego/gosec/v2/cmd/gosec "$GOSEC_VERSION"
goinstall gitleaks github.com/zricethezav/gitleaks/v8 "$GITLEAKS_VERSION"

if want trivy && ! stamp trivy "$TRIVY_VERSION"; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  base="https://github.com/aquasecurity/trivy/releases/download/v${TRIVY_VERSION}"
  tarball="trivy_${TRIVY_VERSION}_Linux-64bit.tar.gz"
  curl -fsSL -o "$tmp/$tarball" "$base/$tarball"
  curl -fsSL -o "$tmp/checksums.txt" "$base/trivy_${TRIVY_VERSION}_checksums.txt"
  (cd "$tmp" && grep " ${tarball}\$" checksums.txt | sha256sum -c -)
  tar -xzf "$tmp/$tarball" -C "$tmp" trivy
  install -m 0755 "$tmp/trivy" "$bin/trivy"
  echo "$TRIVY_VERSION" > "$bin/.trivy.version"
fi
