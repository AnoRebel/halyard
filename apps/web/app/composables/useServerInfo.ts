import type { PublicConfig as Config } from "@halyard/types";
import { serverBase } from "~/lib/transfer";
import { PublicConfig, checkServer } from "~/lib/schemas";

/** The server's public configuration; reachable is false when it can't be fetched. */
export function useServerInfo() {
  const info = useState<Config | null>("server-info", () => null);
  const reachable = useState("server-reachable", () => true);
  onMounted(async () => {
    if (info.value) return;
    let body: unknown;
    try {
      const r = await fetch(serverBase() + "/v1/config");
      if (!r.ok) throw new Error(String(r.status));
      body = await r.json();
      reachable.value = true;
    } catch {
      reachable.value = false;
      return;
    }
    try {
      info.value = checkServer(PublicConfig, body, "server config");
    } catch {
      /* answered, but not with a config this app knows: show no limits */
    }
  });
  return { info, reachable };
}
