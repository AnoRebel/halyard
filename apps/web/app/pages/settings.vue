<script setup lang="ts">
import { LayoutDashboard, Palette } from "@lucide/vue";
import { sectionOf } from "@halyard/ui/app/utils/settings";

const { $t } = useI18n();
const tour = useTour();
const route = useRoute();
const section = computed({
  get: () => sectionOf(route.hash, ["appearance", "workspace"]) ?? "appearance",
  set: (id) => void navigateTo({ hash: `#${id}` }),
});
const groups = computed(() => [
  {
    id: "app",
    label: String($t("app.name")),
    items: [
      { id: "appearance", label: String($t("settings.appearance")), icon: Palette },
      { id: "workspace", label: String($t("settings.workspace")), icon: LayoutDashboard },
    ],
  },
]);
const panels = computed(() => ["send", "receive", "transfers"].map((id) => ({ id, title: String($t(`home.${id}`)) })));
const showTour = () => section.value === "appearance" && tour("appearance", { when: () => section.value === "appearance" });
onMounted(showTour);
watch(section, showTour, { flush: "post" });
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-5xl flex-col gap-6 px-6 pt-5 pb-6">
    <div class="flex min-h-12 items-center justify-between gap-3">
      <NuxtLink to="/" class="flex min-h-12 items-center gap-2 text-sail-text no-underline"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
      <ErrorBoundary :where="String($t('errors.header'))" corner><AppMenu /></ErrorBoundary>
    </div>
    <h1 class="text-2xl font-semibold">{{ $t("settings.title") }}</h1>
    <SettingsLayout v-model:section="section" :groups="groups">
      <template #appearance><AppearanceSettings /></template>
      <template #workspace><WorkspaceSettings app="web" :panels="panels" :layouts="['hoist', 'log']" /></template>
    </SettingsLayout>
  </main>
</template>
