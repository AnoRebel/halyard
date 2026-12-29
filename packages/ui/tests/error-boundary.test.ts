import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, ref } from "vue";
import BackgroundErrors from "../app/components/BackgroundErrors.vue";
import ErrorBoundary from "../app/components/ErrorBoundary.vue";
import FatalError from "../app/components/FatalError.vue";
import { backgroundError } from "../app/utils/background-error";
import { reportKey } from "../app/composables/useReport";

let failing = true;
const Flaky = defineComponent({
  render() {
    if (failing) throw new Error('could not open "/home/ada/report.pdf" from 192.168.1.20');
    return h("p", { "data-testid": "flaky" }, "works");
  },
});
const Fine = defineComponent({ render: () => h("p", { "data-testid": "fine" }, "fine") });
const open = vi.fn();
const provide = { [reportKey as symbol]: { app: "web", version: ref("0.1.0"), open } };

afterEach(() => {
  failing = true;
  backgroundError.value = null;
  open.mockReset();
  document.body.innerHTML = "";
});

function page() {
  return mount(defineComponent({ render: () => [h(ErrorBoundary, { where: "Send" }, () => h(Flaky)), h(ErrorBoundary, { where: "Receive" }, () => h(Fine))] }), {
    attachTo: document.body,
    global: { provide },
  });
}

describe("error boundaries", () => {
  it("the fatal page offers Reload and the start page, and its report names the version", async () => {
    const w = mount(FatalError, { props: { error: new Error("boot failed") }, global: { provide } });
    expect(w.find('[data-testid="error-reload"]').exists()).toBe(true);
    await w.get('[data-testid="error-home"]').trigger("click");
    expect(w.emitted("home")).toHaveLength(1);
    await w.get('[data-testid="error-report"]').trigger("click");
    expect(w.get('[data-testid="error-report-text"]').text()).toContain("web 0.1.0");
  });

  it("catches a failing event handler (a rejected promise) too, and takes keyboard focus", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const Clicky = defineComponent({ render: () => h("button", { "data-testid": "clicky", onClick: () => Promise.reject(new Error("click failed")) }, "go") });
    const w = mount(defineComponent({ render: () => [h(ErrorBoundary, { where: "B" }, () => h(Clicky)), h(Fine)] }), { attachTo: document.body, global: { provide } });
    const button = w.get<HTMLButtonElement>('[data-testid="clicky"]');
    button.element.focus();
    await button.trigger("click");
    await flushPromises();
    expect(w.get('[role="alert"]').text()).toContain('{"where":"B"}');
    expect(w.find('[data-testid="fine"]').exists()).toBe(true);
    expect(document.activeElement?.getAttribute("tabindex")).toBe("-1"); // the notice, not the page
    expect(w.get('[data-testid="error-report"]').attributes("aria-controls")).toBeTruthy();
  });

  it("a new route of the same kind clears the failure too; a background notice leaves focus alone", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const path = ref("/d/a");
    const w = mount(defineComponent({ render: () => h(ErrorBoundary, { where: "Page", page: "d-id", reset: path.value }, () => h(Flaky)) }), { global: { provide } });
    await flushPromises();
    failing = false;
    path.value = "/d/b";
    await flushPromises();
    expect(w.get('[data-testid="flaky"]').text()).toBe("works");
    const bg = mount(BackgroundErrors, { attachTo: document.body, global: { provide } });
    (document.activeElement as HTMLElement | null)?.blur();
    window.dispatchEvent(new ErrorEvent("error", { error: new Error("late") }));
    await flushPromises();
    expect(bg.find('[data-testid="background-error"]').exists()).toBe(true);
    expect(document.activeElement).toBe(document.body);
    bg.unmount();
  });

  it("the browser putting a resize notice off is not a failure", async () => {
    const bg = mount(BackgroundErrors, { global: { provide } });
    window.dispatchEvent(new ErrorEvent("error", { message: "ResizeObserver loop completed with undelivered notifications." }));
    await flushPromises();
    expect(bg.find('[data-testid="background-error"]').exists()).toBe(false);
    window.dispatchEvent(new ErrorEvent("error", { message: "late" }));
    await flushPromises();
    expect(bg.find('[data-testid="background-error"]').exists()).toBe(true);
    bg.unmount();
  });

  it("going to another page clears the old page's failure", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const page = ref("send");
    const w = mount(defineComponent({ render: () => h(ErrorBoundary, { where: "Page", page: page.value }, () => h(Flaky)) }), { global: { provide } });
    await flushPromises();
    expect(w.find('[data-testid="error-boundary"]').exists()).toBe(true);
    failing = false;
    page.value = "receive";
    await flushPromises();
    expect(w.find('[data-testid="error-boundary"]').exists()).toBe(false);
    expect(w.get('[data-testid="flaky"]').text()).toBe("works");
  });

  it("keeps a failure to its own part: the rest of the page still works", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const w = page();
    await flushPromises();
    expect(w.findAll('[data-testid="error-boundary"]')).toHaveLength(1);
    expect(w.get('[role="alert"]').text()).toContain('errors.title {"where":"Send"}');
    expect(w.find('[data-testid="fine"]').exists()).toBe(true);
  });

  it("catches a failure in content written straight into it, first time and on a later update", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const names = ref<string[] | null>(["report"]);
    const bad = null as unknown as string[];
    const outer = vi.fn();
    const w = mount(
      defineComponent({
        components: { ErrorBoundary },
        setup: () => ({ names, bad }),
        template: `<ErrorBoundary where="A"><p data-testid="a">{{ names.length }}</p></ErrorBoundary><ErrorBoundary where="B"><p>{{ bad.length }}</p></ErrorBoundary><p data-testid="beside">fine</p>`,
      }),
      { global: { provide, config: { errorHandler: outer } } },
    );
    await flushPromises();
    expect(w.get('[role="alert"]').text()).toContain('{"where":"B"}');
    names.value = ["a", "b"];
    await flushPromises();
    expect(w.get('[data-testid="a"]').text()).toBe("2"); // still follows its data
    names.value = null;
    await flushPromises();
    expect(w.findAll('[role="alert"]')).toHaveLength(2);
    expect(w.get('[data-testid="beside"]').text()).toBe("fine");
    expect(outer).not.toHaveBeenCalled();
  });

  it("with corner, what works stays and the notice shows in the corner, even for a failure at startup", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const outer = vi.fn();
    const Clicky = defineComponent({ render: () => h("button", { "data-testid": "clicky", onClick: () => { throw new Error("click failed"); } }, "go") });
    const w = mount(defineComponent({ render: () => [h(ErrorBoundary, { where: "Bar", corner: true }, () => [h(Flaky), h(Clicky)]), h(BackgroundErrors)] }), { global: { provide, config: { errorHandler: outer } } });
    await flushPromises();
    expect(w.find('[data-testid="background-error"]').exists()).toBe(true);
    expect(w.find('[data-testid="error-boundary"]').exists()).toBe(false);
    await w.get('[data-testid="error-dismiss"]').trigger("click");
    expect(w.find('[data-testid="background-error"]').exists()).toBe(false);
    await w.get('[data-testid="clicky"]').trigger("click");
    await flushPromises();
    expect(w.find('[data-testid="background-error"]').exists()).toBe(true);
    expect(w.find('[data-testid="clicky"]').exists()).toBe(true);
    expect(outer).not.toHaveBeenCalled();
  });

  it("Try again mounts the part afresh", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const w = page();
    await flushPromises();
    failing = false;
    await w.get('[data-testid="error-retry"]').trigger("click");
    expect(w.find('[data-testid="error-boundary"]').exists()).toBe(false);
    expect(w.get('[data-testid="flaky"]').text()).toBe("works");
  });

  it("shows the redacted report first, and opens the issue only when asked", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const w = page();
    await flushPromises();
    expect(open).not.toHaveBeenCalled();
    await w.get('[data-testid="error-report"]').trigger("click");
    const text = w.get('[data-testid="error-report-text"]').text();
    expect(text).toContain("web 0.1.0");
    expect(text).not.toMatch(/ada|192\.168/);
    await w.get('[data-testid="error-open-issue"]').trigger("click");
    expect(open).toHaveBeenCalledOnce();
    const url = new URL(open.mock.calls[0]![0]);
    expect(url.origin + url.pathname).toBe("https://github.com/AnoRebel/halyard/issues/new");
    expect(url.searchParams.get("body")).not.toMatch(/ada|192\.168/);
  });

  it("a failure outside any component shows once, with a report, until dismissed", async () => {
    const w = mount(BackgroundErrors, { attachTo: document.body, global: { provide } });
    window.dispatchEvent(Object.assign(new Event("unhandledrejection"), { reason: new Error("late failure") }));
    await flushPromises();
    expect(w.find('[data-testid="background-error"]').exists()).toBe(true);
    await w.get('[data-testid="error-dismiss"]').trigger("click");
    expect(w.find('[data-testid="background-error"]').exists()).toBe(false);
  });
});
