<script setup lang="ts">
import type { Progress } from "~/lib/session";
import { formatBytes } from "~/composables/useCodeTransfer";

const props = defineProps<{ stage: string; code: string; link: string; progress: Progress | null; error: string; other: string }>();
const { $t } = useI18n();
const pct = computed(() => (props.progress && props.progress.total ? Math.floor((100 * props.progress.bytes) / props.progress.total) : 0));
const copied = ref(false);
async function copy() {
  await navigator.clipboard?.writeText(props.code);
  copied.value = true;
}
</script>

<template>
  <section class="flex flex-col gap-3" aria-live="polite">
    <div v-if="code && stage === 'waiting'" class="rounded-lg border border-sail p-4">
      <p class="text-sm opacity-75">{{ $t("code.yours") }}</p>
      <p class="font-mono text-3xl tracking-wider" data-testid="code">{{ code }}</p>
      <p class="mt-2 text-sm">{{ $t("code.hint", { cmd: other.replace("CODE", code) }) }}</p>
      <p class="mt-1 break-all text-sm"><a :href="link" class="underline">{{ link }}</a></p>
      <button type="button" class="mt-2 rounded border px-3 py-1 text-sm" @click="copy">{{ copied ? $t("code.copied") : $t("code.copy") }}</button>
      <p class="mt-2 text-sm opacity-75">{{ $t("code.waiting") }}</p>
    </div>
    <p v-if="stage !== 'idle' && stage !== 'error' && stage !== 'waiting'" data-testid="status">{{ $t(`stage.${stage}`) }}</p>
    <progress v-if="progress && (stage === 'transferring' || stage === 'preparing')" class="w-full" :value="pct" max="100">{{ pct }}%</progress>
    <p v-if="progress && stage === 'transferring'" class="text-sm opacity-75">{{ formatBytes(progress.bytes) }} / {{ formatBytes(progress.total) }}</p>
    <p v-if="error" role="alert" class="rounded border-l-4 border-danger bg-surface p-3 text-fg" data-testid="error">{{ error }}</p>
  </section>
</template>
