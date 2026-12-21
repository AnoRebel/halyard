// @vitest-environment happy-dom
import { beforeEach, describe, expect, it } from "vitest";
import { pendingUpload } from "../app/lib/drop";

beforeEach(() => localStorage.clear());

describe("pending drop upload", () => {
  it("reads a saved upload, and ignores a damaged one", () => {
    const p = { url: "https://s/u", token: "t", link: "https://s/d/x#k", file: "drop-up-1", size: 10, expires: new Date(Date.now() + 60_000).toISOString() };
    localStorage.setItem("halyard.drop-upload", JSON.stringify(p));
    expect(pendingUpload()).toEqual(p);
    for (const raw of ["{", "[]", JSON.stringify({ ...p, size: "10" }), JSON.stringify({ url: "x" })]) {
      localStorage.setItem("halyard.drop-upload", raw);
      expect(pendingUpload(), raw).toBeNull();
    }
  });
});
