<script setup lang="ts">
// The desktop shell's first page: which build this is, from the Go side,
// and the shared Appearance area. Transfers come with tasks 3.x.
import { Service as About } from "#bindings/about";

const { $t } = useI18n();
const version = ref("");
onMounted(async () => (version.value = await About.Version()));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-3xl flex-col gap-6 p-6">
    <header class="flex items-center gap-3 text-sail-text">
      <HalyardMark :size="36" />
      <h1 class="text-2xl font-semibold">{{ $t("app.name") }}</h1>
    </header>
    <p class="text-muted">{{ $t("desktop.tagline") }}</p>
    <p v-if="version" class="text-sm text-muted" data-testid="version">{{ $t("desktop.version", { version }) }}</p>
    <section class="flex flex-col gap-4">
      <h2 class="text-xl font-semibold">{{ $t("desktop.appearance") }}</h2>
      <AppearanceSettings />
    </section>
  </main>
</template>
