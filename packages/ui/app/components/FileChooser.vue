<script setup lang="ts">
// Choosing which files of a transfer to take: a tree with sizes and search.
// A ZIP file opens like a folder; what is ticked in it is saved unpacked.
// The app says how to look into one and what to do with the choice.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import { Button, Checkbox, Input, Modal } from "@crystal-neuo/vue";
import { ChevronRight, File, FileArchive, Folder, Lock } from "@lucide/vue";
import ErrorMessage from "./ErrorMessage.vue";
import RenameField from "./RenameField.vue";
import { useBusy } from "../composables/useBusy";
import { formatBytes } from "../utils/bytes";
import { chosen, fileRows, fileTree, namesOf, nameTaken, tickOf, toggle, type ChoosableFile, type FileChoice, type FileNode, type FileRow, type ZipEntry } from "../utils/choose-files";
import { badName, saveAs, type Names } from "../utils/names";

const props = defineProps<{
  title: string;
  action: string; // the button's label
  files: readonly ChoosableFile[];
  all?: boolean; // everything starts ticked
  inside: (file: number) => Promise<readonly ZipEntry[]>;
  take: (choice: FileChoice, everything: boolean) => Promise<void>; // throws to keep the window open
}>();
const open = defineModel<boolean>("open", { default: false });
const { $t } = useI18n();
const { busy, run } = useBusy();

const PAGE = 200; // rows; more on demand, so a transfer of thousands opens at once
const contents = shallowRef(new Map<number, readonly ZipEntry[]>());
const ticks = shallowRef<ReadonlySet<string>>(new Set());
const unfolded = shallowRef<ReadonlySet<string>>(new Set());
const query = ref("");
const limit = ref(PAGE);
const passwords = ref(new Map<number, string>());
const names = shallowRef<Names>({}); // given now
const error = ref("");
const zipErrors = ref(new Map<number, string>());

const tree = computed(() => fileTree(props.files, contents.value));
const rows = computed(() => fileRows(tree.value, unfolded.value, query.value, limit.value));
const sum = computed(() => chosen(tree.value, ticks.value, passwords.value));
const wrong = computed(() => /password/i.test(error.value)); // the core's zipview.ErrPassword
watch(query, () => (limit.value = PAGE));

// Fresh each time it opens. A single folder at the top starts open.
watch(
  open,
  (o) => {
    if (!o) return;
    contents.value = new Map();
    passwords.value = new Map();
    zipErrors.value = new Map();
    names.value = {};
    query.value = error.value = "";
    limit.value = PAGE;
    let t: ReadonlySet<string> = new Set();
    if (props.all) for (const n of tree.value) t = toggle(n, true, t);
    ticks.value = t;
    unfolded.value = new Set(tree.value.length === 1 ? [tree.value[0]!.key] : []);
  },
  { immediate: true },
);

// New names: what was given before, then now.
const before = computed(() => namesOf(props.files));
const given = computed<Names>(() => ({ ...before.value, ...names.value }));
const nameOf = (n: FileNode) => (Object.hasOwn(given.value, n.path) ? given.value[n.path]! : n.name);
const labelOf = (n: FileNode) => (query.value.trim() ? saveAs(n.path, given.value) : nameOf(n));
const renamable = (n: FileNode) => !n.saved && !n.refused && busy.value !== "take";
function checkName(n: FileNode, name: string): string {
  if (badName(name)) return String($t("rename.bad"));
  return nameTaken(tree.value, n, name, nameOf) ? String($t("rename.taken")) : "";
}
const rename = (n: FileNode, name: string) => (names.value = { ...names.value, [n.path]: name });

async function unfold(r: FileRow) {
  const next = new Set(unfolded.value);
  if (next.delete(r.node.key)) {
    unfolded.value = next;
    return;
  }
  const file = r.node.file;
  if (r.node.kind === "zip" && file !== undefined && !contents.value.has(file)) {
    await run(`zip:${file}`, async () => {
      zipErrors.value.delete(file);
      try {
        contents.value = new Map(contents.value).set(file, await props.inside(file));
      } catch (e) {
        zipErrors.value.set(file, e instanceof Error ? e.message : String(e));
      }
    });
    if (!contents.value.has(file)) return;
  }
  unfolded.value = next.add(r.node.key);
}
const tick = (r: FileRow, on: boolean) => (ticks.value = toggle(r.node, on, ticks.value, r.zip));
const whole = (r: FileRow) => !!r.zip && ticks.value.has(r.zip.key);
const root = computed(() => ({ ...tree.value[0]!, kind: "folder" as const, children: tree.value }));
const everything = computed(() => tickOf(root.value, ticks.value));
const stateOf = (r: FileRow) => (r.node.refused ? "off" : r.node.saved ? "on" : tickOf(r.node, ticks.value, whole(r)));
const icon = (r: FileRow) => (r.node.kind === "folder" ? Folder : r.node.kind === "zip" ? FileArchive : File);
const opens = (r: FileRow) => !query.value.trim() && (r.node.kind === "folder" || (r.node.kind === "zip" && !r.node.saved));

function setPassword(file: number, v: string) {
  passwords.value.set(file, v);
  if (wrong.value) error.value = "";
}
const ready = computed(() => sum.value.count > 0 && sum.value.locked.every((z) => passwords.value.get(z.file)));
async function confirm() {
  if (!ready.value) return;
  await run("take", async () => {
    error.value = "";
    try {
      const named = Object.keys(names.value).length > 0;
      await props.take({ ...sum.value.choice, ...(named ? { names: names.value } : {}) }, sum.value.everything && !named);
      open.value = false;
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  });
}
</script>

<template>
  <Modal v-model:open="open" :title="title" size="lg" data-testid="file-chooser">
    <form class="flex max-h-[75dvh] flex-col gap-3" @submit.prevent="confirm">
      <Input v-if="files.length > 8 || contents.size" v-model="query" type="search" size="sm" :label="String($t('chooser.search'))" data-testid="chooser-search" />
      <Checkbox
        v-if="files.length > 1"
        size="sm"
        :label="String($t('transferList.selectAll'))"
        :checked="everything === 'on'"
        :indeterminate="everything === 'some'"
        :disabled="busy === 'take'"
        data-testid="chooser-all"
        @update:checked="(on) => (ticks = toggle(root, on, ticks))"
      />
      <ul class="chooser m-0 flex min-h-24 flex-1 list-none flex-col overflow-y-auto p-0" :aria-label="String($t('chooser.list'))">
        <li v-for="r in rows.rows" :key="r.node.key" class="flex flex-col" :style="{ paddingInlineStart: `${r.depth * 1.25}rem` }" data-testid="chooser-row" :data-key="r.node.key">
          <div class="flex min-h-9 items-center gap-2 text-sm">
            <button
              v-if="opens(r)"
              type="button"
              class="fold grid size-7 shrink-0 cursor-pointer place-items-center rounded-md text-muted"
              :aria-expanded="unfolded.has(r.node.key)"
              :aria-label="String($t(r.node.kind === 'zip' ? 'chooser.lookInside' : 'chooser.unfold', { name: nameOf(r.node) }))"
              :disabled="!!busy"
              @click="unfold(r)"
            >
              <ChevronRight :size="16" :stroke-width="1.75" aria-hidden="true" class="chevron" :class="{ 'is-open': unfolded.has(r.node.key), 'is-busy': busy === `zip:${r.node.file}` }" />
            </button>
            <span v-else class="fold size-7 shrink-0" aria-hidden="true" />
            <component :is="icon(r)" :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
            <RenameField :name="nameOf(r.node)" :disabled="!renamable(r.node)" :check="(name) => checkName(r.node, name)" @rename="(name) => rename(r.node, name)">
              <Checkbox
                size="sm"
                class="min-w-0"
                :label="labelOf(r.node)"
                :checked="stateOf(r) === 'on'"
                :indeterminate="stateOf(r) === 'some'"
                :disabled="r.node.saved || !!r.node.refused || busy === 'take'"
                @update:checked="(on) => tick(r, on)"
              />
            </RenameField>
            <Lock v-if="r.node.locked" :size="14" :stroke-width="1.75" class="shrink-0 text-muted" role="img" :aria-label="String($t('chooser.locked'))" />
            <span v-if="r.node.saved" class="shrink-0 text-xs text-muted">{{ $t("chooser.saved") }}</span>
            <span v-else-if="r.node.refused" class="shrink-0 text-xs text-muted">{{ $t(`chooser.refused.${r.node.refused}`) }}</span>
            <span class="shrink-0 text-xs text-muted tabular-nums">{{ formatBytes(r.node.size) }}</span>
          </div>
          <p v-if="nameOf(r.node) !== r.node.name" class="m-0 pb-1 pl-16 text-xs break-words text-muted" data-testid="was">{{ $t("rename.was", { name: r.node.name }) }}</p>
          <p v-if="r.node.kind === 'zip' && busy === `zip:${r.node.file}`" class="m-0 pb-2 pl-9 text-xs text-muted" role="status">{{ $t("chooser.looking") }}</p>
          <ErrorMessage v-else-if="r.node.kind === 'zip' && zipErrors.has(r.node.file!)" class="pb-2 pl-9" plain :text="String($t('chooser.cantLook'))" :error="zipErrors.get(r.node.file!)!" data-testid="chooser-zip-error" />
          <p v-else-if="r.node.kind === 'zip' && unfolded.has(r.node.key)" class="m-0 pb-2 pl-9 text-xs text-muted">{{ $t("chooser.unpacked", { name: nameOf(r.node).replace(/\.zip$/i, "") }) }}</p>
        </li>
        <li v-if="!rows.rows.length" class="text-sm text-muted">{{ $t("chooser.none") }}</li>
        <li v-if="rows.more"><Button variant="ghost" size="sm" type="button" data-testid="chooser-more" @click="limit += PAGE">{{ $t("transferList.more") }}</Button></li>
      </ul>
      <Input
        v-for="z in sum.locked"
        :key="z.file"
        type="password"
        size="sm"
        autocomplete="off"
        :label="String($t('chooser.password', { name: z.name }))"
        :hint="String($t('chooser.passwordHint'))"
        :error="wrong ? String($t('chooser.wrongPassword')) : undefined"
        :model-value="passwords.get(z.file) ?? ''"
        data-testid="chooser-password"
        @update:model-value="(v: string) => setPassword(z.file, v)"
      />
      <ErrorMessage v-if="error && !wrong" :error="error" />
      <div class="flex flex-wrap items-center justify-end gap-3">
        <span class="mr-auto text-sm text-muted tabular-nums" role="status" data-testid="chooser-sum">{{ $t("chooser.sum", { n: sum.count, size: formatBytes(sum.size) }) }}</span>
        <Button type="button" variant="secondary" :disabled="busy === 'take'" @click="open = false">{{ $t("chooser.cancel") }}</Button>
        <Button type="submit" :loading="busy === 'take'" :disabled="!ready || !!busy" data-testid="chooser-take">{{ action }}</Button>
      </div>
    </form>
  </Modal>
</template>

<style scoped>
.chooser :deep(.cn-choice__label) { min-width: 0; overflow-wrap: anywhere; }
.chevron { transition: rotate var(--motion-duration-fast, 150ms) ease; }
.chevron.is-open { rotate: 90deg; }
@media (prefers-reduced-motion: no-preference) {
  .chevron.is-busy { animation: looking 1s ease-in-out infinite alternate; }
}
@media (prefers-reduced-motion: reduce) { .chevron { transition: none; } }
@media (pointer: coarse) { .fold { width: 2.75rem; height: 2.75rem; } }
@keyframes looking { to { opacity: 0.25; } }
</style>
