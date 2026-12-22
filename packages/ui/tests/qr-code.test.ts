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
});
