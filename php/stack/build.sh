#!/bin/sh
# Builds the velyr-php stack (build image, slim and media run images) and the velyr binary the buildpack runs.
# Usage: php/stack/build.sh [tag-prefix]   (default prefix: velyr-poc)
set -eu
cd "$(dirname "$0")"
prefix=${1:-velyr-poc}
alpine=3.24.4

# Static linux binary for the host architecture (the builder runs on the same arch); override with GOARCH.
(cd ../../ci && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags=-s -o ../php/buildpacks/laravel/bin/velyr .)

docker build --build-arg ALPINE_VERSION=$alpine -t "$prefix/velyr-php-build" -f build.Dockerfile .
docker build --build-arg ALPINE_VERSION=$alpine -t "$prefix/velyr-php-run" -f run.Dockerfile .
docker build --build-arg ALPINE_VERSION=$alpine --build-arg VARIANT=media -t "$prefix/velyr-php-run-media" -f run.Dockerfile .
