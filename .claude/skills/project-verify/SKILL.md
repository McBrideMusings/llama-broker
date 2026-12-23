---
name: project-verify
description: "llama-broker: prove a change works on the real broker (HTTP API and web UI) — launch, doctor, drive, evidence, cleanup. Use before reporting any change to llama-broker works."
---

# Verify llama-broker

Run a freshly built broker against fake upstream models and drive it the way a
client does. No GPU, no model files and no deployed broker are needed.

Tools: Go, `curl`, `jq`; Node for `--ui`. Run every command from the repo root.

## Launch

```sh
.claude/skills/project-verify/tools/serve.sh        # add --ui for a web UI change
```

The script builds the broker, `cmd/fake-model` and `cmd/simple-responder` into
`build/verify/<port>/`, writes `config.yaml` there, and runs the broker in the
foreground. Keep it running in its own terminal and drive it from another. It is
ready when the log prints `llama-swap listening on`. Ctrl-C, or closing that
terminal, stops it and its upstream processes.

It takes the first free port from 18080 and prints `run dir:` and `broker:`
lines. Set `PORT` to ask for one port (it exits when that port is in use) and
`HOST` to listen on something other than loopback. Two runs on different ports
do not share files.

```sh
B=http://127.0.0.1:18080          # the printed broker: line
RUN=$PWD/build/verify/18080       # the printed run dir: line
```

| Model | Upstream | Tenant | One answer |
| --- | --- | --- | --- |
| `low` | fake-model | `chat` (priority 1, refuses when blocked) | about 2 s |
| `slow` | fake-model | `chat` | about 20 s |
| `batch` | fake-model | `background` (priority 0, cut off after 1 s in a higher tenant's way) | about 20 s |
| `echo` | simple-responder | `chat` | at once, returns the request body it got |
| `high` | fake-model | `render` (priority 10) | about 0.4 s |

`render` wants the GPU while the file `$RUN/gpu-wanted` exists. A change that
needs another config key: edit the YAML in `tools/serve.sh` for the run, or add
the key there for good when later runs need it too.

## Doctor

```sh
curl -s $B/api/version                       # commit = `git rev-parse --short HEAD`, plus + when the tree is dirty
curl -s $B/v1/models | jq -c '[.data[].id]'  # ["batch","echo","high","low","slow"]
```

Anything else means another process answers that port. The binary holds the
source as it was at launch, so restart after every edit.

## Drive

Open the file for what the change touches, and drive each one it reaches:

- request routing, streaming, filters, errors, captures: `features/proxy.md`
- tenants, priority, GPU hold and refuse: `features/tenants.md`
- loading, swapping, unloading, ttl, model state: `features/models.md`
- anything under `ui/`: `features/playground.md`

A change none of them covers: drive the route it changes (the route list is in
`internal/server/server.go`) and add the steps to the matching file.

## Evidence

Report the command, the response body and status, and the log or state lines it
produced. For a UI change, a screenshot of the page after the action.

## Logs and state

```sh
cat $RUN/broker.log                               # proxy, upstream and request lines
curl -s $B/running | jq -c .                      # loaded models
curl -s $B/api/tenants | jq -c .                  # tenant state and VRAM accounting
curl -s $B/api/metrics/activity | jq '.data[0]'   # newest request: status, error_msg, duration_ms
```

Every drive ends by reading the log and the state it names back.

## Cleanup

Ctrl-C or close the terminal that runs `serve.sh`. `$RUN` stays for evidence until the
next launch on that port. Never stop a broker by process name: others may be
running.

## Tests

The drive is on top of the tests in `AGENTS.md`: `make test-dev` for Go,
`make test-ui` for `ui/`, `make test-all` before a commit.

## Not verification

A passing build, passing unit tests, or a read diff. A response from a broker
whose `/api/version` does not match the tree.

## Keeping this skill current

- When any fact here is wrong or out of date, fix it in this file in the same turn, before reporting.
- When the project gains a machine, runtime, part, script, tool or measure this skill covers, add it here in the same change.
- When a command here fails because the project changed, fix the command here, then rerun it.
