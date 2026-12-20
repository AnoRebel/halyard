import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import ChangelogModal from "../app/components/ChangelogModal.vue";
import { compareVersions, filterChangelog, highlight, plain, updateRange, type Changelog } from "../app/utils/changelog";

const cl: Changelog = {
  versions: [
    { version: "Unreleased", entries: [{ type: "added", component: "web", text: "Dark mode in the web app" }] },
    {
      version: "1.2.0",
      date: "2027-03-01",
      actions: [{ type: "action", component: "server", text: "Set drop_storage before upgrading" }],
      entries: [
        { type: "fixed", component: "desktop", text: "Tray icon crash on resume" },
        { type: "added", component: "cli", text: "halyard update --check" },
      ],
    },
    { version: "1.1.0", entries: [{ type: "fixed", component: "cli", text: "Resume after a crash" }] },
    { version: "1.0.0", entries: [{ type: "added", text: "First release" }] },
  ],
};

describe("changelog filters", () => {
  it("orders versions", () => {
    expect(compareVersions("1.10.0", "1.9.0")).toBeGreaterThan(0);
    expect(compareVersions("1.0.0-rc.1", "1.0.0")).toBeLessThan(0);
    expect(compareVersions("Unreleased", "9.0.0")).toBeGreaterThan(0);
  });

  it("searches, case-insensitively, and counts", () => {
    const r = filterChangelog(cl, { search: "CRASH" });
    expect(r.count).toBe(2);
    expect(r.versions.map((v) => v.version)).toEqual(["1.2.0", "1.1.0"]);
  });

  it("filters by type, component, and both with a search (the spec's example)", () => {
    expect(filterChangelog(cl, { types: ["fixed"] }).count).toBe(2);
    expect(filterChangelog(cl, { components: ["cli"] }).count).toBe(2);
    const r = filterChangelog(cl, { search: "crash", types: ["fixed"], components: ["desktop"] });
    expect(r.versions.flatMap((v) => v.entries.map((e) => e.text))).toEqual(["Tray icon crash on resume"]);
  });

  it("filters by version range and to required actions only", () => {
    expect(filterChangelog(cl, { since: "1.0.0", until: "1.2.0" }).versions.map((v) => v.version)).toEqual(["1.2.0", "1.1.0"]);
    const a = filterChangelog(cl, { actionsOnly: true });
    expect(a.count).toBe(1);
    expect(a.versions[0]!.actions![0]!.text).toMatch(/drop_storage/);
  });

  it("cuts the update range newest first, with its actions", () => {
    const u = updateRange(cl, "1.0.0", "1.2.0");
    expect(u.versions.map((v) => v.version)).toEqual(["1.2.0", "1.1.0"]);
    expect(u.actions.map((a) => a.version)).toEqual(["1.2.0"]);
    expect(updateRange(cl, "1.1.0", "1.1.0").versions).toEqual([]);
  });

  it("shows and searches entries without Markdown marks", () => {
    const md: Changelog = { versions: [{ version: "1.0.0", entries: [{ type: "added", text: "Choose **Save the docs** with `halyard x`" }] }] };
    expect(plain(md.versions[0]!.entries[0]!.text)).toBe("Choose Save the docs with halyard x");
    expect(filterChangelog(md, { search: "save the docs with halyard" }).count).toBe(1);
  });

  it("highlights every match", () => {
    expect(highlight("crash, Crash", "crash")).toEqual([
      { text: "crash", match: true },
      { text: ", ", match: false },
      { text: "Crash", match: true },
    ]);
    expect(highlight("text", " ")).toEqual([{ text: "text", match: false }]);
  });
});

// $t returns the key and its parameters, so assertions don't depend on English.
const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);

function open(props: Record<string, unknown>) {
  return mount(ChangelogModal, { props: { changelog: cl, open: true, ...props }, global: { mocks: { $t } }, attachTo: document.body });
}

const body = () => document.body;
const q = (id: string) => body().querySelector<HTMLElement>(`[data-testid="${id}"]`);

describe("changelog modal", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  it("full mode: search, filters, highlights, and the result count", async () => {
    const w = open({ mode: "full" });
    await flushPromises();
    const search = q("changelog-search") as HTMLInputElement;
    search.value = "crash";
    search.dispatchEvent(new Event("input"));
    await nextTick();
    expect(q("changelog-count")!.textContent).toBe('changelog.count {"n":2}');
    expect(body().querySelectorAll("mark").length).toBe(2);
    (q("type-fixed") as HTMLInputElement).click();
    (q("component-desktop") as HTMLInputElement).click();
    await nextTick();
    expect(body().querySelectorAll('[data-testid="changelog-entry"]').length).toBe(1);
    expect(q("changelog-count")!.textContent).toBe('changelog.count {"n":1}');
    w.unmount();
  });

  it("full mode: version range and required-actions-only filters", async () => {
    const w = open({ mode: "full" });
    await flushPromises();
    const since = q("changelog-since") as HTMLSelectElement;
    since.value = "1.1.0";
    since.dispatchEvent(new Event("change"));
    const until = q("changelog-until") as HTMLSelectElement;
    until.value = "1.2.0";
    until.dispatchEvent(new Event("change"));
    await nextTick();
    expect([...body().querySelectorAll("[data-version]")].map((e) => e.getAttribute("data-version"))).toEqual(["1.2.0"]);
    (q("changelog-actions-only") as HTMLInputElement).click();
    await nextTick();
    expect(q("changelog-count")!.textContent).toBe('changelog.count {"n":1}');
    w.unmount();
  });

  it("update mode: actions first, and applying waits for the acknowledgement", async () => {
    const w = open({ mode: "update", current: "1.0.0", next: "1.2.0" });
    await flushPromises();
    const text = body().textContent!;
    expect(text.indexOf("Set drop_storage")).toBeLessThan(text.indexOf("Tray icon crash"));
    const apply = q("changelog-apply") as HTMLButtonElement;
    expect(apply.disabled).toBe(true);
    apply.click();
    expect(w.emitted("apply")).toBeUndefined();
    (q("changelog-ack") as HTMLInputElement).click();
    await nextTick();
    expect(apply.disabled).toBe(false);
    apply.click();
    expect(w.emitted("apply")).toHaveLength(1);
    w.unmount();
  });

  it("update mode without actions: apply is available at once", async () => {
    const w = open({ mode: "update", current: "1.0.0", next: "1.1.0" });
    await flushPromises();
    expect(q("changelog-ack")).toBeNull();
    expect((q("changelog-apply") as HTMLButtonElement).disabled).toBe(false);
    w.unmount();
  });

  it("moves focus into the modal, closes on Escape, and returns focus", async () => {
    const opener = document.createElement("button");
    document.body.appendChild(opener);
    opener.focus();
    const w = mount(ChangelogModal, { props: { changelog: cl, mode: "full", open: false }, global: { mocks: { $t } }, attachTo: document.body });
    await w.setProps({ open: true });
    await flushPromises();
    await new Promise((r) => setTimeout(r, 0));
    expect(q("changelog-modal")!.contains(document.activeElement)).toBe(true);
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await flushPromises();
    expect(w.emitted("update:open")?.at(-1)).toEqual([false]);
    await w.setProps({ open: false });
    await flushPromises();
    await new Promise((r) => setTimeout(r, 0));
    expect(document.activeElement).toBe(opener);
    w.unmount();
  });
});
