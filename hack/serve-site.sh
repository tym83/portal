#!/usr/bin/env bash
# Builds the portal and serves a face with the neutral look and an invented
# guest (hack/demo), for the site check: hack/serve-site.sh <face> <port>. The container of the check has no
# Go, so it is fetched there, pinned by its checksum.
set -euo pipefail
cd "$(dirname "$0")/.."
face=$1 port=$2

if ! command -v go >/dev/null; then
  version=1.27.1
  sum=63d339f0da5ab53635a56f2490a7984dfe12dfcff22ad749f63edaf590168445
  dir=$(mktemp -d)
  curl -fsSL "https://go.dev/dl/go$version.linux-amd64.tar.gz" -o "$dir/go.tar.gz"
  echo "$sum  $dir/go.tar.gz" | sha256sum --check --quiet
  tar -xzf "$dir/go.tar.gz" -C "$dir"
  export PATH="$dir/go/bin:$PATH"
fi
# Newer Node images come without corepack; the version is the one that
# web/package.json pins.
if command -v corepack >/dev/null; then
  corepack enable
elif ! command -v pnpm >/dev/null; then
  pin=$(node -p 'require("./web/package.json").packageManager.split("+")[0]')
  npm install --global --ignore-scripts "$pin"
fi
(cd web && pnpm install --frozen-lockfile && pnpm build)
CGO_ENABLED=0 go build -o portal ./cmd/portal
exec go run ./hack/demo --face="$face" --listen="127.0.0.1:$port" --program=./portal
