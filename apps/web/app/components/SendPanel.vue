<script setup lang="ts">
// Sending: files or text, by one-shot code or as a link drop. Used by the
// Send page and the workspace's Quick send panel.
import { codeFromLink, formatBytes } from "~/composables/useCodeTransfer";
import { useSending } from "~/composables/useSending";
import { pendingUpload } from "~/lib/drop";
import { Button, Card, FileUpload, Textarea } from "@crystal-neuo/vue";
import QrCode from "@halyard/ui/app/components/QrCode.vue";
import RenameField from "@halyard/ui/app/components/RenameField.vue";
import { badName } from "@halyard/ui/app/utils/names";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";

const { $t } = useI18n();
// What to send: files, or else text. Sendable when either has something.
const { files, text, busy, t, recipients, dropLink, pending, start, drop, discard } = useSending();
const Sendable = v.object({ files: v.array(v.instance(File)), text: v.string() });
const ok = (s: { files: File[]; text: string }) => v.is(Sendable, s) && (s.files.length > 0 || s.text.trim() !== "");
const form = useForm({ defaultValues: { files: files.value as File[], text: text.value } });
const values = form.useStore((s) => s.values);
watch(values, (now) => {
  files.value = now.files;
  text.value = now.text;
});
const initial = ref("");
onMounted(() => {
  initial.value = codeFromLink();
  if (!busy.value) pending.value = !!pendingUpload();
});

// A file is sent under another name by giving it that name here.
function checkName(f: File, name: string): string {
  if (badName(name)) return String($t("rename.bad"));
  return files.value.some((x) => x !== f && x.name.toLowerCase() === name.toLowerCase()) ? String($t("rename.taken")) : "";
}
const rename = (f: File, name: string) =>
  form.setFieldValue("files", values.value.files.map((x) => (x === f ? new File([f], name, { type: f.type, lastModified: f.lastModified }) : x)));

const total = computed(() => files.value.reduce((n, f) => n + f.size, 0));
const ready = computed(() => ok(values.value));
</script>

<template>
  <div class="flex flex-col gap-5">
    <form.Field v-slot="{ field }" name="files">
      <div data-tour="files"><FileUpload :files="field.state.value" :label="String($t('send.files'))" multiple :disabled="busy" data-testid="files" @update:files="field.handleChange" /></div>
    </form.Field>
    <p v-if="files.length" class="text-sm text-muted">{{ $t("send.chosen", { n: files.length, size: formatBytes(total) }) }}</p>
    <ul v-if="files.length" class="-mx-1 -mt-3 mb-0 flex max-h-60 list-none flex-col overflow-y-auto px-1 py-0 text-sm" :aria-label="String($t('send.files'))">
      <li v-for="f in files" :key="`${f.name} ${f.size} ${f.lastModified}`" class="flex min-h-9 items-center" data-testid="to-send">
        <RenameField :name="f.name" :disabled="busy" :check="(n) => checkName(f, n)" @rename="(n) => rename(f, n)"><span class="min-w-0 truncate" :title="f.name">{{ f.name }}</span></RenameField>
      </li>
    </ul>
    <form.Field v-if="!files.length" v-slot="{ field }" name="text">
      <Textarea :model-value="field.state.value" :label="String($t('send.text'))" :rows="4" :disabled="busy" data-testid="text" @update:model-value="field.handleChange" @blur="field.handleBlur" />
    </form.Field>
    <p class="text-sm text-muted">{{ $t("send.several") }}</p>
    <CodeChoice :disabled="busy || !ready" :initial="initial" @show="start('show')" @join="(c) => start('join', c)" />
    <Card v-if="pending && !busy" size="sm" role="status">
      <div class="flex flex-wrap items-center gap-2">
        <span>{{ $t("drop.pending") }}</span>
        <Button size="sm" variant="primary" data-testid="resume-upload" @click="drop(true)">{{ $t("drop.resume") }}</Button>
        <Button variant="secondary" size="sm" @click="discard">{{ $t("drop.discard") }}</Button>
      </div>
    </Card>
    <div class="flex flex-col gap-1">
      <Button variant="secondary" class="self-start" :loading="busy" :disabled="busy || !ready" data-testid="create-link" @click="drop()">{{ $t("drop.create") }}</Button>
      <p class="text-sm text-muted">{{ $t("drop.createHint") }}</p>
    </div>
    <Card v-if="dropLink" size="sm" variant="raised">
      <p class="break-all">{{ $t("drop.link") }}: <a :href="dropLink" class="underline" data-testid="drop-link">{{ dropLink }}</a></p>
      <QrCode :value="dropLink" :label="String($t('drop.qr'))" class="mt-3" />
    </Card>
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard recv --join CODE" />
    <ul v-if="recipients.length" class="flex flex-col gap-1 text-sm">
      <!-- Only the state is announced, not every byte count. -->
      <li v-for="r in recipients" :key="r.id" data-testid="recipient" :data-state="r.state">
        <span class="font-mono">{{ r.id.slice(0, 9) }}</span>: <span aria-live="polite">{{ $t(`recipient.${r.state}`) }}</span>
        ({{ formatBytes(r.progress.bytes) }} / {{ formatBytes(r.progress.total) }})<span v-if="r.error">: {{ r.error }}</span>
      </li>
    </ul>
    <div class="text-sm text-muted">
      {{ $t("common.encrypted") }}
      <InfoTip :about="String($t('help.encryption'))" :text="String($t('common.encryptedTip'))" />
    </div>
  </div>
</template>
