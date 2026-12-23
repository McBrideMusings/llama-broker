---
title: Sharing one GPU between workloads with tenants
summary: Rank GPU workloads by priority so a higher one holds or refuses lower models, and drains then stops a lower one to make room.
category: guides
tags: [tenants, priority, idle, gpu, drain, busy, condition, preempt, hold, refuse, comfyui, vram, reserve, preload, startup]
config_keys: [tenants, tenants.*.models, tenants.*.groups, tenants.*.priority, tenants.*.idleLoad, tenants.*.vram, tenants.*.condition, tenants.*.busy, tenants.*.drain, tenants.*.interval, tenants.*.onBlocked, tenants.*.evictAfter, vramReserve, vramExternal, models.*.vram, unloadTimeout, hooks.on_startup.preload]
updated: 2026-12-23
---

# Sharing one GPU between workloads with tenants

Groups and the matrix decide which models may run together. Tenants decide
which workload gets the GPU when several want it. A tenant owns llama-swap
models (directly or through routing groups) and has a `priority`. While its
`condition` reads true, the tenant wants the GPU, and three things happen:

1. A request for a model of a lower-priority tenant is held in the queue
   (`onBlocked: hold`, the default) or refused with HTTP 429 and
   `Retry-After: 65` (`onBlocked: refuse`). The body names both tenants.
2. Each running model of a lower tenant is drained, then stopped.
3. A request for the higher tenant's own models waits until those lower
   models have stopped, so it never loads next to them.

When the condition turns false, held requests continue in queue order.
The full ComfyUI recipe, with why each setting is there, is
`guides/upstreams/comfyui-tenant`.

A blocked preload from `hooks.on_startup.preload` is held, never refused,
even under `onBlocked: refuse`: it is sent once and has nobody to retry
after a refusal, so it waits in the queue and loads when the gate opens. Its
decision line reads `action=hold` with a reason starting `preload held,
onBlocked: refuse does not apply to preloads`. Preloads go out one at a
time in list order, each waiting for the one before it to load. A held
preload, under either `onBlocked` value, stops that wait: the models listed
after it still preload, and the held model loads when the gate opens, which
can be while a later model is still loading.

```yaml
tenants:
  game-streaming:            # owns no models; it only claims the GPU
    priority: 100
    condition:
      url: http://127.0.0.1:9000/session
      json: active           # true while .active is truthy
    interval: 5
  comfy:
    priority: 10
    models: [comfy]
    busy:                    # stop waits while this reads true
      url: http://127.0.0.1:8188/prompt
      json: exec_info.queue_remaining
    drain:                   # runs once busy reads false, before the stop
      url: http://127.0.0.1:8188/free
      body: '{"unload_models":true,"free_memory":true}'
  chat:
    priority: 1
    groups: [llms]
    onBlocked: refuse
```

## What a refused client does

The wait is over a minute on purpose. Hindsight puts a job refused this way
back in its queue without counting a retry. The OpenAI Python SDK, from
2.52.0, waits the 65 seconds and tries again, two times by default, so a call
fails after about two minutes of refusals. Older versions ignore a
`Retry-After` over 60 seconds: they retry on their own short backoff and then
fail. Use `onBlocked: hold` for a client that should wait in the queue
instead.

The request history keeps the newest 100 refused requests, counted apart from
served ones, and no captured body for them.

## Requests waiting for the GPU

A tenant does not need a `condition` to be ahead of lower ones. While a
request for one of its models waits in the queue, a new request for a lower
tenant's model is held or refused (per its `onBlocked`) if that wait is for
it: loading the higher model would unload the lower one. Without this, a
steady stream of requests keeps the lower model busy and the higher one never
loads. Requests already being answered finish first. The 429 and the decision
line say `has a request waiting for the GPU`, and `GET /api/tenants` shows
`"waiting": true` on the higher tenant. A higher request held by the VRAM
checks below holds nothing back.

`evictAfter` cuts that wait short, in seconds. It goes on the tenant that may
be cut off, so each tenant has its own rule. Once its running requests have
kept a higher tenant's request waiting for that long, its models are stopped.
The clock starts when the tenant first stands in the way and resets when it no
longer does:

```yaml
tenants:
  comfy:
    priority: 10
    models: [comfy]
  chat:                  # no evictAfter: an answer always finishes
    priority: 1
    models: [llm]
    onBlocked: refuse
  batch:
    priority: 0
    models: [transcriber]
    onBlocked: refuse
    evictAfter: 60       # 0: cut off at once
```

A cut-off request that had not started answering gets a 429 with
`Retry-After: 65`. A streaming answer just ends early. A lower tenant with a
`busy` probe still drains before its stop, so the probe delays the cut.

## Probes and actions

`condition` and `busy` are probes. The url form is true when the response
status equals `status` (default 200). When `json` is set, the value at that
dot path (`a.b`, `items.0.state`) must also be true, a non-zero number, or a
non-empty string, array or object. The cmd form is true when the command
exits 0. A different status, or a non-zero exit, reads false. `cmd` is split
into arguments and run directly, not through a shell, so `;`, `&&`, pipes and
redirects don't work: put them in a script and name the script, or use
`cmd: sh -c "<command>"`.

A probe that fails is not a reading. A probe fails when the request or
command can't run, when the body isn't JSON, or when it takes longer than
`interval` seconds. A failed `condition` probe changes nothing: the tenant
keeps its last reading, so a slow or briefly unreachable endpoint neither
releases held requests nor claims the GPU. Until a tenant's first condition
probe finishes, nobody knows whether it wants the GPU, so loads of every
lower tenant's models are held or refused. A first probe that fails releases them,
and the tenant doesn't want the GPU until a probe reads true. A failed `busy`
probe during a drain counts as busy: the drain keeps waiting, so a job whose
endpoint stops answering is not cut off before `unloadTimeout`.

A `busy` url probe also fails when the status is outside 200-299 and isn't
`status`, such as a 502 from a proxy in front of ComfyUI. Reading that as idle
would run `drain` on a job that may still be running. A 2xx status other than
`status` still reads false. If a busy endpoint answers 404 or 503 to mean idle,
every drain waits out `unloadTimeout`; set `status` to a 2xx code and read
`json` instead. A `condition` probe treats every status as a reading, so an
endpoint that answers 503 while its service is down releases the GPU.

`drain` is an action: a url request (`method` defaults to POST, `body` is sent
as JSON) or a command.

## Drains

Every stop of a tenant's model drains the tenant first. That covers a stop to
make room for a higher tenant, a swap that evicts the model, a ttl unload, an
unload from the API, and shutdown. The drain polls `busy` every `interval`
seconds until it reads false, then runs `drain`, and the model stops. The
busy wait and `drain` together finish within the model's `unloadTimeout`,
counted from the start of the drain; `drain` gets whatever time the busy wait
left. If the tenant is still busy when `unloadTimeout` runs out, the drain
logs a warning, skips `drain` with `drain action skipped: no time left of
unloadTimeout <t>`, and the model stops anyway. A probe or action
command still running at the deadline is killed together with every process
it started.
Each failed busy probe logs its own warning drain step,
`probe="busy probe failed: <error>" reason="treating as busy, waiting (N in a row)"`,
and when `unloadTimeout` runs out while the probe is still failing the drain
logs `busy probe still failing after <unloadTimeout> (N in a row), stopping
anyway`.

A tenant drains once per stop episode: one preempt, swap, API unload or
shutdown that stops several of its models. The first of those stops runs the
drain, bounded by the largest `unloadTimeout` among them; each other one logs
`not draining again: the stop of <model> drained this tenant in the same stop
batch` and stops without probing. An API unload of every model counts as one
episode even when the models have different `unloadTimeout`s. A stop outside
the episode, such as a ttl unload, drains again; only if it starts while
another drain of the tenant is running does it wait for that drain instead.

An API unload drains before it stops anything, so requests for other models
are still served while it waits on a busy tenant; the unload call returns
once its models have stopped. Shutdown, which a config reload also runs, gives
each drain at most its own timeout (30 seconds on a config reload, the rest
of the 30-second shutdown deadline on SIGTERM), even when `unloadTimeout` is
longer, and stops waiting on a drain an unload had already started. A job
still busy then is cut off, so on a reload with a long render running, wait
for it to finish first.

## Loading a default model when the GPU is idle

`idleLoad` names one model of a tenant that the broker loads whenever the GPU
is idle, so a chat model is warm again after a render or a higher workload
ends. Every `interval` seconds of that tenant, the broker checks that no
process is running or starting (tenant or not, except members of a
persistent group), no request is queued, and no
tenant wants the GPU, has an unread condition or is being stopped. When all
of that holds, it sends one load request for the model. The tenant gate
refuses that request rather than holding it, under either `onBlocked`, so a
GPU that stopped being idle in the meantime is left alone; the next check
tries again. At most one tenant may set `idleLoad`.

```yaml
tenants:
  comfy:
    priority: 10
    models: [comfyui]
  chat:
    priority: 1
    models: [qwen-chat, coder]
    idleLoad: qwen-chat     # warm whenever nothing else runs
```

Here a request for `comfyui` evicts `qwen-chat` (they share a swap group);
when the render ends and `comfyui`'s `ttl` stops it, `qwen-chat` loads again
within `interval` seconds. Each idle load writes a decision line with
`action=idle-load`, and `GET /api/tenants` shows the model as `idleLoad`.

- **The model reloads right after an unload, or its `ttl` does nothing.** An
  unload leaves the GPU idle, so the next check loads it again. Don't give the
  `idleLoad` model a `ttl`; to free the GPU, request another tenant's model or
  remove `idleLoad`.
- **It never loads.** Any running model counts, including one outside every
  tenant and the idle model's own siblings; so does a queued request, and a
  tenant whose condition endpoint keeps reading true. A model meant to stay
  loaded beside it, such as an embedder, belongs in a group with
  `persistent: true`, which the check ignores.
- **A load that fails** logs a warning `idle load of <model> failed, next try
  in <wait>`. A model gone within a minute of loading while nothing else ran
  or was requested, such as one that
  crashes after its first answer, logs `idle model <model> was gone within
  <time> of loading, next try in <wait>`. Either doubles the wait, up to 10
  minutes; a load that stays up resets it. A load the gate turns away logs
  `idle load turned away` and does not grow the wait.

## Keeping VRAM free for other programs

Three settings declare GPU memory in MiB, and setting `vramReserve` or
`vramExternal` turns the check on:

- `vramReserve` keeps that much free for programs llama-broker does not know
  about, such as a video transcoder.
- `vramExternal` lists always-on GPU users outside llama-broker, by name, such
  as a qmd container. Their sum is subtracted from the card total for every
  load decision, whether or not they are running.
- `vram` on a tenant is what it uses while any of its models runs. `vram` on a
  model (`models.<id>.vram`) is what that model uses while it runs, for models
  in a persistent group or otherwise outside a tenant that sets `vram`. A model
  in a tenant that sets `vram` is counted through the tenant.

The total is the sum of accelerator memory that hardware detection reports
(`GET /api/hardware`). Before every load the broker checks two figures and
holds the load when either is over the total:

1. Declared: `vramExternal` plus the `vram` of everything running alongside
   the load, plus the loaded model's own `vram`, plus the reserve.
2. Measured: the GPU memory in use now, read with a fresh `nvidia-smi` call
   (reused for at most 2 s), less the declared `vram` of what the load's own
   swap evicts, plus the loaded model's own `vram`, plus the reserve.

A held load waits in the queue, or is refused with a 429 and `Retry-After`
under `onBlocked: refuse`. A model outside every tenant has no `onBlocked`, so
it is always refused. Models that the load's own swap evicts don't count in the
declared figure, and a model or tenant that is already running is never held.

```yaml
vramReserve: 4096            # MiB left for the transcoder
vramExternal:
  qmd: 2138                  # the qmd container's models
models:
  embeddinggemma-300m: {vram: 614}
tenants:
  comfy: {priority: 10, models: [comfy], vram: 12000}
  chat:  {priority: 1, groups: [llms], vram: 9000}
```

On a 24576 MiB card, comfy (12000) and chat (9000) plus the 4096 reserve and
2138 external come to 27234 MiB, so whichever loads second waits until the
first stops. The reserve hold writes the raw numbers into the decision line:

```text
tenants: decision time=2026-10-05T14:02:11Z tenant=chat model=qwen action=hold probe="vram total=24576MiB reserve=4096MiB running=[comfy:12000] need=chat:9000" reason="model qwen (tenant chat) is blocked: its vram 9000 MiB plus 12000 MiB of running tenants plus vramReserve 4096 MiB is 25096 MiB, over the 24576 MiB total"
```

## What goes wrong

- **The higher tenant loads next to the lower one.** The condition is polled,
  so a higher tenant wants the GPU only after a poll has read it true. A
  request between the workload starting and the next poll sees no conflict.
  Lower `interval`, or make the condition turn true before the workload
  starts.
- **Lower models wait right after startup.** Until a higher tenant's first
  condition probe finishes, its lower tenants' requests are held, and under
  `onBlocked: refuse` get a 429 with code `tenant_condition_pending`. The
  decision line's probe reads `condition of <name>: not read yet`. A slow
  probe holds them for up to `interval` seconds.
- **A model outside every tenant still loads.** Tenants never hold or drain
  models that no tenant owns. Only the VRAM checks apply to them, and only
  when `vramReserve` or `vramExternal` is set. Give each GPU model a tenant,
  or a `vram`.
- **Lower tenants stay blocked after the higher workload ended.** The
  condition endpoint stopped answering while it read true, and a failed
  probe keeps that reading. The first failure in a row logs a warning:
  `tenants: <name> (priority N) condition probe failed (1 in a row): <error>;
  keeping wants GPU: true from the reading at <reading time>
  time=<UTC>`. `<reading time>` is when the kept reading was taken; `time`
  is when this probe failed, the same instant `GET /api/tenants` reports as
  `condition.lastErrorAt`. The next successful probe logs `tenants: <name>
  (priority N) condition probe recovered after N failed polls time=<UTC>`,
  where `time` is that reading's `condition.probedAt`. `GET /api/tenants`
  shows the count under `condition.errors`. Bring the endpoint back, or have
  it answer false while the workload is down. A probe slower than `interval`
  fails every poll; raise `interval`.
- **A tenant without a `condition` stops a lower model only when its own
  request loads.** Once the model is loaded and idle, lower requests may swap
  it out again.
- **Requests hang under `hold`.** They wait for as long as the higher tenant
  wants the GPU or has a request waiting for it. Use `onBlocked: refuse` when
  clients would rather retry.
- **A render is cut off.** The drain waits at most `unloadTimeout`. Raise the
  model's `unloadTimeout` to cover your longest job plus the time `drain`
  takes; a job that uses up the whole `unloadTimeout` leaves none for `drain`.
- **Every stop takes the full `unloadTimeout`.** The busy endpoint is
  unreachable, answers something other than JSON, or takes longer than
  `interval`, so every probe fails and counts as busy. The drain logs `busy
  probe failed: <error>` warnings and `GET /api/tenants` shows the count
  under `busy.errors`. Fix the URL or port, or raise `interval` past the
  endpoint's response time.
- **The reserve holds nothing.** When hardware detection reports no
  accelerator memory, the reserve is not enforced: startup logs `tenants:
  vramReserve=... not enforced` and `GET /api/tenants` shows `"totalMiB":
  null`. On unified-memory machines (Apple silicon, GB10) the total is system
  memory.
- **Some GPU memory belongs to nobody the config names.** The broker computes
  `unknownMiB`, the GPU memory in use less the `vram` of everything running
  less `vramExternal`. Above 256 MiB it logs `tenants: unknown VRAM user: <N>
  MiB` (again only when the figure moves by more than 256 MiB). A model with
  no `vram` shows up here as well, and its memory counts against every later
  load. `GET /api/tenants` reports `externalMiB`, `measuredMiB` and
  `unknownMiB` under `vram`.
- **Loads are only checked against declared `vram`.** Without `nvidia-smi`
  (a Mac, or a container without the GPU tools) the measured check is
  skipped: startup logs `tenants: GPU memory is not measured`, and
  `measuredMiB` and `unknownMiB` read `null`.
- **A model waits forever under the reserve.** A tenant whose `vram` plus the
  reserve exceeds the total can never load; startup logs `tenants: <name> can
  never load`. Lower one of the two.
- **Something happened and you want to know why.** Read the decision log
  lines or `GET /api/tenants`, below.

## Watching decisions and state

Every hold, refuse, drain step, stop and load of a tenant's model writes one
info line with the time, tenant, model, action, the probe reading it rests on
(raw value included) and the reason:

```text
tenants: decision time=2026-10-04T20:15:02.1Z tenant=chat model=qwen action=hold probe="condition of game-streaming: true (HTTP 200, active=true)" reason="model qwen (tenant chat, priority 1) is blocked: tenant game-streaming (priority 100) wants the GPU"
tenants: decision time=2026-10-04T20:15:03.4Z tenant=comfy model=comfy action=drain probe="busy true (HTTP 200, exec_info.queue_remaining=1)" reason="busy, waiting"
```

Condition changes log as one line:

```text
tenants: <name> (priority N) condition true (...); wants GPU: true time=<UTC>
```

`time` is when the probe read it, the same instant `GET /api/tenants` reports
as `condition.probedAt` until the next poll.
The same decisions go out on `GET /api/events` as `tenantDecision` messages
whose data is `{time, tenant, model, action, probe, reason}`.

`GET /api/tenants` returns the VRAM accounting and each tenant, highest
priority first:

```json
{"vram": {"totalMiB": 24576, "reserveMiB": 4096, "enforced": true,
  "running": [{"tenant": "comfy", "vramMiB": 12000}], "usedMiB": 12000},
 "tenants": [{"name": "comfy", "priority": 10, "vramMiB": 12000, "onBlocked": "hold",
  "models": ["comfy"], "wantsGPU": false, "condition": null,
  "busy": {"result": false, "raw": "HTTP 200, exec_info.queue_remaining=0", "probedAt": "2026-10-04T20:15:09Z"},
  "draining": false, "drains": 3, "stopping": false, "waiting": false,
  "loaded": [{"model": "comfy", "state": "ready"}], "held": 0}]}
```

`condition` and `busy` are `null` when not configured, and their `result` is
`null` before the first reading. A failed probe leaves `result` as it was and
adds `errors` (failures since the last reading, left out once one succeeds),
`lastError` and `lastErrorAt`. For `condition`, the decision line's probe also
ends with `; failed probes since: N, latest: <error>`. A tenant whose
condition endpoint has timed out twice since it last read true:

```json
"condition": {"result": true, "raw": "HTTP 200, active=true", "probedAt": "2026-10-04T20:15:02Z",
  "errors": 2, "lastError": "Get \"http://127.0.0.1:9000/session\": context deadline exceeded",
  "lastErrorAt": "2026-10-04T20:15:12Z"}
```

The busy probe only runs during a drain, so `busy` is the latest drain's
reading. `drains` counts the drains run since startup, one per stop
episode. `held` counts requests waiting at the
tenant gate, not requests queued behind a swap.
