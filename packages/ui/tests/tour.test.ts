import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { holdTours, presentSteps, registerTour, startTour, tourSeen } from "../app/utils/tour";

const t = (k: string) => k;

beforeAll(() => {
  // Reduced motion on, to check tours honor it.
  globalThis.matchMedia = ((q: string) => ({ matches: q.includes("reduce"), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof matchMedia;
  document.body.innerHTML = '<button id="send">Send</button><button id="receive">Receive</button>';
  registerTour("welcome", [
    { title: "t.hello", text: "t.hello.text" },
    { element: "#send", title: "t.send", text: "t.send.text" },
    { element: "#gone", title: "t.gone", text: "t.gone.text" },
    { element: "#receive", title: "t.receive", text: "t.receive.text" },
  ]);
  registerTour("only-missing", [{ element: "#nowhere", title: "x", text: "y" }]);
});

afterEach(() => document.querySelectorAll(".driver-popover, .driver-overlay").forEach((e) => e.remove()));

describe("tours", () => {
  it("makes way for a dialog, then starts again, unseen until it is closed", () => {
    localStorage.clear();
    startTour("welcome", t);
    holdTours(true);
    expect(document.querySelector(".driver-popover")).toBeNull();
    expect(tourSeen("welcome")).toBe(false);
    expect(startTour("welcome", t)).toBeNull(); // asked for meanwhile: waits
    holdTours(false);
    expect(document.querySelectorAll(".driver-popover")).toHaveLength(1);
    document.querySelector<HTMLElement>(".driver-popover-close-btn")?.click();
    expect(tourSeen("welcome")).toBe(true);
    expect(document.querySelector(".driver-popover")).toBeNull();
    localStorage.clear();
  });

  it("a waiting tour with nothing to show doesn't hold up the ones after it", () => {
    localStorage.clear();
    registerTour("third", [{ title: "t.third", text: "t.third.text" }]);
    const first = startTour("welcome", t)!;
    startTour("only-missing", t); // waits, then has no step on the page
    startTour("third", t);
    first.destroy();
    expect(document.querySelector(".driver-popover")?.textContent).toContain("t.third");
    document.querySelector<HTMLElement>(".driver-popover-close-btn")?.click();
    localStorage.clear();
  });

  it("a waiting tour whose moment passed doesn't run; the highlighted control isn't usable mid-tour", () => {
    localStorage.clear();
    registerTour("fourth", [{ title: "t.fourth", text: "t.fourth.text" }]);
    let still = true;
    const first = startTour("welcome", t)!;
    expect(first.getConfig().disableActiveInteraction).toBe(true);
    startTour("fourth", t, { when: () => still });
    still = false; // e.g. the layout it explains was switched away
    first.destroy();
    expect(document.querySelector(".driver-popover")).toBeNull();
    expect(tourSeen("fourth")).toBe(false);
    localStorage.clear();
  });

  it("runs one tour at a time: another waits for it", () => {
    localStorage.clear();
    registerTour("second", [{ title: "t.second", text: "t.second.text" }]);
    const first = startTour("welcome", t)!;
    expect(startTour("second", t)).toBeNull(); // waits
    expect(document.querySelectorAll(".driver-popover")).toHaveLength(1);
    first.destroy();
    expect(document.querySelector(".driver-popover")?.textContent).toContain("t.second");
    document.querySelector<HTMLElement>(".driver-popover-close-btn")?.click();
    localStorage.clear();
  });

  it("follows a control that something new on the page pushes away, until it ends", () => {
    vi.useFakeTimers();
    localStorage.clear();
    registerTour("moving", [{ element: "#send", title: "t.send", text: "t.send.text" }]);
    let y = 100;
    const place = vi.spyOn(document.querySelector("#send")!, "getBoundingClientRect").mockImplementation(() => new DOMRect(10, y, 50, 20));
    const d = startTour("moving", t)!;
    const refresh = vi.spyOn(d, "refresh");
    vi.advanceTimersByTime(1000);
    expect(refresh).not.toHaveBeenCalled();
    y = 300;
    vi.advanceTimersByTime(1000);
    expect(refresh).toHaveBeenCalledOnce();
    d.destroy();
    y = 100;
    vi.advanceTimersByTime(1000);
    expect(refresh).toHaveBeenCalledOnce();
    place.mockRestore();
    vi.useRealTimers();
  });

  it("leaves out steps whose element is not on the page", () => {
    expect(presentSteps([{ element: "#gone", title: "", text: "" }, { title: "", text: "" }])).toHaveLength(1);
    const d = startTour("welcome", t)!;
    expect(d.getConfig().steps!.map((s) => s.popover!.title)).toEqual(["t.hello", "t.send", "t.receive"]);
    expect(d.getConfig().animate).toBe(false); // reduced motion
    d.destroy();
  });

  it("runs once: finishing or skipping marks it seen", () => {
    localStorage.clear();
    const d = startTour("welcome", t)!;
    expect(d.isActive()).toBe(true);
    expect(tourSeen("welcome")).toBe(false);
    d.destroy(); // the close button and Escape end here too
    expect(tourSeen("welcome")).toBe(true);
    expect(startTour("welcome", t)).toBeNull();
  });

  it("replays from the start", () => {
    const d = startTour("welcome", t, { replay: true })!;
    expect(d.isActive()).toBe(true);
    expect(d.getActiveIndex()).toBe(0);
    d.destroy();
  });

  it("does not run a tour with no steps on the page, or one never registered", () => {
    localStorage.clear();
    expect(startTour("only-missing", t)).toBeNull();
    expect(startTour("grants", t)).toBeNull();
  });
});

describe("tours seen", () => {
  it("a damaged record counts as nothing seen", () => {
    for (const raw of ["{", '{"welcome":true}', "[1,2]"]) {
      localStorage.setItem("halyard.tours-seen", raw);
      expect(tourSeen("welcome"), raw).toBe(false);
    }
    localStorage.setItem("halyard.tours-seen", '["welcome"]');
    expect(tourSeen("welcome")).toBe(true);
  });
});
