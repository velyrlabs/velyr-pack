# velyr-pack CLI

```
velyr-pack compose [-f velyr.toml] [-check] <env>
velyr-pack orbital [-f velyr.toml] <env>
velyr-pack launch  [-f velyr.toml]
velyr-pack version
```

`-f` points to the manifest (default `velyr.toml` in the current directory). Every command validates the whole
manifest first and exits with status 1 and a `velyr-pack: <reason>` message on error.

## compose

Renders the services of `<env>` and writes them into the env's `file`, between the markers:

```yaml
services:
  # velyr:begin
  # velyr:end

  redis:            # hand-written services stay untouched
    image: redis:7-alpine
```

Only the lines from `# velyr:begin` to `# velyr:end` change; anchors, networks, volumes and hand-written services
around them are kept byte for byte. The markers must be indented two spaces, at the start of a line, under
`services:`. The file path is relative to the manifest.

The command does not touch the file when nothing changed.

`-check` writes nothing and fails with `<file> is out of date: run velyr-pack compose <env>` when the file differs
from what the manifest renders. Run it in CI so nobody edits the generated block by hand.

See [rollout policy](rollout.md) for what each generated service contains.

## orbital

Prints one YAML list item per service that has `scale`:

```console
$ velyr-pack orbital production
  - shop-worker:list:default:1:4:500
```

The line format is described in [velyr.toml: scale](velyr-toml.md#scale). Services without `scale` are skipped.

## launch

Prints the CNB `launch.toml` for the manifest's processes, sorted by name:

```toml
[[processes]]
  type = "web"
  command = ["php", "artisan", "octane:start", "--port=8000"]
  default = true
```

The velyr builders run it at build time, so you only need it to debug an image. A process is the `default` when
it is the only one with `health`.

## version

Prints the release tag the binary was built from, or `dev`.
