#!/bin/sh
set -eu

snapshot=$1
artifact=$2
signature=$3

if [ "$snapshot" != true ]; then
	exec cosign sign-blob --yes --bundle "$signature" "$artifact"
fi

# Exercise the signature artifact in dry runs without a publisher identity
# or an entry in the public transparency log.
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export COSIGN_PASSWORD=''
printf '{"mediaType":"application/vnd.dev.sigstore.signingconfig.v0.2+json"}\n' > "$scratch/signing.json"
cosign generate-key-pair --output-key-prefix "$scratch/snapshot"
cosign sign-blob --yes --signing-config "$scratch/signing.json" \
	--key "$scratch/snapshot.key" --bundle "$signature" "$artifact"
