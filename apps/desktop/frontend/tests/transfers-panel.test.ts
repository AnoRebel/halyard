import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h } from "vue";
import DesktopTransfersPanel from "../app/components/DesktopTransfersPanel.vue";

const core = vi.hoisted(() => ({ Sessions: vi.fn(), Pause: vi.fn(), Resume: vi.fn(), Cancel: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

const paused = {
  id: "s1", direction: "send", state: "paused", mode: "e2e", total_bytes: 2048,
  peers: [{ id: "lab", name: "lab", state: "paused", bytes: 1024, chunks: 1, path: "lan" }],
  paths: ["/home/u/report.pdf"],
};
const done = { ...paused, id: "s2", state: "completed", peers: [{ ...paused.peers[0]!, state: "completed" }] };

function panel(stubs = {}) {
  const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
  return mount(DesktopTransfersPanel, { global: { stubs: { DeviceMark: true, Teleport: true, ...stubs }, config: { globalProperties: { $t } } }, attachTo: document.body });
}
const button = (label: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.includes(label));

beforeEach(() => {
  vi.clearAllMocks();
  core.Sessions.mockResolvedValue([paused, done]);
  core.Cancel.mockImplementation(async () => core.Sessions.mockResolvedValue([done]));
  document.body.innerHTML = "";
});
afterEach(() => vi.useRealTimers());

describe("desktop Transfers panel", () => {
  it("says that a received transfer whose sender paused goes on by itself, without a Resume button", async () => {
    core.Sessions.mockResolvedValue([{ ...paused, direction: "receive" }]);
    const w = panel();
    await flushPromises();
    expect(w.get('[data-testid="receive-paused"]').text()).toContain("failedReceiveHint");
    expect(button("desktop.transfers.resume")).toBeUndefined();
    w.unmount();
  });

  it("shows the speed and time left while running, the average once done, nothing while paused or early", async () => {
    const running = { ...paused, id: "s3", state: "running", bytes_per_second: 2_500_000, eta_seconds: 42, peers: [{ ...paused.peers[0]!, state: "running" }] };
    const early = { ...running, id: "s4", bytes_per_second: undefined, eta_seconds: undefined };
    const finished = { ...done, peers: [{ ...done.peers[0]!, average_bytes_per_second: 1_000_000 }] };
    core.Sessions.mockResolvedValue([running, early, { ...paused, bytes_per_second: 9 }, finished]);
    const w = panel();
    await flushPromises();
    const rate = (i: number) => w.findAll('[data-testid="session"]')[i]!.find('[data-testid="rate"]');
    expect(rate(0).text()).toContain("rate.running");
    expect(rate(0).text()).toContain("0:42");
    expect(rate(1).exists()).toBe(false);
    expect(rate(2).exists()).toBe(false);
    expect(rate(3).text()).toContain("rate.average");
    w.unmount();
  });

  it("shows each transfer with its path, and no cancel once done", async () => {
    const w = panel();
    await flushPromises();
    const rows = w.findAll('[data-testid="session"]');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.text()).toContain("report.pdf");
    expect(rows[0]!.get('[data-testid="path"]').text()).toBe("lan");
    expect(rows[0]!.get('[data-testid="mode"]').text()).toBe("encryption.e2e");
    expect(rows[0]!.find('[data-testid="cancel"]').exists()).toBe(true);
    expect(rows[1]!.find('[data-testid="cancel"]').exists()).toBe(false);
    expect(rows[0]!.find('[data-testid="anonymous"]').exists()).toBe(false);
    w.unmount();
  });

  it("one transfer that can't be shown leaves the others usable", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const TransferRow = defineComponent({
      props: ["what"],
      setup: (p) => () => {
        if (p.what === "bad.pdf") throw new Error("can't show it");
        return h("p", p.what);
      },
    });
    core.Sessions.mockResolvedValue([{ ...done, paths: ["/home/u/bad.pdf"] }, paused]);
    const w = panel({ TransferRow });
    await flushPromises();
    const rows = w.findAll('[data-testid="session"]');
    expect(rows[0]!.find('[data-testid="error-boundary"]').exists()).toBe(true);
    expect(rows[1]!.text()).toContain("report.pdf");
    w.unmount();
  });

  it("offers no pause or resume for a receive, and says how it goes on", async () => {
    core.Sessions.mockResolvedValue([{ ...paused, direction: "receive", state: "running" }, { ...paused, id: "s5", direction: "receive", state: "failed" }]);
    const w = panel();
    await flushPromises();
    expect(w.find('[data-testid="toggle"]').exists()).toBe(false);
    expect(w.text()).toContain("failedReceiveHint");
    w.unmount();
  });

  it("gives each recipient its own route, encryption, progress and speed", async () => {
    const two = {
      ...paused, id: "s5", state: "running", total_bytes: 2048,
      peers: [
        { id: "lab", name: "lab", state: "running", bytes: 1024, chunks: 1, path: "lan", bytes_per_second: 1_000_000, eta_seconds: 3 },
        { id: "far", name: "far", state: "completed", bytes: 2048, chunks: 2, path: "relay", average_bytes_per_second: 500_000 },
      ],
    };
    core.Sessions.mockResolvedValue([two]);
    const w = panel();
    await flushPromises();
    const r = w.findAll('[data-testid="recipient-row"]');
    expect(r.map((x) => x.get('[data-testid="path"]').text())).toEqual(["lan", "relay"]);
    expect(r.map((x) => x.get('[data-testid="mode"]').text())).toEqual(["encryption.e2e", "encryption.e2e"]);
    expect(r[0]!.get('[data-testid="progress"]').text()).toContain('"pct":"50"');
    expect(r[0]!.get('[data-testid="rate"]').text()).toContain("rate.running");
    expect(r[1]!.get('[data-testid="progress"]').text()).toContain('"pct":"100"');
    expect(r[1]!.get('[data-testid="rate"]').text()).toContain("rate.average");
    w.unmount();
  });

  it("a recipient that failed while the others run says so on its own line", async () => {
    const mixed = {
      ...paused, id: "s6", state: "running", total_bytes: 2048,
      peers: [
        { id: "lab", name: "lab", state: "running", bytes: 1024, chunks: 1, path: "lan" },
        { id: "far", name: "far", state: "failed", bytes: 0, chunks: 0, path: "relay", error: "unreachable" },
      ],
    };
    core.Sessions.mockResolvedValue([mixed]);
    const w = panel();
    await flushPromises();
    const r = w.findAll('[data-testid="recipient-row"]');
    expect(r[0]!.find('[data-testid="recipient-state"]').exists()).toBe(false); // same as the transfer
    expect(r[1]!.get('[data-testid="recipient-state"]').text()).toBe("desktop.transfers.state.failed");
    expect(r[1]!.get('[data-testid="recipient-state"]').attributes("title")).toBe("problem.unreachable");
    expect(r[1]!.find('[data-testid="progress"]').exists()).toBe(false);
    w.unmount();
  });

  it("a failed send to several still shows the recipient that got everything", async () => {
    const partly = {
      ...paused, id: "s7", state: "failed", total_bytes: 2048,
      peers: [
        { id: "lab", name: "lab", state: "completed", bytes: 2048, chunks: 2, path: "lan" },
        { id: "far", name: "far", state: "failed", bytes: 0, chunks: 0, path: "relay", error: "unreachable" },
      ],
    };
    core.Sessions.mockResolvedValue([partly]);
    const w = panel();
    await flushPromises();
    const r = w.findAll('[data-testid="recipient-row"]');
    expect(r[0]!.get('[data-testid="progress"]').text()).toContain('"pct":"100"');
    expect(r[1]!.find('[data-testid="progress"]').exists()).toBe(false);
    w.unmount();
  });

  it("marks transfers done with a throwaway identity", async () => {
    core.Sessions.mockResolvedValue([{ ...paused, anonymous: true }, done]);
    const w = panel();
    await flushPromises();
    const rows = w.findAll('[data-testid="session"]');
    expect(rows[0]!.get('[data-testid="anonymous"]').text()).toBe("desktop.transfers.anonymous");
    expect(rows[0]!.get('[data-testid="anonymous"]').attributes("title")).toBe("desktop.transfers.anonymousHint");
    expect(rows[1]!.find('[data-testid="anonymous"]').exists()).toBe(false);
    w.unmount();
  });

  it("asks before cancelling, keeps the transfer on 'Keep it'", async () => {
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="cancel"]').trigger("click");
    expect(document.body.textContent).toContain("desktop.transfers.cancelSend");
    button("desktop.transfers.keep")!.click();
    await flushPromises();
    expect(core.Cancel).not.toHaveBeenCalled();
    w.unmount();
  });

  it("cancels after confirming and drops the row", async () => {
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="cancel"]').trigger("click");
    button("desktop.transfers.cancelConfirm")!.click();
    await flushPromises();
    expect(core.Cancel).toHaveBeenCalledWith("s1");
    expect(w.findAll('[data-testid="session"]')).toHaveLength(1);
    w.unmount();
  });

  it("draws a running transfer's speed over the last seconds, and none once it stops", async () => {
    vi.useFakeTimers();
    const running = { ...paused, id: "s3", state: "running", bytes_per_second: 2_500_000, peers: [{ ...paused.peers[0]!, state: "running" }] };
    core.Sessions.mockResolvedValue([running, done]);
    const w = panel();
    await flushPromises();
    const line = (i: number) => w.findAll('[data-testid="session"]')[i]!.find('[data-testid="speed-line"]');
    expect(line(0).exists()).toBe(false); // one sample isn't a line
    await vi.advanceTimersByTimeAsync(2000);
    expect(line(0).exists()).toBe(true);
    expect(line(0).attributes("aria-hidden")).toBe("true");
    expect(line(1).exists()).toBe(false); // completed
    core.Sessions.mockResolvedValue([{ ...running, state: "paused" }, done]);
    await vi.advanceTimersByTimeAsync(2000);
    expect(line(0).exists()).toBe(false);
  });

  it("says how much is done of the total, and shows a spinner while pausing", async () => {
    const running = { ...paused, id: "s3", state: "running", peers: [{ ...paused.peers[0]!, state: "running" }] };
    let answer = () => {};
    core.Pause.mockImplementation(() => new Promise<void>((r) => (answer = r)));
    core.Sessions.mockResolvedValue([running, done]);
    const w = panel();
    await flushPromises();
    const row = (i: number) => w.findAll('[data-testid="session"]')[i]!;
    expect(row(0).get('[data-testid="progress"]').text()).toBe('rate.progress {"done":"1.0 KB","total":"2.0 KB","pct":"50"}');
    expect(row(1).get('[data-testid="progress"]').text()).toContain('"pct":"100"');
    await row(0).get('[data-testid="toggle"]').trigger("click");
    expect(row(0).get('[data-testid="toggle"]').attributes("aria-busy")).toBe("true");
    expect(row(0).get('[data-testid="cancel"]').attributes("disabled")).toBeDefined(); // nothing else while it acts
    answer();
    await flushPromises();
    expect(row(0).get('[data-testid="toggle"]').attributes("aria-busy")).toBeUndefined();
  });

  it("says what a transfer waits for", async () => {
    core.Sessions.mockResolvedValue([
      { ...paused, id: "q1", state: "queued", peers: [{ ...paused.peers[0]!, state: "queued" }] },
      { ...paused, id: "h1", state: "running", peers: [{ ...paused.peers[0]!, state: "held" }] },
    ]);
    const w = panel();
    await flushPromises();
    expect(w.text()).toContain("transfers.state.queued");
    expect(w.text()).toContain("transfers.state.held");
    expect(w.findAll("[data-testid=toggle]")).toHaveLength(2); // both can be paused
  });
});

describe("many transfers, priorities and files left out", () => {
  const caps = { ...core, Capabilities: vi.fn(), SetPriority: vi.fn(), Forget: vi.fn(), Files: vi.fn(), LookInside: vi.fn(), FetchMore: vi.fn() };
  beforeEach(() => {
    Object.assign(core, caps);
    caps.Capabilities.mockResolvedValue(["queue", "choose"]);
    caps.SetPriority.mockResolvedValue({});
    caps.Forget.mockResolvedValue(undefined);
  });
  const queued = { ...paused, id: "q", state: "queued", priority: "normal", names: ["movie.mp4", "b", "c"] };
  const menuItem = (label: string) => [...document.querySelectorAll<HTMLElement>('[role^="menuitem"]')].find((b) => b.textContent?.includes(label));

  it("changes a waiting one's priority and moves it up; an older core offers neither", async () => {
    core.Sessions.mockResolvedValue([queued, { ...queued, id: "i", interrupted: true }]);
    const w = panel();
    await flushPromises();
    expect(w.text()).toContain('desktop.transfers.andMore {"name":"movie.mp4","n":2}');
    expect(w.findAll('[data-testid="interrupted"]')).toHaveLength(1);
    menuItem("priority.high")!.click();
    await flushPromises();
    menuItem("priority.top")!.click();
    await flushPromises();
    expect(caps.SetPriority.mock.calls).toEqual([["q", "high", false], ["q", "", true]]);
    w.unmount();
    caps.Capabilities.mockResolvedValue([]);
    const old = panel();
    await flushPromises();
    expect(old.find('[data-testid="priority"]').exists()).toBe(false);
    old.unmount();
  });

  it("answers a waiting transfer on its own row", async () => {
    const answer = Object.assign(core, { Answer: vi.fn().mockResolvedValue(undefined) }).Answer;
    core.Sessions.mockResolvedValue([{ ...paused, id: "ask", direction: "receive", state: "asking", names: ["Trip"], files: 4 }]);
    const w = panel();
    await flushPromises();
    expect(w.find('[data-testid="cancel"]').exists()).toBe(false);
    expect(w.find('[data-testid="choose"]').exists()).toBe(true);
    await w.get('[data-testid="accept"]').trigger("click");
    await flushPromises();
    expect(answer).toHaveBeenCalledWith("ask", true);
    w.unmount();
  });

  it("takes a finished one off the list, and gets files that were left out", async () => {
    const left = { ...done, id: "p", direction: "receive", state: "partial", left: 2, can_fetch: true, error: "x.txt: wrong password for the ZIP file" };
    core.Sessions.mockResolvedValue([left]);
    caps.Files.mockResolvedValue([{ index: 0, path: "a.txt", size: 1, saved: true }, { index: 1, path: "b.txt", size: 2 }]);
    caps.FetchMore.mockResolvedValue(undefined);
    const w = panel();
    await flushPromises();
    expect(w.get('[data-testid="left"]').text()).toContain('desktop.transfers.left {"n":2}');
    expect(w.get('[data-testid="problems"]').text()).toContain("problem.password");
    await w.get('[data-testid="get-more"]').trigger("click");
    await flushPromises();
    const box = document.querySelector<HTMLInputElement>('[data-key="f:1"] input')!;
    box.click();
    await flushPromises();
    document.querySelector<HTMLFormElement>('[data-testid="file-chooser"] form')!.requestSubmit();
    await flushPromises();
    expect(caps.FetchMore).toHaveBeenCalledWith("p", { files: [1] });
    await w.get('[data-testid="forget"]').trigger("click");
    await flushPromises();
    expect(caps.Forget).toHaveBeenCalledWith("p");
    w.unmount();
  });

  it("shows the tools for more than five, and cancels the selected ones after asking once", async () => {
    core.Cancel.mockResolvedValue(undefined); // the list stays as it is
    core.Sessions.mockResolvedValue([queued, { ...paused, id: "x" }, ...["1", "2", "3", "4"].map((id) => ({ ...done, id }))]);
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="list-select"]').trigger("click");
    await w.get('[data-testid="list-all"]').setValue(true);
    await flushPromises();
    expect(w.get('[data-testid="all-forget"]').text()).toContain('"n":4');
    await w.get('[data-testid="all-cancel"]').trigger("click");
    expect(document.body.textContent).toContain('desktop.transfers.cancelMany {"n":2}');
    button("cancelConfirm")!.click();
    await flushPromises();
    expect(core.Cancel.mock.calls.map((c) => c[0])).toEqual(["q", "x"]);
    core.Cancel.mockClear();
    await w.get('[data-testid="list-clear"]').trigger("click");
    await flushPromises();
    expect(caps.Forget).toHaveBeenLastCalledWith("");
    w.unmount();
  });
});
