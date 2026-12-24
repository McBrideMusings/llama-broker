import { get } from "svelte/store";
import { afterEach, describe, expect, it } from "vitest";
import { handleAPIEventMessage, inflightRequestEntries, inFlightRequests, models, uiConfig } from "./api";

afterEach(() => {
  models.set([]);
  inflightRequestEntries.set([]);
  inFlightRequests.set(0);
});

const send = (type: string, data: unknown) => handleAPIEventMessage(JSON.stringify({ type, data: JSON.stringify(data) }));
const request = (id: string, timestamp: string, phase: string) => ({ id, timestamp, phase });

describe("api store event handling", () => {
  it("follows a request from queued to gone", () => {
    send("inflight", { operation: "snapshot", requests: [request("2", "2026-01-01T00:00:02Z", "running")] });
    send("inflight", { operation: "upsert", request: request("1", "2026-01-01T00:00:01Z", "queued") });
    expect(get(inflightRequestEntries).map((r) => r.id)).toEqual(["1", "2"]);

    send("inflight", { operation: "upsert", request: request("1", "2026-01-01T00:00:01Z", "loading") });
    expect(get(inflightRequestEntries)[0].phase).toBe("loading");

    send("inflight", { operation: "remove", id: "1" });
    expect(get(inFlightRequests)).toBe(1);
  });

  it("keeps the caller names from the config", () => {
    send("uiConfig", { activity: { session_id: [] }, callers: { "10.0.0.1": "agent" } });
    expect(get(uiConfig).callers).toEqual({ "10.0.0.1": "agent" });
  });

  it("sorts models by name", () => {
    send("modelStatus", [{ id: "b", name: "" }, { id: "a", name: "" }]);
    expect(get(models).map((m) => m.id)).toEqual(["a", "b"]);
  });
});
