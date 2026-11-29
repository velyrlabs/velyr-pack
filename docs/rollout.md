# Rollout policy

`velyr-pack compose` writes every service with the same rules, so a deploy behaves the same for every service of
the same kind. There are two kinds: **web** (the process has `health`) and **worker** (everything else).

| | Web | Worker |
| - | --- | ------ |
| Update order | `start-first`: the new task starts and must be healthy before the old one stops | `stop-first`: the old task stops before the new one starts |
| Healthcheck | `curl -fsS http://localhost:<port><path>`, every 10s, timeout 5s, 3 retries, `start_period` from the manifest | none |
| Monitor window | `start_period` (default 60s) | 30s |
| `stop_grace_period` | process or service `grace`, default 45s | process or service `grace`, Swarm default if unset |
| On update failure | roll back, same order | roll back, same order |
| If the rollback fails | pause | pause |

Both kinds update one task at a time (`parallelism: 1`) and get `init: true`.

## Web: no dropped requests

With `start-first`, Swarm keeps the old task serving until the new one passes its healthcheck, then stops the
old one with the grace period to finish in-flight requests. The image needs `curl`, which the velyr-php run
images include.

Give `start_period` enough room for a cold start: it is both the time the container may stay unhealthy and the
window in which a failure still triggers a rollback.

## Workers: no duplicate consumers

Workers usually hold a queue or a consumer group. `stop-first` makes sure two versions of the same worker never
consume at once, at the cost of a short gap. Set `grace` to the longest job you want to let finish on shutdown.

A single-replica service that must never run twice, like a scheduler, should stay a worker with one replica.

## Why `init: true`

With `init: true`, Docker runs a tiny init as PID 1 that forwards signals and reaps orphaned processes. Without
it, the app is PID 1 and never reaps the children it does not wait for: a PHP scheduler that runs tasks in the
background accumulated thousands of zombie processes in a few hours before this became the default.

## Resources

Every service gets `resources.limits` (`cpus`, `memory`) from the service or the env. Size them for the peak,
not the average: short-lived child processes (a scheduler starting several artisan commands at the top of the
minute, for example) add up, and a cgroup that hits its memory limit kills one of them.

## Checking a rollout

`docker stack deploy` returns before Swarm finishes rolling out. To know whether a deploy converged or rolled
back, watch the service update state:

```console
$ docker service inspect <stack>_<service> --format '{{.UpdateStatus.State}}'
completed
```

`rollback_completed` or `paused` means the new version did not become healthy.
