# Proxy

A client sends an OpenAI-style request, the broker picks the model's process,
starts it if needed, forwards the request and streams the answer back.

## Sub-features

- `plain`: one JSON answer
- `stream`: server-sent events ending in `data: [DONE]`
- `body`: what the upstream receives after filters
- `errors`: unknown model
- `upstream`: `/upstream/<model>/<path>` passthrough

## How to get to it (user POV)

Any OpenAI client pointed at `$B/v1`, or the Playground.

## Driving it with curl

Preconditions: the broker passes the doctor.

```sh
chat() { curl -s -i -m 60 $B/v1/chat/completions -H 'Content-Type: application/json' -d "$1"; echo; }
chat '{"model":"low","messages":[{"role":"user","content":"hi"}]}'                 # 200, chat.completion
chat '{"model":"low","stream":true,"messages":[{"role":"user","content":"hi"}]}'   # data: chunks, then data: [DONE]
chat '{"model":"echo","messages":[]}'                                             # request_body = what the upstream got
chat '{"model":"nope","messages":[]}'                                             # 404, code not_found
curl -s -o /dev/null -w '%{http_code}\n' $B/upstream/low/health                   # 200
```

Log lines: `<low> Health check passed`, then
`Request 127.0.0.1 "POST /v1/chat/completions HTTP/1.1" 200`.
State: `/api/metrics/activity` holds each request with `model`,
`resp_status_code` and `error_msg`; `/api/captures/<id>` holds its headers and
bodies, base64, when `has_capture` is true.

## Gotchas

- A capture's `req_body` is what the client sent. To see what the upstream got,
  use the `echo` model.
- A streamed `fake-model` answer carries no token usage: its activity entry
  shows zero tokens and the log says `no valid JSON data found in stream`. Both
  are expected. Use `echo` when the change reads timings.
- `echo` streams only with `?stream=true` in the URL.
