<script module lang="ts">
  import { getJSON, type DayCount } from "../lib/broker";
  import type { ActivityPage } from "../lib/types";

  const pageSize = 50;

  // Kept while another tab is open, so coming back shows the same filters and rows.
  let days = $state(1);
  let search = $state("");
  let errorsOnly = $state(false);
  let page = $state(1);
  let rows = $state<ActivityPage | null>(null);
  let counts = $state<DayCount[]>([]);
  let failure = $state("");
  let latest = 0;

  function currentQuery(): URLSearchParams {
    const start = new Date();
    start.setHours(0, 0, 0, 0);
    start.setDate(start.getDate() - days + 1);
    const query = new URLSearchParams({ limit: String(pageSize), page: String(page), start: start.toISOString() });
    if (search.trim()) query.set("search", search.trim());
    if (errorsOnly) query.set("errors", "1");
    return query;
  }

  async function read(query: URLSearchParams, span: number): Promise<void> {
    const request = ++latest;
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    try {
      const [list, daily] = await Promise.all([
        getJSON<ActivityPage>(`/api/metrics/activity?${query}`),
        getJSON<DayCount[]>(`/api/history/daily?days=${span}&tz=${encodeURIComponent(zone)}`),
      ]);
      // A slower, older answer must not replace a newer one.
      if (request !== latest) return;
      rows = list;
      counts = daily;
      failure = "";
    } catch (error) {
      failure = `The broker did not answer (${(error as Error).message})`;
    }
  }

  export function load(): void {
    void read(currentQuery(), days);
  }
</script>

<script lang="ts">
  import { onDestroy } from "svelte";
  import * as Card from "$lib/components/ui/card/index.js";
  import * as Table from "$lib/components/ui/table/index.js";
  import { Badge } from "$lib/components/ui/badge/index.js";
  import { Button } from "$lib/components/ui/button/index.js";
  import { Input } from "$lib/components/ui/input/index.js";
  import CaptureDialog from "../components/CaptureDialog.svelte";
  import { activityRevision, getCapture, models, uiConfig } from "../stores/api";
  import { callerName, modelName } from "../lib/broker";
  import { formatAbsoluteTime, formatDuration } from "../lib/format";
  import type { ActivityLogEntry, ReqRespCapture } from "../lib/types";

  const ranges = [
    { days: 1, label: "Today" },
    { days: 7, label: "7 days" },
    { days: 30, label: "30 days" },
  ];
  let capture = $state<ReqRespCapture | null>(null);
  let arrived = $state(0);
  let pending: ReturnType<typeof setTimeout> | undefined;

  // At most one re-read a second, however fast requests finish.
  $effect(() => {
    void $activityRevision;
    pending ??= setTimeout(() => {
      pending = undefined;
      arrived++;
    }, 1000);
  });
  onDestroy(() => clearTimeout(pending));

  $effect(() => {
    void arrived;
    const query = currentQuery();
    const span = days;
    // Waits for a pause in typing.
    const timer = setTimeout(() => void read(query, span), 250);
    return () => clearTimeout(timer);
  });

  let most = $derived(Math.max(1, ...counts.map((d) => d.served + d.errors + d.refused)));

  function result(row: ActivityLogEntry): string {
    if (row.metadata?.refused) return "turned away";
    return row.resp_status_code < 400 ? "ok" : String(row.resp_status_code);
  }

  async function show(row: ActivityLogEntry): Promise<void> {
    capture = await getCapture(row.id);
    if (!capture) failure = "The contents of that request are no longer kept.";
  }
</script>

<div class="flex flex-col gap-4">
  <div class="flex flex-wrap items-center gap-2">
    {#each ranges as range (range.days)}
      <Button
        size="sm"
        variant={days === range.days ? "secondary" : "outline"}
        aria-pressed={days === range.days}
        onclick={() => {
          days = range.days;
          page = 1;
        }}>{range.label}</Button
      >
    {/each}
    <Button
      size="sm"
      variant={errorsOnly ? "secondary" : "outline"}
      aria-pressed={errorsOnly}
      onclick={() => {
        errorsOnly = !errorsOnly;
        page = 1;
      }}>Errors only</Button
    >
    <Input
      class="ml-auto w-full sm:w-64"
      placeholder="Filter by model or caller"
      aria-label="Filter by model or caller"
      bind:value={search}
      oninput={() => (page = 1)}
    />
  </div>

  {#if failure}
    <p class="text-destructive text-sm" role="alert">{failure}</p>
  {/if}

  <Card.Root class="gap-2 p-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-sm font-semibold">Requests per day</h2>
      <div class="text-muted-foreground flex gap-3 text-xs">
        <span><span class="mr-1 inline-block size-2 bg-teal-500"></span>answered</span>
        <span><span class="mr-1 inline-block size-2 bg-red-500"></span>errors</span>
        <span><span class="mr-1 inline-block size-2 bg-amber-500"></span>turned away</span>
      </div>
    </div>
    <div class="flex h-24 items-end gap-1">
      {#each counts as day (day.day)}
        <div
          class="flex h-full max-w-24 flex-1 flex-col justify-end"
          title="{day.day}: {day.served} answered, {day.errors} errors, {day.refused} turned away"
        >
          <div class="bg-amber-500" style="height:{(day.refused / most) * 100}%"></div>
          <div class="bg-red-500" style="height:{(day.errors / most) * 100}%"></div>
          <div class="bg-teal-500" style="height:{(day.served / most) * 100}%"></div>
        </div>
      {/each}
    </div>
    <div class="text-muted-foreground flex justify-between text-xs">
      <span>{counts[0]?.day ?? ""}</span>
      {#if counts.length > 1}<span>{counts[counts.length - 1].day}</span>{/if}
    </div>
  </Card.Root>

  <Card.Root class="overflow-x-auto p-0">
    <Table.Root>
      <Table.Header>
        <Table.Row>
          <Table.Head>Time</Table.Head>
          <Table.Head>Model</Table.Head>
          <Table.Head class="hidden sm:table-cell">Caller</Table.Head>
          <Table.Head>Result</Table.Head>
          <Table.Head class="text-right">Took</Table.Head>
        </Table.Row>
      </Table.Header>
      <Table.Body>
        {#each rows?.data ?? [] as row (row.id)}
          <Table.Row>
            <Table.Cell class="text-muted-foreground whitespace-nowrap tabular-nums">
              {days === 1 ? formatAbsoluteTime(row.timestamp).slice(11) : formatAbsoluteTime(row.timestamp).slice(5)}
            </Table.Cell>
            <Table.Cell class="max-w-32 truncate font-medium sm:max-w-none">
              {#if row.has_capture}
                <button class="hover:underline" title="Show the request and answer" onclick={() => show(row)}>
                  {modelName(row.model, $models)}
                </button>
              {:else}
                {modelName(row.model, $models)}
              {/if}
            </Table.Cell>
            <Table.Cell class="hidden sm:table-cell">{callerName(row.src, $uiConfig.callers ?? {})}</Table.Cell>
            <Table.Cell title={row.error_msg}>
              <Badge variant={row.resp_status_code < 400 ? "secondary" : "destructive"}>{result(row)}</Badge>
            </Table.Cell>
            <Table.Cell class="text-right whitespace-nowrap">
              {formatDuration(row.duration_ms, { precision: 1, subSecondMs: true })}
            </Table.Cell>
          </Table.Row>
        {:else}
          <Table.Row>
            <Table.Cell colspan={5} class="text-muted-foreground">{rows ? "No requests." : ""}</Table.Cell>
          </Table.Row>
        {/each}
      </Table.Body>
    </Table.Root>
  </Card.Root>

  {#if rows && rows.total_pages > 1}
    <div class="flex items-center justify-end gap-2 text-sm">
      <span class="text-muted-foreground">Page {page} of {rows.total_pages} · {rows.total} requests</span>
      <Button size="sm" variant="outline" disabled={page <= 1} onclick={() => page--}>Newer</Button>
      <Button size="sm" variant="outline" disabled={page >= rows.total_pages} onclick={() => page++}>Older</Button>
    </div>
  {/if}
</div>

<CaptureDialog {capture} open={capture !== null} onclose={() => (capture = null)} />
