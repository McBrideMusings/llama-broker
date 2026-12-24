<script module lang="ts">
  import { getJSON, type EventHistory, type Tenant, type Tenants } from "../lib/broker";

  type Tab = "events" | "proxy" | "upstream";
  const pageSize = 500;

  // Kept while another tab is open, so coming back shows the same view.
  let tab = $state<Tab>("events");
  let search = $state("");
  let history = $state<EventHistory | null>(null);
  let tenants = $state<Tenant[]>([]);
  let failure = $state("");
  let limit = $state(pageSize);
  let latest = 0;

  async function read(text: string, count: number): Promise<void> {
    const request = ++latest;
    const query = new URLSearchParams({ limit: String(count) });
    if (text) query.set("search", text);
    try {
      const found = await getJSON<EventHistory>(`/api/history/events?${query}`);
      // A slower, older answer must not replace a newer one.
      if (request !== latest) return;
      history = found;
      tenants = (await getJSON<Tenants>("/api/tenants")).tenants;
      failure = "";
    } catch (error) {
      failure = `The broker did not answer (${(error as Error).message})`;
    }
  }

  export function load(): void {
    void read(search.trim(), limit);
  }
</script>

<script lang="ts">
  import * as Card from "$lib/components/ui/card/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import LogPanel from "../components/LogPanel.svelte";
  import { models } from "../stores/api";
  import { connectLogStreams, proxyLogs, upstreamLogs } from "../stores/logs";
  import { eventText, isProblem } from "../lib/broker";
  import { formatAbsoluteTime } from "../lib/format";

  const tabs: { id: Tab; label: string }[] = [
    { id: "events", label: "What happened" },
    { id: "proxy", label: "Broker log" },
    { id: "upstream", label: "Model output" },
  ];

  $effect(() => {
    const text = search.trim();
    const count = limit;
    // Waits for a pause in typing.
    const first = setTimeout(() => void read(text, count), 250);
    const timer = setInterval(() => void read(text, count), 5000);
    return () => {
      clearTimeout(first);
      clearInterval(timer);
    };
  });

  $effect(() => {
    if (tab === "events") return;
    return connectLogStreams([tab]);
  });

  let lines = $derived((history?.events ?? []).map((e) => ({ e, text: eventText(e, tenants, $models) })));
</script>

<div class="flex h-full flex-col gap-4">
  <div class="flex flex-wrap items-center gap-2">
    {#each tabs as t (t.id)}
      <Button size="sm" variant={tab === t.id ? "secondary" : "outline"} aria-pressed={tab === t.id} onclick={() => (tab = t.id)}>
        {t.label}
      </Button>
    {/each}
    {#if tab === "events"}
      <Input class="ml-auto w-full sm:w-64" placeholder="Search" aria-label="Search" bind:value={search} oninput={() => (limit = pageSize)} />
    {/if}
  </div>

  {#if failure}
    <p class="text-destructive text-sm" role="alert">{failure}</p>
  {/if}

  {#if tab === "events"}
    <Card.Root class="gap-0 p-0">
      {#each lines as { e, text } (e.id)}
        <div class="flex gap-4 border-b px-4 py-2.5 text-sm last:border-b-0">
          <span class="text-muted-foreground shrink-0 tabular-nums">{formatAbsoluteTime(e.time).slice(5)}</span>
          <div class="min-w-0">
            <div class={isProblem(e) ? "text-amber-600 dark:text-amber-500" : ""}>{text}</div>
            {#if e.message}<div class="text-muted-foreground text-xs break-words">{e.message}</div>{/if}
          </div>
        </div>
      {:else}
        <p class="text-muted-foreground px-4 py-3 text-sm">
          {!history ? "" : search ? "Nothing matches." : "Nothing has happened yet."}
        </p>
      {/each}
    </Card.Root>
    {#if history && history.events.length >= limit}
      <Button size="sm" variant="outline" class="self-start" onclick={() => (limit += pageSize)}>Show older</Button>
    {/if}
    {#if history}
      <p class="text-muted-foreground text-xs">Kept for {history.keep_days} days.</p>
    {/if}
  {:else}
    <div class="min-h-0 flex-1">
      {#key tab}
        <LogPanel
          id={tab}
          title={tab === "proxy" ? "Broker log" : "Model output"}
          logData={tab === "proxy" ? $proxyLogs : $upstreamLogs}
        />
      {/key}
    </div>
  {/if}
</div>
