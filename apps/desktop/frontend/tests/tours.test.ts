import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { presentSteps, registerTour, startTour } from "@halyard/ui/app/utils/tour";
import { desktopTours, forPhone } from "../app/utils/tours";

import DesktopSendPanel from "../app/components/DesktopSendPanel.vue";
import DesktopDevicesPanel from "../app/components/DesktopDevicesPanel.vue";
import DesktopReceivePanel from "../app/components/DesktopReceivePanel.vue";
import HelpMenu from "../app/components/HelpMenu.vue";

vi.mock("#bindings/mobile", () => ({ Background: { Targets: async () => {} } }));
vi.mock("#bindings/links", () => ({ Service: {} }));
vi.mock("#bindings/core", () => ({ Service: { Peers: vi.fn(async () => []), Send: vi.fn(), PickFiles: vi.fn(), Size: vi.fn(), TestPeer: vi.fn(),
  Requests: vi.fn(async () => []), Status: vi.fn(async () => ({})), ReceiveSettings: vi.fn(async () => ({ dest: "/d", ask_paired: false })) } }));
vi.mock("#bindings/help", () => ({ Service: { Available: vi.fn(async () => true), Open: vi.fn() } }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } }, stubs: { DeviceMark: true, Teleport: true } };
const t = (k: string) => k;

afterEach(() => {
  document.querySelector(".driver-popover")?.remove();
  document.body.innerHTML = "";
  localStorage.clear();
});

describe("desktop tours", () => {
  it("leave out the tray and dropping files on a phone", () => {
    const texts = forPhone(desktopTours.workspace!).map((step) => step.text);
    expect(texts).toContain("tours.android-drop.text");
    expect(texts).not.toContain("tours.desktop-drop.text");
    expect(texts).not.toContain("tours.desktop-tray.text");
    expect(texts).toHaveLength(desktopTours.workspace!.length - 1);
  });

  it("point at the real Send panel and Help menu", async () => {
    mount(DesktopSendPanel, { attachTo: document.body, global });
    mount(HelpMenu, { attachTo: document.body, global });
    await flushPromises();
    const shown = presentSteps(desktopTours.workspace!).map((s) => s.text);
    for (const key of ["desktop-drop", "desktop-encryption", "desktop-tray", "desktop-help"]) {
      expect(shown).toContain(`tours.${key}.text`);
    }
  });

  it("mention the speed test when the Devices panel is on the page, and skip it otherwise", async () => {
    const key = "tours.desktop-devices.text";
    expect(presentSteps(desktopTours.workspace!).map((s) => s.text)).not.toContain(key);
    const host = document.createElement("section");
    host.dataset.panel = "devices";
    document.body.append(host);
    mount(DesktopDevicesPanel, { attachTo: host, global });
    await flushPromises();
    expect(presentSteps(desktopTours.workspace!).map((s) => s.text)).toContain(key);
  });

  it("show where received files go, on the Receive panel", async () => {
    const host = document.createElement("section");
    host.dataset.panel = "receive";
    document.body.append(host);
    const w = mount(DesktopReceivePanel, { attachTo: host, global });
    await flushPromises();
    expect(presentSteps(desktopTours.workspace!).map((s) => s.text)).toContain("tours.desktop-receive.text");
    w.unmount();
  });

  it("run once on first use, and again when replayed", async () => {
    mount(DesktopSendPanel, { attachTo: document.body, global });
    await flushPromises();
    registerTour("workspace", desktopTours.workspace!);
    const first = startTour("workspace", t);
    expect(first).not.toBeNull();
    expect(document.querySelector(".driver-popover-title")?.textContent).toBe("tours.desktop-drop.title");
    first!.destroy(); // closing it counts as seen
    expect(startTour("workspace", t)).toBeNull();
    const again = startTour("workspace", t, { replay: true });
    expect(again).not.toBeNull();
    again!.destroy();
  });

  it("show Updates the first time Settings opens", () => {
    document.body.innerHTML = '<section id="updates"></section>';
    registerTour("desktop-updates", desktopTours["desktop-updates"]!);
    const d = startTour("desktop-updates", t);
    expect(document.querySelector(".driver-popover-title")?.textContent).toBe("tours.desktop-updates.title");
    d!.destroy();
    expect(startTour("desktop-updates", t)).toBeNull();
  });
});
