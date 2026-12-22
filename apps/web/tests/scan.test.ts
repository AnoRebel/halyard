// @vitest-environment happy-dom
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import QrScanner from "../app/components/QrScanner.vue";
import { codeFromScan } from "../app/lib/scan";

afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("scanned text", () => {
  it("takes the code from a code link or a bare code", () => {
    expect(codeFromScan("https://h.example/send#c=17-4821-7703")).toBe("17-4821-7703");
    expect(codeFromScan(" 17-4821-7703 ")).toBe("17-4821-7703");
    expect(codeFromScan("https://example.com/")).toBe("");
    expect(codeFromScan("hello")).toBe("");
  });
});

describe("scanner", () => {
  it("says so when the camera is refused, and doesn't hang", async () => {
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: () => Promise.reject(new DOMException("no", "NotAllowedError")) } });
    mount(QrScanner, { props: { open: true }, attachTo: document.body });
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
    const w = mount(QrScanner, { props: { open: true, "onUpdate:open": (o: boolean) => w.setProps({ open: o }) }, attachTo: document.body });
    await vi.waitFor(() => expect(w.emitted("code")?.[0]).toEqual(["17-4821-7703"]), { timeout: 2000 });
    await flushPromises();
    expect(stopTrack).toHaveBeenCalled();
  });
});
