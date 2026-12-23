# Tenants

A higher-priority tenant that wants the GPU, or has a request waiting for it,
stops or holds back the models of lower ones. The rules are in
`docs/kb/guides/routing/tenants.md`.

## Sub-features

- `condition`: the tenant wants the GPU, lower models are stopped and refused
- `release`: the condition ends and lower models load again
- `waiting`: a queued higher request refuses new lower ones
- `evictAfter`: a queued higher request cuts off a tenant that allows it

## How to get to it (user POV)

A request for a model, while another workload wants the GPU.

## Driving it with curl

Preconditions: the broker passes the doctor.

```sh
ask() { curl -s -i -m 60 $B/v1/chat/completions -H 'Content-Type: application/json' -d "{\"model\":\"$1\",\"messages\":[]}"; echo; }
tenants() { curl -s $B/api/tenants | jq -c '.tenants[]|{name,wantsGPU,waiting,held,loaded}'; }
```

`condition` and `release`:

```sh
ask low; touch $RUN/gpu-wanted; sleep 3   # low loads, then is stopped
ask low                                   # 429, Retry-After: 65, code tenant_blocked, "tenant render (priority 10) wants the GPU"
tenants                                   # render wantsGPU true, chat loaded []
rm $RUN/gpu-wanted; sleep 3
ask low                                   # 200
```

`waiting`:

```sh
ask slow >$RUN/slow.out & sleep 2         # in flight for about 20 s
ask high >$RUN/high.out & sleep 2         # queued behind it
ask low                                   # 429, "has a request waiting for the GPU"
tenants                                   # render waiting true, chat loaded slow
wait; head -1 $RUN/slow.out $RUN/high.out # both 200: the running answer finished first
```

`evictAfter`:

```sh
ask batch >$RUN/batch.out & sleep 2       # in flight for about 20 s
time ask high                             # 200 after about 7 s, against about 19 s behind slow
wait; cat $RUN/batch.out                  # 429, "was cut off for a higher-priority tenant"
```

Log lines: `grep 'tenants:' $RUN/broker.log` shows `action=load`,
`action=stop`, `action=refuse` with `probe=` and `reason=`, and
`condition true (exit 0); wants GPU: true`.

## Gotchas

- The condition is polled every second; wait 3 s after touching or removing
  the file.
- Remove `$RUN/gpu-wanted` before driving anything else, or `chat` stays refused.
- The config has no `vram`, `busy`, `drain` or `idleLoad`.
  A change to one of those adds it to the YAML in `tools/serve.sh`.
