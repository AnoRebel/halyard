import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import LookEditor from "../app/components/LookEditor.vue";
import { duplicate } from "../app/utils/custom-looks";

const $t = (k: string) => k;
const settle = async () => {
  await new Promise((r) => setTimeout(r, 400)); // the contrast check is debounced
  await flushPromises();
};
function mountEditor(label = "Sea") {
  const w = mount(LookEditor, {
    props: { draft: duplicate("harbor", label, []), open: true },
    attachTo: document.body,
    global: { config: { globalProperties: { $t } as never }, stubs: { Teleport: true } },
  });
  const q = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)!;
  const name = () => (q("look-name").matches("input") ? q("look-name") : q("look-name").querySelector("input")!) as HTMLInputElement;
  const type = async (s: string) => {
    name().value = s;
    name().dispatchEvent(new Event("input"));
    name().dispatchEvent(new Event("blur"));
    await settle();
  };
  return { w, q, name, type };
}
afterEach(() => (document.body.innerHTML = ""));

describe("look editor form", () => {
  it("takes its preview off the page once closed", async () => {
    const { w } = mountEditor();
    await settle();
    const previews = () => [...document.head.querySelectorAll("style")].filter((s) => s.textContent!.includes("[data-material="));
    expect(previews()).toHaveLength(1);
    await w.setProps({ open: false });
    expect(previews()).toHaveLength(0);
    w.unmount();
  });

  it("explains a missing or long name under the field and doesn't save", async () => {
    const { w, q, name, type } = mountEditor();
    await settle();
    for (const bad of ["   ", "x".repeat(61)]) {
      await type(bad);
      expect(name().getAttribute("aria-invalid"), bad).toBe("true");
      expect(document.getElementById(name().getAttribute("aria-describedby")!)!.textContent).toBe("appearance.editor.badName");
      expect(q("look-save").hasAttribute("disabled"), bad).toBe(true);
    }
    expect(w.emitted("save")).toBeUndefined();
    w.unmount();
  });

  it("saves with a good name, trimmed, and the compiled stylesheet", async () => {
    const { w, q, type } = mountEditor();
    await settle();
    await type("  Deep sea ");
    expect(q("look-save").hasAttribute("disabled")).toBe(false);
    q("look-save").click();
    await flushPromises();
    const [saved] = w.emitted("save")![0] as [{ label: string; css: string }];
    expect(saved.label).toBe("Deep sea");
    expect(saved.css).toContain("--");
    w.unmount();
  });

  it("a colour below AA blocks saving even with a good name", async () => {
    const { w, q } = mountEditor();
    await settle();
    const ink = q("look-light-ink") as HTMLInputElement;
    ink.value = "#fdfdfd";
    ink.dispatchEvent(new Event("input"));
    await settle();
    expect(q("look-errors")).toBeTruthy();
    expect(q("look-save").hasAttribute("disabled")).toBe(true);
    w.unmount();
  });
});
