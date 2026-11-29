#!/bin/sh
# Builds the velyr-php stack for each PHP version in php-versions.txt: the build image (with the velyr-pack CLI)
# and the slim and media run images, tagged <tag>-php<minor>; the default version also gets the plain <tag>.
# Usage:
#   php/stack/build.sh                              velyr-poc/*:latest-php<minor> for the host arch, loaded into docker
#   php/stack/build.sh ghcr.io/velyrlabs --push     linux/amd64 + linux/arm64 images and the builders (builder.sh), pushed
# Env:
#   VELYR_TAG                    image tag (default latest)
#   PHP_VERSIONS                 space-separated minors to build (default: all of php-versions.txt)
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
# tags <image>: -t flags for one PHP version, plus the plain tag for the default version.
tags() {
    printf -- '-t %s:%s-php%s' "$prefix/$1" "$tag" "$php"
    [ "$php" != "$default" ] || printf -- ' -t %s:%s' "$prefix/$1" "$tag"
}

default=$(awk '!/^#/ && NF {print $1; exit}' php-versions.txt)
wanted=${PHP_VERSIONS:-$(awk '!/^#/ && NF {print $1}' php-versions.txt)}
for php in $wanted; do
    line=$(awk -v v="$php" '$1 == v' php-versions.txt)
    [ -n "$line" ] || { echo "build.sh: PHP $php is not in php-versions.txt" >&2; exit 1; }
    cli=$(echo "$line" | awk '{print $2}')
    frankenphp=$(echo "$line" | awk '{print $3}')
    # shellcheck disable=SC2046 # tags prints several -t flags
    build $(tags velyr-php-build) --build-arg BASE_IMAGE="$cli" -f build.Dockerfile
    # shellcheck disable=SC2046
    build $(tags velyr-php-run) --build-arg BASE_IMAGE="$frankenphp" -f run.Dockerfile
    # shellcheck disable=SC2046
    build $(tags velyr-php-run-media) --build-arg BASE_IMAGE="$frankenphp" --build-arg VARIANT=media -f run.Dockerfile
done

[ "$push" = --push ] || exit 0
for php in $wanted; do
    ./builder.sh "$prefix" "$php"
done
