import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import DesktopReceivePanel from "../app/components/DesktopReceivePanel.vue";
import ReceiveSettings from "../app/components/ReceiveSettings.vue";

const core = vi.hoisted(() => ({
  Requests: vi.fn(), Answer: vi.fn(), Status: vi.fn(), Capabilities: vi.fn(), Files: vi.fn(), LookInside: vi.fn(), AnswerChoice: vi.fn(),
  ReceiveSettings: vi.fn(), SetReceiveSettings: vi.fn(), ChooseFolder: vi.fn(),
}));
vi.mock("#bindings/links", () => ({ Service: {} }));
vi.mock("#bindings/core", () => ({ Service: core }));

const req = (o: Record<string, unknown> = {}) => ({
  session: "s1", peer: "abcdefghijkl", peer_name: "lab", paired: true,
  names: ["report.pdf"], files: 1, total_bytes: 2048, time: "", ...o,
});
const mountPanel = () => mount(DesktopReceivePanel, { global: { stubs: { DeviceMark: true } } });

beforeEach(() => {
  vi.clearAllMocks();
  core.Requests.mockResolvedValue([]);
  core.Capabilities.mockResolvedValue(["choose"]);
  core.Status.mockResolvedValue({ mode: "in-process", stateDir: "/s" });
  core.ReceiveSettings.mockResolvedValue({ dest: "/home/u/Downloads/Halyard", ask_paired: false });
  core.SetReceiveSettings.mockImplementation(async (s: { dest: string; ask_paired: boolean }) => ({ ...s, dest: s.dest || "/home/u/Downloads/Halyard" }));
  core.Answer.mockResolvedValue(undefined);
});
afterEach(() => vi.useRealTimers());

describe("desktop Receive panel", () => {
  it("shows the folder and that it is ready, with nothing waiting", async () => {
    const w = mountPanel();
    await flushPromises();
    expect(w.get('[data-testid="receive-dest"]').text()).toBe("/home/u/Downloads/Halyard");
    expect(w.find('[data-testid="receive-idle"]').exists()).toBe(true);
    expect(w.find('[data-testid="not-receiving"]').exists()).toBe(false);
    w.unmount();
  });

  it("says why it is not receiving", async () => {
    core.Status.mockResolvedValue({ mode: "in-process", stateDir: "/s", receiveError: "cannot receive on port 47474: in use" });
    const w = mountPanel();
    await flushPromises();
    expect(w.get('[data-testid="not-receiving"]').text()).toContain("in use");
    w.unmount();
  });

  it("lists a waiting transfer and accepts or declines it", async () => {
    core.Requests.mockResolvedValue([req(), req({ session: "s2", paired: false, names: ["a", "b", "c", "d"], files: 9 })]);
    const w = mountPanel();
    await flushPromises();
    const rows = w.findAll('[data-testid="request"]');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.text()).toContain('desktop.receive.wants {"name":"lab"}');
    expect(rows[0]!.get('[data-testid="request-what"]').text()).toContain('"name":"report.pdf"');
    expect(rows[0]!.find('[data-testid="once"]').exists()).toBe(false);
    expect(rows[1]!.find('[data-testid="once"]').exists()).toBe(true);
    expect(rows[1]!.get('[data-testid="request-what"]').text()).toContain('"names":"a, b, cdesktop.receive.more {\\"n\\":6}"'); // " and {n} more" in English
    await rows[0]!.get('[data-testid="accept"]').trigger("click");
    await rows[1]!.get('[data-testid="decline"]').trigger("click");
    await flushPromises();
    expect(core.Answer).toHaveBeenCalledWith("s1", true);
    expect(core.Answer).toHaveBeenCalledWith("s2", false);
    w.unmount();
  });

  it("takes only some files, or plainly accepts when all are ticked", async () => {
    core.Requests.mockResolvedValue([req({ names: ["trip"], files: 2 }), req({ session: "s2" })]);
    core.Files.mockResolvedValue([{ index: 1, path: "trip/a", size: 1 }, { index: 2, path: "trip/b", size: 1 }]);
    const w = mountPanel();
    await flushPromises();
    expect(w.findAll('[data-testid="choose"]').map((b) => b.text())).toEqual(["desktop.receive.choose", "desktop.receive.rename"]); // one plain file: only its name
    const go = async () => {
      await w.get('[data-testid="file-chooser"] form').trigger("submit");
      await flushPromises();
    };
    await w.get('[data-testid="choose"]').trigger("click");
    await flushPromises();
    await go();
    expect(core.Answer).toHaveBeenCalledWith("s1", true);
    await w.get('[data-testid="choose"]').trigger("click");
    await flushPromises();
    await w.get('[data-key="f:1"] input').setValue(false);
    await flushPromises();
    await go();
    expect(core.AnswerChoice).toHaveBeenCalledWith("s1", { files: [2] });
    w.unmount();
  });

  it("shows an answer that failed (it timed out meanwhile)", async () => {
    core.Requests.mockResolvedValue([req()]);
    core.Answer.mockRejectedValue(new Error("no session is waiting"));
    const w = mountPanel();
    await flushPromises();
    await w.get('[data-testid="accept"]').trigger("click");
    await flushPromises();
    expect(w.text()).toContain("no session is waiting");
    w.unmount();
  });
});

describe("Receiving settings", () => {
  it("asks for paired devices, changes the folder, and goes back to the default", async () => {
    const $t = (k: string) => k;
    const w = mount(ReceiveSettings, { global: { config: { globalProperties: { $t } } } });
    await flushPromises();
    await w.get('[data-testid="ask-paired"]').setValue(true);
    await flushPromises();
    expect(core.SetReceiveSettings).toHaveBeenLastCalledWith({ dest: "/home/u/Downloads/Halyard", ask_paired: true });

    core.ChooseFolder.mockResolvedValueOnce(""); // cancelled
    await w.get('[data-testid="receive-change"]').trigger("click");
    await flushPromises();
    expect(core.SetReceiveSettings).toHaveBeenCalledTimes(1);
    core.ChooseFolder.mockResolvedValueOnce("/data/in");
    await w.get('[data-testid="receive-change"]').trigger("click");
    await flushPromises();
    expect(core.ChooseFolder).toHaveBeenLastCalledWith("/home/u/Downloads/Halyard");
    expect(core.SetReceiveSettings).toHaveBeenLastCalledWith({ dest: "/data/in", ask_paired: true });
    expect(w.get('[data-testid="receive-dest"]').text()).toBe("/data/in");

    await w.get('[data-testid="receive-default"]').trigger("click");
    await flushPromises();
    expect(core.SetReceiveSettings).toHaveBeenLastCalledWith({ dest: "", ask_paired: true });
    expect(w.get('[data-testid="receive-dest"]').text()).toBe("/home/u/Downloads/Halyard");
  });

  it("keeps a storage plugin set elsewhere when saving", async () => {
    core.ReceiveSettings.mockResolvedValue({ dest: "/in", ask_paired: false, hidden: false, store: "s3" });
    const w = mount(ReceiveSettings, { global: { config: { globalProperties: { $t: (k: string) => k } } } });
    await flushPromises();
    await w.get('[data-testid="ask-paired"]').setValue(true);
    await flushPromises();
    expect(core.SetReceiveSettings).toHaveBeenLastCalledWith({ dest: "/in", ask_paired: true, hidden: false, store: "s3" });
  });
});
