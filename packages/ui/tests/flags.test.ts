import { describe, expect, it } from "vitest";
import { LETTERS, NUMERALS, codeGroups, deviceFlags, flagDef } from "../app/utils/flags";

describe("signal flags", () => {
  it("every numeral and letter used has a drawing", () => {
    for (const d of "0123456789") expect(NUMERALS[d]?.pennant).toBe(true);
    for (const def of Object.values(LETTERS)) expect(def.shapes.length).toBeGreaterThan(0);
    expect(flagDef("?")).toBeUndefined();
  });

  it("a device ID always gives the same two different flags", () => {
    const id = "hy4bqn7xk2m3p5r6s7t8u9v";
    expect(deviceFlags(id)).toEqual(deviceFlags(id));
    const seen = new Set<string>();
    for (let i = 0; i < 2000; i++) {
      const [a, b] = deviceFlags(`device-${i}`);
      expect(a).not.toBe(b);
      expect(LETTERS[a] && LETTERS[b]).toBeTruthy();
      seen.add(a + b);
    }
    // Spread over the pairs, so neighbouring IDs rarely share a mark.
    expect(seen.size).toBeGreaterThan(300);
  });

  it("splits a code into digit groups", () => {
    expect(codeGroups("17-4821-7703")).toEqual([["1", "7"], ["4", "8", "2", "1"], ["7", "7", "0", "3"]]);
    expect(codeGroups("")).toEqual([]);
  });
});
