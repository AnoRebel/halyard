<script setup lang="ts">
// Desktop settings: startup and closing, receiving, visibility, server, workspace, devices, appearance, updates.
import { ArrowLeft } from "@lucide/vue";
import { Button } from "@crystal-neuo/vue";
import { NuxtLink } from "#components";

const { $t } = useI18n();
const tour = useTour();
// The same panels as the start page, so any of them can open first.
const panels = computed(() => [...["send", "receive", "transfers"].map((id) => ({ id, title: String($t(`home.${id}`)) })), { id: "devices", title: String($t("desktop.devices.title")) }]);
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-3xl flex-col gap-6 p-6">
    <Button href="/" :link-as="NuxtLink" variant="ghost" size="sm" class="self-start" data-testid="back-home">
      <ArrowLeft :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("workspace.back") }}
    </Button>
    <h1 class="m-0 text-2xl font-semibold">{{ $t("settings.title") }}</h1>
    <section id="startup" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.startupTitle") }}</h2>
      <ErrorBoundary :where="String($t('desktop.startupTitle'))">
        <StartupSettings />
      </ErrorBoundary>
    </section>
    <section id="receiving" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.receive.settingsTitle") }}</h2>
      <ErrorBoundary :where="String($t('desktop.receive.settingsTitle'))">
        <ReceiveSettings />
      </ErrorBoundary>
    </section>
    <section id="visibility" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.visibility.title") }}</h2>
      <ErrorBoundary :where="String($t('desktop.visibility.title'))">
        <VisibilitySettings />
      </ErrorBoundary>
    </section>
    <section id="server" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.server.title") }}</h2>
      <ErrorBoundary :where="String($t('desktop.server.title'))">
        <ServerSettings />
      </ErrorBoundary>
    </section>
    <section id="workspace" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("settings.workspace") }}</h2>
      <ErrorBoundary :where="String($t('settings.workspace'))">
        <WorkspaceSettings app="desktop" :panels="panels" :layouts="['hoist', 'log', 'station']" />
      </ErrorBoundary>
    </section>
    <section id="devices" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.devices.settingsTitle") }}</h2>
      <ErrorBoundary :where="String($t('desktop.devices.settingsTitle'))">
        <MeasureSettings />
      </ErrorBoundary>
    </section>
    <section id="appearance" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.appearance") }}</h2>
      <ErrorBoundary :where="String($t('desktop.appearance'))">
        <AppearanceSettings />
        <WindowSettings />
        <ThemeSyncSettings />
      </ErrorBoundary>
    </section>
    <section id="updates" class="flex flex-col gap-4">
      <h2 class="m-0 text-xl font-semibold">{{ $t("desktop.updatesTitle") }}</h2>
      <ErrorBoundary :where="String($t('desktop.updatesTitle'))">
        <UpdateSettings @ready="tour('desktop-updates')" />
        <ChangelogButton />
      </ErrorBoundary>
    </section>
    <ShellDialogs />
  </main>
</template>
