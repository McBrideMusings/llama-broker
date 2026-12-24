---
title: Observability, storage and history
summary: Use logs, metrics, captures and the Requests page to diagnose requests and retain useful history.
category: guides
tags: [operations, logs, metrics, activity, captures, stdout, http]
config_keys: [logLevel, logToStdout, metricsMaxInMemory, captureBuffer, store.path, store.keepDays, ui.callers]
updated: 2026-12-23
---

# Observability, storage and history

Use the web UI's Requests page for request timing, its Logs page for GPU events
and for process and proxy failures, and metrics for trends. `metricsMaxInMemory` and
`captureBuffer` bound retained in-memory data; increase them only when the
memory cost is acceptable.

`metricsMaxInMemory` counts served requests only. Requests a tenant rule
refuses are capped apart at the newest 100, also with `store.path` set; see
`guides/routing/tenants`.

```yaml
logLevel: debug
logToStdout: "proxy,http"
metricsMaxInMemory: 1000
captureBuffer: 100
```

## Saved history

Without `store.path`, requests and GPU events are lost on restart. With it they
stay until they are `store.keepDays` days old (30 by default). `ui.callers`
names the addresses requests come from.

```yaml
store:
  path: /data/history.sqlite
  keepDays: 30
ui:
  callers:
    "192.0.2.10": "build server"
```

- `GET /api/history/events` lists GPU events: requests refused or held, models
  loaded and stopped, and problems. Repeats within 5 minutes are one line with
  a count. It returns the newest 500; `limit`, `search`, `days` and `kind`
  change that.
- `GET /api/history/daily?days=7&tz=America/New_York` counts requests per day.

What goes wrong: history that disappears after a restart means `store.path` is
unset, or points inside a container without a volume.

## Log streams

llama-swap keeps three log streams, each with its own endpoint, `GET /logs/stream/<stream>`:

- `proxy`: llama-swap's own messages, such as model swaps, loading and errors.
- `upstream`: a copy of the upstream processes' stdout and stderr.
- `http`: one access log line per HTTP request (client, method, path, status,
  size, duration).

`logToStdout` chooses which streams are also written to stdout. It takes a
comma separated list such as `"proxy,http"` or `"upstream,http"`, or one of
`"both"` (every stream) and `"none"`. The default is `"proxy"`.

What goes wrong:

- HTTP access lines used to be part of the proxy log. With the default
  `"proxy"` they no longer reach stdout. Use `"proxy,http"` to keep them.
- A value outside the list, like `true` or `"proxy,debug"`, fails config
  loading.
- `logToStdout` is read at startup only. Restart llama-swap after changing it.

Do not put secrets in captures or debug logs. Reduce retention after diagnosing
an issue.
