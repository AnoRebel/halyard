import { serverBase } from "~/lib/transfer";

export interface Limits {
  session_bytes: number;
  day_bytes: number;
  drop_ttl_seconds: number;
  drop_storage_bytes: number;
}

/** The server's public configuration; reachable is false when it can't be fetched. */
export function useServerInfo() {
  const info = useState<{ profile: string; limits: Limits } | null>("server-info", () => null);
  const reachable = useState("server-reachable", () => true);
  onMounted(async () => {
    if (info.value) return;
    try {
      const r = await fetch(serverBase() + "/v1/config");
      if (!r.ok) throw new Error(String(r.status));
      info.value = await r.json();
      reachable.value = true;
    } catch {
      reachable.value = false;
    }
  });
  return { info, reachable };
}
