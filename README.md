# velyr-pack

Build and deploy for apps on Docker Swarm. You describe your app once in `velyr.toml`; velyr-pack builds the
image with [Cloud Native Buildpacks](https://buildpacks.io) and writes the Swarm services with a rollout policy
that does not drop requests or run two copies of a worker.

> [!WARNING]
> velyr-pack is **alpha** (`v0.1.0-alpha.4`). The manifest format, image names and CLI flags can still change
> between releases. Pin the builder and the CLI to a release tag.

## Why

A Swarm stack file for a real app grows to dozens of services that differ in a command, a replica count and a
memory limit, and every one of them repeats the same healthcheck, update order and restart policy. Each copy is
one more place to get wrong. The image has the same problem: a Dockerfile per app, kept in step with PHP
releases by hand.

velyr-pack moves both into one manifest:

- **One list of processes.** `web`, `worker`, `scheduler`: the image declares each one, and every service runs
  one of them with its own arguments.
- **Generated services, hand-written everything else.** velyr-pack only rewrites the block between
  `# velyr:begin` and `# velyr:end` in your stack file. Networks, volumes, anchors and services you write by
  hand stay byte for byte.
- **The same rollout for every service of a kind.** Web processes start the new task and wait for its
  healthcheck before stopping the old one; workers stop the old task first, so two versions never consume the
  same queue. Every service gets an init process.
- **No Dockerfile.** The `velyr-php` builder turns a Laravel app into an Octane on FrankenPHP image, for PHP 8.3,
  8.4 and 8.5 on linux/amd64 and linux/arm64, with bases pinned by digest and updated weekly.
- **Drift fails CI.** `velyr-pack compose -check` fails when someone edits the generated block by hand.

## How it fits together

```mermaid
flowchart LR
    manifest["velyr.toml<br/>processes + envs"]
    subgraph build ["pack build"]
        builder["velyr-php-builder"] --> image["app image<br/>/cnb/process/web<br/>/cnb/process/worker"]
    end
    subgraph deploy ["velyr-pack compose"]
        stack["stack.yml<br/># velyr:begin ... # velyr:end"]
    end
    manifest --> builder
    manifest --> stack
    image --> swarm["docker stack deploy"]
    stack --> swarm
```

The builder reads `[processes]` to declare the image entrypoints. The CLI reads `[envs]` to write the services
that run them. Both read the same file, so the image and the stack cannot disagree on what a process is.

## A quick look

```toml
# velyr.toml
[processes.web]
command = ["php", "artisan", "octane:start", "--server=frankenphp", "--host=0.0.0.0", "--port=8000"]
health = { path = "/up", port = 8000, start_period = "60s" }

[processes.worker]
command = ["php", "artisan", "queue:work"]

[envs.production]
file = "stack.yml"
image = "cnb"
service_extends = ["*app"]
cpus = "0.5"
memory = "512M"
services = [
  { name = "web", process = "web", replicas = 2, cpus = "2", memory = "1G" },
  { name = "worker", process = "worker", args = ["--queue=default"] },
  { name = "worker-mail", process = "worker", args = ["--queue=mail"] },
]
```

```console
$ pack build ghcr.io/you/shop --builder ghcr.io/velyrlabs/velyr-php-builder:v0.1.0-alpha.4-php8.5
$ velyr-pack compose production          # writes the services into stack.yml
$ docker stack deploy -c stack.yml shop
```

The [getting started guide](docs/getting-started.md) walks through it end to end, and
[`examples/laravel`](examples/laravel) is a complete app layout.

## Install

**CLI.** Each [GitHub release](https://github.com/velyrlabs/velyr-pack/releases) publishes static binaries for
linux and darwin, amd64 and arm64, with a `SHA256SUMS` file:

```console
$ curl -fsSLO https://github.com/velyrlabs/velyr-pack/releases/download/v0.1.0-alpha.4/velyr-pack-linux-amd64
$ curl -fsSLO https://github.com/velyrlabs/velyr-pack/releases/download/v0.1.0-alpha.4/SHA256SUMS
$ sha256sum --ignore-missing -c SHA256SUMS
$ install -m 0755 velyr-pack-linux-amd64 /usr/local/bin/velyr-pack
```

Or build it with Go 1.24 or newer:

```console
$ go install github.com/velyrlabs/velyr-pack/cmd/velyr-pack@v0.1.0-alpha.4
```

**Builder.** Nothing to install besides [`pack`](https://buildpacks.io/docs/for-platform-operators/how-to/integrate-ci/pack/).
The images are on `ghcr.io/velyrlabs`; see [velyr-php](docs/velyr-php.md) for the tags.

## Documentation

| | |
| - | - |
| [Getting started](docs/getting-started.md) | From a Laravel app to a running Swarm stack. |
| [Concepts](docs/concepts.md) | Processes, environments, services, and how the image and the stack connect. |
| [velyr.toml reference](docs/velyr-toml.md) | Every key, its default and how it is validated. |
| [CLI reference](docs/cli.md) | `compose`, `orbital`, `launch`, `build`, `version`. |
| [velyr-php builder](docs/velyr-php.md) | Images, PHP versions, extensions and what the buildpack does. |
| [Runtime configuration](docs/configuration.md) | Environment variables, Swarm configs and secrets. |
| [Rollout policy](docs/rollout.md) | What every generated service contains, and why. |
| [Recipes](docs/recipes.md) | Migrations, config cache, one process for many consumers, and more. |
| [CI/CD](docs/ci.md) | GitHub Actions and GitLab CI pipelines. |
| [Troubleshooting](docs/troubleshooting.md) | Every CLI error, and the build and rollout failures you can hit. |
| [Releasing](docs/releasing.md) | For maintainers: how images, builders and binaries are published. |

The same documentation is published at [velyr.dev/pack](https://velyr.dev/pack).

## Status

| Part | Status |
| ---- | ------ |
| `velyr.toml` and `velyr-pack compose` | Used in production. The format can still change before 1.0. |
| `velyr-php` builder | Used in production for Laravel Octane on FrankenPHP. |
| `velyr-pack orbital` | Prints entries for an external autoscaler; the autoscaler is not part of this repository. |
| `velyr-pack build` | Detects Go apps (with an embedded JS front) and pnpm Node apps (Next.js standalone or a `start` script) and builds them with BuildKit cache mounts. Other languages are not started; PHP keeps the `velyr-php` builder. |

## Development

```console
$ go test ./...                                                      # CLI
$ go run ./cmd/velyr-pack compose -f examples/laravel/velyr.toml -check production
$ shellcheck --severity=warning php/buildpacks/laravel/bin/* php/stack/*.sh
$ PHP_VERSIONS=8.5 php/stack/build.sh                                # stack images for the host arch
```

See [Releasing](docs/releasing.md), [CONTRIBUTING](https://github.com/velyrlabs/.github/blob/main/CONTRIBUTING.md)
and the [changelog](CHANGELOG.md).

## License

[Apache-2.0](LICENSE)
