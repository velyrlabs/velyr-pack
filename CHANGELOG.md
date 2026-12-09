# Changelog

All notable changes to velyr-pack are listed here. Versions follow [Semantic Versioning](https://semver.org);
until 1.0, minor versions can break the manifest format.

## Unreleased

### Added

- `velyr-pack build`: detects a Go app (and a JS front embedded with `//go:embed`) and builds it with BuildKit cache
  mounts into a distroless image that also exposes the binary at `/cnb/process/<name>`.
- `velyr-pack build` detects Node apps in a pnpm workspace (Next.js standalone, or a `start` script, installing only the
  Chromium headless shell when the package uses Playwright, and only the target's workspace dependencies). New repeatable flags `-build-arg KEY=VALUE` and `-env KEY=VALUE`, Node only.
- Documentation: getting started, concepts, runtime configuration, recipes, CI/CD, troubleshooting and releasing
  guides; the velyr.toml, CLI, rollout and velyr-php references now cover defaults, formats and generated output.

## 0.1.0-alpha.4 - 2026-11-29

### Changed

- The plain `<version>` tag of the velyr-php images and builder is now PHP 8.5, the newest version. Use
  `<version>-php8.4` to stay on PHP 8.4.

## 0.1.0-alpha.3 - 2026-11-29

### Added

- velyr-php for PHP 8.3, 8.4 and 8.5 on serversideup/php: images and builders tagged `<version>-php<minor>`. The
  plain `<version>` tag stays PHP 8.4.
- Bases pinned to the newest PHP patches of serversideup/php v5.2.2, kept current by a weekly update pull request.

## 0.1.0-alpha.2 - 2026-11-29

### Fixed

- Release: the velyr-php builder failed to publish to GHCR with `MANIFEST_BLOB_UNKNOWN`. The builder is now created
  per arch and joined into one multi-arch tag, after copying the build image into the builder repository.

### Added

- Release workflow can be run by hand for an existing tag, rebuilding everything or only the builder.

## 0.1.0-alpha.1 - 2026-11-29

### Added

- `velyr.toml` manifest: processes, environments and services, validated before use.
- `velyr-pack compose`: writes an environment's Swarm services between `# velyr:begin` and `# velyr:end`, with
  `-check` for CI.
- `velyr-pack orbital`: autoscaler entries for services with `scale`.
- `velyr-pack launch`: CNB `launch.toml` from the manifest, used by the builders.
- Rollout policy: start-first behind a healthcheck for web processes, stop-first for workers, `init: true` for
  every service.
- velyr-php builder for Laravel Octane on FrankenPHP: build image, slim and media run images, linux/amd64 and
  linux/arm64.
