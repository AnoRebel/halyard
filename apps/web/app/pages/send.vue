<script setup lang="ts">
import { codeFromLink, formatBytes, useCodeTransfer } from "~/composables/useCodeTransfer";
import { createDrop, discardUpload, pendingUpload, resumeUpload } from "~/lib/drop";
import type { Outgoing } from "~/lib/session";
import type { Recipient } from "~/lib/transfer";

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

function pick(e: Event) {
  files.value = Array.from((e.target as HTMLInputElement).files ?? []);
}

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
    <NuxtLink to="/" class="flex items-center gap-2 text-sail"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
    <h1 class="text-2xl font-semibold">{{ $t("send.title") }}</h1>
    <label class="flex flex-col gap-2">
      <span>{{ $t("send.files") }}</span>
      <input type="file" multiple :disabled="busy" data-testid="files" @change="pick" >
    </label>
    <p v-if="files.length" class="text-sm opacity-75">{{ $t("send.chosen", { n: files.length, size: formatBytes(total) }) }}</p>
    <label v-else class="flex flex-col gap-2">
      <span>{{ $t("send.text") }}</span>
      <textarea v-model="text" rows="4" class="rounded border p-2" :disabled="busy" data-testid="text" />
    </label>
    <p class="text-sm opacity-75">{{ $t("send.several") }}</p>
    <CodeChoice :disabled="busy || !ready" :initial="initial" @show="start('show')" @join="(c) => start('join', c)" />
    <div v-if="pending && !busy" class="flex flex-wrap items-center gap-2 rounded border border-sail p-3" role="status">
      <span>{{ $t("drop.pending") }}</span>
      <button type="button" class="rounded bg-sail px-3 py-1 text-sail-ink" data-testid="resume-upload" @click="drop(true)">{{ $t("drop.resume") }}</button>
      <button type="button" class="rounded border px-3 py-1" @click="discard">{{ $t("drop.discard") }}</button>
    </div>
    <div class="flex flex-col gap-1">
      <button type="button" class="self-start rounded-lg border px-4 py-2 disabled:opacity-60" :disabled="busy || !ready" data-testid="create-link" @click="drop()">{{ $t("drop.create") }}</button>
      <p class="text-sm opacity-75">{{ $t("drop.createHint") }}</p>
    </div>
    <p v-if="dropLink" class="break-all rounded border border-sail p-3">
      {{ $t("drop.link") }}: <a :href="dropLink" class="underline" data-testid="drop-link">{{ dropLink }}</a>
    </p>
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard recv --join CODE" />
    <ul v-if="recipients.length" class="flex flex-col gap-1 text-sm" aria-live="polite">
      <li v-for="r in recipients" :key="r.id" data-testid="recipient" :data-state="r.state">
        <span class="font-mono">{{ r.id.slice(0, 9) }}</span>: {{ $t(`recipient.${r.state}`) }}
        ({{ formatBytes(r.progress.bytes) }} / {{ formatBytes(r.progress.total) }})<span v-if="r.error"> — {{ r.error }}</span>
      </li>
    </ul>
    <p class="text-sm opacity-75">{{ $t("common.encrypted") }}</p>
    <ServerNotice />
  </main>
</template>
