<script setup lang="ts">
// Receiving: where files go, and transfers waiting for an answer.
// Imports are explicit so Vitest can mount it.
import { onMounted, ref } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Service as Sessions } from "#bindings/core";
import ReceiveFolder from "./ReceiveFolder.vue";
import RequestList from "./RequestList.vue";
import ScanButton from "./ScanButton.vue";

const { $t } = useI18n();
const notReceiving = ref(""); // why this app can't receive (in-process only)
onMounted(async () => (notReceiving.value = (await Sessions.Status().catch(() => null))?.receiveError ?? ""));
</script>

<template>
  <div class="flex h-full flex-col gap-3">
    <ReceiveFolder />
    <ScanButton />
    <ErrorMessage v-if="notReceiving" :title="String($t('desktop.receive.notReceiving'))" :error="notReceiving" data-testid="not-receiving" />
    <RequestList>
      <div class="grid flex-1 place-content-center gap-1 text-center" data-testid="receive-idle">
        <p class="font-semibold">{{ $t("desktop.receive.ready") }}</p>
        <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.receive.readyHint") }}</p>
      </div>
    </RequestList>
  </div>
</template>
