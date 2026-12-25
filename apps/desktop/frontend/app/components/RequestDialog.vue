<script setup lang="ts">
// A transfer that waits for an answer pops up on whatever screen is open. One
// put off with Not now stays in the Receive panel and in Transfers.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "#imports";
import { Button, Modal } from "@crystal-neuo/vue";
import { holdTours } from "@halyard/ui/app/utils/tour";
import RequestList from "./RequestList.vue";
import { useRequests } from "../composables/useRequests";

const { $t } = useI18n();
const { requests, fresh, postpone } = useRequests();
const open = ref(false);
// Every poll replaces requests, so this also looks again after another window closed.
watch(
  requests,
  () => {
    if (!fresh.value.length) open.value = false;
    else if (!open.value && !document.querySelector("dialog[open]")) open.value = true;
  },
  { immediate: true },
);
watch(open, (o) => holdTours(o));
onBeforeUnmount(() => open.value && holdTours(false));
function close() {
  postpone();
  open.value = false;
}
</script>

<template>
  <Modal :open="open" :title="String($t('desktop.receive.popupTitle'))" data-testid="request-dialog" @update:open="(o) => !o && close()">
    <div v-if="open" class="flex flex-col gap-4">
      <RequestList />
      <!-- Focused first: a key meant for something else must not accept. -->
      <Button variant="ghost" size="sm" class="self-start" autofocus data-testid="request-later" @click="close">{{ $t("desktop.receive.later") }}</Button>
    </div>
  </Modal>
</template>
