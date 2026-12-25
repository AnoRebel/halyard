import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import TransferTime from "../app/components/TransferTime.vue";
import { formatTaken } from "../app/utils/dates";

describe("time taken", () => {
  it("names the two largest units", () => {
    const at = (s: number) => formatTaken(0, s * 1000);
    expect([at(0.2), at(1), at(42), at(65), at(3600), at(3725), at(90_061)]).toEqual(["", "1 second", "42 seconds", "1 minute 5 seconds", "1 hour", "1 hour 2 minutes", "1 day 1 hour"]);
    expect(formatTaken(5000, 0)).toBe(""); // a clock set back
  });

  it("shows how long it took, with start and end on hover and tap", () => {
    const w = mount(TransferTime, { props: { started: "2026-12-25T02:43:10Z", ended: "2026-12-25T02:43:52Z" } });
    expect(w.text()).toContain('times.took {"time":"42 seconds"}');
    expect(w.get("[title]").attributes("title")).toMatch(/times\.started .*:43:10.*\n.*times\.ended .*:43:52/s);
    expect(w.get('[data-testid="times"]').text()).toMatch(/43:10.*43:52/s);
  });

  it("before the end says when it started; before the start, nothing", () => {
    expect(mount(TransferTime, { props: { started: "2026-12-25T02:43:10Z" } }).get('[data-testid="started"]').text()).toContain("times.started");
    expect(mount(TransferTime, { props: { ended: "2026-12-25T02:43:10Z" } }).text()).toBe("");
  });
});
