# CLI reference

```
velyr-pack compose [-f velyr.toml] [-check] <env>
velyr-pack orbital [-f velyr.toml] <env>
velyr-pack launch  [-f velyr.toml]
velyr-pack build   [-C dir] [-target ./cmd/x] [-name x] [-t image:tag]... [-ldflags "..."] [-no-front] [-push] [-print] [-platform linux/amd64]
velyr-pack version
```

| Flag | Commands | Meaning |
| ---- | -------- | ------- |
| `-f <path>` | `compose`, `orbital`, `launch` | Manifest to read. Default `velyr.toml` in the current directory. |
| `-check` | `compose` | Fail instead of writing when the stack file is out of date. |

Flags go **before** the environment name: `velyr-pack compose -check production`, not
`velyr-pack compose production -check` (the second form prints the usage and exits 1).

Every command except `build` and `version` loads and [validates](velyr-toml.md#validation) the whole manifest first, so an
error in one environment fails commands for every environment.

**Exit status.** `0` on success. `1` on any error, with one line on stderr: `velyr-pack: <reason>`. The
[troubleshooting page](troubleshooting.md) lists the messages.

## compose

```
velyr-pack compose [-f velyr.toml] [-check] <env>
```

Renders the services of `<env>` and writes them into the env's `file`, replacing the lines from `# velyr:begin`
to `# velyr:end`:

```yaml
services:
  # velyr:begin
  # velyr:end

  redis:            # outside the markers: never touched
    image: redis:7-alpine
```

- `file` is resolved relative to the manifest, not the current directory: with `-f deploy/velyr.toml` and
  `file = "stack.yml"`, the command writes `deploy/stack.yml`.
- Only the block changes. Anchors, networks, volumes and hand-written services around it are kept byte for byte;
  velyr-pack does not parse or reformat the YAML.
- When the rendered block equals the current one, the file is not written (its modification time stays).
- The file must already exist and contain both markers, indented two spaces at the start of a line.

With `-check`, nothing is written. The command exits 0 when the file is up to date and 1 with
`<file> is out of date: run velyr-pack compose <env>` when it is not. Run it in CI so the generated block can
only change through `velyr.toml`:

```console
$ velyr-pack compose -check production
velyr-pack: stack.yml is out of date: run velyr-pack compose production
$ echo $?
1
```

To regenerate every environment:

```console
$ for env in production staging; do velyr-pack compose "$env"; done
```

See the [rollout policy](rollout.md) for what each generated service contains.

## orbital

```
velyr-pack orbital [-f velyr.toml] <env>
```

Prints one YAML list item per service of `<env>` that has `scale`, in manifest order. Services without `scale`
are skipped, and an env without any prints nothing.

```console
$ velyr-pack orbital production
  - shop_worker:list:default:1:4:500
  - shop_consumer-orders:kafka:orders:2:12:1000:3
```

The line format and every field are described in [velyr.toml: scale](velyr-toml.md#scale). The two-space indent
lets you paste the output under a key of the autoscaler's YAML config.

## launch

```
velyr-pack launch [-f velyr.toml]
```

Prints the [CNB `launch.toml`](https://github.com/buildpacks/spec/blob/main/buildpack.md#launchtoml-toml)
process list for the manifest, sorted by process name:

```console
$ velyr-pack launch -f examples/laravel/velyr.toml
[[processes]]
  type = "scheduler"
  command = ["php", "artisan", "schedule:work"]

[[processes]]
  type = "web"
  command = ["php", "artisan", "octane:start", "--server=frankenphp", "--host=0.0.0.0", "--port=8000"]
  default = true

[[processes]]
  type = "worker"
  command = ["php", "artisan", "queue:work", "--max-time=3600"]
```

The velyr builders run this at build time, so you only need it to see what an image will declare. A process is
`default` when it is the only one with `health`. `launch` takes no environment: it only reads `[processes]`.

## build

```
velyr-pack build [-C dir] [-target ./cmd/x] [-name x] [-t image:tag]... [-ldflags "..."] [-no-front] [-build-arg KEY=VALUE]... [-env KEY=VALUE]... [-push] [-print] [-platform linux/amd64]
```

Detects a Go app or a pnpm Node app, generates a multi-stage Dockerfile and builds it with `docker buildx build`. The Go build
cache, the Go module cache and the JS package manager cache are BuildKit cache mounts, so they stay in the
host BuildKit between builds and an incremental build takes seconds instead of the minutes a `pack build`
spends restoring and exporting cache layers. `build` does not read `velyr.toml`.

| Flag | Meaning |
| ---- | ------- |
| `-C <dir>` | Project directory. Default `.`. |
| `-target <pkg>` | Go: package to build, like `./cmd/controller`. Node: workspace package directory, like `apps/ui` (default `.`). Default: the only `cmd/*` directory with Go files, else `.` when the root is `package main`. With several commands the error lists them. |
| `-name <name>` | Binary and process name. Default: the base of the target (the module's last element for `.`). |
| `-t <image:tag>` | Image tag. Repeatable; at least one is required unless `-print`. |
| `-ldflags <flags>` | Passed to `go build -ldflags`. Default `-s -w`. |
| `-no-front` | Skip the embedded JS front and create an empty `<dir>/dist/.keep` so `//go:embed all:dist` still compiles. |
| `-build-arg KEY=VALUE` | Node only. Passed to `buildx --build-arg` and exported as `ENV` in the build stage, for values baked at build time such as `NEXT_PUBLIC_*`. Repeatable. |
| `-env KEY=VALUE` | Node only. `ENV` in the runtime stage. Repeatable. |
| `-push` | Push the image. Without it the image is loaded into the local Docker daemon. |
| `-print` | Print the generated Dockerfile and `.dockerignore` to stdout and do not run Docker. |
| `-platform <p>` | Target platform. The Go and JS stages run on the build host and cross-compile. |

**Detection.**

- `go.mod` at the root: Go. The base image is `golang:<major.minor>-bookworm`, from the `toolchain` line, else the
  `go` line. The build is `CGO_ENABLED=0 go build -trimpath`.
- A directory (the root or one level down) with a `package.json` that has a `build` script, whose `dist/` is
  embedded by a `//go:embed` directive, is built first and its `dist/` copied in before `go build`. The package
  manager comes from the lockfile: `bun.lock`/`bun.lockb` (bun), `pnpm-lock.yaml` (pnpm), `yarn.lock` (yarn),
  `package-lock.json` (`npm ci`), none (`npm install`). Dependencies install with a frozen lockfile when there is one.
- `package.json` and `pnpm-lock.yaml` at the root, without `go.mod` or `composer.json`: Node (pnpm only; a `package.json` without
  `pnpm-lock.yaml` is an error). `-target` picks the workspace package, and `-name`, `-ldflags` and `-no-front` are ignored.
  If its `package.json` depends on `next` and its `next.config.{ts,js,mjs}` mentions `standalone`, it is a Next.js
  standalone app. Otherwise it needs a `start` script, run as is after the package `build` script, if any.
- `composer.json` without `go.mod`: error, PHP apps build with the [velyr-php builder](velyr-php.md).

**Image.** `gcr.io/distroless/static-debian12`, running as `1002:1000`. The binary is at `/app/<name>` (the
`ENTRYPOINT`) and at `/cnb/process/<name>`, so Swarm healthchecks written for buildpack images
(`/cnb/process/<name> healthcheck`) keep working.

**Node image.** All stages use `/app` as the workdir, so the package runs from `/app/<target>`. Next.js: `node:22-alpine`,
running `node server.js`; this assumes `outputFileTracingRoot` is the workspace root, so the standalone output nests at
`<target>/server.js`. Start script: build on `node:22-bookworm-slim`, run on the same image. When the package depends on `playwright`, the first runtime layer installs curl and only the
Chromium headless shell (the Playwright CLI at the `X.Y.Z` read from `pnpm-lock.yaml`, browsers in `/ms-playwright`).
In a workspace with a non-root target, the install is limited to `--filter "./<target>..."` (the package and its
workspace dependencies), so the image carries only what the target needs; there is no `pnpm fetch` step, the pnpm store is a BuildKit cache mount. The command is `CMD ["sh", "-c", "exec <start script>"]`. Node 22 is fixed. No `USER`, `EXPOSE` or `HEALTHCHECK`.

`.dockerignore` excludes `.git`, `**/node_modules`, each front's `dist` and the SQLite files (Node: `.git`,
`**/node_modules` and `**/.next`), followed by the project's own `.dockerignore`, if any.

```console
$ velyr-pack build -C ~/dev/autoscaler -target ./cmd/controller -t registry.example.com/controller:1.4.0 -push
$ velyr-pack build -C ~/dev/dash -target apps/ui -build-arg NEXT_PUBLIC_API_URL=https://api.example.com -env PORT=4319 -t registry.example.com/ui:1.4.0
```

## version

```
velyr-pack version
```

Prints the release tag the binary was built from (`v0.1.0-alpha.4`), or `dev` for a binary built with
`go install` or `go build`.
