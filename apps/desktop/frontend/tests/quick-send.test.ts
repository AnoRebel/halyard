import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import QuickPage from "../app/pages/quick.vue";
import { useShellRequests } from "../app/composables/useShellRequests";
import { goBack } from "../app/utils/back";

const core = vi.hoisted(() => ({ Peers: vi.fn(), SavedPeers: vi.fn(async (): Promise<unknown> => []), Send: vi.fn(), Sessions: vi.fn(), Resume: vi.fn(), PickFiles: vi.fn() }));
const quick = vi.hoisted(() => ({ Take: vi.fn() }));
const links = vi.hoisted(() => ({ TakeShared: vi.fn() }));
const phoneApp = vi.hoisted(() => ({ Panel: vi.fn(async () => 24), Leave: vi.fn(async () => {}), Targets: vi.fn(async () => {}) }));
const wails = vi.hoisted(() => ({ on: {} as Record<string, undefined | (() => void)>, Close: vi.fn() }));
vi.mock("#bindings/links", () => ({ Service: links }));
vi.mock("#bindings/mobile", () => ({ Background: phoneApp }));
vi.mock("#bindings/core", () => ({ Service: core }));
vi.mock("#bindings/quick", () => ({ Service: quick }));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (name: string, fn: () => void) => ((wails.on[name] = fn), () => (wails.on[name] = undefined)) },
  Window: { Close: wails.Close },
}));

const lab = { id: "sthjlbtloxnnc67dtdyqgb7rgqrx4wki", name: "lab", paired: true, sources: ["lan"] };
const phone = { id: "phonephonephone", name: "phone", paired: true, sources: ["manual"] }; // a saved address, not found now
const stranger = { id: "zzzz", name: "stranger", paired: false, sources: ["lan"] };
const sent = (state: string, more = {}) => ({ id: "s1", direction: "send", state, mode: "e2e", total_bytes: 10, names: ["a.txt"], peers: [{ id: lab.id, name: "lab", state, bytes: 5 }], ...more });

let w: ReturnType<typeof mount>;
async function open() {
  w = mount(QuickPage, { global: { stubs: { DeviceMark: true } }, attachTo: document.body });
  await flushPromises();
}
const get = (id: string) => w.get(`[data-testid="${id}"]`);
const pickPeer = (name: string) => w.findAll('[data-testid="quick-peer"]').find((p) => p.text().includes(name))!.trigger("click");

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  quick.Take.mockResolvedValueOnce(["/tmp/a.txt"]).mockResolvedValue([]);
  core.Peers.mockResolvedValue([phone, lab, stranger]);
  core.Send.mockResolvedValue(sent("running"));
  core.Sessions.mockResolvedValue([sent("running")]);
});
afterEach(() => {
  w.unmount();
  vi.useRealTimers();
});

describe("quick send", () => {
  it("lists the devices that can be reached first, and only paired ones", async () => {
    await open();
    expect(w.findAll('[data-testid="quick-peer"]').map((p) => p.text())).toEqual([expect.stringContaining("lab"), "phone"]);
    expect(get("quick-away").text()).toContain("phone");
    expect(get("quick-send").attributes("disabled")).toBeDefined();
  });

  it("shows saved devices at once, and can send before the search ends", async () => {
    core.SavedPeers.mockResolvedValueOnce([phone]);
    core.Peers.mockReturnValue(new Promise(() => {}));
    await open();
    expect(get("quick-away").text()).toContain("desktop.quick.looking");
    expect(w.find('[data-testid="quick-away-note"]').exists()).toBe(false);
    await get("quick-form").trigger("submit"); // the only device is chosen already
    expect(core.Send).toHaveBeenCalledWith(expect.objectContaining({ to: [phone.id], wait: true }));
  });

  it("sends the file it was opened with, shows progress, and closes once done", async () => {
    await open();
    expect(get("quick-file").text()).toContain("a.txt");
    await pickPeer("lab");
    await get("quick-form").trigger("submit");
    await flushPromises();
    expect(core.Send).toHaveBeenCalledWith(expect.objectContaining({ paths: ["/tmp/a.txt"], to: [lab.id], mode: "e2e", wait: false }));
    expect(get("quick-close").text()).toBe("desktop.quick.background");
    core.Sessions.mockResolvedValue([sent("completed")]);
    await vi.advanceTimersByTimeAsync(600);
    expect(wails.Close).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(3000);
    expect(wails.Close).toHaveBeenCalledOnce();
  });

  it("says a device can't be found before sending, and then waits for it", async () => {
    await open();
    await pickPeer("phone");
    expect(get("quick-away-note").text()).toBe('desktop.quick.wait {"name":"phone"}');
    expect(get("quick-send").text()).toBe("desktop.quick.sendLater");
    await get("quick-form").trigger("submit");
    await flushPromises();
    expect(core.Send).toHaveBeenCalledWith(expect.objectContaining({ to: [phone.id], wait: true }));
  });

  it("stays open and offers to try again when it fails", async () => {
    await open();
    await pickPeer("lab");
    await get("quick-form").trigger("submit");
    core.Sessions.mockResolvedValue([sent("failed", { error: "cannot reach lab" })]);
    await vi.advanceTimersByTimeAsync(5000);
    expect(wails.Close).not.toHaveBeenCalled();
    core.Resume.mockResolvedValue(sent("running"));
    await get("quick-retry").trigger("click");
    expect(core.Resume).toHaveBeenCalledWith("s1");
  });

  it("starts a new one for files added while the last is on its way", async () => {
    await open();
    await pickPeer("lab");
    await get("quick-form").trigger("submit");
    await flushPromises();
    quick.Take.mockResolvedValueOnce(["/tmp/b.txt"]);
    wails.on["halyard:quick"]!();
    await flushPromises();
    expect(w.findAll('[data-testid="quick-file"]').map((f) => f.text())).toEqual([expect.stringContaining("b.txt")]);
    expect(w.findAll('[aria-pressed="true"]')).toHaveLength(0); // the last recipient isn't kept
  });

  it("names only the devices it still waits for", async () => {
    await open();
    await pickPeer("lab");
    await pickPeer("phone");
    await get("quick-form").trigger("submit");
    core.Sessions.mockResolvedValue([sent("running", { peers: [{ id: lab.id, state: "completed", bytes: 10 }, { id: phone.id, state: "waiting", bytes: 0 }] })]);
    await vi.advanceTimersByTimeAsync(600);
    expect(get("quick-waiting").text()).toBe('desktop.quick.wait {"name":"phone"}');
  });

  describe("on Android", () => {
    beforeEach(() => {
      vi.spyOn(navigator, "userAgent", "get").mockReturnValue("Linux; Android 15");
      quick.Take.mockReset().mockResolvedValue([]);
    });
    afterEach(() => vi.restoreAllMocks());

    it("is a panel over the other app, with what was shared and the chosen device", async () => {
      core.SavedPeers.mockResolvedValueOnce([phone, lab]);
      useShellRequests().shared.value = { files: ["content://m/1#a.jpg"], text: "", to: lab.id };
      await open();
      expect(phoneApp.Panel).toHaveBeenCalledWith(true);
      expect(document.documentElement.classList.contains("over-app")).toBe(true);
      expect(w.get(".quick-panel").attributes("style")).toContain("24px");
      expect(get("quick-file").text()).toContain("a.jpg");
      expect(get("quick-send").attributes("disabled")).toBeUndefined();
      expect(phoneApp.Targets).toHaveBeenCalledWith([{ id: phone.id, name: "phone" }, { id: lab.id, name: "lab" }]);
      expect(goBack()).toBe(true); // Android's Back
      await flushPromises();
      expect(phoneApp.Leave).toHaveBeenCalledOnce();
      expect(wails.Close).not.toHaveBeenCalled();
      w.unmount();
      expect(phoneApp.Panel).toHaveBeenLastCalledWith(false);
      expect(document.documentElement.classList.contains("over-app")).toBe(false);
    });

    it("doesn't send to a device that isn't paired, whoever names it", async () => {
      core.SavedPeers.mockResolvedValueOnce([phone, lab]);
      useShellRequests().shared.value = { files: ["content://m/1#a.jpg"], text: "", to: "unknown" };
      await open();
      await get("quick-form").trigger("submit");
      expect(core.Send).not.toHaveBeenCalled();
    });

    it("takes more while it is open", async () => {
      await open();
      links.TakeShared.mockResolvedValueOnce({ files: null, text: "hello", to: "", quick: true });
      wails.on["halyard:shared"]!();
      await flushPromises();
      expect(w.get("textarea").element.value).toBe("hello");
    });
  });
});
