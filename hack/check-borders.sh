#!/usr/bin/env bash
# Proves that the linter keeps the borders of .golangci.yml: it writes a
# package with each forbidden import, and one with an allowed import, and
# checks the linter's verdicts.
set -euo pipefail
cd "$(dirname "$0")/.."

probe=zz_border_probe
trap 'rm -rf internal/public/'"$probe"' internal/intake/'"$probe"' internal/store/'"$probe" EXIT

self=github.com/tym83/portal/internal
platform=github.com/aenix-io/aemarket/pkg
failed=0

expect() { # refused|allowed, directory, import
  local dir=$2/$probe out verdict
  mkdir -p "$dir"
  printf '// Package probe is written by hack/check-borders.sh.\npackage probe\n\nimport _ "%s"\n' "$3" >"$dir/probe.go"
  if out=$(golangci-lint run --enable-only depguard "./$dir/..." 2>&1); then
    verdict=allowed
  elif grep -qF "import '$3' is not allowed" <<<"$out"; then
    verdict=refused
  else
    verdict="not checked: $out"
  fi
  if [ "$verdict" = "$1" ]; then
    echo "ok: $3 in $2 is $1"
  else
    echo "FAIL: $3 in $2 must be $1, it is $verdict"
    failed=1
  fi
}

expect refused internal/public database/sql
expect refused internal/public modernc.org/sqlite
expect refused internal/public os
expect refused internal/public "$self/intake"
expect refused internal/public "$self/keys"
expect refused internal/public "$platform/sales"
expect refused internal/intake database/sql
expect refused internal/store "$platform/sales"
expect allowed internal/store database/sql
expect allowed internal/public "$self/store"
expect allowed internal/public "$platform/platform/brand"
exit "$failed"
