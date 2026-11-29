# Changelog

All notable changes to velyr-pack are listed here. Versions follow [Semantic Versioning](https://semver.org);
until 1.0, minor versions can break the manifest format.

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
