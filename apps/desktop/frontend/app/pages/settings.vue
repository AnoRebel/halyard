<script setup lang="ts">
// Settings, and the screens that manage folders, plugins and statistics.
import { ArrowLeft } from "@lucide/vue";
import { Button } from "@crystal-neuo/vue";
import { useMediaQuery } from "@vueuse/core";
import { NuxtLink } from "#components";
import { Service as Sessions } from "#bindings/core";
import { sectionOf } from "@halyard/ui/app/utils/settings";
import { GROUPS, MOVED, shownGroups } from "../utils/sections";

const { $t } = useI18n();
const tour = useTour();
const route = useRoute();
const phone = onPhone();
const ids = GROUPS.flatMap((g) => g.sections.map((s) => s.id));
const section = computed({
  get: () => sectionOf(route.hash, ids, MOVED) ?? (phone ? "appearance" : "general"),
  set: (id) => void navigateTo({ hash: `#${id}` }),
});
const wide = useMediaQuery("(min-width: 768px)"); // below it the list is a drop-down
const caps = shallowRef<string[]>([]);
onMounted(async () => {
  caps.value = ((await Sessions.Capabilities().catch(() => [])) ?? []).filter(Boolean); // no core: only what works without one
  await nextTick(); // the list with the core's sections
  if (wide.value) tour("settings");
});
const groups = computed(() =>
  shownGroups(caps.value, section.value, onAndroid(), phone).map((g) => ({
    id: g.id,
    label: String($t(`desktop.settings.groups.${g.id}`)),
    items: g.sections.map((s) => ({ id: s.id, label: String($t(s.title)), icon: s.icon })),
  })),
);
// The same panels as the start page, so any of them can open first.
const panels = computed(() => [...["send", "receive", "transfers"].map((id) => ({ id, title: String($t(`home.${id}`)) })), { id: "devices", title: String($t("desktop.devices.title")) }]);
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-5xl flex-col gap-6 p-6">
    <header class="flex flex-wrap items-center gap-3">
      <Button href="/" :link-as="NuxtLink" variant="ghost" size="sm" data-testid="back-home">
        <ArrowLeft :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("workspace.back") }}
      </Button>
      <h1 class="m-0 text-2xl font-semibold">{{ $t("settings.title") }}</h1>
    </header>
    <SettingsLayout v-model:section="section" :groups="groups">
      <template #general>
        <ErrorBoundary :where="String($t('desktop.settings.general'))"><StartupSettings /></ErrorBoundary>
        <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.quick.settings") }}</h3>
        <ErrorBoundary :where="String($t('desktop.quick.settings'))"><QuickSettings /></ErrorBoundary>
      </template>
      <template #appearance>
        <ErrorBoundary :where="String($t('desktop.appearance'))"><AppearanceSettings /></ErrorBoundary>
        <ErrorBoundary :where="String($t('desktop.appearance'))"><WindowSettings v-if="!phone" /></ErrorBoundary>
        <ErrorBoundary :where="String($t('desktop.appearance'))"><ThemeSyncSettings /></ErrorBoundary>
      </template>
      <template #workspace><WorkspaceSettings app="desktop" :panels="panels" :layouts="['hoist', 'log', 'station']" /></template>
      <template #updates>
        <ErrorBoundary :where="String($t('desktop.updatesTitle'))"><UpdateSettings @ready="tour('desktop-updates')" /></ErrorBoundary>
        <ErrorBoundary :where="String($t('desktop.updatesTitle'))"><ChangelogButton /></ErrorBoundary>
      </template>
      <template #lock><LockSettings /></template>
      <template #receiving>
        <ErrorBoundary :where="String($t('desktop.receive.settingsTitle'))"><ReceiveSettings /></ErrorBoundary>
        <ErrorBoundary :where="String($t('desktop.limits.title'))"><LimitSettings /></ErrorBoundary>
        <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.visibility.title") }}</h3>
        <ErrorBoundary :where="String($t('desktop.visibility.title'))"><VisibilitySettings /></ErrorBoundary>
      </template>
      <template #background><BackgroundSettings /></template>
      <template #connections>
        <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.server.title") }}</h3>
        <ErrorBoundary :where="String($t('desktop.server.title'))"><ServerSettings /></ErrorBoundary>
        <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.settings.measure") }}</h3>
        <ErrorBoundary :where="String($t('desktop.settings.measure'))"><MeasureSettings /></ErrorBoundary>
      </template>
      <template #devices><DesktopDevicesPanel folders @manage="(s) => (section = s)" @ready="tour('desktop-devices')" /></template>
      <template #grants><GrantManager @ready="tour('desktop-grants')" /></template>
      <template #sync><SyncManager @ready="tour('desktop-sync')" /></template>
      <template #plugins><PluginManager @ready="tour('desktop-plugins')" /></template>
      <template #stats><StatsView @ready="tour('desktop-stats')" /></template>
    </SettingsLayout>
    <ErrorBoundary :where="String($t('errors.dialog'))" corner><ShellDialogs /></ErrorBoundary>
  </main>
</template>
