<script setup lang="ts">
// Transfers waiting for an answer (from a device trusted only through a code,
// or from any device when "Ask before receiving from paired devices" is on).
// In the Receive panel, and at the top of start pages where that panel is
// missing or far down. Nothing is saved before Accept.
// ponytail: polls Requests() every second, like Transfers; use the event
// stream if it ever matters. Imports are explicit so Vitest can mount it.
import { onMounted, ref, shallowRef } from "vue";
import { useIntervalFn } from "@vueuse/core";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import { Service as Sessions } from "#bindings/core";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import AnswerButtons from "./AnswerButtons.vue";
import { useCapabilities } from "../composables/useCapabilities";
import { choosable } from "../utils/files";
import type { Request } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const requests = shallowRef<Request[]>([]);
const error = ref(""); // listing failed

async function refresh() {
  try {
    requests.value = ((await Sessions.Requests()) ?? []).filter(Boolean) as Request[];
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
useIntervalFn(refresh, 1000);
onMounted(refresh);

const can = useCapabilities();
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
  <ErrorMessage v-if="error" :error="error" />
  <ul v-else-if="requests.length" class="m-0 flex list-none flex-col gap-3 p-0" aria-live="polite">
    <li v-for="r in requests" :key="r.session" class="flex flex-col gap-2 rounded-md border border-line bg-surface p-3" data-testid="request">
      <div class="flex items-center gap-2 text-sm">
        <DeviceMark :id="r.peer" />
        <span class="font-medium">{{ $t("desktop.receive.wants", { name: who(r) }) }}</span>
        <span v-if="!r.paired" class="text-xs text-muted" data-testid="once">{{ $t("desktop.receive.once") }}</span>
      </div>
      <p class="m-0 break-words text-sm text-muted" data-testid="request-what">{{ what(r) }}</p>
      <AnswerButtons :session="r.session" :name="who(r)" :choose="can('choose') && choosable(r)" @answered="refresh" />
    </li>
  </ul>
  <slot v-else />
</template>
