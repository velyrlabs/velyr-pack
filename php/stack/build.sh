#!/bin/sh
# Builds the velyr-php stack (build image with the velyr CLI, slim and media run images).
# Usage:
#   php/stack/build.sh                               velyr-poc/* for the host arch, loaded into docker
#   php/stack/build.sh ghcr.io/lucasbrito-wdt --push linux/amd64 + linux/arm64 images and the builder, pushed
set -eu
cd "$(dirname "$0")"
prefix=${1:-velyr-poc}
push=${2:-}
alpine=3.24.4
platforms=linux/amd64,linux/arm64

for arch in amd64 arm64; do
    (cd ../../ci && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags=-s -o "../php/stack/velyr-linux-$arch" .)
done

build() {
    if [ "$push" = --push ]; then
        docker buildx build --platform "$platforms" --push --build-arg ALPINE_VERSION=$alpine "$@" .
    else
        docker build --build-arg ALPINE_VERSION=$alpine "$@" .
    fi
}
build -t "$prefix/velyr-php-build" -f build.Dockerfile
build -t "$prefix/velyr-php-run" -f run.Dockerfile
build --build-arg VARIANT=media -t "$prefix/velyr-php-run-media" -f run.Dockerfile

[ "$push" = --push ] || exit 0

# Multi-arch builder: pack runs in a container, logged in to the registry through a throwaway docker config.
cd ..
tmp=$(mktemp -d)
trap 'rm -rf "$tmp" builder.publish.toml' EXIT
sed "s#velyr-poc/#$prefix/#" builder.toml > builder.publish.toml
registry=${prefix%%/*}
user=${prefix#*/}
user=${user%%/*}
printf '{"auths":{"%s":{"auth":"%s"}}}' "$registry" "$(printf '%s:%s' "$user" "$(gh auth token)" | base64 | tr -d '\n')" > "$tmp/config.json"
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v "$PWD:/w" -w /w -v "$tmp:/cfg:ro" \
    -e DOCKER_CONFIG=/cfg -e DOCKER_API_VERSION=1.44 buildpacksio/pack:0.40.11 \
    builder create "$prefix/velyr-php-builder" --config builder.publish.toml --publish \
    --target linux/amd64 --target linux/arm64
