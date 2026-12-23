<script setup lang="ts">
// What every failure shows: what stopped, that the rest is fine, a way to
// recover (the actions slot) and a report. Report shows the redacted report
// first; nothing leaves the device until the person opens the issue.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, useId, useTemplateRef } from "vue";
import { useI18n } from "#imports";
import { useClipboard } from "@vueuse/core";
import { Button } from "@crystal-neuo/vue";
import { TriangleAlert } from "@lucide/vue";
import { useReport } from "../composables/useReport";
import { issueUrl, reportText } from "../utils/report";

const props = withDefaults(defineProps<{ error: unknown; where: string; page?: string; title: string; text: string; focus?: boolean }>(), { focus: true });
const { $t } = useI18n();
const ctx = useReport();
const showing = ref(false);
const { copy, copied } = useClipboard({ legacy: true, copiedDuring: 2000 });
const previewId = useId();
// Keyboard focus that was inside the part that failed lands here, not on the page.
const root = useTemplateRef<HTMLElement>("root");
onMounted(() => {
  const active = document.activeElement;
  if (props.focus && (!active || active === document.body)) root.value?.focus({ preventScroll: true });
});
const report = computed(() => ({ app: ctx.app, version: ctx.version.value, where: props.where, page: props.page, error: props.error }));
const body = computed(() => reportText(report.value));
</script>

<template>
  <div ref="root" tabindex="-1" class="flex flex-col gap-3 rounded-lg border border-line-soft bg-surface p-4 outline-none" data-testid="error-notice">
    <div role="alert" class="flex flex-col gap-3">
      <p class="m-0 flex items-center gap-2 font-semibold"><TriangleAlert :size="16" :stroke-width="1.75" class="shrink-0 text-danger" aria-hidden="true" />{{ title }}</p>
      <p class="m-0 text-sm text-muted">{{ text }}</p>
    </div>
    <div class="flex flex-wrap gap-2">
      <slot />
      <Button variant="ghost" size="sm" :aria-expanded="showing" :aria-controls="previewId" data-testid="error-report" @click="showing = !showing">{{ $t("errors.report") }}</Button>
    </div>
    <div v-if="showing" :id="previewId" class="flex flex-col gap-2" data-testid="error-preview">
      <p class="m-0 text-sm text-muted">{{ $t("errors.reportHint") }}</p>
      <pre tabindex="0" :aria-label="String($t('errors.reportLabel'))" class="m-0 max-h-60 overflow-auto rounded-md bg-canvas p-3 text-xs whitespace-pre-wrap" data-testid="error-report-text">{{ body.body }}</pre>
      <div class="flex flex-wrap gap-2">
        <Button variant="primary" size="sm" data-testid="error-open-issue" @click="ctx.open(issueUrl(report))">{{ $t("errors.openIssue") }}</Button>
        <Button variant="ghost" size="sm" data-testid="error-copy" @click="copy(`${body.title}\n\n${body.body}`)">{{ copied ? $t("errors.copied") : $t("errors.copy") }}</Button>
      </div>
    </div>
  </div>
</template>
