#!/bin/sh
# Rewrites php-versions.txt to the newest patch of each PHP minor on the latest serversideup/php release,
# pinned by digest. Keeps the minors and their order (the first line stays the default).
# Usage: php/stack/update-php-versions.sh [serversideup-release]     (default: latest GitHub release, e.g. v5.2.2)
set -eu
cd "$(dirname "$0")"
release=${1:-$(curl -fsS https://api.github.com/repos/serversideup/docker-php/releases/latest | jq -r .tag_name)}
hub=https://hub.docker.com/v2/repositories/serversideup/php/tags

# pin <minor> <variant>: serversideup/php:<patch>-<variant>-alpine-<release>@<digest> for the newest patch.
pin() {
    digest=$(curl -fsS "$hub/$1-$2-alpine-$release" | jq -r .digest)
    for page in 1 2 3 4 5; do
        tag=$(curl -fsS "$hub?page_size=100&page=$page&name=$1.&ordering=last_updated" \
            | jq -r --arg s "-$2-alpine-$release" --arg d "$digest" --arg m "$1." \
                '[.results[] | select((.name | startswith($m)) and (.name | endswith($s)) and .digest == $d) | .name] | first // empty')
        if [ -n "$tag" ]; then
            echo "serversideup/php:$tag@$digest"
            return
        fi
    done
    echo "update-php-versions.sh: no patch tag of $1-$2-alpine-$release has digest $digest" >&2
    exit 1
}

out=$(mktemp)
trap 'rm -f "$out"' EXIT
while IFS= read -r line; do
    case $line in
        '#'*|'') echo "$line" ;;
        *) minor=${line%% *}; echo "$minor $(pin "$minor" cli) $(pin "$minor" frankenphp)" ;;
    esac
done < php-versions.txt > "$out"
cp "$out" php-versions.txt
echo "php-versions.txt on serversideup/php $release:"
awk '!/^#/ && NF {split($2, a, ":"); split(a[2], b, "-"); print "  " $1 " -> " b[1]}' php-versions.txt
