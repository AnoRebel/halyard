<script setup lang="ts">
import { Alert, Button, Card, Progress as ProgressBar } from "@crystal-neuo/vue";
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
    <Card v-if="code && stage === 'waiting'" variant="raised">
      <p class="text-sm text-muted">{{ $t("code.yours") }}</p>
      <p class="font-mono text-3xl tracking-wider" data-testid="code">{{ code }}</p>
      <p class="mt-2 text-sm">{{ $t("code.hint", { cmd: other.replace("CODE", code) }) }}</p>
      <p class="mt-1 break-all text-sm"><a :href="link" class="underline">{{ link }}</a></p>
      <Button variant="secondary" size="sm" class="mt-2" @click="copy">{{ copied ? $t("code.copied") : $t("code.copy") }}</Button>
      <p class="mt-2 text-sm text-muted">{{ $t("code.waiting") }}</p>
    </Card>
    <p v-if="stage !== 'idle' && stage !== 'error' && stage !== 'waiting'" data-testid="status">{{ $t(`stage.${stage}`) }}</p>
    <ProgressBar v-if="progress && (stage === 'transferring' || stage === 'preparing')" :value="pct" :max="100" :label="String($t(`stage.${stage}`))" />
    <p v-if="progress && stage === 'transferring'" class="text-sm text-muted">{{ formatBytes(progress.bytes) }} / {{ formatBytes(progress.total) }}</p>
    <Alert v-if="error" variant="danger" live data-testid="error">{{ error }}</Alert>
  </section>
</template>
