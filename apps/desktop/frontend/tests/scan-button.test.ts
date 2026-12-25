import { mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import QrScanner from "@halyard/ui/app/components/QrScanner.vue";
import ScanButton from "../app/components/ScanButton.vue";
import { usePairing } from "../app/composables/usePairing";
import { useShellRequests } from "../app/composables/useShellRequests";

const links = vi.hoisted(() => ({ Scan: vi.fn() }));
vi.mock("#bindings/links", () => ({ Service: links }));
vi.mock("@wailsio/runtime", () => ({ Browser: {} }));

const on = (userAgent: string) => vi.spyOn(navigator, "userAgent", "get").mockReturnValue(userAgent);
const reader = () => mount(ScanButton).getComponent(QrScanner).props("read") as (t: string) => Promise<string>;

beforeEach(() => {
  on("Mozilla/5.0 (Linux; Android 15)");
  usePairing().open.value = false;
  useShellRequests().link.value = undefined;
});
afterEach(() => vi.restoreAllMocks());

describe("scanning on the phone", () => {
  it("isn't offered on computers", () => {
    on("Mozilla/5.0 (X11; Linux x86_64)");
    expect(mount(ScanButton).find('[data-testid="scan"]').exists()).toBe(false);
  });

  it("a pairing code opens the question to pair, with its ticket", async () => {
    links.Scan.mockResolvedValue({ link: { kind: "pair", ticket: "halyard1:abc" } });
    expect(await reader()("halyard://pair?t=halyard1:abc")).toBe("");
    const p = usePairing();
    expect([p.open.value, p.mode.value, p.ticket.value]).toEqual([true, "use", "halyard1:abc"]);
  });

  it("a one-time code or drop goes to the start page's question, closing Pair a device", async () => {
    usePairing().show("use");
    const link = { kind: "receive", code: "17-4821-7703", server: "https://h.example" };
    links.Scan.mockResolvedValue({ link });
    expect(await reader()("https://h.example/receive#c=17-4821-7703")).toBe("");
    expect(useShellRequests().link.value).toEqual(link);
    expect(usePairing().open.value).toBe(false);
  });

  it("says why anything else can't be used, and opens nothing", async () => {
    links.Scan.mockResolvedValue({ problem: "foreign" });
    expect(await reader()("https://example.com/")).toBe("desktop.scan.foreign");
    expect(useShellRequests().link.value).toBeUndefined();
    expect(usePairing().open.value).toBe(false);
  });
});
