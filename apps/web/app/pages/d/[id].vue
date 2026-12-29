<script setup lang="ts">
import { formatBytes } from "~/composables/useCodeTransfer";
import { fetchDrop } from "~/lib/drop";
import type { Progress, Received } from "~/lib/session";
import { Button, Progress as ProgressBar } from "@crystal-neuo/vue";

const { $t } = useI18n();
const got = ref<Received | null>(null);
const urls = ref<string[]>([]);
const progress = ref<Progress | null>(null);
const error = ref("");
const busy = ref(false);

async function open() {
  busy.value = true;
  error.value = "";
  try {
    got.value = await fetchDrop(location.href, (p) => (progress.value = p));
    urls.value.forEach((u) => URL.revokeObjectURL(u));
    urls.value = got.value.files.map((f) => URL.createObjectURL(f.blob));
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
  busy.value = false;
}

onMounted(open);
onBeforeUnmount(() => urls.value.forEach((u) => URL.revokeObjectURL(u)));
const pct = computed(() => (progress.value?.total ? Math.floor((100 * progress.value.bytes) / progress.value.total) : 0));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col gap-6 px-6 pt-5 pb-6">
    <div class="flex min-h-12 items-center justify-between gap-3">
      <NuxtLink to="/" class="flex min-h-12 items-center gap-2 text-sail-text no-underline"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
      <ErrorBoundary :where="String($t('errors.header'))" corner><AppMenu /></ErrorBoundary>
    </div>
    <h1 class="text-2xl font-semibold">{{ $t("drop.title") }}</h1>
    <section class="flex flex-col gap-2">
      <template v-if="busy">
        <p aria-live="polite" data-testid="status">{{ $t("drop.downloading") }}</p>
        <ProgressBar v-if="progress" :value="pct" :max="100" :label="String($t('drop.downloading'))" />
        <p v-if="progress" class="text-sm text-muted" data-testid="progress">{{ formatBytes(progress.bytes) }} / {{ formatBytes(progress.total) }}</p>
      </template>
      <ErrorMessage v-if="error" :error="error" data-testid="error" />
      <Button v-if="error && !busy" variant="secondary" class="self-start" @click="open">{{ $t("drop.retry") }}</Button>
    </section>
    <section v-if="got?.files.length" class="flex flex-col gap-2" :data-compressed="got.compressed">
      <h2 class="text-lg font-semibold">{{ $t("receive.files") }}</h2>
      <a v-for="(f, i) in got.files" :key="f.path" :href="urls[i]" :download="f.path.split('/').pop()" class="underline" data-testid="download">
        {{ f.path }} ({{ formatBytes(f.size) }})
      </a>
    </section>
    <section v-if="got?.text" class="flex flex-col gap-2">
      <h2 class="text-lg font-semibold">{{ $t("receive.text") }}</h2>
      <pre class="rounded-md border border-line bg-surface p-3 whitespace-pre-wrap" data-testid="received-text">{{ got.text.data }}</pre>
    </section>
    <div class="text-sm text-muted">
      {{ $t("drop.note") }}
      <InfoTip :about="String($t('help.drops'))" :text="String($t('drop.noteTip'))" />
    </div>
  </main>
</template>
