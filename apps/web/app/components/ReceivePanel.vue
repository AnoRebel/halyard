<script setup lang="ts">
// Receiving by one-shot code (shown or entered). Used by the Receive page and
// the workspace's Receive panel.
import { codeFromLink, formatBytes, useCodeTransfer } from "~/composables/useCodeTransfer";
import type { Received } from "~/lib/session";

const { $t } = useI18n();
const busy = ref(false);
const initial = ref("");
const got = ref<Received | null>(null);
const urls = ref<string[]>([]);
const t = useCodeTransfer("send");

const revoke = () => {
  urls.value.forEach((u) => URL.revokeObjectURL(u));
  urls.value = [];
};

async function start(mode: "show" | "join", code = "") {
  busy.value = true;
  got.value = null;
  revoke();
  try {
    const tr = await t.pair(mode, code);
    if (tr) {
      got.value = await tr.receive(t.onProgress);
      urls.value = got.value.files.map((f) => URL.createObjectURL(f.blob));
    }
  } catch (e) {
    t.fail(e);
  } finally {
    t.done();
    busy.value = false;
  }
}

onMounted(() => {
  initial.value = codeFromLink();
  if (initial.value) start("join", initial.value); // opened from a code link
});
onBeforeUnmount(revoke);
</script>

<template>
  <div class="flex flex-col gap-5">
    <CodeChoice :disabled="busy" :initial="initial" @show="start('show')" @join="(c) => start('join', c)" />
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard send --join CODE FILE" />
    <section v-if="got?.files.length" class="flex flex-col gap-2" :data-compressed="got.compressed">
      <h2 class="font-semibold">{{ $t("receive.files") }}</h2>
      <a v-for="(f, i) in got.files" :key="f.path" :href="urls[i]" :download="f.path.split('/').pop()" class="underline" data-testid="download">
        {{ f.path }} ({{ formatBytes(f.size) }})
      </a>
    </section>
    <section v-if="got?.text" class="flex flex-col gap-2">
      <h2 class="font-semibold">{{ $t("receive.text") }}</h2>
      <pre class="rounded-md border border-line bg-surface p-3 whitespace-pre-wrap" data-testid="received-text">{{ got.text.data }}</pre>
    </section>
    <div class="text-sm text-muted">
      {{ $t("common.encrypted") }}
      <InfoTip :about="String($t('help.encryption'))" :text="String($t('common.encryptedTip'))" />
    </div>
  </div>
</template>
