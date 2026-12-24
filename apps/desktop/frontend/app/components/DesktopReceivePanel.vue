<script setup lang="ts">
// Receiving: where files go, and transfers waiting for an answer (from a
// device trusted only through a code, or from any device when "Ask before
// receiving from paired devices" is on). Nothing is saved before Accept.
// ponytail: polls Requests() every second, like Transfers; use the event
// stream if it ever matters. Imports are explicit so Vitest can mount it.
import { onMounted, ref, shallowRef } from "vue";
import { useIntervalFn } from "@vueuse/core";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import { Button } from "@crystal-neuo/vue";
import { Service as Sessions } from "#bindings/core";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import ReceiveFolder from "./ReceiveFolder.vue";
import type { Request } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const requests = shallowRef<Request[]>([]);
const notReceiving = ref(""); // why this app can't receive (in-process only)
const error = ref(""); // listing failed
const answerError = ref(""); // the last Accept or Decline failed (e.g. it timed out meanwhile)
const answering = ref("");

async function refresh() {
  try {
    requests.value = ((await Sessions.Requests()) ?? []).filter(Boolean) as Request[];
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
useIntervalFn(refresh, 1000);
onMounted(async () => {
  refresh();
  notReceiving.value = (await Sessions.Status().catch(() => null))?.receiveError ?? "";
});

async function answer(r: Request, accept: boolean) {
  answering.value = `${r.session}:${accept ? "accept" : "decline"}`; // the pressed button spins
  answerError.value = "";
  try {
    await Sessions.Answer(r.session, accept);
  } catch (e) {
    answerError.value = e instanceof Error ? e.message : String(e);
  } finally {
    answering.value = "";
    refresh();
  }
}

const who = (r: Request) => r.peer_name || r.peer.slice(0, 8);
function what(r: Request) {
  if (r.text) return String($t("desktop.receive.textOf", { size: formatBytes(r.total_bytes) }));
  const names = r.names ?? [];
  if (r.files === 1 && names.length === 1) return String($t("desktop.receive.fileOf", { name: names[0] ?? "", size: formatBytes(r.total_bytes) }));
  const shown = names.slice(0, 3).join(", ");
  const more = r.files > 3 && names.length > 3 ? String($t("desktop.receive.more", { n: r.files - 3 })) : "";
  return String($t("desktop.receive.filesOf", { names: shown + more, n: r.files, size: formatBytes(r.total_bytes) }));
}
</script>

<template>
  <div class="flex h-full flex-col gap-3">
    <ReceiveFolder />
    <ErrorMessage v-if="notReceiving" :title="String($t('desktop.receive.notReceiving'))" :error="notReceiving" data-testid="not-receiving" />
    <ErrorMessage v-if="error || answerError" :error="error || answerError" />
    <div v-if="!requests.length" class="grid flex-1 place-content-center gap-1 text-center" data-testid="receive-idle">
      <p class="font-semibold">{{ $t("desktop.receive.ready") }}</p>
      <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.receive.readyHint") }}</p>
    </div>
    <ul v-else class="flex flex-col gap-3" aria-live="polite">
      <li v-for="r in requests" :key="r.session" class="flex flex-col gap-2 rounded-md border border-line p-3" data-testid="request">
        <div class="flex items-center gap-2 text-sm">
          <DeviceMark :id="r.peer" />
          <span class="font-medium">{{ $t("desktop.receive.wants", { name: who(r) }) }}</span>
          <span v-if="!r.paired" class="text-xs text-muted" data-testid="once">{{ $t("desktop.receive.once") }}</span>
        </div>
        <p class="m-0 break-words text-sm text-muted" data-testid="request-what">{{ what(r) }}</p>
        <div class="flex gap-2">
          <Button size="sm" :loading="answering === `${r.session}:accept`" :disabled="!!answering" data-testid="accept" @click="answer(r, true)">{{ $t("desktop.receive.accept") }}</Button>
          <Button variant="ghost" size="sm" :loading="answering === `${r.session}:decline`" :disabled="!!answering" data-testid="decline" @click="answer(r, false)">{{ $t("desktop.receive.decline") }}</Button>
        </div>
      </li>
    </ul>
  </div>
</template>
