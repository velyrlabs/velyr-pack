# velyr-php builder

A [Cloud Native Buildpacks](https://buildpacks.io) builder for Laravel apps served by
[Octane](https://laravel.com/docs/octane) on FrankenPHP.

| Image | Contents |
| ----- | -------- |
| `ghcr.io/velyrlabs/velyr-php-builder` | The builder: build image, `velyr/laravel` buildpack, lifecycle 0.21.30 |
| `ghcr.io/velyrlabs/velyr-php-build` | Build image: PHP CLI, Composer, the extensions below, `velyr-pack` |
| `ghcr.io/velyrlabs/velyr-php-run` | Default run image: FrankenPHP, the extensions below, `bash`, `curl` |
| `ghcr.io/velyrlabs/velyr-php-run-media` | Run image plus `ffmpeg` |

All images are based on [serversideup/php](https://serversideup.net/open-source/docker-php/) on Alpine 3.24,
run as `www-data` (33:33) and are published for linux/amd64 and linux/arm64.

## PHP versions

Every image is published for PHP 8.3, 8.4 and 8.5, the versions serversideup/php ships with FrankenPHP. The tag
is the velyr-pack release plus the PHP version; the plain release tag is the newest, PHP 8.5:

| Tag | PHP |
| --- | --- |
| `:v0.1.0-php8.3` | 8.3 |
| `:v0.1.0-php8.4` | 8.4 |
| `:v0.1.0-php8.5`, `:v0.1.0` | 8.5 |

Pick the version with the builder. Its run images are the same PHP version, so build and runtime always match.
If `composer.json` requires a PHP the image does not have, `composer install` fails the build.

The base images are pinned by digest in [`php/stack/php-versions.txt`](../php/stack/php-versions.txt), always
on the newest patch of each PHP minor from the latest serversideup/php release. A weekly workflow runs
`php/stack/update-php-versions.sh` and opens a pull request when a newer patch or release is out; the next
velyr-pack release publishes it.

PHP extensions in both build and run images: `pcntl`, `pdo_pgsql`, `pgsql`, `redis`, `zip`, `intl`, `bcmath`,
`sodium`, `gd`, `rdkafka`, `opentelemetry`, `protobuf`, `opcache`.

## Build an app

```console
$ pack build ghcr.io/you/shop \
    --builder ghcr.io/velyrlabs/velyr-php-builder:<version>-php8.5 \
    --path .
```

For the media run image, add `--run-image ghcr.io/velyrlabs/velyr-php-run-media:<version>-php8.5`, with the same
PHP version as the builder.

A [`project.toml`](../examples/laravel/project.toml) keeps `vendor`, `node_modules`, tests and local files out of
the build context.

## What the buildpack does

`velyr/laravel` detects an app whose `composer.json` requires `laravel/framework`. The build then:

1. runs `composer install --no-dev --optimize-autoloader` with a cached Composer layer;
2. copies your Caddyfile over Octane's FrankenPHP stub, from `BP_OCTANE_CADDYFILE` or
   `docker/frankenphp/Caddyfile` when it exists;
3. creates the `storage` and `bootstrap/cache` directories and runs `post-autoload-dump`;
4. caches routes with a throwaway environment and leaves no config cache behind, so configuration is read at
   runtime;
5. declares the processes (below).

## Processes

With a [`velyr.toml`](velyr-toml.md), every `[processes.<name>]` becomes an image process, run as
`/cnb/process/<name>`. The process with `health` is the image default. Arguments given to the container are
appended to the process command, so one process serves several services:

```yaml
worker-mail:
  entrypoint: ["/cnb/process/worker"]
  command: ["--queue=mail"]          # runs: php artisan queue:work --queue=mail
```

Without `velyr.toml`, the image gets a default `web` process
(`php artisan octane:start --server=frankenphp --host=0.0.0.0 --port=8000 --workers=auto`) plus one process per
`Procfile` entry, run through `/bin/sh -c`.

## Runtime environment

Before a process starts, the image reads `KEY=VALUE` lines from these files when they exist, later files
overriding earlier ones:

1. `/config/common.env`
2. `/run/secrets/app_secrets`

Mount a Swarm config and a Swarm secret there to keep shared settings and secrets out of the stack file.
Blank lines and `#` comments are skipped; values are taken literally (no quotes or expansion). `SSL_MODE` is set
to `off` because TLS is expected to end at the reverse proxy.

## Build the images yourself

```console
$ php/stack/build.sh                                  # velyr-poc/* for the host arch, every PHP version
$ PHP_VERSIONS=8.5 php/stack/build.sh                 # only PHP 8.5
$ VELYR_TAG=v0.1.0 php/stack/build.sh ghcr.io/you --push   # multi-arch images and builders, pushed
```

Pushing logs pack in to the registry with `REGISTRY_USER` and `REGISTRY_TOKEN`, or with your `gh` CLI login
when they are unset.

The builder repository also holds `base-<version>-php<minor>`, a copy of the build image that the builder is created on top
of. It is not meant to be used directly.
