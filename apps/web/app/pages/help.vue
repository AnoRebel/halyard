<script setup lang="ts">
import { docsSaved, saveDocs } from "~/lib/offline-docs";

const { $t } = useI18n();
const saved = ref(false);
const saving = ref<{ done: number; total: number } | null>(null);
const error = ref("");
onMounted(async () => (saved.value = await docsSaved().catch(() => false)));

async function save() {
  error.value = "";
  saving.value = { done: 0, total: 0 };
  try {
    await saveDocs((done, total) => (saving.value = { done, total }));
    saved.value = true;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = null;
  }
}
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col justify-center gap-6 p-6">
    <h1 class="text-2xl font-semibold">{{ $t("help.title") }}</h1>
    <section class="flex flex-col gap-2">
      <NuxtLink to="/?tour=1" class="self-start rounded-lg bg-sail px-4 py-2 text-sail-ink" data-testid="replay-tour">{{ $t("tour.replay") }}</NuxtLink>
    </section>
    <section class="flex flex-col gap-2">
      <h2 class="font-semibold">{{ $t("help.docs") }}</h2>
      <ul class="list-disc pl-5">
        <li><a href="/docs/user-guide/codes" class="underline">{{ $t("help.codes") }}</a></li>
        <li><a href="/docs/user-guide/drops" class="underline">{{ $t("help.drops") }}</a></li>
        <li><a href="/docs/user-guide/encryption" class="underline">{{ $t("help.encryption") }}</a></li>
        <li><a href="/docs/" class="underline" data-testid="docs-link">{{ $t("help.all") }}</a></li>
      </ul>
      <p class="text-sm opacity-75">{{ $t("help.offline") }}</p>
      <button type="button" class="self-start rounded-lg border px-4 py-2 disabled:opacity-60" :disabled="!!saving" data-testid="save-docs" @click="save">
        {{ saved ? $t("help.saveAgain") : $t("help.save") }}
      </button>
      <p aria-live="polite" class="text-sm" data-testid="save-docs-status">
        <template v-if="saving">{{ $t("help.saving", { done: saving.done, total: saving.total }) }}</template>
        <template v-else-if="error">{{ $t("help.saveFailed", { error }) }}</template>
        <template v-else-if="saved">{{ $t("help.saved") }}</template>
      </p>
    </section>
  </main>
</template>
