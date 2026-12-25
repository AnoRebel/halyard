import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import LinkPanel from "../app/components/LinkPanel.vue";
import { usePairing } from "../app/composables/usePairing";
import { useShellRequests } from "../app/composables/useShellRequests";
import ServerSettings from "../app/components/ServerSettings.vue";

const core = vi.hoisted(() => ({ ReceiveDrop: vi.fn(), DropReceive: vi.fn(), CancelDrop: vi.fn(), OpenFolder: vi.fn(), UseLinkServer: vi.fn(), UseLinkServerFromNow: vi.fn(), JoinCode: vi.fn(), Server: vi.fn(), SetServer: vi.fn() }));
const links = vi.hoisted(() => ({ Pending: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));
vi.mock("#bindings/links", () => ({ Service: links }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } } };
const receiveLink = { link: { kind: "receive", code: "ab-1234-5678", server: "https://relay.example" } };
const click = async (w: ReturnType<typeof mount>, id: string) => {
  await w.get(`[data-testid="${id}"]`).trigger("click");
  await flushPromises();
};

beforeEach(() => vi.clearAllMocks());

describe("receive links", () => {
  it("ask the same when scanned on this page", async () => {
    links.Pending.mockResolvedValue(null);
    const w = mount(LinkPanel, { global });
    await flushPromises();
    useShellRequests().link.value = receiveLink.link as never;
    await flushPromises();
    expect(w.get('[data-testid="link-ask"]').text()).toContain("relay.example");
    expect(core.JoinCode).not.toHaveBeenCalled();
    expect(useShellRequests().link.value).toBeUndefined();
  });

  it("do nothing until confirmed, then use the code through the link's server", async () => {
    links.Pending.mockResolvedValue(receiveLink);
    core.UseLinkServer.mockResolvedValue(undefined);
    core.JoinCode.mockResolvedValue({ id: "abcdefghijklm", name: "" });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    expect(core.UseLinkServer).not.toHaveBeenCalled();
    await click(w, "link-receive");
    expect(core.UseLinkServer).toHaveBeenCalledWith("https://relay.example");
    expect(core.JoinCode).toHaveBeenCalledWith("ab-1234-5678", false);
    expect(w.get('[data-testid="link-joined"]').text()).toContain('"name":"abcdefghi"');
    expect(w.find('[data-testid="link-receive"]').exists()).toBe(false);
  });

  it("can run anonymously: off by default, explained when on, gone once joined", async () => {
    links.Pending.mockResolvedValue(receiveLink);
    core.UseLinkServer.mockResolvedValue(undefined);
    core.JoinCode.mockResolvedValue({ id: "abcdefghijklm", name: "" });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    const box = w.get('[data-testid="link-anonymous"]');
    expect((box.element as HTMLInputElement).checked).toBe(false);
    expect(w.find('[data-testid="link-anonymous-hint"]').exists()).toBe(false);
    await box.setValue(true);
    expect(w.get('[data-testid="link-anonymous-hint"]').text()).toContain("desktop.link.anonymousHint");
    await click(w, "link-receive");
    expect(core.JoinCode).toHaveBeenCalledWith("ab-1234-5678", true);
    expect(w.find('[data-testid="link-anonymous"]').exists()).toBe(false);
  });

  it("offer to switch when Halyard uses another server, and never join", async () => {
    links.Pending.mockResolvedValue(receiveLink);
    core.UseLinkServer.mockRejectedValue(new Error("this link is for relay.example, but Halyard uses home.example"));
    core.UseLinkServerFromNow.mockResolvedValue({});
    const w = mount(LinkPanel, { global });
    await flushPromises();
    await click(w, "link-receive");
    expect(core.JoinCode).not.toHaveBeenCalled();
    expect(w.get('[data-testid="link-failed"]').text()).toContain("home.example");
    await click(w, "link-use-server");
    expect(core.UseLinkServerFromNow).toHaveBeenCalledWith("https://relay.example");
    expect(w.find('[data-testid="link-saved"]').exists()).toBe(true);
  });

  it("show why a code failed, without offering to switch", async () => {
    links.Pending.mockResolvedValue(receiveLink);
    core.UseLinkServer.mockResolvedValue(undefined);
    core.JoinCode.mockRejectedValue(new Error("code not found or expired (ask for a new one)"));
    const w = mount(LinkPanel, { global });
    await flushPromises();
    await click(w, "link-receive");
    expect(w.get('[data-testid="link-failed"]').text()).toContain("expired");
    expect(w.find('[data-testid="link-use-server"]').exists()).toBe(false);
  });
});

describe("Server settings", () => {
  it("save the address and token and say what is in use", async () => {
    core.Server.mockResolvedValue({ url: "", token: "", active: "" });
    core.SetServer.mockResolvedValue({ url: "wss://h.example/v1/ws", token: "t", active: "wss://h.example/v1/ws" });
    const w = mount(ServerSettings, { global });
    await flushPromises();
    expect(w.get('[data-testid="server-status"]').text()).toBe("desktop.server.none");
    await w.get('[data-testid="server-url"]').setValue("wss://h.example/v1/ws");
    await w.get('[data-testid="server-token"]').setValue("t");
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(core.SetServer).toHaveBeenCalledWith("wss://h.example/v1/ws", "t");
    expect(w.get('[data-testid="server-status"]').text()).toContain('"host":"h.example"');
  });

  it("show a failed connection and a pending restart", async () => {
    core.Server.mockResolvedValue({ url: "wss://b.example/v1/ws", token: "", active: "wss://a.example/v1/ws", restart: true, error: "" });
    const w = mount(ServerSettings, { global });
    await flushPromises();
    expect(w.get('[data-testid="server-status"]').text()).toContain('"active":"a.example"');
    core.SetServer.mockResolvedValue({ url: "wss://b.example/v1/ws", token: "", active: "", error: "connection refused" });
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(w.get('[data-testid="server-error"]').text()).toContain("connection refused");
  });

  it("say when the server in use only came from a link", async () => {
    core.Server.mockResolvedValue({ url: "", token: "", active: "ws://127.0.0.1:18090/v1/ws", restart: true });
    const w = mount(ServerSettings, { global });
    await flushPromises();
    expect(w.get('[data-testid="server-status"]').text()).toContain("desktop.server.linkOnly");
  });
});

describe("drop links", () => {
  const dropLink = { link: { kind: "drop", drop: "https://relay.example/d/abc#key" } };
  const start = { id: "j1", got: 0, total: -1, done: false, dest: "/dl" };

  it("can be fetched anonymously", async () => {
    links.Pending.mockResolvedValue(dropLink);
    core.ReceiveDrop.mockResolvedValue({ ...start, done: true, paths: ["plan.txt"] });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    await w.get('[data-testid="link-anonymous"]').setValue(true);
    await click(w, "link-drop");
    expect(core.ReceiveDrop).toHaveBeenCalledWith("https://relay.example/d/abc#key", true);
  });

  it("pair links ask in the Pair a device dialog, not in the panel", async () => {
    links.Pending.mockResolvedValue({ link: { kind: "pair", ticket: "halyard1:x" } });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    expect(w.find('[data-testid="link-panel"]').exists()).toBe(false);
    expect(usePairing()).toMatchObject({ open: { value: true }, mode: { value: "use" }, ticket: { value: "halyard1:x" } });
    usePairing().open.value = false;
  });

  it("do nothing until confirmed, then show progress and what arrived", async () => {
    vi.useFakeTimers();
    links.Pending.mockResolvedValue(dropLink);
    core.ReceiveDrop.mockResolvedValue(start);
    core.DropReceive.mockResolvedValueOnce({ ...start, got: 512, total: 1024 })
      .mockResolvedValueOnce({ ...start, got: 1024, total: 1024, done: true, paths: ["plan.txt"] });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    expect(core.ReceiveDrop).not.toHaveBeenCalled();
    await click(w, "link-drop");
    expect(core.ReceiveDrop).toHaveBeenCalledWith("https://relay.example/d/abc#key", false);
    await vi.advanceTimersByTimeAsync(300);
    expect(w.find('[data-testid="drop-progress"]').exists()).toBe(true);
    await vi.advanceTimersByTimeAsync(300);
    expect(w.find('[data-testid="drop-progress"]').exists()).toBe(false);
    expect(w.get('[data-testid="drop-done"]').text()).toContain("plan.txt");
    expect(core.DropReceive).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(1000);
    expect(core.DropReceive).toHaveBeenCalledTimes(2); // stops when done
    core.OpenFolder.mockResolvedValue(undefined);
    await click(w, "drop-open-folder");
    expect(core.OpenFolder).toHaveBeenCalledWith(start.dest);
    vi.useRealTimers();
  });

  it("stop a drop, say what's kept, and offer to receive it again", async () => {
    vi.useFakeTimers();
    links.Pending.mockResolvedValue(dropLink);
    core.ReceiveDrop.mockResolvedValue(start);
    core.CancelDrop.mockResolvedValue(undefined);
    core.DropReceive.mockResolvedValueOnce({ ...start, got: 512, total: 1024 }).mockResolvedValueOnce({ ...start, got: 512, total: 1024, done: true, canceled: true });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    await click(w, "link-drop");
    await vi.advanceTimersByTimeAsync(300);
    await click(w, "drop-stop");
    expect(core.CancelDrop).toHaveBeenCalledWith(start.id);
    await vi.advanceTimersByTimeAsync(300);
    expect(w.find('[data-testid="drop-stopped"]').exists()).toBe(true);
    expect(w.find('[data-testid="drop-done"]').exists()).toBe(false);
    expect(w.find('[data-testid="link-drop"]').exists()).toBe(true); // receive again resumes it
    vi.useRealTimers();
  });

  it("show a text drop with Copy, and say why one failed", async () => {
    vi.useFakeTimers();
    links.Pending.mockResolvedValue(dropLink);
    core.ReceiveDrop.mockResolvedValue(start);
    core.DropReceive.mockResolvedValueOnce({ ...start, done: true, text: { content_type: "text/plain", data: "door code 4711" } });
    const w = mount(LinkPanel, { global });
    await flushPromises();
    await click(w, "link-drop");
    await vi.advanceTimersByTimeAsync(300);
    expect(w.get('[data-testid="drop-text"]').text()).toBe("door code 4711");
    expect(w.find('[data-testid="drop-copy"]').exists()).toBe(true);

    core.ReceiveDrop.mockResolvedValue(start);
    core.DropReceive.mockResolvedValueOnce({ ...start, done: true, error: "drop expired" });
    links.Pending.mockResolvedValue(dropLink);
    const w2 = mount(LinkPanel, { global });
    await flushPromises();
    await click(w2, "link-drop");
    await vi.advanceTimersByTimeAsync(300);
    expect(w2.get('[data-testid="link-failed"]').text()).toContain("drop expired");
    expect(w2.find('[data-testid="drop-done"]').exists()).toBe(false);
    vi.useRealTimers();
  });
});

describe("the anonymous tour", () => {
  const clean = () => {
    document.querySelector(".driver-popover")?.remove();
    document.body.innerHTML = "";
    localStorage.clear();
  };
  it("explains the option on the first code or drop link, once, and never on a pair link", async () => {
    const { registerTour } = await import("@halyard/ui/app/utils/tour");
    const { desktopTours } = await import("../app/utils/tours");
    registerTour("desktop-anonymous", desktopTours["desktop-anonymous"]!);
    clean();

    links.Pending.mockResolvedValue({ link: { kind: "pair", ticket: "halyard1:x" } });
    let w = mount(LinkPanel, { global, attachTo: document.body });
    await flushPromises();
    expect(document.querySelector(".driver-popover")).toBeNull();
    w.unmount();

    links.Pending.mockResolvedValue(receiveLink);
    w = mount(LinkPanel, { global, attachTo: document.body });
    await flushPromises();
    expect(document.querySelector(".driver-popover")?.textContent).toContain("tours.desktop-anonymous.title");
    document.querySelector<HTMLButtonElement>(".driver-popover-close-btn")?.click();
    await flushPromises();
    w.unmount();
    expect(JSON.parse(localStorage.getItem("halyard.tours-seen") ?? "[]")).toContain("desktop-anonymous");
    document.querySelector(".driver-popover")?.remove();
    document.body.innerHTML = "";

    w = mount(LinkPanel, { global, attachTo: document.body });
    await flushPromises();
    expect(document.querySelector(".driver-popover")).toBeNull(); // seen
    w.unmount();
    clean();
  });
});
