import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, ref } from "vue";
import BackgroundErrors from "../app/components/BackgroundErrors.vue";
import ErrorBoundary from "../app/components/ErrorBoundary.vue";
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
  it("keeps a failure to its own part: the rest of the page still works", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const w = page();
    await flushPromises();
    expect(w.findAll('[data-testid="error-boundary"]')).toHaveLength(1);
    expect(w.get('[role="alert"]').text()).toContain('errors.title {"where":"Send"}');
    expect(w.find('[data-testid="fine"]').exists()).toBe(true);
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
