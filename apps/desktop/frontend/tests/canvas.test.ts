import { describe, expect, it } from "vitest";
import { canvasHex, solidCanvasHex } from "../app/utils/canvas";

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

describe("solidCanvasHex", () => {
  it("reads a translucent window's solid colour and leaves the window translucent", () => {
    const style = document.createElement("style");
    style.textContent = 'body { background-color: rgb(14, 16, 20); } :root[data-window="translucent"] body { background-color: rgba(14, 16, 20, 0.85); }';
    document.head.append(style);
    document.body.style.backgroundColor = document.documentElement.style.backgroundColor = "";
    document.documentElement.dataset.window = "translucent";
    expect(canvasHex()).toBeUndefined();
    expect(solidCanvasHex()).toBe("#0e1014");
    expect(document.documentElement.dataset.window).toBe("translucent");
    delete document.documentElement.dataset.window;
    style.remove();
  });
});
