// @vitest-environment happy-dom
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import CodeChoice from "../app/components/CodeChoice.vue";

afterEach(() => (document.body.innerHTML = ""));
function mountIt(props: { initial?: string; disabled?: boolean } = {}) {
  const w = mount(CodeChoice, { props, attachTo: document.body });
  const input = w.get<HTMLInputElement>('input[data-testid="code-input"], [data-testid="code-input"] input');
  const type = async (s: string) => {
    await input.setValue(s);
    await input.trigger("blur");
    await flushPromises();
  };
  const join = () => w.get<HTMLButtonElement>('[data-testid="join"]');
  return { w, input, type, join };
}

describe("code entry", () => {
  it("can't be edited while a transfer starts", () => {
    expect(mountIt({ disabled: true }).input.attributes("disabled")).toBeDefined();
    expect(mountIt().input.attributes("disabled")).toBeUndefined();
  });

  it("explains what isn't a code under the field and won't connect", async () => {
    const { w, input, type, join } = mountIt();
    expect(join().attributes("disabled")).toBeDefined(); // empty
    for (const bad of ["1234", "17-4821-77031234", "https://h/#17-4821-7703", "abc-4821-7703", "1 4821 7703", "17-4821-7703, 99"]) {
      await type(bad);
      expect(input.attributes("aria-invalid"), bad).toBe("true");
      expect(document.getElementById(input.attributes("aria-describedby")!)!.textContent).toBe("code.bad");
      expect(join().attributes("disabled"), bad).toBeDefined();
    }
    expect(w.emitted("join")).toBeUndefined();
  });

  it("connects with a code as people type it", async () => {
    const { w, input, type, join } = mountIt();
    for (const ok of ["17-4821-7703", " 482177031 ", "17-4821-7703 9-1234-5678", "17-4821-7703,9-1234-5678"]) {
      await type(ok);
      expect(input.attributes("aria-invalid"), ok).toBeUndefined();
      join().element.click();
      await flushPromises();
      expect(w.emitted("join")!.at(-1)).toEqual([ok.trim()]);
    }
  });

  it("starts with a code from a link, and stays off while busy", async () => {
    const { input, join } = mountIt({ initial: "17-4821-7703", disabled: true });
    expect(input.element.value).toBe("17-4821-7703");
    expect(join().attributes("disabled")).toBeDefined();
  });
});
