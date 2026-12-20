<script setup lang="ts">
import { codeFromLink, formatBytes, useCodeTransfer } from "~/composables/useCodeTransfer";
import { createDrop, discardUpload, pendingUpload, resumeUpload } from "~/lib/drop";
import type { Outgoing } from "~/lib/session";
import type { Recipient } from "~/lib/transfer";
import { Button, Card, FileUpload, Textarea } from "@crystal-neuo/vue";

const { $t } = useI18n();
const files = ref<File[]>([]);
const text = ref("");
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
const ready = computed(() => files.value.length > 0 || text.value.trim() !== "");

function outgoing(): Outgoing {
  if (files.value.length) return { files: files.value.map((f) => ({ path: f.webkitRelativePath || f.name, file: f })) };
  return { text: text.value };
}

async function start(mode: "show" | "join", code = "") {
  const out = outgoing();
  busy.value = true;
  recipients.value = [];
  const tr = await t.pair(mode, code);
  const track = (r: Recipient) => {
    const i = recipients.value.findIndex((x) => x.id === r.id);
    if (i < 0) recipients.value.push(r);
    else recipients.value[i] = r;
  };
  if (tr) await tr.send(out, t.onProgress, tr.peers.length > 1 ? track : undefined).catch(t.fail);
  t.done();
  busy.value = false;
}

/** A link drop: upload now, the recipient downloads later. */
async function drop(resume = false) {
  busy.value = true;
  t.error.value = "";
  try {
    dropLink.value = resume ? await resumeUpload((p) => t.onProgress("transferring", p)) : await createDrop(outgoing(), t.onProgress);
    t.onProgress("done");
  } catch (e) {
    t.fail(e);
  }
  pending.value = !!pendingUpload();
  busy.value = false;
}

function discard() {
  discardUpload();
  pending.value = false;
}
onMounted(() => useTour()("send"));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col gap-6 p-6">
    <NuxtLink to="/" class="flex items-center gap-2 text-sail-text no-underline!"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
    <h1 class="text-2xl font-semibold">{{ $t("send.title") }}</h1>
    <div data-tour="files"><FileUpload v-model:files="files" :label="String($t('send.files'))" multiple :disabled="busy" data-testid="files" /></div>
    <p v-if="files.length" class="text-sm text-muted">{{ $t("send.chosen", { n: files.length, size: formatBytes(total) }) }}</p>
    <Textarea v-else v-model="text" :label="String($t('send.text'))" :rows="4" :disabled="busy" data-testid="text" />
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
      <Button variant="secondary" class="self-start" :disabled="busy || !ready" data-testid="create-link" @click="drop()">{{ $t("drop.create") }}</Button>
      <p class="text-sm text-muted">{{ $t("drop.createHint") }}</p>
    </div>
    <Card v-if="dropLink" size="sm" variant="raised">
      <p class="break-all">{{ $t("drop.link") }}: <a :href="dropLink" class="underline" data-testid="drop-link">{{ dropLink }}</a></p>
    </Card>
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard recv --join CODE" />
    <ul v-if="recipients.length" class="flex flex-col gap-1 text-sm" aria-live="polite">
      <li v-for="r in recipients" :key="r.id" data-testid="recipient" :data-state="r.state">
        <span class="font-mono">{{ r.id.slice(0, 9) }}</span>: {{ $t(`recipient.${r.state}`) }}
        ({{ formatBytes(r.progress.bytes) }} / {{ formatBytes(r.progress.total) }})<span v-if="r.error"> — {{ r.error }}</span>
      </li>
    </ul>
    <p class="text-sm text-muted">{{ $t("common.encrypted") }}</p>
    <ServerNotice />
  </main>
</template>
