#!/usr/bin/env bash
# Builds everything a CLI release publishes into dist/release: one binary for each
# system and SHA256SUMS. The install scripts and "agentbox upgrade" in every
# installed version look for exactly these names.
set -euo pipefail
cd "$(dirname "$0")/../.."

releases_url="${RELEASES_URL:-https://github.com/amxv/agentbox/releases}"
targets=(darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64)

rm -rf dist/release
mkdir -p dist/release
for target in "${targets[@]}"; do
  system="${target%/*}"
  name="agentbox_${system}_${target#*/}"
  if [[ "$system" == windows ]]; then name="$name.exe"; fi
  echo "Building $name"
  CGO_ENABLED=0 GOOS="$system" GOARCH="${target#*/}" go build -trimpath \
    -ldflags "-s -w -X agentbox/internal/agentbox/version.ReleasesURL=$releases_url" \
    -o "dist/release/$name" ./cmd/agentbox
done

cd dist/release
if command -v sha256sum >/dev/null; then sha256sum agentbox_* >SHA256SUMS; else shasum -a 256 agentbox_* >SHA256SUMS; fi
echo "Built agentbox $(cd ../.. && go run ./cmd/agentbox --version) for $releases_url"
