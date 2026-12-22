import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick } from "vue";
import * as v from "valibot";
import { readStored, removeStored, useCheckedStorage, writeStored } from "../app/utils/stored";

const Schema = v.object({ on: v.boolean(), n: v.number() });
const fallback = { on: true, n: 1 };

beforeEach(() => localStorage.clear());

describe("stored values", () => {
  it("reads what was written", () => {
    writeStored("k", { on: false, n: 7 });
    expect(readStored("k", Schema, fallback)).toEqual({ on: false, n: 7 });
  });
  it("falls back for missing, damaged, or wrongly shaped values", () => {
    expect(readStored("k", Schema, fallback)).toEqual(fallback);
    for (const raw of ["{", "null", "[]", '"x"', '{"on":"yes","n":1}', '{"on":true}']) {
      localStorage.setItem("k", raw);
      expect(readStored("k", Schema, fallback), raw).toEqual(fallback);
    }
  });
  it("never hands out the fallback object itself", () => {
    const a = readStored("k", Schema, fallback);
    a.n = 99;
    expect(fallback.n).toBe(1);
  });
  it("doesn't save the default until something changes it", async () => {
    const s = useCheckedStorage("d", Schema, fallback);
    await nextTick();
    expect(localStorage.getItem("d")).toBeNull();
    s.value = { on: true, n: 2 };
    await nextTick();
    expect(localStorage.getItem("d")).toBe('{"on":true,"n":2}');
  });
  it("keeps reactive state in storage, and a damaged value reads as the fallback", async () => {
    localStorage.setItem("r", "{broken");
    const s = useCheckedStorage("r", Schema, fallback);
    expect(s.value).toEqual(fallback);
    expect(localStorage.getItem("r")).toBe("{broken"); // nothing written until it changes
    s.value = { on: false, n: 3 };
    await nextTick();
    expect(JSON.parse(localStorage.getItem("r")!)).toEqual({ on: false, n: 3 });
  });
  it("treats blocked or full storage as empty instead of throwing", () => {
    const blocked = () => {
      throw new DOMException("blocked", "SecurityError");
    };
    vi.stubGlobal("localStorage", { getItem: blocked, setItem: blocked, removeItem: blocked });
    try {
      expect(readStored("k", Schema, fallback)).toEqual(fallback);
      expect(writeStored("k", fallback)).toBe(false);
      expect(removeStored("k")).toBe(false);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
