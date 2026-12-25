import { describe, expect, it } from "vitest";
import { codeFromScan } from "../app/lib/scan";

describe("scanned text", () => {
  it("takes the code from a code link or a bare code", () => {
    expect(codeFromScan("https://h.example/send#c=17-4821-7703")).toBe("17-4821-7703");
    expect(codeFromScan(" 17-4821-7703 ")).toBe("17-4821-7703");
    expect(codeFromScan("https://example.com/")).toBe("");
    expect(codeFromScan("hello")).toBe("");
    // Only real codes: 9 to 12 digits, as the code field accepts.
    for (const bad of ["---------", "12345678", "1234-5678-90123", "https://h.example/send#c=junk"]) expect(codeFromScan(bad), bad).toBe("");
    expect(codeFromScan("123-456-789")).toBe("123-456-789");
    expect(codeFromScan("1234-5678-9012")).toBe("1234-5678-9012");
  });
});
