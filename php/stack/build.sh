#!/bin/sh
# Builds the velyr-php stack: the build image (with the velyr-pack CLI) and the slim and media run images.
# Usage:
#   php/stack/build.sh                              velyr-poc/*:latest for the host arch, loaded into docker
#   php/stack/build.sh ghcr.io/velyrlabs --push     linux/amd64 + linux/arm64 images and the builder, pushed
# Env:
#   VELYR_TAG                    image tag (default latest)
#   REGISTRY_USER/REGISTRY_TOKEN registry login for pack when pushing (default: the gh CLI login)
set -eu
cd "$(dirname "$0")"
prefix=${1:-velyr-poc}
push=${2:-}
tag=${VELYR_TAG:-latest}
alpine=3.24.4
platforms=linux/amd64,linux/arm64

for arch in amd64 arm64; do
    (cd ../.. && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags=-s -o "php/stack/velyr-pack-linux-$arch" ./cmd/velyr-pack)
done

build() {
    if [ "$push" = --push ]; then
        docker buildx build --platform "$platforms" --push --build-arg ALPINE_VERSION=$alpine "$@" .
    else
        docker build --build-arg ALPINE_VERSION=$alpine "$@" .
    fi
}
build -t "$prefix/velyr-php-build:$tag" -f build.Dockerfile
build -t "$prefix/velyr-php-run:$tag" -f run.Dockerfile
build --build-arg VARIANT=media -t "$prefix/velyr-php-run-media:$tag" -f run.Dockerfile

[ "$push" = --push ] || exit 0

# Multi-arch builder: pack runs in a container, logged in to the registry through a throwaway docker config.
cd ..
tmp=$(mktemp -d)
trap 'rm -rf "$tmp" builder.publish.toml' EXIT
sed -E "s#\"velyr-poc/([a-z-]+)\"#\"$prefix/\\1:$tag\"#" builder.toml > builder.publish.toml
user=${REGISTRY_USER:-$(gh api user --jq .login)}
token=${REGISTRY_TOKEN:-$(gh auth token)}
printf '{"auths":{"%s":{"auth":"%s"}}}' "${prefix%%/*}" "$(printf '%s:%s' "$user" "$token" | base64 | tr -d '\n')" > "$tmp/config.json"
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -v "$PWD:/w" -w /w -v "$tmp:/cfg:ro" \
    -e DOCKER_CONFIG=/cfg -e DOCKER_API_VERSION=1.44 buildpacksio/pack:0.40.11 \
    builder create "$prefix/velyr-php-builder:$tag" --config builder.publish.toml --publish \
    --target linux/amd64 --target linux/arm64
