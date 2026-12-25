import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import RenameField from "../app/components/RenameField.vue";
import { badName, saveAs } from "../app/utils/names";

describe("names", () => {
  it("applies to a file and to everything in a folder", () => {
    const n = { trip: "Holiday", "trip/a.jpg": "beach.jpg" };
    expect(["trip/a.jpg", "trip/b.jpg", "tripod/a.jpg", "toString"].map((p) => saveAs(p, n))).toEqual(["Holiday/beach.jpg", "Holiday/b.jpg", "tripod/a.jpg", "toString"]);
  });

  it("refuses what can't be saved everywhere", () => {
    expect(["", ".", "..", "a/b", "a\\b", "c:", "a\nb", " a", "a.", ".Halyard-Part", "x".repeat(256)].filter((n) => !badName(n))).toEqual([]);
    expect(["a.jpg", "jaribio ⛵ é.txt", ".profile", "a b"].filter(badName)).toEqual([]);
  });
});

const field = (check?: (n: string) => string) => mount(RenameField, { props: { name: "IMG_1.jpg", check }, slots: { default: "<b>IMG_1.jpg</b>" }, attachTo: document.body });

describe("RenameField", () => {
  it("selects the name without its ending, and keeps it on Enter", async () => {
    const w = field();
    await w.get('[data-testid="rename"]').trigger("click");
    await flushPromises();
    const i = w.get("input");
    expect(document.activeElement).toBe(i.element);
    expect([i.element.selectionStart, i.element.selectionEnd]).toEqual([0, 5]);
    await i.setValue(" beach.jpg ");
    await i.trigger("keydown", { key: "Enter" });
    expect(w.emitted("rename")).toEqual([["beach.jpg"]]);
    expect(w.find("input").exists()).toBe(false);
    w.unmount();
  });

  it("Escape keeps the old name", async () => {
    const w = field();
    await w.get('[data-testid="rename"]').trigger("click");
    await w.get("input").setValue("x.jpg");
    await w.get("input").trigger("keydown", { key: "Escape" });
    await flushPromises();
    expect(w.emitted("rename")).toBeUndefined();
    expect(w.text()).toBe("IMG_1.jpg");
    w.unmount();
  });

  it("stays open with what is wrong, also when left", async () => {
    const w = field((n) => (n === "taken.jpg" ? "taken" : ""));
    await w.get('[data-testid="rename"]').trigger("click");
    await w.get("input").setValue("taken.jpg");
    await w.get("input").trigger("focusout");
    expect(w.text()).toContain("taken");
    expect(w.get("input").element.validity.valid).toBe(false); // its form can't be sent
    await w.get("input").setValue("free.jpg");
    await w.get("input").trigger("focusout");
    expect(w.emitted("rename")).toEqual([["free.jpg"]]);
    w.unmount();
  });
});
