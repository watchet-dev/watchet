#!/bin/sh
# Build the release agents into dist/release/, then render install-agent.sh, install-hub.sh and SHA256SUMS next to them
# (docs/spec/impl/stage-8, S8-BLD-1).
set -eu

go_cmd=$1
ldflags=$2
version=$3
out=dist/release
mkdir -p "$out"
for arch in amd64 arm64 armv7; do
	echo "Building linux/$arch agent" >&2
	goarch=$arch
	if [ "$arch" = armv7 ]; then
		goarch=arm
	fi
	CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" GOARM=7 "$go_cmd" build -trimpath -buildvcs=false -ldflags "$ldflags" \
		-o "$out/watchet-agent-$arch" ./cmd/agent
done
"$go_cmd" run ./tools/release assets "$version" "$out"
