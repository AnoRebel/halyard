<script setup lang="ts">
import { codeFromLink, formatBytes, useCodeTransfer } from "~/composables/useCodeTransfer";
import type { Outgoing } from "~/lib/session";

const { $t } = useI18n();
const files = ref<File[]>([]);
const text = ref("");
const initial = ref("");
const busy = ref(false);
const t = useCodeTransfer("receive");
onMounted(() => (initial.value = codeFromLink()));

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
  const tr = await t.pair(mode, code);
  if (tr) await tr.send(out, t.onProgress).catch(t.fail);
  t.done();
  busy.value = false;
}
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
    <CodeChoice :disabled="busy || !ready" :initial="initial" @show="start('show')" @join="(c) => start('join', c)" />
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard recv --join CODE" />
    <p class="text-sm opacity-75">{{ $t("common.encrypted") }}</p>
  </main>
</template>
