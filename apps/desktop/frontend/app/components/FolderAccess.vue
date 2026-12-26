<script setup lang="ts">
// On Android: why Halyard asks for access to files before a folder is chosen,
// and why a chosen folder can't be used (composables/useFolder.ts).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { ref, watch } from "vue";
import { useIntervalFn } from "@vueuse/core";
import { Button, Modal } from "@crystal-neuo/vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Background } from "#bindings/mobile";
import { useFolderAccess } from "../composables/useFolder";

const { asking, error, settle } = useFolderAccess();
const failed = ref(""); // the phone's settings didn't open
watch(asking, () => (failed.value = ""));
async function allow() {
  failed.value = "";
  try {
    await Background.AskFiles();
  } catch (e) {
    failed.value = e instanceof Error ? e.message : String(e);
  }
}
// Android's switch is on a screen of its own, and the web view gets no focus
// event when it closes: go on as soon as it is on.
useIntervalFn(async () => {
  if (asking.value && (await Background.FilesAllowed().catch(() => false)) && asking.value) settle(true);
}, 1000);
</script>

<template>
  <Modal :open="asking" :title="String($t('desktop.folder.title'))" data-testid="folder-access" @update:open="(o: boolean) => !o && settle(false)">
    <p class="m-0 text-sm">{{ $t("desktop.folder.ask") }}</p>
    <p class="mt-2 mb-0 text-sm text-muted">{{ $t("desktop.folder.how") }}</p>
    <ErrorMessage v-if="failed" class="mt-3" :error="failed" />
    <div class="mt-4 flex flex-wrap justify-end gap-2">
      <Button variant="secondary" data-testid="folder-later" @click="settle(false)">{{ $t("desktop.folder.later") }}</Button>
      <Button data-testid="folder-allow" @click="allow">{{ $t("desktop.folder.allow") }}</Button>
    </div>
  </Modal>
  <Modal :open="!!error" :title="String($t('desktop.folder.failed'))" data-testid="folder-failed" @update:open="(o: boolean) => !o && (error = '')">
    <ErrorMessage :error="error" :text="String($t('desktop.folder.failedText'))" plain />
    <div class="mt-4 flex justify-end"><Button data-testid="folder-close" @click="error = ''">{{ $t("desktop.folder.close") }}</Button></div>
  </Modal>
</template>
