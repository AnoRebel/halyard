import { flushPromises, mount } from "@vue/test-utils";
import { expect, it, vi } from "vitest";
import LimitSettings from "../app/components/LimitSettings.vue";

const core = vi.hoisted(() => ({ TransferLimits: vi.fn(), SetTransferLimits: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));
const show = () => mount(LimitSettings, { global: { config: { globalProperties: { $t: (k: string) => k } } } });

it("shows and saves the limits, and is hidden without them", async () => {
  core.TransferLimits.mockResolvedValue({ sends: 3, receives: 3 });
  core.SetTransferLimits.mockImplementation(async (l) => l);
  const w = show();
  await flushPromises();
  const input = w.get<HTMLInputElement>('[data-testid="limit-sends"] input, input[data-testid="limit-sends"]');
  expect(input.element.value).toBe("3");
  await input.setValue("1");
  await input.trigger("blur");
  await flushPromises();
  expect(core.SetTransferLimits).toHaveBeenCalledWith({ sends: 1, receives: 3 });
  core.TransferLimits.mockRejectedValue(new Error("404"));
  const old = show();
  await flushPromises();
  expect(old.find('[data-testid="limit-settings"]').exists()).toBe(false);
});
