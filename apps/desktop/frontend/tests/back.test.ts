import { beforeEach, describe, expect, it, vi } from "vitest";
import { goBack } from "../app/utils/back";

beforeEach(() => (document.body.innerHTML = ""));

describe("the phone's Back button", () => {
  it("leaves the page alone when nothing is open", () => {
    document.body.innerHTML = "<dialog></dialog>";
    expect(goBack()).toBe(false);
  });

  it("closes the tour first, then the window opened last", () => {
    document.body.innerHTML = '<dialog open id="a"></dialog><dialog open id="b"></dialog><button class="driver-popover-close-btn"></button>';
    const tour = vi.fn(), a = vi.fn(), b = vi.fn();
    const button = document.querySelector("button")!;
    button.onclick = () => (tour(), button.remove());
    document.getElementById("a")!.addEventListener("cancel", a);
    document.getElementById("b")!.addEventListener("cancel", b);
    expect(goBack()).toBe(true);
    expect([tour.mock.calls.length, b.mock.calls.length]).toEqual([1, 0]);
    expect(goBack()).toBe(true);
    expect([a.mock.calls.length, b.mock.calls.length]).toEqual([0, 1]);
  });
});
