# Web UI

The pages the broker serves under `/ui/`: GPU, Requests and Logs.

## Sub-features

- `gpu`: who has the GPU, what runs and waits, each model, unload, turned away
- `requests`: history by day, filter, errors only, a request's contents
- `logs`: GPU events, broker log, model output

## How to get to it (user POV)

`$B/ui/`, `$B/ui/#/requests`, `$B/ui/#/logs`, or the three links.

## Driving it with a headless browser

Preconditions: launched with `serve.sh --ui`, and the doctor passes.

1. Open `$B/ui/#/`. Send a chat request to `slow` with curl: within 2 s "Now and
   next" shows it as `loading`, then `running`.
2. Click its `Cancel`; the row goes.
3. Click the `low` row's `Unload`, then `Unload` in the dialog; the row reads
   `stopped` and `/running` no longer lists it.
4. Create the `gpu-wanted` file in the run dir (see `tenants.md`): the headline
   names `high`, and a request to `low` appears under "Turned away, not queued".
5. Open Requests: the row for each request is there; click a model name to see
   its contents.
6. Open Logs: "What happened" lists the loads and refusals in order.

Screenshot each page. State: `/api/tenants`, `/api/history/events`.

## Gotchas

- A change under `ui/` needs a relaunch with `--ui`, then a new browser session:
  changing only the `#/` part of the URL does not reload the page.
- A broker built without `--ui` serves no web pages.
- The test config has no ComfyUI and no `store.path`, so there are no ComfyUI
  jobs and history is lost when the broker stops.
- Do not run `make test-ui` while `serve.sh --ui` builds: both install
  `ui/node_modules`.
