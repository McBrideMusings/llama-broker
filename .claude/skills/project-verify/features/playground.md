# Web UI

The pages the broker serves under `/ui/`: the Playground, Models, Activity and
Logs.

## Sub-features

- `chat`: send a message in the Playground and read the streamed answer
- `models`: model states, Load model, Unload model, Unload All

## How to get to it (user POV)

`$B/ui/#/playground`, `$B/ui/#/models`, or the sidebar links.

## Driving it with a headless browser

Preconditions: launched with `serve.sh --ui`, and the doctor passes.

Chat:

1. Open `$B/ui/#/playground`.
2. Click the `Model` combobox, then the `low` option.
3. Type into `Type a message...` and click `Send message`.
4. After 3 s the page shows your message, a lorem ipsum answer, `~100 tokens`
   and about `50 t/s`.

Models (after the chat above, so `low` is loaded):

1. Click the sidebar link `Models Toggle models section`.
2. The heading counts `1 READY` and the `low` row reads `READY`.
3. Click its `Unload model`; the row reads `STOPPED` and `/running` is empty.
4. Click the first `Load model`; the `echo` row reads `READY`.
5. Click `Unload All`; the heading counts `0 READY` and `/running` is empty.

Screenshot after the action. State: `/running`, and the newest
`/api/metrics/activity` entry has `req_path` `/v1/chat/completions` and status 200.

## Gotchas

- A change under `ui/` needs a relaunch with `--ui`, then a new browser session:
  changing only the `#/` part of the URL does not reload the page.
- A broker built without `--ui` serves no web pages.
