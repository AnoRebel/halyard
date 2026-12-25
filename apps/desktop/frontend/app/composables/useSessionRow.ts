// A transfer as TransferRow shows it: the same in Transfers and in the quick
// send window.
import { useI18n } from "#imports";
import type { RowRecipient } from "@halyard/ui/app/components/TransferRow.vue";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import type { Rate } from "@halyard/ui/app/utils/rate";
import type { SessionInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

export function useSessionRow() {
  const { $t } = useI18n();
  const problem = useProblem();
  const total = (s: SessionInfo) => (s as unknown as { total_bytes?: number }).total_bytes ?? 0;
  // Its files' names; text by its kind, and one from an older core by its size.
  const what = (s: SessionInfo) =>
    String(
      s.names?.length
        ? s.names.length === 1
          ? s.names[0]
          : $t("desktop.transfers.andMore", { name: s.names[0]!, n: s.names.length - 1 })
        : s.paths?.length
        ? s.paths.length === 1
          ? s.paths[0]!.split("/").pop()
          : $t("desktop.transfers.files", { n: s.paths.length })
        : s.text
          ? $t("desktop.transfers.text")
          : formatBytes(total(s)),
    );
  // The core's speed: the session's while it runs, the fastest recipient's average once done.
  const rate = (s: SessionInfo): Rate =>
    s.state === "completed"
      ? { averageBytesPerSecond: Math.max(0, ...s.peers.map((p) => p.average_bytes_per_second ?? 0)) }
      : { bytesPerSecond: s.bytes_per_second, etaSeconds: s.eta_seconds };
  // What a transfer is doing: one that only waits for its devices says so.
  const stateOf = (s: SessionInfo) => {
    if (s.state !== "running" || s.direction !== "send") return s.state;
    const left = s.peers.filter((p) => p.state !== "completed" && p.state !== "declined");
    return left.length && left.every((p) => p.state === "waiting" || p.state === "held") ? left[0]!.state : s.state;
  };
  // One line per recipient: its own route, progress and speed. A transfer with
  // one recipient uses the session's figures, which are the same.
  const recipients = (s: SessionInfo): RowRecipient[] =>
    s.peers.map((p) => {
      const one = s.peers.length === 1;
      const state = one ? stateOf(s) : p.state;
      return {
        key: p.id,
        id: p.id,
        name: p.name || p.id.slice(0, 9),
        route: p.path,
        mode: s.mode,
        state,
        done: p.bytes,
        total: total(s),
        // In a send to several, a recipient whose state differs says so.
        label: !one && p.state !== stateOf(s) ? String($t(`desktop.transfers.state.${p.state}`)) : undefined,
        detail: p.error ? problem(p.error) : undefined,
        rate: one
          ? rate(s)
          : state === "completed"
            ? { averageBytesPerSecond: p.average_bytes_per_second }
            : { bytesPerSecond: p.bytes_per_second, etaSeconds: p.eta_seconds },
      };
    });
  return { total, what, stateOf, recipients };
}
