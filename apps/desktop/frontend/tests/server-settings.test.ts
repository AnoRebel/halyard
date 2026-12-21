import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ServerSettings from "../app/components/ServerSettings.vue";

const core = vi.hoisted(() => ({ Server: vi.fn(), SetServer: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } } };
const view = (over = {}) => ({ url: "", token: "", active: "", restart: false, error: "", ...over });

async function setup() {
  const w = mount(ServerSettings, { global, attachTo: document.body });
  await flushPromises();
  const input = w.get<HTMLInputElement>('[data-testid="server-url"] input, input[data-testid="server-url"]');
  const type = async (s: string) => {
    await input.setValue(s);
    await input.trigger("blur");
    await flushPromises();
  };
  const save = async () => {
    await w.get("form").trigger("submit");
    await flushPromises();
  };
  return { w, input, type, save };
}

beforeEach(() => {
  vi.clearAllMocks();
  core.Server.mockResolvedValue(view({ url: "wss://saved.example/v1/ws" }));
  core.SetServer.mockImplementation(async (url: string, token: string) => view({ url, token, active: url }));
});

describe("server settings form", () => {
  it("loads the saved server", async () => {
    const { input } = await setup();
    expect(input.element.value).toBe("wss://saved.example/v1/ws");
  });

  it("refuses an address the engine wouldn't take, under the field, and doesn't save", async () => {
    const { w, input, type, save } = await setup();
    for (const bad of ["halyard.example.com", "ws://halyard.example.com/v1/ws", "ftp://x"]) {
      await type(bad);
      expect(input.attributes("aria-invalid"), bad).toBe("true");
      const id = input.attributes("aria-describedby")!;
      expect(w.get(`#${id}`).text()).toBe("desktop.server.badUrl");
      expect(w.get('[data-testid="server-save"]').attributes("disabled")).toBeDefined();
    }
    await save();
    expect(core.SetServer).not.toHaveBeenCalled();
  });

  it("saves a valid address, or none, trimmed", async () => {
    const { input, type, save } = await setup();
    for (const ok of ["  wss://h.example/v1/ws ", "https://h.example", "ws://localhost:8080/v1/ws", ""]) {
      await type(ok);
      expect(input.attributes("aria-invalid"), ok).toBeUndefined();
      await save();
      expect(core.SetServer).toHaveBeenLastCalledWith(ok.trim(), "");
    }
  });

  it("disables saving while it saves, and shows the engine's error", async () => {
    let finish!: () => void;
    core.SetServer.mockImplementationOnce(() => new Promise((_, fail) => (finish = () => fail(new Error("no route to host")))));
    const { w, type, save } = await setup();
    await type("wss://down.example/v1/ws");
    await save();
    expect(w.get('[data-testid="server-save"]').attributes("disabled")).toBeDefined();
    finish();
    await flushPromises();
    expect(w.get('[data-testid="server-save"]').attributes("disabled")).toBeUndefined();
    expect(w.get('[data-testid="server-error"]').text()).toContain("no route to host");
  });
});
