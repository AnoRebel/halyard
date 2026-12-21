import { describe, expect, it } from "vitest";
import { useBusy } from "../app/composables/useBusy";

describe("useBusy", () => {
  it("marks one action as running, ignores a second, and clears even on failure", async () => {
    const { busy, run } = useBusy();
    let release = () => {};
    const first = run("save", () => new Promise<string>((r) => (release = () => r("saved"))));
    expect(busy.value).toBe("save");
    expect(await run("other", async () => "ran")).toBeUndefined(); // ignored while busy
    release();
    expect(await first).toBe("saved");
    expect(busy.value).toBe("");
    await expect(run("fail", async () => Promise.reject(new Error("no")))).rejects.toThrow("no");
    expect(busy.value).toBe("");
  });
});
