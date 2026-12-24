import { writable } from "svelte/store";
import type {
  Model,
  APIEventEnvelope,
  ReqRespCapture,
  InFlightStats,
  InflightRequestEntry,
  UIConfig,
  Profile,
  ProfileState,
} from "../lib/types";
import { connectionState } from "./theme";

// Stores
export const models = writable<Model[]>([]);
export const profiles = writable<Profile[]>([]);
export const activeProfile = writable<string | null>(null);

export const activityRevision = writable<number>(0);
export const inFlightRequests = writable<number>(0);
export const inflightRequestEntries = writable<InflightRequestEntry[]>([]);
const defaultUIConfig = (): UIConfig => ({
  activity: { session_id: ["X-Session-ID", "X-Litellm-Session-Id"] },
});
export const uiConfig = writable<UIConfig>(defaultUIConfig());
let apiEventSource: EventSource | null = null;
let profileRevision = 0;
export function enableAPIEvents(enabled: boolean): void {
  if (!enabled) {
    apiEventSource?.close();
    apiEventSource = null;
    activityRevision.set(0);
    inFlightRequests.set(0);
    inflightRequestEntries.set([]);
    uiConfig.set(defaultUIConfig());
    profiles.set([]);
    activeProfile.set(null);
    profileRevision++;
    return;
  }

  let retryCount = 0;
  const initialDelay = 1000; // 1 second

  const connect = () => {
    apiEventSource?.close();
    apiEventSource = new EventSource("/api/events");

    connectionState.set("connecting");

    apiEventSource.onopen = () => {
      // Clear everything on connect to keep things in sync
      activityRevision.update((n) => n + 1);
      inFlightRequests.set(0);
      inflightRequestEntries.set([]);
      uiConfig.set(defaultUIConfig());
      models.set([]);
      profiles.set([]);
      activeProfile.set(null);
      profileRevision++;
      retryCount = 0;
      connectionState.set("connected");
      void fetchProfiles().catch((error) => console.error(error));
    };

    apiEventSource.onmessage = (e: MessageEvent) => {
      try {
        handleAPIEventMessage(e.data);
      } catch (err) {
        console.error(e.data, err);
      }
    };

    apiEventSource.onerror = () => {
      apiEventSource?.close();
      retryCount++;
      const delay = Math.min(initialDelay * Math.pow(2, retryCount - 1), 5000);
      connectionState.set("disconnected");
      setTimeout(connect, delay);
    };
  };

  connect();
}

export function handleAPIEventMessage(data: string): void {
  const message = JSON.parse(data) as APIEventEnvelope;
  switch (message.type) {
    case "modelStatus": {
      const receivedAt = Date.now();
      const newModels = (JSON.parse(message.data) as Model[]).map((m) =>
        m.uptimeMs !== undefined ? { ...m, readyAt: receivedAt - m.uptimeMs } : m,
      );
      // Sort models by name and id
      newModels.sort((a, b) => {
        return (a.name + a.id).localeCompare(b.name + b.id, undefined, { numeric: true });
      });
      models.set(newModels);
      break;
    }

    case "activity": {
      activityRevision.update((n) => n + 1);
      break;
    }

    case "inflight": {
      const stats = JSON.parse(message.data) as InFlightStats;
      const withReceiptTime = (request: InflightRequestEntry): InflightRequestEntry => ({
        ...request,
        client_received_at_ms: performance.now(),
      });
      inflightRequestEntries.update((current) => {
        let requests = current;
        switch (stats.operation) {
          case "snapshot":
            requests = (stats.requests ?? []).map(withReceiptTime);
            break;
          case "upsert": {
            if (!stats.request) break;
            const received = withReceiptTime(stats.request);
            const index = current.findIndex((request) => request.id === received.id);
            requests = index === -1
              ? [...current, received]
              : current.map((request, i) => i === index ? received : request);
            break;
          }
          case "remove":
            requests = current.filter((request) => request.id !== stats.id);
            break;
        }
        requests.sort((a, b) => {
          const byTime = Date.parse(a.timestamp) - Date.parse(b.timestamp);
          return byTime || a.id.localeCompare(b.id, undefined, { numeric: true });
        });
        inFlightRequests.set(requests.length);
        return requests;
      });
      break;
    }

    case "uiConfig": {
      uiConfig.set(JSON.parse(message.data) as UIConfig);
      break;
    }

    case "profileChanged": {
      const state = JSON.parse(message.data) as Pick<ProfileState, "active">;
      profileRevision++;
      activeProfile.set(state.active);
      break;
    }
  }
}

export async function fetchProfiles(): Promise<ProfileState> {
  const revision = profileRevision;
  const response = await fetch("/api/profiles");
  if (!response.ok) {
    throw new Error(`Failed to list profiles: ${response.status}`);
  }
  const state = await response.json() as ProfileState;
  profiles.set(state.profiles);
  if (profileRevision === revision) activeProfile.set(state.active);
  return state;
}

export async function setActiveProfile(name: string | null): Promise<void> {
  const revision = profileRevision;
  const response = await fetch("/api/profiles/active", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  });
  if (!response.ok) {
    throw new Error(`Failed to switch profile: ${response.status}`);
  }
  const state = await response.json() as Pick<ProfileState, "active">;
  if (profileRevision === revision) activeProfile.set(state.active);
}


export async function unloadSingleModel(model: string): Promise<void> {
  try {
    const response = await fetch(`/api/models/unload/${model}`, {
      method: "POST",
    });
    if (!response.ok) {
      throw new Error(`Failed to unload model: ${response.status}`);
    }
  } catch (error) {
    console.error("Failed to unload model", model, error);
    throw error;
  }
}

export async function cancelInflightRequest(id: string): Promise<void> {
  try {
    const response = await fetch(`/api/inflight/${encodeURIComponent(id)}/cancel`, {
      method: "POST",
    });
    if (!response.ok) {
      throw new Error(`Failed to cancel request: ${response.status}`);
    }
  } catch (error) {
    console.error("Failed to cancel inflight request", id, error);
    throw error;
  }
}

export async function getCapture(id: number): Promise<ReqRespCapture | null> {
  try {
    const response = await fetch(`/api/captures/${id}`);
    if (response.status === 404) {
      return null;
    }
    if (!response.ok) {
      throw new Error(`Failed to fetch capture: ${response.status}`);
    }
    return await response.json();
  } catch (error) {
    console.error("Failed to fetch capture:", error);
    return null;
  }
}
