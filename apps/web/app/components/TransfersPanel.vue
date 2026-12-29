<script setup lang="ts">
// Transfers started in this tab, newest first, with their progress. The
// browser always travels by WebRTC, encrypted end to end; a send to several
// shows each recipient.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import ErrorBoundary from "@halyard/ui/app/components/ErrorBoundary.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import TransferRow, { type RowRecipient } from "@halyard/ui/app/components/TransferRow.vue";
import { useSpeedTrails } from "@halyard/ui/app/composables/useSpeedTrails";
import TransferTools from "@halyard/ui/app/components/TransferTools.vue";
import { groupOf, useTransferList, type ListedTransfer } from "@halyard/ui/app/composables/useTransferList";
import { Button, Checkbox } from "@crystal-neuo/vue";
import { X } from "@lucide/vue";
import { computed } from "vue";
import { ended, forget, tabTransfers, type TabTransfer } from "~/composables/useCodeTransfer";

const { $t } = useI18n();
const problem = useProblem();
// The browser's stages as the rate's states: moving data is "running".
const state = (stage: string) => (stage === "transferring" || stage === "uploading" ? "running" : stage === "done" ? "completed" : stage === "error" ? "failed" : stage);
const what = (t: TabTransfer) => {
  const [name, ...others] = t.names;
  return String(!name ? $t(t.direction === "send" ? "home.sending" : "home.receiving") : others.length ? $t("home.andMore", { name, n: others.length }) : name);
};
const stateLabel = (t: TabTransfer) => String(t.stage === "error" ? $t("home.failedShort") : t.stage === "idle" ? "" : $t(`stage.${t.stage}`));
// Search, filters and a selection, once the list is long.
type Listed = ListedTransfer & { t: TabTransfer };
const tools = useTransferList(() =>
  tabTransfers.value.map((t): Listed => ({ id: String(t.id), direction: t.direction, group: groupOf(state(t.stage)), text: [what(t), ...t.names, stateLabel(t)].join(" "), size: t.progress?.total ?? 0, t })),
);
const shown = computed(() => (tools.shown as Listed[]).map((x) => x.t));
const actions = computed(() => [{ id: "forget", label: String($t("home.remove")), ids: (tools.selected as Listed[]).filter((x) => ended(x.t)).map((x) => x.id) }]);
// The last minute of each moving transfer's speed, for its line.
const trails = useSpeedTrails(() => tabTransfers.value.filter((t) => state(t.stage) === "running").map((t) => ({ id: t.id, bytesPerSecond: t.rate.bytesPerSecond })));

function recipients(t: TabTransfer): RowRecipient[] {
  const each = { route: "webrtc", mode: "e2e" };
  if ((t.recipients?.length ?? 0) > 1)
    // Only the whole transfer's speed is measured, so recipients show no speed of their own.
    return t.recipients.map((r) => ({
      ...each,
      key: r.id,
      name: r.id.slice(0, 9),
      state: r.state === "done" ? "completed" : r.state === "partial" ? "partial" : r.state === "failed" ? "failed" : "running",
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
  <div v-else class="flex flex-col gap-4">
  <TransferTools v-if="tools.many" :list="tools" :actions="actions" clearable @act="(_, ids) => forget(ids.map(Number))" @clear="forget(tabTransfers.filter(ended).map((t) => t.id))" />
  <ul class="m-0 flex list-none flex-col gap-4 p-0">
    <li v-for="t in shown" :key="t.id" data-testid="tab-transfer" :data-stage="t.stage">
      <ErrorBoundary :where="String($t('errors.transfer'))">
      <TransferRow
        :direction="t.direction"
        :what="what(t)"
        :started="t.started"
        :ended="ended(t) ? t.ended : null"
        :state="state(t.stage)"
        :state-label="stateLabel(t)"
        :recipients="recipients(t)"
        :samples="trails[t.id] ?? []"
      >
        <template v-if="tools.many && tools.selecting" #lead>
          <Checkbox size="sm" class="pick" :label="String($t('transferList.pick', { what: what(t) }))" :checked="tools.picked.has(String(t.id))" data-testid="pick" @update:checked="(on) => tools.select(String(t.id), on)" />
        </template>
        <template v-if="ended(t)" #actions>
          <Button variant="ghost" size="sm" data-testid="forget" @click="forget([t.id])">
            <X :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t("home.removeOne", { what: what(t) }) }}</span>
          </Button>
        </template>
        <ErrorMessage v-if="t.stage === 'error'" plain :error="t.error" data-testid="transfer-error" />
      </TransferRow>
      </ErrorBoundary>
    </li>
  </ul>
  <Button v-if="tools.shown.length < tools.matching.length" variant="secondary" size="sm" class="self-center" data-testid="more" @click="tools.more()">{{ $t("transferList.more") }}</Button>
  </div>
</template>

<style scoped>
.pick :deep(.cn-choice__label) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
