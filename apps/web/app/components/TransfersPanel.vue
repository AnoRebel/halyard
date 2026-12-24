<script setup lang="ts">
// Transfers started in this tab, newest first, with their progress. The
// browser always travels by WebRTC, encrypted end to end; a send to several
// shows each recipient.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import TransferRow, { type RowRecipient } from "@halyard/ui/app/components/TransferRow.vue";
import { useSpeedTrails } from "@halyard/ui/app/composables/useSpeedTrails";
import { tabTransfers, type TabTransfer } from "~/composables/useCodeTransfer";
import { formatTime } from "@halyard/ui/app/utils/dates";

const { $t } = useI18n();
const problem = useProblem();
// The browser's stages as the rate's states: moving data is "running".
const state = (stage: string) => (stage === "transferring" || stage === "uploading" ? "running" : stage === "done" ? "completed" : stage === "error" ? "failed" : stage);
// The last minute of each moving transfer's speed, for its line.
const trails = useSpeedTrails(() => tabTransfers.value.filter((t) => state(t.stage) === "running").map((t) => ({ id: t.id, bytesPerSecond: t.rate.bytesPerSecond })));

const stateLabel = (t: TabTransfer) => String(t.stage === "error" ? $t("home.failedShort") : t.stage === "idle" ? "" : $t(`stage.${t.stage}`));
function recipients(t: TabTransfer): RowRecipient[] {
  const each = { route: "webrtc", mode: "e2e" };
  if ((t.recipients?.length ?? 0) > 1)
    // Only the whole transfer's speed is measured, so recipients show no speed of their own.
    return t.recipients.map((r) => ({
      ...each,
      key: r.id,
      name: r.id.slice(0, 9),
      state: r.state === "done" ? "completed" : r.state === "failed" ? "failed" : "running",
      label: r.state === "failed" ? String($t("home.failed", { error: problem(r.error ?? "") })) : undefined,
      done: r.progress.bytes,
      total: r.progress.total,
      rate: {},
    }));
  // A failed transfer still says how it travelled; its reason is the transfer's own state.
  if (t.stage === "error") return [{ ...each, key: "only", state: "failed", done: 0, total: 0, rate: {} }];
  if (!t.progress) return [];
  return [{ ...each, key: "only", state: state(t.stage), done: t.progress.bytes, total: t.progress.total, rate: t.rate }];
}
</script>

<template>
  <div v-if="!tabTransfers.length" class="grid h-full place-content-center gap-1 text-center" data-testid="transfers-empty">
    <p class="font-semibold">{{ $t("home.noTransfers") }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("home.noTransfersHint") }}</p>
  </div>
  <ul v-else class="m-0 flex list-none flex-col gap-4 p-0">
    <li v-for="t in tabTransfers" :key="t.id" data-testid="tab-transfer" :data-stage="t.stage">
      <TransferRow
        :direction="t.direction"
        :what="String($t(t.direction === 'send' ? 'home.sending' : 'home.receiving'))"
        :when="formatTime(t.started)"
        :state="state(t.stage)"
        :state-label="stateLabel(t)"
        :recipients="recipients(t)"
        :samples="trails[t.id] ?? []"
      >
        <ErrorMessage v-if="t.stage === 'error'" plain :error="t.error" data-testid="transfer-error" />
      </TransferRow>
    </li>
  </ul>
</template>
