#!/bin/sh
# Install checksum-verified release tools on the Linux release runner.
set -eu

destination=$1
case $(uname -m) in
	x86_64) arch=amd64 goreleaser_arch=x86_64 ;;
	aarch64) arch=arm64 goreleaser_arch=arm64 ;;
	*) echo "unsupported release runner architecture" >&2; exit 1 ;;
esac

mkdir -p "$destination"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
cd "$scratch"

download() {
	base=$1
	asset=$2
	checksums=$3
	curl --fail --location --retry 3 --progress-bar -O "$base/$asset" -O "$base/$checksums"
	awk -v asset="$asset" '$2 == asset || $2 == "*" asset' "$checksums" | sha256sum --check -
}

download https://github.com/goreleaser/goreleaser/releases/download/v2.13.3 "goreleaser_Linux_$goreleaser_arch.tar.gz" checksums.txt
tar -xzf "goreleaser_Linux_$goreleaser_arch.tar.gz" goreleaser
install -m 0755 goreleaser "$destination/goreleaser"

syft=1.40.1
download "https://github.com/anchore/syft/releases/download/v$syft" "syft_${syft}_linux_$arch.tar.gz" "syft_${syft}_checksums.txt"
tar -xzf "syft_${syft}_linux_$arch.tar.gz" syft
install -m 0755 syft "$destination/syft"

download https://github.com/sigstore/cosign/releases/download/v3.0.5 "cosign-linux-$arch" cosign_checksums.txt
install -m 0755 "cosign-linux-$arch" "$destination/cosign"
