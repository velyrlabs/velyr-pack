# Releasing

For maintainers. A release publishes, for one tag:

- `velyr-pack` binaries for linux and darwin, amd64 and arm64, with `SHA256SUMS`, on GitHub Releases;
- the velyr-php images (`velyr-php-build`, `velyr-php-run`, `velyr-php-run-media`) and the builder
  (`velyr-php-builder`), for every PHP version in `php/stack/php-versions.txt`, on `ghcr.io/velyrlabs`.

## Cut a release

1. Move the `## Unreleased` entries of [`CHANGELOG.md`](../CHANGELOG.md) under the new version and date.
2. Update the version mentioned in the README and the docs, if it changed.
3. Commit (`chore: release 0.1.0-alpha.5`), tag and push:

   ```console
   $ git tag v0.1.0-alpha.5
   $ git push origin main v0.1.0-alpha.5
   ```

The [release workflow](../.github/workflows/release.yml) runs on every `v*` tag:

| Job | What it does |
| --- | ------------ |
| `versions` | Reads the PHP minors from `php-versions.txt`. |
| `images` | One job per PHP minor: `php/stack/build.sh ghcr.io/velyrlabs --push` builds the stack images for linux/amd64 and linux/arm64 (arm64 under QEMU, up to two hours) and creates the builder. |
| `cli` | Builds the binaries with `-X main.version=<tag>` and creates the GitHub release, marked as a pre-release when the tag has a `-`. |

## Tags

For a tag `v0.1.0-alpha.5` and the PHP minors `8.5 8.4 8.3` (the first line of `php-versions.txt` is the
default):

| Image | Tags |
| ----- | ---- |
| stack images | `v0.1.0-alpha.5-php8.5`, `v0.1.0-alpha.5-php8.4`, `v0.1.0-alpha.5-php8.3`, and `v0.1.0-alpha.5` for the default |
| builder | the same, plus `-amd64`/`-arm64` per-arch builders and `base-<tag>-php<minor>` |

Tags are never moved. A broken release is fixed by a new one.

## Rebuild an existing tag

The workflow can run by hand (Actions, Release, Run workflow) for a tag that already exists:

- `tag`: the existing tag, like `v0.1.0-alpha.4`;
- `builder_only`: recreate only the builders from the stack images already pushed, without rebuilding PHP.

The manual run does not create a GitHub release or binaries.

Rebuilding a tag replaces the images under it. Do it only to repair a release whose publish failed, never to
change what a tag contains.

## Why the builder is published in two steps

`pack builder create --publish` with several targets fails on GHCR with `MANIFEST_BLOB_UNKNOWN` (pack 0.40.11),
because pack builds on the build image without copying its layers into the builder repository. `builder.sh`
works around it:

1. copies the build image into the builder repository as `base-<tag>-php<minor>`, so every base layer exists
   there;
2. creates one builder per arch (`-amd64`, `-arm64`);
3. joins them into one multi-arch tag with `docker buildx imagetools create`.

## PHP base updates

[`update-php.yml`](../.github/workflows/update-php.yml) runs every Monday at 06:00 UTC and on demand. It runs
`php/stack/update-php-versions.sh`, which pins each PHP minor to the newest patch of the latest serversideup/php
release, by digest. When a pin changes, it opens (or updates) the `update-php-bases` pull request and dispatches
CI on it, since pushes made with `GITHUB_TOKEN` do not trigger workflows.

Merging the pull request does not publish anything. The next release does.

To add or drop a PHP minor, edit `php-versions.txt` (the first line is the default) and the CI matrix in
[`ci.yml`](../.github/workflows/ci.yml), which is kept in sync by hand.

## CI

[`ci.yml`](../.github/workflows/ci.yml) runs on pushes to `main` and on pull requests:

- `cli`: `go vet`, `go test`, and `compose -check` on `examples/laravel`, so the example stays in step with the
  renderer;
- `scripts`: `shellcheck` on the buildpack and stack scripts;
- `stack`: builds the stack images for linux/amd64, one job per PHP minor, without pushing.
