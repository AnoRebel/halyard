import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import { nextTick, ref } from "vue";
import TransferTools from "../app/components/TransferTools.vue";
import { groupOf, PAGE, useTransferList, type ListedTransfer } from "../app/composables/useTransferList";

const one = (id: string, o: Partial<ListedTransfer> = {}): ListedTransfer => ({ id, direction: "send", group: "done", text: id, size: 1, ...o });
const six = () => [
  one("a", { text: "report.pdf laptop", size: 5 }),
  one("b", { text: "photos phone", group: "going", size: 9 }),
  one("c", { text: "Album 10", direction: "receive" }),
  one("d", { text: "Album 9", direction: "receive", group: "failed" }),
  one("e", { text: "notes laptop", group: "paused" }),
  one("f", { text: "movie phone", group: "going", size: 7 }),
];
const ids = (l: readonly ListedTransfer[]) => l.map((t) => t.id).join("");

describe("a long list of transfers", () => {
  it("searches all words, filters and sorts", () => {
    const l = useTransferList(ref(six()));
    expect(ids(l.shown)).toBe("abcdef");
    l.view.query = "LAPTOP rep";
    expect(ids(l.shown)).toBe("a");
    l.view.query = "";
    l.view.group = "going";
    expect(ids(l.shown)).toBe("bf");
    l.view.group = "all";
    l.view.direction = "receive";
    l.view.order = "name";
    expect(ids(l.shown)).toBe("dc"); // 9 before 10
    l.reset();
    l.view.order = "largest";
    expect(ids(l.shown).slice(0, 3)).toBe("bfa");
    l.view.order = "oldest";
    expect(ids(l.shown)).toBe("fedcba");
  });

  it("acts only on what is selected and shown", async () => {
    const l = useTransferList(ref(six()));
    l.selecting = true;
    await nextTick();
    l.selectAll(true);
    l.view.group = "going";
    expect(ids(l.selected)).toBe("bf");
    l.select("b", false);
    expect(ids(l.selected)).toBe("f");
    l.selecting = false;
    await nextTick();
    expect(l.picked.size).toBe(0);
  });

  it("drops the filters when the list gets short, so nothing stays hidden", async () => {
    const src = ref(six());
    const l = useTransferList(src);
    l.view.group = "failed";
    src.value = src.value.slice(0, 3);
    await nextTick();
    expect(l.many).toBe(false);
    expect(ids(l.shown)).toBe("abc");
    expect(l.view.group).toBe("all");
  });

  it("shows a page at a time, and reveals one further down or filtered out", async () => {
    const src = ref(Array.from({ length: PAGE * 2 + 5 }, (_, i) => one(`t${i}`)));
    const l = useTransferList(src);
    expect(l.shown.length).toBe(PAGE);
    l.more();
    expect(l.shown.length).toBe(PAGE * 2);
    l.view.query = "t1";
    await nextTick();
    l.reveal(`t${PAGE * 2 + 1}`);
    await nextTick();
    expect(l.shown.some((t) => t.id === `t${PAGE * 2 + 1}`)).toBe(true);
  });

  it("filters by device, and stops when its last transfer is gone", async () => {
    const src = ref(six().map((t, i) => ({ ...t, devices: [i < 2 ? "phone" : "lab"] })));
    const l = useTransferList(src);
    expect(l.devices).toEqual(["lab", "phone"]);
    l.view.device = "phone";
    expect(ids(l.shown)).toBe("ab");
    src.value = src.value.map((t) => ({ ...t, devices: ["lab"] }));
    await nextTick();
    expect(ids(l.shown)).toBe("abcdef");
  });

  it("groups the states", () => {
    expect(["running", "queued", "held", "waiting", "asking", "partial", "declined", "paused"].map(groupOf)).toEqual(["going", "going", "going", "going", "going", "done", "failed", "paused"]);
  });
});

describe("TransferTools", () => {
  it("filters, clears finished ones, and offers the actions that apply", async () => {
    const list = useTransferList(ref(six()));
    const w = mount(TransferTools, { props: { list, clearable: true, actions: [{ id: "pause", label: "Pause", ids: ["b"] }, { id: "resume", label: "Resume", ids: [] }] } });
    expect(w.find('[data-testid="list-filter-fields"]').exists()).toBe(false);
    await w.get('[data-testid="list-filters"]').trigger("click");
    await w.get('[data-testid="list-filter-fields"] select').setValue("paused");
    expect(ids(list.shown)).toBe("e");
    expect(w.get('[data-testid="list-count"]').text()).toContain('"n":1,"all":6');
    await w.get('[data-testid="list-reset"]').trigger("click");
    expect(list.shown.length).toBe(6);
    await w.get('[data-testid="list-clear"]').trigger("click");
    expect(w.emitted("clear")).toHaveLength(1);
    await w.get('[data-testid="list-select"]').trigger("click");
    expect(w.find('[data-testid="all-resume"]').exists()).toBe(false);
    await w.get('[data-testid="all-pause"]').trigger("click");
    expect(w.emitted("act")).toEqual([["pause", ["b"]]]);
    w.unmount();
  });
});
