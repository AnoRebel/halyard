// @vitest-environment happy-dom
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import QrScanner from "../app/components/QrScanner.vue";
import { keepReaderOffline } from "../app/utils/qr-detector";

const read = vi.fn((text: string) => (text.includes("17-4821-7703") ? "" : "not ours"));
afterEach(() => {
  read.mockClear();
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("offline reader", () => {
  it("is stored ahead in the reader cache only where the browser has no QR reader of its own", async () => {
    const add = vi.fn(() => Promise.resolve());
    const open = vi.fn(() => Promise.resolve({ match: () => Promise.resolve(undefined), add }));
    vi.stubGlobal("caches", { open });
    vi.stubGlobal("BarcodeDetector", undefined);
    await keepReaderOffline();
    expect(open).toHaveBeenCalledWith("halyard-wasm");
    expect(String((add.mock.calls[0] as unknown[])[0])).toMatch(/\.wasm/);
    add.mockClear();
    vi.stubGlobal("BarcodeDetector", { getSupportedFormats: () => Promise.resolve(["qr_code"]) });
    await keepReaderOffline();
    expect(add).not.toHaveBeenCalled();
  });
});

describe("scanner", () => {
  it("says so when the camera is refused, and doesn't hang", async () => {
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.reject(new DOMException("no", "NotAllowedError")) } });
    mount(QrScanner, { props: { read, open: true }, attachTo: document.body });
    await flushPromises();
    await flushPromises();
    expect(document.body.querySelector('[data-testid="scan-error"]')?.textContent).toBe("scan.denied");
  });

  it("reports the code it sees and stops the camera", async () => {
    const stopTrack = vi.fn();
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.resolve({ getTracks: () => [{ stop: stopTrack }] }) } });
    vi.stubGlobal("BarcodeDetector", Object.assign(
      class { detect = () => Promise.resolve([{ rawValue: "https://h.example/send#c=17-4821-7703" }]); },
      { getSupportedFormats: () => Promise.resolve(["qr_code"]) },
    ));
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(4);
    vi.spyOn(HTMLMediaElement.prototype, "srcObject", "set").mockImplementation(() => {}); // the stub isn't a real MediaStream
    const w = mount(QrScanner, { props: { read, open: true, "onUpdate:open": (o: boolean) => w.setProps({ open: o }) }, attachTo: document.body });
    await vi.waitFor(() => expect(read).toHaveBeenCalledWith(expect.stringContaining("17-4821-7703")), { timeout: 2000 });
    await flushPromises();
    expect(stopTrack).toHaveBeenCalled();
  });

  it("says why a QR code isn't one of ours, and keeps scanning", async () => {
    vi.resetModules();
    const { default: Scanner } = await import("../app/components/QrScanner.vue");
    const seen = ["https://example.com/", "17-4821-7703"];
    let next = 0;
    vi.stubGlobal("BarcodeDetector", Object.assign(
      class { detect = () => Promise.resolve([{ rawValue: seen[next]! }]); },
      { getSupportedFormats: () => Promise.resolve(["qr_code"]) },
    ));
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.resolve({ getTracks: () => [{ stop() {} }] }) } });
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(4);
    vi.spyOn(HTMLMediaElement.prototype, "srcObject", "set").mockImplementation(() => {});
    const w = mount(Scanner, { props: { read, open: true }, attachTo: document.body });
    await vi.waitFor(() => expect(document.body.querySelector('[data-testid="scan-error"]')?.textContent).toBe("not ours"), { timeout: 2000 });
    expect(w.emitted("update:open")).toBeUndefined();
    next = 1;
    await vi.waitFor(() => expect(w.emitted("update:open")).toEqual([[false]]), { timeout: 2000 });
    w.unmount();
  });

  it("stops a camera that arrives after the scanner was closed", async () => {
    const stopTrack = vi.fn();
    let grant!: (s: unknown) => void;
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => new Promise((r) => (grant = r)) } });
    const w = mount(QrScanner, { props: { read, open: true }, attachTo: document.body });
    await flushPromises();
    await w.setProps({ open: false });
    grant({ getTracks: () => [{ stop: stopTrack }] });
    await flushPromises();
    expect(stopTrack).toHaveBeenCalled();
  });

  it("closed and opened again while asking: only the newest camera stays on", async () => {
    const grants: ((s: unknown) => void)[] = [];
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => new Promise((r) => grants.push(r)) } });
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, "srcObject", "set").mockImplementation(() => {});
    const w = mount(QrScanner, { props: { read, open: true }, attachTo: document.body });
    await flushPromises();
    await w.setProps({ open: false });
    await w.setProps({ open: true });
    await flushPromises();
    const first = vi.fn(), second = vi.fn();
    grants[1]!({ getTracks: () => [{ stop: second }] });
    await flushPromises();
    grants[0]!({ getTracks: () => [{ stop: first }] });
    await flushPromises();
    expect(first).toHaveBeenCalled();
    expect(second).not.toHaveBeenCalled();
    w.unmount();
    expect(second).toHaveBeenCalled();
  });

  it("a scan still running when the scanner closes and reopens is ignored", async () => {
    vi.resetModules(); // a fresh reader, not one cached by another test
    const { default: Scanner } = await import("../app/components/QrScanner.vue");
    const scans: ((r: { rawValue: string }[]) => void)[] = [];
    vi.stubGlobal("BarcodeDetector", Object.assign(
      class { detect = () => new Promise<{ rawValue: string }[]>((r) => scans.push(r)); },
      { getSupportedFormats: () => Promise.resolve(["qr_code"]) },
    ));
    const stopTrack = vi.fn();
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.resolve({ getTracks: () => [{ stop: stopTrack }] }) } });
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(4);
    vi.spyOn(HTMLMediaElement.prototype, "srcObject", "set").mockImplementation(() => {});
    const w = mount(Scanner, { props: { read, open: true }, attachTo: document.body });
    await vi.waitFor(() => expect(scans).toHaveLength(1), { timeout: 2000 });
    await w.setProps({ open: false });
    await w.setProps({ open: true });
    await flushPromises();
    stopTrack.mockClear();
    scans[0]!([{ rawValue: "17-4821-7703" }]); // the old scan finds a code
    await flushPromises();
    expect(read).not.toHaveBeenCalled();
    expect(w.emitted("update:open")?.some(([o]) => o === false)).toBeFalsy();
    expect(stopTrack).not.toHaveBeenCalled();
    w.unmount();
  });

  it("a scan that never finishes doesn't stop the scanner working after it reopens", async () => {
    vi.resetModules();
    const { default: Scanner } = await import("../app/components/QrScanner.vue");
    let calls = 0;
    vi.stubGlobal("BarcodeDetector", Object.assign(
      class { detect = () => (++calls === 1 ? new Promise<{ rawValue: string }[]>(() => {}) : Promise.resolve([{ rawValue: "17-4821-7703" }])); },
      { getSupportedFormats: () => Promise.resolve(["qr_code"]) },
    ));
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.resolve({ getTracks: () => [{ stop() {} }] }) } });
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(4);
    vi.spyOn(HTMLMediaElement.prototype, "srcObject", "set").mockImplementation(() => {});
    const w = mount(Scanner, { props: { read, open: true }, attachTo: document.body });
    await vi.waitFor(() => expect(calls).toBe(1), { timeout: 2000 });
    await w.setProps({ open: false });
    await w.setProps({ open: true });
    await vi.waitFor(() => expect(read).toHaveBeenCalledWith(expect.stringContaining("17-4821-7703")), { timeout: 2000 });
    w.unmount();
  });

  it("stops the camera when the video can't play, or nothing can read QR codes", async () => {
    for (const fail of ["play", "detect"] as const) {
      const stopTrack = vi.fn();
      vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.resolve({ getTracks: () => [{ stop: stopTrack }] }) } });
      vi.stubGlobal("BarcodeDetector", Object.assign(
        class { detect = () => Promise.reject(new Error("no reader")); },
        { getSupportedFormats: () => Promise.resolve(["qr_code"]) },
      ));
      vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(() => (fail === "play" ? Promise.reject(new Error("blocked")) : Promise.resolve()));
      vi.spyOn(HTMLMediaElement.prototype, "readyState", "get").mockReturnValue(4);
      vi.spyOn(HTMLMediaElement.prototype, "srcObject", "set").mockImplementation(() => {});
      vi.resetModules(); // a fresh reader: the failing one above, not one cached by another test
      const { default: Scanner } = await import("../app/components/QrScanner.vue");
      const w = mount(Scanner, { props: { read, open: true }, attachTo: document.body });
      await vi.waitFor(() => expect(stopTrack, fail).toHaveBeenCalled(), { timeout: 2000 });
      if (fail === "detect") await vi.waitFor(() => expect(document.body.querySelector('[data-testid="scan-error"]')?.textContent).toBe("scan.unsupported"));
      expect(read, fail).not.toHaveBeenCalled();
      w.unmount();
      vi.restoreAllMocks();
    }
  });
});
