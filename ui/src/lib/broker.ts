// What the broker says about the GPU, and the words the pages put on it.
import type { Model } from "./types";

export const COMFY_MODEL = "comfyui_auto";

export interface Tenant {
  name: string;
  models: string[];
  wantsGPU: boolean;
}

export interface Tenants {
  vram: {
    totalMiB: number | null;
    measuredMiB: number | null;
    running: { tenant: string; model?: string; vramMiB: number }[];
    modelsMiB?: Record<string, number> | null;
  };
  tenants: Tenant[];
}

export interface ComfyJob {
  id: string;
  state: "running" | "queued";
  kind: string;
}

export interface ComfyQueue {
  configured: boolean;
  reachable: boolean;
  jobs: ComfyJob[];
}

export type EventKind = "refused" | "held" | "stopping" | "problem" | "loaded" | "stopped" | "failed";

export interface BrokerEvent {
  id: number;
  time: string;
  last_time: string;
  kind: EventKind;
  tenant?: string;
  model?: string;
  message?: string;
  count: number;
}

export interface EventHistory {
  events: BrokerEvent[];
  keep_days: number;
}

export interface DayCount {
  day: string;
  served: number;
  errors: number;
  refused: number;
}

export async function getJSON<T>(url: string): Promise<T> {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`${url}: ${response.status}`);
  return (await response.json()) as T;
}

export async function post(url: string): Promise<void> {
  const response = await fetch(url, { method: "POST" });
  if (!response.ok) throw new Error(`${url}: ${response.status}`);
}

export function modelName(id: string, models: Model[]): string {
  if (id === COMFY_MODEL) return "ComfyUI";
  return models.find((m) => m.id === id)?.name || id;
}

export function tenantName(name: string, tenants: Tenant[], models: Model[]): string {
  const tenant = tenants.find((t) => t.name === name);
  if (tenant?.models.includes(COMFY_MODEL)) return "ComfyUI";
  return tenant?.models.length === 1 ? modelName(tenant.models[0], models) : name;
}

// A source is an address with the way it was learned in front: "ip:10.0.0.1".
export function callerName(source: string, callers: Record<string, string> = {}): string {
  const address = source.replace(/^(ip|xff):/, "");
  return callers[address] ?? (address || "-");
}

export function gigabytes(mib: number): string {
  return `${(mib / 1024).toFixed(1)} GB`;
}

export function headline(state: Tenants | null, models: Model[]): string {
  if (!state) return "Reading the GPU…";
  const wants = state.tenants.find((t) => t.wantsGPU);
  if (wants) return `${tenantName(wants.name, state.tenants, models)} has the GPU`;
  const loaded = models.filter((m) => !m.peerID && m.id !== COMFY_MODEL && m.state === "ready").length;
  if (loaded === 0) return "The GPU is free";
  return `${loaded} ${loaded === 1 ? "model is" : "models are"} loaded`;
}

export interface Segment {
  name: string;
  mib: number;
}

// The parts of GPU memory in use, biggest first. Memory nobody declared belongs
// to the tenant that wants the GPU, when one does.
export function memorySegments(state: Tenants, models: Model[]): Segment[] {
  const segments = state.vram.running
    .filter((r) => r.vramMiB > 0)
    .map((r) => ({
      name: r.model ? modelName(r.model, models) : tenantName(r.tenant, state.tenants, models),
      mib: r.vramMiB,
    }));
  const rest = (state.vram.measuredMiB ?? 0) - segments.reduce((sum, s) => sum + s.mib, 0);
  if (rest > 512) {
    const wants = state.tenants.find((t) => t.wantsGPU);
    segments.push({ name: wants ? tenantName(wants.name, state.tenants, models) : "Other programs", mib: rest });
  }
  // One part per name: the list is keyed by it.
  const byName = new Map<string, number>();
  for (const s of segments) byName.set(s.name, (byName.get(s.name) ?? 0) + s.mib);
  return [...byName].map(([name, mib]) => ({ name, mib })).sort((a, b) => b.mib - a.mib);
}

export function eventText(e: BrokerEvent, tenants: Tenant[], models: Model[]): string {
  const subject = e.model
    ? modelName(e.model, models)
    : tenantName(e.tenant ?? "", tenants, models);
  const times = e.count > 1 ? ` ${e.count} times` : "";
  switch (e.kind) {
    case "refused":
      return `${subject} turned away${times}`;
    case "held":
      return `${subject} held in the queue${times}`;
    case "stopping":
      return `Stopping ${subject}`;
    case "problem":
      return `Problem: the check on ${tenantName(e.tenant ?? "", tenants, models)} failed${times}`;
    case "loaded":
      return `${subject} loaded`;
    case "stopped":
      return `${subject} stopped`;
    case "failed":
      return `Problem: ${subject} failed to load`;
  }
}

export function isProblem(e: BrokerEvent): boolean {
  return e.kind === "problem" || e.kind === "failed";
}
