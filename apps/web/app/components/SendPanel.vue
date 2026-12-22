<script setup lang="ts">
// Sending: files or text, by one-shot code or as a link drop. Used by the
// Send page and the workspace's Quick send panel.
import { codeFromLink, formatBytes, useCodeTransfer } from "~/composables/useCodeTransfer";
import { createDrop, discardUpload, pendingUpload, resumeUpload } from "~/lib/drop";
import type { Outgoing } from "~/lib/session";
import type { Recipient } from "~/lib/transfer";
import { Button, Card, FileUpload, Textarea } from "@crystal-neuo/vue";
import QrCode from "@halyard/ui/app/components/QrCode.vue";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";

const { $t } = useI18n();
// What to send: files, or else text. Sendable when either has something.
const Sendable = v.object({ files: v.array(v.instance(File)), text: v.string() });
const ok = (s: { files: File[]; text: string }) => v.is(Sendable, s) && (s.files.length > 0 || s.text.trim() !== "");
const form = useForm({ defaultValues: { files: [] as File[], text: "" } });
const values = form.useStore((s) => s.values);
const files = computed(() => values.value.files);
const text = computed(() => values.value.text);
const initial = ref("");
const busy = ref(false);
const t = useCodeTransfer("receive");
const dropLink = ref("");
const recipients = ref<Recipient[]>([]);
const pending = ref(false);
onMounted(() => {
  initial.value = codeFromLink();
  pending.value = !!pendingUpload();
});

const total = computed(() => files.value.reduce((n, f) => n + f.size, 0));
const ready = computed(() => ok(values.value));

function outgoing(): Outgoing {
  if (files.value.length) return { files: files.value.map((f) => ({ path: f.webkitRelativePath || f.name, file: f })) };
  return { text: text.value };
}

async function start(mode: "show" | "join", code = "") {
  const out = outgoing();
  busy.value = true;
  recipients.value = [];
  dropLink.value = "";
  const track = (r: Recipient) => {
    const i = recipients.value.findIndex((x) => x.id === r.id);
    if (i < 0) recipients.value.push(r);
    else recipients.value[i] = r;
  };
  try {
    const tr = await t.pair(mode, code);
    if (tr) await tr.send(out, t.onProgress, tr.peers.length > 1 ? track : undefined);
  } catch (e) {
    t.fail(e);
  } finally {
    t.done();
    busy.value = false;
  }
}

/** A link drop: upload now, the recipient downloads later. */
async function drop(resume = false) {
  busy.value = true;
  t.reset();
  dropLink.value = "";
  recipients.value = [];
  try {
    dropLink.value = resume ? await resumeUpload((p) => t.onProgress("transferring", p)) : await createDrop(outgoing(), t.onProgress);
    t.onProgress("done");
  } catch (e) {
    t.fail(e);
  } finally {
    pending.value = !!pendingUpload();
    busy.value = false;
  }
}

function discard() {
  discardUpload();
  pending.value = false;
}
</script>

<template>
  <div class="flex flex-col gap-5">
    <form.Field v-slot="{ field }" name="files">
      <div data-tour="files"><FileUpload :files="field.state.value" :label="String($t('send.files'))" multiple :disabled="busy" data-testid="files" @update:files="field.handleChange" /></div>
    </form.Field>
    <p v-if="files.length" class="text-sm text-muted">{{ $t("send.chosen", { n: files.length, size: formatBytes(total) }) }}</p>
    <form.Field v-else v-slot="{ field }" name="text">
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
    <p class="text-sm text-muted">{{ $t("common.encrypted") }}</p>
  </div>
</template>
