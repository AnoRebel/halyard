<script setup lang="ts">
// The in-app Help menu: the documentation and the changelog (both built in,
// so they work offline) and the start page's tour.
import { computed, onMounted, ref, useTemplateRef } from "vue";
import { useI18n } from "#imports";
import { Menu } from "@crystal-neuo/vue";
import { Service as Help } from "#bindings/help";
import { useChangelogOpen } from "../composables/useChangelogOpen";

const emit = defineEmits<{ tour: [] }>();
const { $t } = useI18n();
const changelog = useChangelogOpen();
// The dialog gives focus back to what had it when it opened. Opened from a
// menu item, that's hidden afterwards (Enter would open it again): open it
// once the menu has closed, from the Help button.
const root = useTemplateRef<{ $el: HTMLElement }>("menu");
const openChangelog = () =>
  setTimeout(() => {
    root.value?.$el.querySelector?.<HTMLElement>("button")?.focus();
    changelog.value = true;
  });
const docs = ref(false); // this build has the docs
onMounted(async () => (docs.value = await Help.Available().catch(() => false)));
const items = computed(() => [
  ...(docs.value ? [{ label: String($t("menu.docs")), onSelect: () => void Help.Open() }] : []),
  { label: String($t("menu.changelog")), onSelect: openChangelog },
  { label: String($t("tour.replay")), onSelect: () => emit("tour") },
]);
</script>

<template>
  <Menu ref="menu" :label="String($t('menu.help'))" :items="items" trigger-variant="ghost" data-testid="help-menu" />
</template>
