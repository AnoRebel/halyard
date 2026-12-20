<script setup lang="ts">
// The menu on every page: the changelog, help, the documentation, and this build's version.
import { Menu } from "@crystal-neuo/vue";

const { $t } = useI18n();
const changelogOpen = ref(false);
// The dialog returns focus to what had it on opening: here a menu item, hidden
// once the menu closes. On its close event (after that), send it to the menu button.
const root = useTemplateRef<{ $el: HTMLElement }>("menu");
const focusMenu = () => root.value?.$el.querySelector("button")?.focus();
const changelog = useChangelog();
const version = useBuildVersion();
const items = computed(() => [
  { label: String($t("menu.changelog")), onSelect: () => (changelogOpen.value = true) },
  { label: String($t("menu.appearance")), onSelect: () => navigateTo("/settings") },
  { label: String($t("menu.help")), onSelect: () => navigateTo("/help") },
  { label: String($t("menu.docs")), onSelect: () => (location.href = "/docs/") },
  { separator: true as const },
  { type: "heading" as const, label: String($t("menu.version", { version: version.value })) },
]);
</script>

<template>
  <div>
    <Menu ref="menu" :label="String($t('menu.open'))" :items="items" trigger-variant="ghost" data-testid="app-menu" />
    <ChangelogModal v-model:open="changelogOpen" :changelog="changelog" mode="full" @close="focusMenu" />
  </div>
</template>
