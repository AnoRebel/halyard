import { flushPromises, mount } from "@vue/test-utils";
import { beforeAll, describe, expect, it, vi } from "vitest";
import FileChooser from "../app/components/FileChooser.vue";

beforeAll(() => {
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) { this.open = true; };
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) { this.open = false; };
});
const files = [
  { index: 0, path: "trip/a.txt", size: 1000 },
  { index: 1, path: "trip/photos.zip", size: 5000, zip: true },
  { index: 2, path: "trip/broken.zip", size: 10, zip: true },
];
const inside = vi.fn(async (file: number) => {
  if (file === 2) throw new Error("damaged ZIP file");
  return [{ index: 0, path: "x.jpg", size: 300, locked: true }, { index: 1, path: "link", size: 0, refused: "link" }];
});
const chooser = (o: Record<string, unknown> = {}) =>
  mount(FileChooser, { props: { open: true, title: "t", action: "Accept", files, all: true, inside, take: vi.fn(async () => {}), ...o }, global: { stubs: { teleport: true } }, attachTo: document.body });
type W = ReturnType<typeof chooser>;
const row = (w: W, key: string) => w.get(`[data-key="${key}"]`);
const box = (w: W, key: string) => row(w, key).get<HTMLInputElement>("input[type=checkbox]");

describe("FileChooser", () => {
  it("starts with everything and says so when it's all taken", async () => {
    const take = vi.fn(async () => {});
    const w = chooser({ take });
    await flushPromises();
    expect(w.get('[data-testid="chooser-sum"]').text()).toContain('"n":3,"size":"6.0 KB"');
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(take).toHaveBeenCalledWith({ files: [0, 2, 1] }, true);
    expect(w.emitted("update:open")).toEqual([[false]]);
    w.unmount();
  });

  it("opens a ZIP file, asks for its password, and stays open when it is wrong", async () => {
    const take = vi.fn().mockRejectedValueOnce(new Error("wrong password for the ZIP file")).mockResolvedValue(undefined);
    const w = chooser({ take, all: false });
    await flushPromises();
    expect(w.get('[data-testid="chooser-take"]').attributes("disabled")).toBeDefined();
    await row(w, "f:1").get("button.fold").trigger("click");
    await flushPromises();
    expect(box(w, "z:1:1").element.disabled).toBe(true);
    await box(w, "z:1:0").setValue(true);
    expect(box(w, "f:1").element.indeterminate).toBe(true);
    const pw = w.get<HTMLInputElement>('input[type="password"]');
    expect(w.get('[data-testid="chooser-take"]').attributes("disabled")).toBeDefined();
    await pw.setValue("nope");
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(w.text()).toContain("chooser.wrongPassword");
    expect(w.emitted("update:open")).toBeUndefined();
    await pw.setValue("right");
    expect(w.text()).not.toContain("chooser.wrongPassword");
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(take).toHaveBeenLastCalledWith({ files: [], zips: [{ file: 1, entries: [0], password: "right" }] }, false);
    w.unmount();
  });

  it("says when a file can't be looked into, and it can still be taken whole", async () => {
    const w = chooser();
    await flushPromises();
    await row(w, "f:2").get("button.fold").trigger("click");
    await flushPromises();
    expect(w.get('[data-testid="chooser-zip-error"]').text()).toContain("chooser.cantLook");
    expect(box(w, "f:2").element.checked).toBe(true);
    w.unmount();
  });

  it("starts afresh for another transfer", async () => {
    const w = chooser({ all: false });
    await flushPromises();
    await box(w, "f:0").setValue(true);
    await w.setProps({ open: false });
    await w.setProps({ open: true });
    await flushPromises();
    expect(box(w, "f:0").element.checked).toBe(false);
    w.unmount();
  });

  it("gives new names to folders and files, and refuses one that is taken", async () => {
    const take = vi.fn(async () => {});
    const w = chooser({ take, files: [{ ...files[0]!, save_as: "trip/first.txt" }, files[1]!, files[2]!] });
    await flushPromises();
    expect(row(w, "f:0").text()).toContain("first.txt"); // from before
    const rename = async (key: string, name: string) => {
      await row(w, key).get('[data-testid="rename"]').trigger("click");
      await row(w, key).get('[data-testid="rename-field"] input, input[data-testid="rename-field"]').setValue(name);
      await row(w, key).get('[data-testid="rename-field"]').trigger("keydown", { key: "Enter" });
      await flushPromises();
    };
    await rename("f:2", "FIRST.txt");
    expect(row(w, "f:2").text()).toContain("rename.taken");
    await row(w, "f:2").get('[data-testid="rename-field"]').trigger("keydown", { key: "Escape" });
    await rename("d:/trip", "Holiday");
    expect(row(w, "d:/trip").text()).toContain('rename.was {"name":"trip"}');
    await w.get("form").trigger("submit");
    await flushPromises();
    expect(take).toHaveBeenCalledWith({ files: [0, 2, 1], names: { trip: "Holiday" } }, false);
    w.unmount();
  });
});
