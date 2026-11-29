#!/bin/sh
# Creates and pushes the multi-arch velyr-php builder of one PHP version from stack images already in the registry.
# Usage: php/stack/builder.sh <prefix> <php-minor>     (e.g. ghcr.io/velyrlabs 8.5)
# Env: VELYR_TAG (default latest); REGISTRY_USER/REGISTRY_TOKEN for the registry (default: the gh CLI login)
set -eu
cd "$(dirname "$0")/.."
prefix=${1:?usage: builder.sh <prefix> <php-minor>}
php=${2:?usage: builder.sh <prefix> <php-minor>}
grep -q "^$php " stack/php-versions.txt || { echo "builder.sh: PHP $php is not in php-versions.txt" >&2; exit 1; }
tag=${VELYR_TAG:-latest}-php$php
image="$prefix/velyr-php-builder:$tag"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp" builder.publish.toml' EXIT
sed -E "s#\"velyr-poc/([a-z-]+)\"#\"$prefix/\\1:$tag\"#" builder.toml > builder.publish.toml
user=${REGISTRY_USER:-$(gh api user --jq .login)}
token=${REGISTRY_TOKEN:-$(gh auth token)}
printf '{"auths":{"%s":{"auth":"%s"}}}' "${prefix%%/*}" "$(printf '%s:%s' "$user" "$token" | base64 | tr -d '\n')" > "$tmp/config.json"

# pack builds on the build image without copying its layers into the builder repository, and GHCR rejects the
# manifest (MANIFEST_BLOB_UNKNOWN). Copying the build image there first puts every base layer in place.
DOCKER_CONFIG=$tmp docker buildx imagetools create -t "$prefix/velyr-php-builder:base-$tag" "$prefix/velyr-php-build:$tag"

# One builder per arch, then an index: a single multi-target `pack builder create --publish` fails on GHCR
# with MANIFEST_BLOB_UNKNOWN (pack 0.40.11).
for arch in amd64 arm64; do
    docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v "$PWD:/w" -w /w -v "$tmp:/cfg:ro" \
        -e DOCKER_CONFIG=/cfg -e DOCKER_API_VERSION=1.44 buildpacksio/pack:0.40.11 \
        builder create "$image-$arch" --config builder.publish.toml --publish --target "linux/$arch"
done
DOCKER_CONFIG=$tmp docker buildx imagetools create -t "$image" "$image-amd64" "$image-arm64"
if [ "$php" = "$(awk '!/^#/ && NF {print $1; exit}' stack/php-versions.txt)" ]; then
    DOCKER_CONFIG=$tmp docker buildx imagetools create -t "$prefix/velyr-php-builder:${VELYR_TAG:-latest}" "$image"
fi
