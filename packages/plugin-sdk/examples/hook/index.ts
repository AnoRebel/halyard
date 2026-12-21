// A post-transfer hook: writes one log line per finished transfer.
// Capabilities: session:hook:* (plugin.json).
import { handle, host, quote } from "../../assembly/index";
export { halyard_abi, halyard_alloc, halyard_call, halyardAbort } from "../../assembly/index";

handle("hook", (params: string): string => {
  host("log", '{"message":' + quote("transfer finished: " + params) + "}");
  return "null";
});
