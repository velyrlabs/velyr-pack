# velyr-pack

Build and deploy for apps on Docker Swarm: Cloud Native Buildpacks builders and a small CLI that turns one
manifest, `velyr.toml`, into Swarm services with a safe rollout policy.

> [!WARNING]
> velyr-pack is **alpha**. The manifest format, image names and CLI flags can still change.

## What is in the box

| Part | What it does |
| ---- | ------------ |
| [`velyr.toml`](docs/velyr-toml.md) | Declares the processes your app runs and how each environment runs them. |
| [`velyr-pack` CLI](docs/cli.md) | Writes the Swarm services of an environment into your stack file, prints autoscaler entries and the CNB `launch.toml`. |
| [velyr-php builder](docs/velyr-php.md) | A CNB builder for Laravel Octane on FrankenPHP (Alpine, PHP 8.3, 8.4 and 8.5, linux/amd64 and linux/arm64). |
| [Rollout policy](docs/rollout.md) | Web processes roll out start-first behind a healthcheck; workers roll out stop-first. Every service gets an init process. |

## A quick look

Declare the processes once:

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
]
```

Mark where the generated services go in your stack file, then generate them:

```yaml
# stack.yml
services:
  # velyr:begin
  # velyr:end
```

```console
$ velyr-pack compose production
$ velyr-pack compose -check production   # in CI: fails when stack.yml is out of date
```

Build the image with the builder. It reads the same `velyr.toml`, so every process becomes an image
entrypoint (`/cnb/process/web`, `/cnb/process/worker`) and `web` is the default:

```console
$ pack build ghcr.io/you/shop --builder ghcr.io/velyrlabs/velyr-php-builder:<version>
```

A full example lives in [`examples/laravel`](examples/laravel).

## Install

Download a binary from [GitHub Releases](https://github.com/velyrlabs/velyr-pack/releases), or build it with Go
1.24 or newer:

```console
$ go install github.com/velyrlabs/velyr-pack/cmd/velyr-pack@latest
```

The builder images are published to `ghcr.io/velyrlabs` on every release.

## Documentation

- [velyr.toml reference](docs/velyr-toml.md)
- [CLI reference](docs/cli.md)
- [Rollout policy](docs/rollout.md)
- [velyr-php builder](docs/velyr-php.md)

## Development

```console
$ go test ./...                                                # CLI
$ shellcheck --severity=warning php/buildpacks/laravel/bin/*   # buildpack scripts
$ php/stack/build.sh                                           # stack images for the host arch (velyr-poc/*)
```

`php/stack/build.sh ghcr.io/velyrlabs --push` builds and pushes the multi-arch images and the builder; the
[release workflow](.github/workflows/release.yml) runs it for every `v*` tag. See
[CONTRIBUTING](https://github.com/velyrlabs/.github/blob/main/CONTRIBUTING.md) and the
[changelog](CHANGELOG.md).

## License

[Apache-2.0](LICENSE)
