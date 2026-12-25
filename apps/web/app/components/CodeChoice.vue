<script setup lang="ts">
// Create a code, or connect with the other side's. Imports are explicit (not
// Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref, useId, watch } from "vue";
import { useI18n } from "#imports";
import { Button, Input } from "@crystal-neuo/vue";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";
import { fieldError, submitWith } from "@halyard/ui/app/utils/forms";
import QrScanner from "@halyard/ui/app/components/QrScanner.vue";
import { keepReaderOffline } from "@halyard/ui/app/utils/qr-detector";
import { codeFromScan, isCode } from "~/lib/scan";

const props = defineProps<{ disabled?: boolean; initial?: string }>();
const emit = defineEmits<{ show: []; join: [code: string] }>();
onMounted(() => void keepReaderOffline()); // scanning offline later, on browsers without a QR reader
const { $t } = useI18n();
const inputId = useId(); // two of these can share a page (the workspace)

// One or more codes (several make several recipients), split as pair() does:
// on spaces or commas. Each is what parseCode reads: SLOT-NNNN-NNNN, 9 to 12 digits.
const Code = v.pipe(
  v.string(),
  v.trim(),
  v.check((c) => c !== "" && c.split(/[\s,]+/).every(isCode), () => String($t("code.bad"))),
);
const form = useForm({
  defaultValues: { code: props.initial ?? "" },
  onSubmit: ({ value }) => emit("join", value.code.trim()),
});
const submit = submitWith(form);
watch(() => props.initial, (c) => c && form.setFieldValue("code", c));
const scanning = ref(false);
const canScan = typeof navigator !== "undefined" && !!navigator.mediaDevices?.getUserMedia;
function scanned(text: string) {
  const code = codeFromScan(text);
  if (!code) return String($t("scan.notCode"));
  const now = form.getFieldValue("code").trim();
  form.setFieldValue("code", now && !now.split(/[\s,]+/).includes(code) ? `${now} ${code}` : code);
  return "";
}
</script>

<template>
  <div class="flex flex-col gap-3">
    <Button variant="primary" :disabled="disabled" data-testid="show-code" @click="emit('show')">{{ $t("code.show") }}</Button>
    <form class="flex flex-wrap items-end gap-2" novalidate @submit="submit">
      <form.Field v-slot="{ field }" name="code" :validators="{ onChange: Code }">
        <div class="min-w-52 flex-1"><Input
          :id="inputId"
          :model-value="field.state.value"
          :disabled="disabled"
          class="[&_input]:font-mono"
          :label="String($t('code.input'))"
          :error="fieldError(field.state.meta)"
          inputmode="numeric"
          autocomplete="off"
          :placeholder="String($t('code.placeholder'))"
          data-testid="code-input"
          @update:model-value="field.handleChange"
          @blur="field.handleBlur"
        /></div>
      </form.Field>
      <div class="flex gap-2">
        <form.Subscribe v-slot="{ canSubmit, isSubmitting, values }">
          <Button variant="secondary" type="submit" :loading="isSubmitting" :disabled="disabled || !canSubmit || !values.code.trim()" data-testid="join">{{ $t("code.join") }}</Button>
        </form.Subscribe>
        <Button v-if="canScan" variant="ghost" type="button" :disabled="disabled" data-testid="scan" @click="scanning = true">{{ $t("scan.button") }}</Button>
      </div>
    </form>
    <QrScanner v-if="canScan" v-model:open="scanning" :read="scanned" />
  </div>
</template>
