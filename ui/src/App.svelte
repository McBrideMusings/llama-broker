<script lang="ts">
  import { onMount } from "svelte";
  import Router, { location } from "svelte-spa-router";
  import { Activity, Gauge, Monitor, Moon, ScrollText, Sun } from "@lucide/svelte";
  import { Button } from "$lib/components/ui/button/index.js";
  import * as Select from "$lib/components/ui/select/index.js";
  import ConnectionStatus from "./components/ConnectionStatus.svelte";
  import Gpu, { load as loadGpu } from "./routes/Gpu.svelte";
  import Requests, { load as loadRequests } from "./routes/Requests.svelte";
  import Logs, { load as loadLogs } from "./routes/Logs.svelte";
  import { activeProfile, enableAPIEvents, profiles, setActiveProfile } from "./stores/api";
  import { connectionState, initSystemThemeListener, isDarkMode, themeMode, toggleTheme } from "./stores/theme";

  const routes = {
    "/": Gpu,
    "/requests": Requests,
    "/logs": Logs,
    "*": Gpu,
  };

  const nav = [
    { href: "/", label: "GPU", icon: Gauge },
    { href: "/requests", label: "Requests", icon: Activity },
    { href: "/logs", label: "Logs", icon: ScrollText },
  ];

  const noProfile = "__none__";
  let current = $derived(nav.some((n) => n.href === $location) ? $location : "/");

  $effect(() => {
    document.documentElement.classList.toggle("dark", $isDarkMode);
  });

  $effect(() => {
    const icon = $connectionState === "connecting" ? "\u{1F7E1}" : $connectionState === "connected" ? "\u{1F7E2}" : "\u{1F534}";
    document.title = `${icon} llama-broker`;
  });

  onMount(() => {
    const cleanupSystemTheme = initSystemThemeListener();
    enableAPIEvents(true);
    loadGpu();
    loadRequests();
    loadLogs();
    return () => {
      cleanupSystemTheme();
      enableAPIEvents(false);
    };
  });
</script>

<div class="bg-background text-foreground flex h-dvh flex-col sm:flex-row">
  <nav class="bg-sidebar flex shrink-0 flex-wrap items-center gap-1 border-b p-2 sm:w-52 sm:flex-col sm:flex-nowrap sm:items-stretch sm:border-r sm:border-b-0">
    <div class="hidden items-center px-2 py-2 sm:flex">
      <ConnectionStatus />
      <span class="text-base font-semibold">llama-broker</span>
    </div>
    <div class="flex items-center sm:hidden"><ConnectionStatus /></div>
    {#each nav as item (item.href)}
      <Button
        variant={current === item.href ? "secondary" : "ghost"}
        class="justify-start"
        href="#{item.href}"
        aria-current={current === item.href ? "page" : undefined}
      >
        <item.icon />{item.label}
      </Button>
    {/each}
    <div class="ml-auto flex items-center gap-2 sm:mt-auto sm:ml-0 sm:justify-between">
      {#if $profiles.length > 0}
        <Select.Root
          type="single"
          value={$activeProfile ?? noProfile}
          onValueChange={(value) => value && void setActiveProfile(value === noProfile ? null : value).catch(console.error)}
        >
          <Select.Trigger class="w-32" aria-label="Active profile">{$activeProfile ?? "No profile"}</Select.Trigger>
          <Select.Content>
            <Select.Item value={noProfile}>No profile</Select.Item>
            {#each $profiles as profile (profile.id)}
              <Select.Item value={profile.id}>{profile.id}</Select.Item>
            {/each}
          </Select.Content>
        </Select.Root>
      {/if}
      <Button variant="ghost" size="icon" onclick={toggleTheme} title="Theme: {$themeMode}">
        {#if $themeMode === "system"}<Monitor />{:else if $themeMode === "light"}<Sun />{:else}<Moon />{/if}
        <span class="sr-only">Change theme</span>
      </Button>
    </div>
  </nav>
  <main class="min-h-0 min-w-0 flex-1 overflow-auto p-4">
    <Router {routes} />
  </main>
</div>
