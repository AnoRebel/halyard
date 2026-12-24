<script setup lang="ts">
// About Halyard, from the tray and the Help menu: which version this is,
// how it reaches its engine, and where the project lives.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { ref, watch } from "vue";
import { useI18n } from "#imports";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import { Button, Modal } from "@crystal-neuo/vue";
import HalyardMark from "@halyard/ui/app/components/HalyardMark.vue";
import { Service as About } from "#bindings/about";
import { Service as Sessions } from "#bindings/core";
import { useChangelogOpen } from "../composables/useChangelogOpen";
import { openURL } from "../utils/platform";

const open = defineModel<boolean>("open", { required: true });
const { $t } = useI18n();
const problem = useProblem();
const changelog = useChangelogOpen();
const version = ref("");
const engine = ref("");
watch(
  open,
  async (o) => {
    if (!o) return;
    version.value = await About.Version().catch(() => "");
    const s = await Sessions.Status().catch(() => null);
    engine.value = s ? String(s.error ? $t("desktop.engine.failed", { error: problem(s.error) }) : $t(`desktop.engine.${s.mode}`)) : "";
  },
  { immediate: true },
);
function changes() {
  open.value = false;
  changelog.value = true;
}
</script>

<template>
  <Modal v-model:open="open" :title="String($t('desktop.about.title'))" data-testid="about">
    <div class="flex items-center gap-4">
      <HalyardMark :size="48" class="shrink-0 text-sail-text" />
      <div class="flex min-w-0 flex-col gap-1">
        <p v-if="version" class="m-0 font-semibold" data-testid="about-version">{{ $t("desktop.version", { version }) }}</p>
        <p class="m-0 text-sm text-muted">{{ $t("desktop.about.what") }}</p>
      </div>
    </div>
    <p v-if="engine" class="mt-4 mb-0 text-sm text-muted" data-testid="about-engine">{{ engine }}</p>
    <p class="mt-1 mb-0 text-sm text-muted">{{ $t("desktop.about.license") }}</p>
    <div class="mt-4 flex flex-wrap gap-2">
      <Button variant="secondary" data-testid="about-changelog" @click="changes">{{ $t("menu.changelog") }}</Button>
      <Button variant="secondary" data-testid="about-source" @click="openURL('https://github.com/AnoRebel/halyard')">{{ $t("desktop.about.source") }}</Button>
      <Button class="ml-auto" data-testid="about-close" @click="open = false">{{ $t("desktop.about.close") }}</Button>
    </div>
  </Modal>
</template>
