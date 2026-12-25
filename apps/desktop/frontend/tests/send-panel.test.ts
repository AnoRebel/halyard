import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Select } from "@crystal-neuo/vue";
import DesktopSendPanel from "../app/components/DesktopSendPanel.vue";
import { usePairing } from "../app/composables/usePairing";
import { useSendDraft } from "../app/composables/useSendDraft";
import { useShellRequests } from "../app/composables/useShellRequests";

const core = vi.hoisted(() => ({ Peers: vi.fn(), SavedPeers: vi.fn(async (): Promise<unknown> => []), Send: vi.fn(), PickFiles: vi.fn(), Size: vi.fn() }));
const drop = vi.hoisted(() => ({ handler: undefined as undefined | ((ev: { data: unknown }) => void) }));
vi.mock("#bindings/core", () => ({ Service: core }));
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (name: string, fn: (ev: { data: unknown }) => void) => {
      if (name === "halyard:files-dropped") drop.handler = fn;
      return () => (drop.handler = undefined);
    },
  },
}));

const lab = { id: "sthjlbtloxnnc67dtdyqgb7rgqrx4wki", name: "lab", paired: true, sources: ["lan"] };
const stranger = { id: "zzzz", name: "", paired: false, sources: ["lan"] };

function panel() {
  return mount(DesktopSendPanel, { global: { stubs: { DeviceMark: true, Teleport: true } }, attachTo: document.body });
}
const sendButton = (w: ReturnType<typeof panel>) => w.get('[data-testid="send"]');

beforeEach(() => {
  vi.clearAllMocks();
  core.Peers.mockResolvedValue([lab, stranger]);
  core.Send.mockResolvedValue({ id: "s1" });
  document.body.innerHTML = "";
  const d = useSendDraft(); // kept while the app runs
  d.files.value = d.to.value = [];
  d.text.value = "";
  d.mode.value = "e2e";
  d.via.value = {};
});

describe("desktop Send panel", () => {
  it("keeps what was chosen when it is rebuilt, as on another start page", async () => {
    const w = panel();
    await flushPromises();
    await w.get("textarea").setValue("hi");
    await w.get('[data-testid="peer"]').trigger("click");
    w.unmount();
    const next = panel();
    await flushPromises();
    expect(next.get("textarea").element.value).toBe("hi");
    expect(sendButton(next).attributes("disabled")).toBeUndefined();
    next.unmount();
  });

  it("takes what another app shares, showing a document by its name", async () => {
    core.Size.mockResolvedValue(5);
    const w = panel();
    await flushPromises();
    useShellRequests().shared.value = { files: ["content://media/5#a%20%231.jpg"], text: "" };
    await flushPromises();
    expect(w.text()).toContain("a #1.jpg");
    expect(w.text()).not.toContain("content://");
    expect(useShellRequests().shared.value).toBeUndefined();
    w.unmount();
    useShellRequests().shared.value = { files: [], text: "hello" }; // shared before the panel is there
    const next = panel();
    await flushPromises();
    expect(next.get("textarea").element.value).toBe("hello");
    next.unmount();
  });

  it("shows a placeholder while looking, then only paired devices", async () => {
    let done!: (v: unknown) => void;
    core.Peers.mockReturnValue(new Promise((r) => (done = r)));
    const w = panel();
    await flushPromises();
    expect(w.find('[aria-busy="true"]').exists()).toBe(true);
    done([lab, stranger]);
    await flushPromises();
    const peers = w.findAll('[data-testid="peer"]');
    expect(peers).toHaveLength(1);
    expect(peers[0]!.text()).toContain("lab");
  });

  it("says how to pair when there are no devices", async () => {
    core.Peers.mockResolvedValue([]);
    const w = panel();
    await flushPromises();
    expect(w.find('[data-testid="no-peers"]').exists()).toBe(true);
  });

  it("lists a device as soon as it is paired", async () => {
    core.Peers.mockResolvedValue([]);
    const w = panel();
    await flushPromises();
    core.Peers.mockResolvedValue([lab]);
    usePairing().paired.value++;
    await flushPromises();
    expect(w.find('[data-testid="no-peers"]').exists()).toBe(false);
  });

  it("is ready only with something to send and a recipient, and names the recipient", async () => {
    const w = panel();
    await flushPromises();
    expect(sendButton(w).attributes("disabled")).toBeDefined();
    await w.get("textarea").setValue("meet at 6");
    expect(sendButton(w).attributes("disabled")).toBeDefined();
    await w.get('[data-testid="peer"]').trigger("click");
    expect(w.get('[data-testid="peer"]').attributes("aria-pressed")).toBe("true");
    expect(sendButton(w).attributes("disabled")).toBeUndefined();
    expect(sendButton(w).text()).toContain('desktop.send.to {"name":"lab"}');
    await sendButton(w).trigger("click");
    await flushPromises();
    expect(core.Send).toHaveBeenCalledWith({ paths: [], names: {}, text: "meet at 6", to: [lab.id], mode: "e2e", unencrypted: false, via: {} });
    expect(w.get('[role="status"]').text()).toContain("desktop.send.sendingTo");
  });

  it("takes files dropped on the window, once each, instead of text", async () => {
    const w = panel();
    await flushPromises();
    drop.handler!({ data: ["/home/u/a.iso", "/home/u/b.txt", "/home/u/a.iso"] });
    await flushPromises();
    expect(w.text()).toContain("a.iso");
    expect(w.text()).toContain("b.txt");
    expect(w.find("textarea").exists()).toBe(false);
    await w.get('[data-testid="peer"]').trigger("click");
    await sendButton(w).trigger("click");
    await flushPromises();
    expect(core.Send.mock.calls[0]![0]).toMatchObject({ paths: ["/home/u/a.iso", "/home/u/b.txt"], text: "" });
  });

  it("asks before sending unencrypted, and sends only after confirming", async () => {
    const w = panel();
    await flushPromises();
    await w.get("textarea").setValue("x");
    await w.get('[data-testid="peer"]').trigger("click");
    await w.get('input[type="radio"][value="none"]').setValue(true);
    await sendButton(w).trigger("click");
    await flushPromises();
    expect(core.Send).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain("desktop.send.unencryptedTitle");
    const confirm = [...document.querySelectorAll("button")].find((b) => b.textContent?.includes("desktop.send.unencryptedConfirm"));
    confirm!.click();
    await flushPromises();
    expect(core.Send).toHaveBeenCalledWith(expect.objectContaining({ mode: "none", unencrypted: true }));
  });

  it("shows why a send failed", async () => {
    core.Send.mockRejectedValue(new Error("peer not found"));
    const w = panel();
    await flushPromises();
    await w.get("textarea").setValue("x");
    await w.get('[data-testid="peer"]').trigger("click");
    await sendButton(w).trigger("click");
    await flushPromises();
    expect(w.text()).toContain("peer not found");
  });

  describe("connection and estimate", () => {
    const multi = {
      ...lab,
      connections: [
        { name: "lan", endpoints: [], measurement: { path: "lan", latencyMs: 1, at: "" } },
        { name: "tailscale", endpoints: [], measurement: { path: "tailscale", latencyMs: 9, bytesPerSecond: 1_000_000, at: "" } },
      ],
    };
    beforeEach(() => core.Peers.mockResolvedValue([multi]));

    it("sends over the chosen connection; automatic sends none", async () => {
      const w = panel();
      await flushPromises();
      await w.get("textarea").setValue("hi");
      expect(w.find('[data-testid="via"]').exists()).toBe(false); // no recipient yet
      await w.get('[data-testid="peer"]').trigger("click");
      const select = w.getComponent(Select);
      expect((select.props("options") as { value: string }[]).map((o) => o.value)).toEqual(["auto", "lan", "tailscale"]);
      await sendButton(w).trigger("click");
      await flushPromises();
      expect(core.Send.mock.calls[0]![0].via).toEqual({});
      await w.get("textarea").setValue("hi");
      select.vm.$emit("update:modelValue", "tailscale");
      await flushPromises();
      await sendButton(w).trigger("click");
      await flushPromises();
      expect(core.Send.mock.calls[1]![0].via).toEqual({ [multi.id]: "tailscale" });
    });

    it("estimates from the chosen connection's speed test, or the first tested one", async () => {
      core.Size.mockResolvedValue(90_000_000); // 90 MB at 1 MB/s = 1:30
      const w = panel();
      await flushPromises();
      drop.handler?.({ data: ["/tmp/a.iso"] });
      await flushPromises();
      await w.get('[data-testid="peer"]').trigger("click");
      expect(core.Size).toHaveBeenCalledWith(["/tmp/a.iso"]);
      expect(w.get('[data-testid="estimate"]').text()).toBe('desktop.send.estimate {"time":"1:30","path":"tailscale"}');
      w.getComponent(Select).vm.$emit("update:modelValue", "lan"); // lan has no speed test
      await flushPromises();
      expect(w.find('[data-testid="estimate"]').exists()).toBe(false);
    });
  });
});
