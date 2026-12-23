<script setup lang="ts">
const { $t } = useI18n();
const panels = computed(() => ["send", "receive", "transfers"].map((id) => ({ id, title: String($t(`home.${id}`)) })));
onMounted(() => useTour()("appearance"));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-3xl flex-col gap-6 px-6 pt-5 pb-6">
    <div class="flex min-h-12 items-center justify-between gap-3">
      <NuxtLink to="/" class="flex min-h-12 items-center gap-2 text-sail-text no-underline"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
      <AppMenu />
    </div>
    <h1 class="text-2xl font-semibold">{{ $t("settings.title") }}</h1>
    <section id="appearance" class="flex flex-col gap-4">
      <h2 class="text-xl font-semibold">{{ $t("settings.appearance") }}</h2>
      <ErrorBoundary :where="String($t('settings.appearance'))">
        <AppearanceSettings />
      </ErrorBoundary>
    </section>
    <section id="workspace" class="flex flex-col gap-4">
      <h2 class="text-xl font-semibold">{{ $t("settings.workspace") }}</h2>
      <ErrorBoundary :where="String($t('settings.workspace'))">
        <WorkspaceSettings app="web" :panels="panels" :layouts="['hoist', 'log']" />
      </ErrorBoundary>
    </section>
  </main>
</template>
