import { describe, expect, it } from "vitest";
import { canvasHex } from "../app/utils/canvas";

describe("canvasHex", () => {
  it("reads the body's background, else html's, as #rrggbb", () => {
    document.body.style.backgroundColor = "rgb(242, 243, 245)";
    expect(canvasHex()).toBe("#f2f3f5");
    document.body.style.backgroundColor = "transparent";
    document.documentElement.style.backgroundColor = "rgb(14, 16, 20)";
    expect(canvasHex()).toBe("#0e1014");
  });

  it("gives nothing for a translucent or missing background", () => {
    document.body.style.backgroundColor = "rgba(255, 255, 255, 0.5)";
    document.documentElement.style.backgroundColor = "";
    expect(canvasHex()).toBeUndefined();
  });
});
