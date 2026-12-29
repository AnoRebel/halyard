<script setup lang="ts">
import { Button } from "@crystal-neuo/vue";
import { NuxtLink } from "#components";
import { docsSaved, saveDocs } from "~/lib/offline-docs";

const { $t } = useI18n();
const saved = ref<boolean | null>(null); // null until it's known
const saving = ref<{ done: number; total: number } | null>(null);
const error = ref("");
onMounted(async () => (saved.value = await docsSaved().catch(() => false)));

async function save() {
  if (saving.value) return;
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
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col gap-6 px-6 pt-5 pb-6">
    <div class="flex min-h-12 items-center justify-between gap-3">
      <NuxtLink to="/" class="flex min-h-12 items-center gap-2 text-sail-text no-underline"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
      <ErrorBoundary :where="String($t('errors.header'))" corner><AppMenu /></ErrorBoundary>
    </div>
    <h1 class="text-2xl font-semibold">{{ $t("help.title") }}</h1>
    <section class="flex flex-col gap-2">
      <Button href="/?tour=1" :link-as="NuxtLink" variant="primary" class="self-start" data-testid="replay-tour">{{ $t("tour.replay") }}</Button>
    </section>
    <section class="flex flex-col gap-2">
      <h2 class="font-semibold">{{ $t("help.docs") }}</h2>
      <ul class="list-disc pl-5">
        <li><a href="/docs/user-guide/codes" class="underline">{{ $t("help.codes") }}</a></li>
        <li><a href="/docs/user-guide/drops" class="underline">{{ $t("help.drops") }}</a></li>
        <li><a href="/docs/user-guide/encryption" class="underline">{{ $t("help.encryption") }}</a></li>
        <li><a href="/docs/" class="underline" data-testid="docs-link">{{ $t("help.all") }}</a></li>
      </ul>
      <p class="text-sm text-muted">{{ $t("help.offline") }}</p>
      <Button variant="secondary" class="self-start" :loading="!!saving" :disabled="!!saving || saved === null" data-testid="save-docs" @click="save">
        {{ saved ? $t("help.saveAgain") : $t("help.save") }}
      </Button>
      <p v-if="saving" class="text-sm" data-testid="save-docs-progress">{{ $t("help.saving", { done: saving.done, total: saving.total }) }}</p>
      <p aria-live="polite" class="text-sm" data-testid="save-docs-status">
        <ErrorMessage v-if="error" plain :error="error" :text="String($t('help.saveFailed'))" />
        <template v-else-if="saved">{{ $t("help.saved") }}</template>
      </p>
    </section>
  </main>
</template>
