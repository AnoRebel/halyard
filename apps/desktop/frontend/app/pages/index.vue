<script setup lang="ts">
// The desktop shell's first page: which build this is, from the Go side,
// and the shared Appearance area. Transfers come with tasks 3.x.
import { Service as About } from "#bindings/about";
import { Service as Sessions } from "#bindings/core";

const { $t } = useI18n();
const version = ref("");
const engine = ref("");
onMounted(async () => {
  version.value = await About.Version();
  const s = await Sessions.Status();
  engine.value = String(s.error ? $t("desktop.engine.failed", { error: s.error }) : $t(`desktop.engine.${s.mode}`));
});
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-3xl flex-col gap-6 p-6">
    <header class="flex items-center gap-3 text-sail-text">
      <HalyardMark :size="36" />
      <h1 class="text-2xl font-semibold">{{ $t("app.name") }}</h1>
    </header>
    <p class="text-muted">{{ $t("desktop.tagline") }}</p>
    <p v-if="version" class="text-sm text-muted" data-testid="version">{{ $t("desktop.version", { version }) }}</p>
    <p v-if="engine" class="text-sm text-muted" data-testid="engine">{{ engine }}</p>
    <LinkPanel />
    <section class="flex flex-col gap-4">
      <h2 class="text-xl font-semibold">{{ $t("desktop.startupTitle") }}</h2>
      <StartupSettings />
    </section>
    <section class="flex flex-col gap-4">
      <h2 class="text-xl font-semibold">{{ $t("desktop.appearance") }}</h2>
      <AppearanceSettings />
    </section>
    <ShellDialogs />
  </main>
</template>
