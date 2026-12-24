<script setup lang="ts">
import { Button, Card, Progress as ProgressBar } from "@crystal-neuo/vue";
import type { Progress } from "~/lib/session";
import { formatBytes } from "~/composables/useCodeTransfer";
import QrCode from "@halyard/ui/app/components/QrCode.vue";

const props = defineProps<{ stage: string; code: string; link: string; progress: Progress | null; error: string; other: string }>();
const { $t } = useI18n();
const pct = computed(() => (props.progress && props.progress.total ? Math.floor((100 * props.progress.bytes) / props.progress.total) : 0));
const { copy: copyText, copied } = useClipboard({ legacy: true });
const copy = () => copyText(props.code);
// Only the stage is announced, not every progress tick or the controls.
const announce = computed(() => (props.stage === "waiting" ? $t("code.waiting") : props.stage === "idle" || props.stage === "error" ? "" : $t(`stage.${props.stage}`)));
</script>

<template>
  <section class="flex flex-col gap-3">
    <p class="sr-only" aria-live="polite">{{ announce }}</p>
    <Card v-if="code && stage === 'waiting'" variant="raised">
      <p class="text-sm text-muted">{{ $t("code.yours") }}</p>
      <CodeHoist :code="code" class="mt-3 mb-4" />
      <div class="text-sm mt-2">
        {{ $t("code.hint") }}
        <InfoTip :about="String($t('code.yours'))" :text="String($t('code.hintTip', { cmd: other.replace('CODE', code) }))" />
      </div>
      <p class="mt-1 break-all text-sm"><a :href="link" target="_blank" rel="noopener" class="underline">{{ link }}</a></p>
      <QrCode v-if="link" :value="link" :label="String($t('code.qr'))" class="mt-3" />
      <Button variant="secondary" size="sm" class="mt-2" @click="copy">{{ copied ? $t("code.copied") : $t("code.copy") }}</Button>
      <p class="mt-2 text-sm text-muted">{{ $t("code.waiting") }}</p>
    </Card>
    <p v-if="stage !== 'idle' && stage !== 'error' && stage !== 'waiting'" data-testid="status">{{ $t(`stage.${stage}`) }}</p>
    <ProgressBar v-if="progress && (stage === 'transferring' || stage === 'preparing')" :value="pct" :max="100" :label="String($t(`stage.${stage}`))" />
    <p v-if="progress && stage === 'transferring'" class="text-sm text-muted">{{ formatBytes(progress.bytes) }} / {{ formatBytes(progress.total) }}</p>
    <ErrorMessage v-if="error" :error="error" data-testid="error" />
  </section>
</template>
