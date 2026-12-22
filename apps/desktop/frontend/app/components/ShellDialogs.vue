<script setup lang="ts">
// What the tray and the window's close button ask the window to show:
// the first-close question, the quit confirmation, screens, and the full
// changelog (bundled with the app, so it opens offline).
import { onBeforeUnmount, onMounted, ref } from "vue";
import { useRouter } from "#imports";
import { Button, Modal } from "@crystal-neuo/vue";
import ChangelogModal from "@halyard/ui/app/components/ChangelogModal.vue";
import PairDialog from "./PairDialog.vue";
import { useChangelog } from "@halyard/ui/app/composables/useChangelog";
import { useChangelogOpen } from "../composables/useChangelogOpen";
import { Events } from "@wailsio/runtime";
import { Shell } from "#bindings/shell";

const router = useRouter();
const askClose = ref(false);
const confirmQuit = ref(0); // running transfers; 0 = closed
const missing = ref(""); // a screen this build doesn't have yet
const changelogOpen = useChangelogOpen();
const changelog = useChangelog();

const offs: (() => void)[] = [];
onMounted(() => {
  offs.push(
    Events.On("halyard:ask-close", () => (askClose.value = true)),
    Events.On("halyard:confirm-quit", (ev) => (confirmQuit.value = Number(ev.data) || 1)),
    Events.On("halyard:changelog", () => (changelogOpen.value = true)),
    Events.On("halyard:navigate", (ev) => {
      // A panel request carries a time, so asking for the same panel again
      // is a new navigation.
      const to = String(ev.data).replace(/\?panel=.*/, (q) => `${q}&at=${Date.now()}`);
      if (router.resolve(to).matched.length) void router.push(to);
      else missing.value = to;
    }),
  );
});
onBeforeUnmount(() => offs.forEach((off) => off()));

async function answer(close: "tray" | "quit") {
  askClose.value = false;
  await Shell.AnswerClose(close);
}
async function quit() {
  confirmQuit.value = 0;
  await Shell.Quit();
}
</script>

<template>
  <Modal :open="askClose" :title="String($t('desktop.shell.askTitle'))" data-testid="ask-close" @update:open="(o) => (askClose = o)">
    <p>{{ $t("desktop.shell.askBody") }}</p>
    <p class="text-sm text-muted">{{ $t("desktop.shell.askLater") }}</p>
    <div class="mt-4 flex flex-wrap gap-2">
      <Button data-testid="close-tray" @click="answer('tray')">{{ $t("desktop.shell.keepRunning") }}</Button>
      <Button variant="secondary" data-testid="close-quit" @click="answer('quit')">{{ $t("desktop.shell.quit") }}</Button>
    </div>
  </Modal>
  <Modal :open="confirmQuit > 0" :title="String($t('desktop.shell.quitTitle'))" data-testid="confirm-quit" @update:open="(o) => !o && (confirmQuit = 0)">
    <p>{{ $t("desktop.shell.quitBody", { n: confirmQuit }) }}</p>
    <div class="mt-4 flex flex-wrap gap-2">
      <Button data-testid="quit-anyway" @click="quit">{{ $t("desktop.shell.quitAnyway") }}</Button>
      <Button variant="secondary" data-testid="quit-cancel" @click="confirmQuit = 0">{{ $t("desktop.shell.cancel") }}</Button>
    </div>
  </Modal>
  <Modal :open="!!missing" :title="String($t('desktop.shell.missingTitle'))" data-testid="missing-screen" @update:open="(o) => !o && (missing = '')">
    <p>{{ $t("desktop.shell.missingBody") }}</p>
    <Button variant="secondary" class="mt-4" @click="missing = ''">{{ $t("desktop.shell.ok") }}</Button>
  </Modal>
  <ChangelogModal v-model:open="changelogOpen" :changelog="changelog" mode="full" />
  <PairDialog />
</template>
