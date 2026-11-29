# velyr.toml reference

`velyr.toml` lives at the root of your app. It has two tables:

- `processes`: what the app can run. The builder turns each one into an image process.
- `envs`: one entry per Swarm stack file, listing the services that run those processes.

Unknown keys are an error, so a typo fails instead of being ignored.

## `[processes.<name>]`

```toml
[processes.web]
command = ["php", "artisan", "octane:start", "--port=8000"]
grace = "30s"
health = { path = "/up", port = 8000, start_period = "120s" }
```

| Key | Type | Required | Meaning |
| --- | ---- | -------- | ------- |
| `command` | array of strings | yes | The command, without a shell. Services can append arguments to it. |
| `grace` | duration | no | `stop_grace_period` for every service of this process. |
| `health` | table | no | Makes it a **web** process: HTTP healthcheck and start-first rollout. |
| `health.path` | string | with `health` | Path probed with `curl -fsS http://localhost:<port><path>`. |
| `health.port` | integer | with `health` | Port the process listens on inside the container. |
| `health.start_period` | duration | no | Healthcheck start period and rollout monitor window. Default `60s`. |

The process name must match `^[a-z0-9][a-z0-9-]*$`. Durations use Go syntax (`45s`, `2m`, `1m30s`).

If exactly one process has `health`, it is the image's default process.

## `[envs.<name>]`

```toml
[envs.production]
file = "stack.yml"
image = "cnb"
service_extends = ["*app"]
deploy_extends = ["*restart", "*placement"]
replicas = 1
cpus = "0.5"
memory = "512M"
orbital_prefix = "shop-"
services = [
  { name = "web", process = "web", replicas = 2, cpus = "2", memory = "1G" },
]
```

| Key | Type | Required | Meaning |
| --- | ---- | -------- | ------- |
| `file` | string | yes | Stack file, relative to `velyr.toml`. It must contain the `# velyr:begin` / `# velyr:end` markers under `services:`. |
| `image` | `dockerfile` or `cnb` | no | `cnb` runs services through `/cnb/process/<name>` (images built by a velyr builder). Default `dockerfile`: the full command goes in `command:`. |
| `service_extends` | array of YAML aliases | no | Merged into every service (`<<: *app`). Define the anchors yourself in the stack file. |
| `deploy_extends` | array of YAML aliases | no | Merged into every service's `deploy:` (restart policy, placement). |
| `replicas` | integer | no | Default replicas per service. Default `1`. |
| `cpus` | string | yes, here or per service | CPU limit, like `"0.5"`. |
| `memory` | string | yes, here or per service | Memory limit, like `512M` or `1G`. |
| `orbital_prefix` | string | no | Prefix for the service names printed by `velyr-pack orbital` (the Swarm stack name, for example). |
| `services` | array of tables | no | The services, in the order they are written. |

Aliases must look like `*name`. velyr-pack only references them; the anchors (`x-app: &app`) stay hand-written
in the stack file, next to anything else you do not generate.

## Services

Each entry of `services` is one Swarm service.

| Key | Type | Meaning |
| --- | ---- | ------- |
| `name` | string | Service name, unique in the env, `^[a-z0-9][a-z0-9-]*$`. |
| `process` | string | A process from `[processes]`. Set this or `command`. |
| `args` | array of strings | Appended to the process command (`--queue=mail`). Only with `process`. |
| `command` | array of strings | A raw command instead of a process. Not allowed when `image = "cnb"`. |
| `replicas` | integer | Overrides the env default. |
| `cpus`, `memory` | string | Override the env limits. |
| `grace` | duration | Overrides the process `grace`. |
| `note` | string | Written as a YAML comment above the service. Newlines make several comment lines. |
| `extends` | array of YAML aliases | Replaces the env's `service_extends` for this service. |
| `deploy_extends` | array of YAML aliases | Replaces the env's `deploy_extends` for this service. |
| `environment` | YAML alias | `environment: *alias`. |
| `volumes` | array of strings | Swarm volume entries. |
| `env_file` | array of strings | Env files for the service. |
| `scale` | table | Autoscaler entry, see below. Does not change the stack file. |

`extends` and `deploy_extends` replace the env lists instead of adding to them, so a service can opt out of a
shared default by listing only what it needs (an empty list opts out of all).

## `scale`

`scale` describes how an external autoscaler should size the service. `velyr-pack orbital <env>` prints one
line per scaled service:

```
<orbital_prefix><name>:<source>:<ref>:<min>:<max>:<target>[:<conn_weight>]
```

| Key | Meaning |
| --- | ------- |
| `source` | Load signal: `kafka` (consumer group lag), `list` (queue list length), `stream` (stream consumer group lag), `caddy` (FrankenPHP/Caddy utilization) or `cpu`. |
| `ref` | What to read for that source: the consumer group, the queue name or the stream profile. Printed as `-` when empty. |
| `min`, `max` | Replica bounds, `1 <= min <= max`. |
| `target` | Backlog per replica the autoscaler aims for (unused by `caddy`). |
| `conn_weight` | Database connections one replica uses, for a shared connection budget. Omitted when `0`. |

## Validation

`velyr-pack` loads and checks the whole manifest before doing anything:

- every service has exactly one of `process` or `command`, and its process exists;
- `args` only goes with `process`, and `image = "cnb"` services must use `process`;
- `cpus` and `memory` resolve to a value, from the service or the env;
- durations parse, aliases look like `*name`, names are lowercase and unique;
- `scale.source` is a known source and the bounds are valid.
