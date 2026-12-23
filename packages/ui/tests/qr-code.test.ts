// @vitest-environment happy-dom
import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { encode } from "uqr";
import QrCode from "../app/components/QrCode.vue";

describe("QR code", () => {
  it("draws every dark module of the encoded link, and nothing else", () => {
    const value = "https://h.example/receive#c=17-4821-7703";
    const w = mount(QrCode, { props: { value, label: "QR code of the link" } });
    const drawn = new Set([...w.get("path").attributes("d")!.matchAll(/M(\d+) (\d+)/g)].map((m) => `${m[1]},${m[2]}`));
    const { data } = encode(value, { ecc: "L", border: 0 });
    const want = new Set<string>();
    data.forEach((row, y) => row.forEach((on, x) => on && want.add(`${x},${y}`)));
    expect(drawn).toEqual(want);
    expect(w.get("svg").attributes("aria-label")).toBe("QR code of the link");
  });

  it("keeps a four-module white border, dark on light whatever the theme", () => {
    const value = "17-4821-7703";
    const w = mount(QrCode, { props: { value, label: "code" } });
    const n = encode(value, { ecc: "L", border: 0 }).size;
    expect(w.get("svg").attributes("viewBox")).toBe(`-4 -4 ${n + 8} ${n + 8}`);
    const bg = w.get("rect");
    expect([bg.attributes("x"), bg.attributes("y"), bg.attributes("width"), bg.attributes("fill")]).toEqual(["-4", "-4", String(n + 8), "#fff"]);
    expect(w.get("path").attributes("fill")).toBe("#111");
  });
});
