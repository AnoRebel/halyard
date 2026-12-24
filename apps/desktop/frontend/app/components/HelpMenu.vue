<script setup lang="ts">
// The in-app Help menu: the documentation and the changelog (both built in,
// so they work offline), the start page's tour, and About.
import { computed, onMounted, ref } from "vue";
import { useI18n } from "#imports";
import { Menu } from "@crystal-neuo/vue";
import { Service as Help } from "#bindings/help";
import { useAboutOpen, useChangelogOpen } from "../composables/useChangelogOpen";
import { onAndroid } from "../utils/platform";

const emit = defineEmits<{ tour: [] }>();
const { $t } = useI18n();
const changelog = useChangelogOpen();
const openChangelog = () => (changelog.value = true); // the dialog returns focus to the Help button
const about = useAboutOpen();
const docs = ref(false); // this build has the docs
onMounted(async () => (docs.value = await Help.Available().catch(() => false)));
// A window of its own, or on Android, which has one, the page: Back returns.
function openDocs() {
  if (onAndroid()) window.location.href = "/docs/";
  else void Help.Open();
}
const items = computed(() => [
  ...(docs.value ? [{ label: String($t("menu.docs")), onSelect: openDocs }] : []),
  { label: String($t("menu.changelog")), onSelect: openChangelog },
  { label: String($t("tour.replay")), onSelect: () => emit("tour") },
  { label: String($t("desktop.about.title")), onSelect: () => (about.value = true) },
]);
</script>

<template>
  <Menu :label="String($t('menu.help'))" :items="items" trigger-variant="ghost" data-testid="help-menu" />
</template>
