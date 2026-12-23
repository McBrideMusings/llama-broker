# Models

A model's process starts on its first request, one swaps out another, and it
can be unloaded by hand.

## Sub-features

- `load`: the first request starts the process
- `swap`: a request for another model stops the running one
- `unload`: by model or all at once

## How to get to it (user POV)

A request for the model, the Models page in the UI, or the unload routes.

## Driving it with curl

Preconditions: the broker passes the doctor and `$RUN/gpu-wanted` is absent.

```sh
ask() { curl -s -o /dev/null -w '%{http_code}\n' -m 60 $B/v1/chat/completions -H 'Content-Type: application/json' -d "{\"model\":\"$1\",\"messages\":[]}"; }
running() { curl -s $B/running | jq -c '[.running[]|{model,state}]'; }
ask low;  running                               # [{"model":"low","state":"ready"}]
ask high; running                               # high replaces low
curl -s -X POST $B/api/models/unload/high; running   # []
ask low; curl -s -X POST $B/api/models/unload; running   # {"msg":"ok"}, then []
```

Log lines: `<low> Health check passed` on each load, `shutting down...` from the
upstream on each stop, and `tenants:` decision lines.

## Gotchas

- The `slow` model holds the GPU for its whole 20 s answer; a swap waits for it.
