<script module lang="ts">
  import { getJSON, type BrokerEvent, type ComfyQueue, type EventHistory, type Tenants } from "../lib/broker";
  import type { ActivityPage } from "../lib/types";

  // Kept while another tab is open, so coming back shows the last answer at once.
  let tenants = $state<Tenants | null>(null);
  let comfy = $state<ComfyQueue | null>(null);
  let events = $state<BrokerEvent[]>([]);
  let problems = $state<BrokerEvent[]>([]);
  let refusedCallers = $state<Record<string, string>>({});
  let failure = $state("");

  // Neither tenant conditions nor ComfyUI's queue send events, so this page
  // asks while it is open.
  async function readGPU(): Promise<void> {
    try {
      [tenants, comfy] = await Promise.all([
        getJSON<Tenants>("/api/tenants"),
        getJSON<ComfyQueue>("/api/comfyui/queue"),
      ]);
      failure = "";
    } catch (error) {
      failure = `The broker did not answer (${(error as Error).message})`;
    }
  }

  async function readHistory(): Promise<void> {
    try {
      events = (await getJSON<EventHistory>("/api/history/events?days=1&kind=refused")).events;
      problems = (await getJSON<EventHistory>("/api/history/events?days=1&kind=problem&kind=failed&limit=5")).events;
      const refused = await getJSON<ActivityPage>("/api/metrics/activity?errors=1&limit=200");
      const callers: Record<string, string> = {};
      // Newest first, so the first row seen for a model is its latest.
      for (const row of refused.data) {
        if (row.metadata?.refused) callers[row.model] ??= row.src;
      }
      refusedCallers = callers;
    } catch (error) {
      console.error(error);
    }
  }

  export function load(): void {
    void readGPU();
    void readHistory();
  }
</script>

<script lang="ts">
  import { onMount } from "svelte";
  import { PowerOff, TriangleAlert, X } from "@lucide/svelte";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Table from "$lib/components/ui/table/index.js";
  import * as Dialog from "$lib/components/ui/dialog/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { inflightRequestEntries, models, uiConfig, cancelInflightRequest, unloadSingleModel } from "../stores/api";
  import {
    COMFY_MODEL,
    callerName,
    eventText,
    gigabytes,
    headline,
    memorySegments,
    modelName,
    post,
    tenantName,
  } from "../lib/broker";
  import { formatRelativeTime, formatUptime } from "../lib/format";
  import { liveElapsedMs } from "../lib/inflight";
  import type { Model } from "../lib/types";

  const colors = ["bg-fuchsia-600", "bg-sky-600", "bg-rose-600", "bg-lime-600", "bg-amber-600", "bg-violet-600"];

  let now = $state(performance.now());
  let unloading = $state<Model | null>(null);

  onMount(() => {
    load();
    const timers = [
      setInterval(() => void readGPU(), 2000),
      setInterval(() => void readHistory(), 10000),
      setInterval(() => (now = performance.now()), 1000),
    ];
    return () => timers.forEach(clearInterval);
  });

  interface Row {
    key: string;
    state: "running" | "loading" | "queued";
    what: string;
    detail: string;
    who: string;
    time: string;
    cancel: () => Promise<void>;
  }

  const order = { running: 0, loading: 1, queued: 2 };

  // The tenant that wants the GPU says more than the scheduler's full reason.
  function waitingFor(model: string, reason = ""): string {
    const wants = tenants?.tenants.find((t) => t.wantsGPU);
    if (!reason || !wants || wants.models.includes(model)) return reason;
    return `waiting for ${tenantName(wants.name, tenants!.tenants, $models)} to finish`;
  }

  let rows = $derived.by((): Row[] => {
    // Most requests are over in milliseconds: shown, they only blink.
    const lasting = $inflightRequestEntries.filter(
      (r) => liveElapsedMs(r.elapsed_ms, r.client_received_at_ms, now) >= 1000,
    );
    const requests: Row[] = lasting.map((r) => ({
      key: `request-${r.id}`,
      state: (r.phase ?? "running") as Row["state"],
      what: modelName(r.model, $models),
      detail: waitingFor(r.model, r.waiting_for),
      who: callerName(r.remote_ip, $uiConfig.callers ?? {}),
      time: formatUptime(liveElapsedMs(r.elapsed_ms, r.client_received_at_ms, now)),
      cancel: () => cancelInflightRequest(r.id),
    }));
    const jobs: Row[] = (comfy?.jobs ?? []).map((job) => ({
      key: `job-${job.id}`,
      state: job.state,
      what: `ComfyUI job: ${job.kind}`,
      detail: "",
      who: "",
      time: "",
      cancel: () => post(`/api/comfyui/queue/${encodeURIComponent(job.id)}/cancel`),
    }));
    return [...jobs, ...requests].sort((a, b) => order[a.state] - order[b.state]);
  });

  let segments = $derived(tenants ? memorySegments(tenants, $models) : []);
  let used = $derived(tenants?.vram.measuredMiB ?? segments.reduce((sum, s) => sum + s.mib, 0));
  // Declared needs can add up to more than the card holds.
  let total = $derived(Math.max(tenants?.vram.totalMiB ?? 0, used));
  let table = $derived($models.filter((m) => !m.peerID && m.id !== COMFY_MODEL));
  let refused = $derived(
    events.filter((e) => e.kind === "refused" && Date.now() - Date.parse(e.last_time) < 3_600_000),
  );
  // One line per model: the history is newest first.
  let turnedAway = $derived.by(() => {
    const byModel = new Map<string, { model: string; count: number; latest: string }>();
    for (const e of refused) {
      const model = e.model ?? "";
      const line = byModel.get(model) ?? { model, count: 0, latest: e.last_time };
      line.count += e.count;
      byModel.set(model, line);
    }
    return [...byModel.values()];
  });

  function usedFor(model: Model): string {
    if (model.description) return model.description;
    const tenant = tenants?.tenants.find((t) => t.models.includes(model.id));
    return tenant ? tenant.name : "";
  }

  function memoryOf(id: string): string {
    const mib = tenants?.vram.modelsMiB?.[id];
    return mib ? gigabytes(mib) : "not counted";
  }

  async function act(action: () => Promise<void>): Promise<void> {
    try {
      await action();
      await readGPU();
    } catch (error) {
      failure = (error as Error).message;
    }
  }
</script>

<div class="flex flex-col gap-4">
  {#if failure}
    <p class="text-destructive text-sm" role="alert">{failure}</p>
  {/if}

  <Card.Root class="gap-3 p-4">
    <div class="flex flex-wrap items-baseline justify-between gap-2">
      <h1 class="text-lg font-semibold">{headline(tenants, $models)}</h1>
      {#if tenants && total > 0}
        <span class="text-muted-foreground text-sm">{gigabytes(total - used)} free of {gigabytes(total)}</span>
      {/if}
    </div>
    <div class="bg-muted flex h-9 w-full overflow-hidden rounded-md">
      {#each segments as segment, i (segment.name)}
        <div
          class="{colors[i % colors.length]} flex items-center justify-center overflow-hidden text-xs font-medium whitespace-nowrap text-white"
          style="width:{total > 0 ? (segment.mib / total) * 100 : 0}%"
          title="{segment.name}: {gigabytes(segment.mib)}"
        >
          {segment.mib / total > 0.2 ? segment.name : ""}
        </div>
      {/each}
    </div>
  </Card.Root>

  <Card.Root class="gap-0 p-0">
    <h2 class="p-4 pb-2 text-sm font-semibold">Now and next{rows.length > 5 ? ` · ${rows.length}` : ""}</h2>
    <!-- Five rows high whatever it holds, so nothing below moves as requests come and go. -->
    <div class="h-62 overflow-y-auto">
    {#each rows as row (row.key)}
      <div class="flex items-center gap-3 border-t px-4 py-2.5 text-sm">
        <Badge class="w-20" variant={row.state === "queued" ? "outline" : "default"}>{row.state}</Badge>
        <div class="min-w-0 flex-1">
          <div class="font-medium break-words">{row.what}</div>
          {#if row.detail}<div class="text-muted-foreground text-xs">{row.detail}</div>{/if}
        </div>
        <span class="text-muted-foreground hidden shrink-0 sm:block">{row.who}</span>
        {#if row.time}<span class="text-muted-foreground shrink-0 text-right tabular-nums">{row.time}</span>{/if}
        <Button variant="ghost" size="icon-sm" title="Cancel" aria-label="Cancel {row.what}" onclick={() => act(row.cancel)}>
          <X />
        </Button>
      </div>
    {:else}
      <p class="text-muted-foreground border-t px-4 py-3 text-sm">Nothing running or waiting.</p>
    {/each}
    </div>
  </Card.Root>

  <Card.Root class="overflow-x-auto p-0">
    <Table.Root>
      <Table.Header>
        <Table.Row>
          <Table.Head>Model</Table.Head>
          <Table.Head class="hidden sm:table-cell">Used for</Table.Head>
          <Table.Head>State</Table.Head>
          <Table.Head class="text-right">Memory</Table.Head>
          <Table.Head><span class="sr-only">Unload</span></Table.Head>
        </Table.Row>
      </Table.Header>
      <Table.Body>
        {#each table as model (model.id)}
          <Table.Row>
            <Table.Cell class="font-medium break-all whitespace-normal sm:break-normal">{model.name || model.id}</Table.Cell>
            <Table.Cell class="text-muted-foreground hidden sm:table-cell">{usedFor(model)}</Table.Cell>
            <Table.Cell>
              <Badge variant={model.state === "ready" ? "secondary" : "outline"}>
                {model.state === "ready" ? "loaded" : model.state === "starting" ? "loading" : model.state}
              </Badge>
            </Table.Cell>
            <Table.Cell class="text-right whitespace-nowrap">{memoryOf(model.id)}</Table.Cell>
            <Table.Cell class="text-right">
              {#if model.state === "ready"}
                <Button variant="ghost" size="icon-sm" title="Unload" aria-label="Unload {model.name || model.id}" onclick={() => (unloading = model)}>
                  <PowerOff />
                </Button>
              {/if}
            </Table.Cell>
          </Table.Row>
        {/each}
      </Table.Body>
    </Table.Root>
  </Card.Root>

  <div class="grid gap-4 lg:grid-cols-2">
    <Card.Root class="gap-2 p-4">
      <h2 class="text-sm font-semibold">Turned away, not queued</h2>
      {#each turnedAway as line (line.model)}
        <p class="text-sm">
          {modelName(line.model, $models)}
          <span class="text-muted-foreground">
            · {line.count} {line.count === 1 ? "time" : "times"}{refusedCallers[line.model]
              ? ` from ${callerName(refusedCallers[line.model], $uiConfig.callers ?? {})}`
              : ""}, latest {formatRelativeTime(line.latest)}
          </span>
        </p>
      {:else}
        <p class="text-muted-foreground text-sm">Nothing in the last hour.</p>
      {/each}
    </Card.Root>
    <Card.Root class="gap-2 p-4">
      <h2 class="flex items-center gap-2 text-sm font-semibold">
        {#if problems.length > 0}<TriangleAlert class="size-4 text-amber-500" />{/if}Needs a look
      </h2>
      {#each problems as e (e.id)}
        <p class="text-sm">
          {eventText(e, tenants?.tenants ?? [], $models)}
          <span class="text-muted-foreground">· {formatRelativeTime(e.last_time)}</span>
        </p>
      {:else}
        <p class="text-muted-foreground text-sm">No problems in the last day.</p>
      {/each}
    </Card.Root>
  </div>
</div>

<Dialog.Root open={unloading !== null} onOpenChange={(open) => !open && (unloading = null)}>
  <Dialog.Content>
    {#if unloading}
      <Dialog.Header>
        <Dialog.Title>Unload {modelName(unloading.id, $models)}?</Dialog.Title>
        <Dialog.Description>Requests it is answering now are cut off.</Dialog.Description>
      </Dialog.Header>
      <Dialog.Footer>
        <Button variant="outline" onclick={() => (unloading = null)}>Keep it</Button>
        <Button
          variant="destructive"
          onclick={() => {
            const id = unloading!.id;
            unloading = null;
            void act(() => unloadSingleModel(id));
          }}>Unload</Button
        >
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
