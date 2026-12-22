// Any Vue warning fails the test that caused it: an unresolved component in
// a test means the test renders a placeholder instead of the real child.
import { config } from "@vue/test-utils";
import { afterEach } from "vitest";

const warnings: string[] = [];
config.global.config.warnHandler = (msg, _instance, trace) => void warnings.push(`${msg}${trace}`);
afterEach(() => {
  const w = warnings.splice(0);
  if (w.length) throw new Error(`Vue warnings:\n${w.join("\n")}`);
});
