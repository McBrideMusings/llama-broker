---
title: Configuration overview
summary: Start with one small config.yaml, get one model running, then grow into config.example.yaml as you need more.
category: guides
tags: [getting-started, configuration, minimal, mcp, cmd]
config_keys: [models.*.cmd, models.*.capabilities]
updated: 2026-12-23
---

# Configuration overview

llama-swap's whole setup lives in one YAML file, passed with `-config` when
you start the binary. Models, routing, profiles, peers — everything is one
file you edit incrementally, not separate settings scattered across several
places. (`-config-dir` can split it across multiple files later, but you
don't need that yet.)

## Start smaller than you think

Nothing requires a full configuration before llama-swap will run. The most
useful first step is getting one model running, then adding settings as you
need them, instead of reading it all here.

`cmd` is the only required setting on a model — see
`guides/model-runtime/writing-cmd` for the full picture. Here's a minimal
config for gemma-4-12B in
[Q4_K_M](https://huggingface.co/unsloth/gemma-4-12b-it-GGUF). If you have a
smaller GPU or none at all, use the lighter
[gemma-4-E4B](https://huggingface.co/unsloth/gemma-4-E4B-it-GGUF) instead —
same config, just point `--model` at that GGUF.

```yaml
models:
  gemma-4-12B:
    cmd: |
      llama-server --port ${PORT}
      --model /path/to/gemma-4-12b-it-Q4_K_M.gguf
    capabilities:
      tools: true
```

Recent llama-server builds enable `--jinja` (needed for tool calling) by
default. If the model describes a tool call in prose instead of making one,
your build is older than that — add `--jinja` to `cmd` explicitly. See
`guides/model-runtime/writing-cmd` and
`guides/model-runtime/capabilities-and-model-listings` for more on
`capabilities.tools: true`, which only advertises support in `/v1/models`
and doesn't enable it by itself.

Start llama-swap and open http://localhost:8080:

```bash
llama-swap -config config.yaml -listen localhost:8080
```

`-validate` checks a config file and exits without starting anything, which
is useful while you're still getting the YAML right:

```bash
llama-swap -config config.yaml -validate
```

## Ask, don't grep

Point an MCP client at `http://localhost:8080/api/mcp` and ask it directly —
how do I add a second model, what does `ttl` do, why won't my model load. It
reads the same knowledge base and `config.example.yaml` that back these
articles, so its answers point at the same real settings instead of guessing.
See `guides/api-integration/mcp-endpoint`.

## When you need everything

[`config.example.yaml`](../../../config.example.yaml) documents every setting
llama-swap has, each with its own comment. It's long and covers advanced
cases most configs never touch — treat it as a reference to search, not
something to read top to bottom.

## Related

- `guides/model-runtime/writing-cmd` — the full `cmd` and `proxy` picture
- `guides/model-runtime/capabilities-and-model-listings` — what `capabilities` does and doesn't do
- `guides/model-runtime/troubleshooting-model-wont-load` — when a model won't start
- `reference/config/*` — every setting in `config.example.yaml`, searchable by section
