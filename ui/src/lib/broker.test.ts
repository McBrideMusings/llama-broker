import { describe, expect, it } from "vitest";
import { callerName, eventText, headline, memorySegments, type Tenants } from "./broker";
import type { Model } from "./types";

const model = (id: string, state: Model["state"]): Model => ({
  id,
  state,
  name: "",
  description: "",
  unlisted: false,
  peerID: "",
});

const state = (wantsGPU: boolean): Tenants => ({
  vram: { totalMiB: 24576, measuredMiB: 21000, running: [{ tenant: "", model: "embed", vramMiB: 600 }] },
  tenants: [{ name: "comfy", models: ["comfyui_auto"], wantsGPU }],
});

describe("broker words", () => {
  it("names a caller by its address", () => {
    expect(callerName("ip:10.0.0.1", { "10.0.0.1": "agent" })).toBe("agent");
    expect(callerName("xff:10.0.0.2")).toBe("10.0.0.2");
  });

  it("says who has the GPU", () => {
    expect(headline(state(true), [])).toBe("ComfyUI has the GPU");
    expect(headline(state(false), [model("embed", "ready")])).toBe("1 model is loaded");
    expect(headline(state(false), [model("embed", "stopped")])).toBe("The GPU is free");
  });

  it("gives memory nobody declared to the tenant that wants the GPU", () => {
    expect(memorySegments(state(true), []).map((s) => s.name)).toEqual(["ComfyUI", "embed"]);
    expect(memorySegments(state(false), [])[0].name).toBe("Other programs");
  });

  it("shows one part per name", () => {
    const s = state(true);
    s.vram.running = [{ tenant: "comfy", vramMiB: 8000 }];
    expect(memorySegments(s, [])).toEqual([{ name: "ComfyUI", mib: 21000 }]);
  });

  it("counts repeated refusals in one sentence", () => {
    const e = { id: 1, time: "", last_time: "", kind: "refused" as const, model: "gpt", count: 3 };
    expect(eventText(e, [], [])).toBe("gpt turned away 3 times");
  });
});
