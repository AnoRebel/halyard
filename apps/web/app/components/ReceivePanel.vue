<script setup lang="ts">
// Receiving by one-shot code (shown or entered). Used by the Receive page and
// the workspace's Receive panel.
import { codeFromLink, formatBytes, useCodeTransfer } from "~/composables/useCodeTransfer";
import type { Choosing, Received } from "~/lib/session";
import { Button, Card } from "@crystal-neuo/vue";
import type { ChoosableFile, FileChoice } from "@halyard/ui/app/utils/choose-files";

const { $t } = useI18n();
const busy = ref(false);
const initial = ref("");
const t = useCodeTransfer("send");
// What arrived, with a link to save each file. Files got later join the list.
const files = shallowRef<{ path: string; size: number; url: string }[]>([]);
const got = shallowRef<Received | null>(null);
const problems = ref<string[]>([]);
// The question for several files or a ZIP file, until it is answered.
const offer = shallowRef<{ o: Choosing; answer: (c: FileChoice | "all" | null) => void } | null>(null);
const choosing = ref(false);
const offered = computed(() => offer.value?.o.files() ?? []);

function add(r: Received) {
  got.value = r;
  files.value = [...files.value, ...r.files.map((f) => ({ path: f.path, size: f.size, url: URL.createObjectURL(f.blob) }))];
  problems.value = r.problems ?? [];
}
function clear() {
  files.value.forEach((f) => URL.revokeObjectURL(f.url));
  files.value = [];
  problems.value = [];
  void got.value?.more?.close();
  got.value = null;
  offer.value = null;
}
const ask = (o: Choosing) =>
  new Promise<FileChoice | "all" | null>((ok) => {
    t.names.value = o.files().map((f) => f.path.split("/").pop()!);
    offer.value = {
      o,
      answer: (c) => {
        offer.value = null;
        ok(c);
      },
    };
  });
async function take(choice: FileChoice, everything: boolean) {
  if (!everything) await offer.value?.o.check(choice); // a wrong password keeps the window open
  offer.value?.answer(everything ? "all" : choice);
}

// What was left out, while the sender's tab is still open.
const more = shallowRef<ChoosableFile[]>();
async function takeMore(choice: FileChoice) {
  const m = got.value!.more!;
  await m.check(choice);
  const r = await m.take(choice);
  add(r);
  if (!r.left) t.stage.value = "done";
}

async function start(mode: "show" | "join", code = "") {
  busy.value = true;
  clear();
  try {
    const tr = await t.pair(mode, code);
    const r = await tr?.receive(t.onProgress, ask);
    if (r) {
      add(r);
      t.names.value = r.files.map((f) => f.path.split("/").pop()!);
    }
  } catch (e) {
    offer.value = null;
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
onBeforeUnmount(clear);
</script>

<template>
  <div class="flex flex-col gap-5">
    <CodeChoice :disabled="busy" :initial="initial" @show="start('show')" @join="(c) => start('join', c)" />
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard send --join CODE FILE" />
    <Card v-if="offer" variant="raised" data-testid="offer">
      <p class="m-0 font-semibold">{{ $t("receive.offer", { n: offered.length, size: formatBytes(offer.o.manifest.total_size) }) }}</p>
      <p class="mt-1 mb-3 text-sm break-words text-muted">{{ offered.slice(0, 3).map((f) => f.path).join(", ") }}{{ offered.length > 3 ? "…" : "" }}</p>
      <div class="flex flex-wrap gap-2">
        <Button size="sm" data-testid="accept" @click="offer.answer('all')">{{ $t("receive.accept") }}</Button>
        <Button variant="secondary" size="sm" data-testid="choose" @click="choosing = true">{{ $t("receive.choose") }}</Button>
        <Button variant="ghost" size="sm" data-testid="decline" @click="offer.answer(null)">{{ $t("receive.decline") }}</Button>
      </div>
      <FileChooser
        v-model:open="choosing"
        :title="String($t('receive.chooseTitle'))"
        :action="String($t('receive.accept'))"
        :files="offered"
        all
        :inside="(file) => offer!.o.inside(file)"
        :take="take"
      />
    </Card>
    <section v-if="files.length" class="flex flex-col gap-2" :data-compressed="got?.compressed">
      <h2 class="text-lg font-semibold">{{ $t("receive.files") }}</h2>
      <a v-for="f in files" :key="f.path" :href="f.url" :download="f.path.split('/').pop()" class="underline" data-testid="download">
        {{ f.path }} ({{ formatBytes(f.size) }})
      </a>
    </section>
    <ErrorMessage v-for="p in problems" :key="p" :text="String($t('receive.problem'))" :error="p" data-testid="unpack-problem" />
    <div v-if="got?.left" class="flex flex-wrap items-center gap-2 text-sm text-muted" data-testid="left">
      {{ $t("receive.left", { n: got.left }) }}
      <Button v-if="got.more" variant="secondary" size="sm" data-testid="get-more" @click="more = got.more.files()">{{ $t("receive.getMore") }}</Button>
      <InfoTip v-if="got.more" :about="String($t('receive.getMore'))" :text="String($t('receive.getMoreTip'))" />
    </div>
    <FileChooser
      :open="!!more"
      :title="String($t('receive.getMoreTitle'))"
      :action="String($t('receive.getThem'))"
      :files="more ?? []"
      :inside="(file) => got!.more!.inside(file)"
      :take="takeMore"
      @update:open="(o: boolean) => !o && (more = undefined)"
    />
    <section v-if="got?.text" class="flex flex-col gap-2">
      <h2 class="text-lg font-semibold">{{ $t("receive.text") }}</h2>
      <pre class="rounded-md border border-line bg-surface p-3 whitespace-pre-wrap" data-testid="received-text">{{ got.text.data }}</pre>
    </section>
    <div class="text-sm text-muted">
      {{ $t("common.encrypted") }}
      <InfoTip :about="String($t('help.encryption'))" :text="String($t('common.encryptedTip'))" />
    </div>
  </div>
</template>
