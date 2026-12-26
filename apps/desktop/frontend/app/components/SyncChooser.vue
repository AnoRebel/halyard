<script setup lang="ts">
// Choose what to sync: the folders inside a synced one, ticked if this
// device syncs them. With start, saving also turns the syncing on.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onBeforeUnmount, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import { Button, Checkbox, Modal } from "@crystal-neuo/vue";
import { ChevronRight, Folder } from "@lucide/vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import { holdTours } from "@halyard/ui/app/utils/tour";
import { Service as Core } from "#bindings/core";
import { isSkipped, setSynced, stateOf, visible } from "../utils/sync-folders";
import type { SyncInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";
import type { Folder as SyncFolder } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/foldersync/models";

const props = defineProps<{ pair: SyncInfo | null; start?: boolean }>();
const emit = defineEmits<{ close: []; saved: [] }>();
const { $t } = useI18n();
const { busy, run } = useBusy();
const folders = shallowRef<SyncFolder[]>([]);
const skip = shallowRef<string[]>([]);
const unfolded = shallowRef<ReadonlySet<string>>(new Set());
const limit = ref(200); // rows; more on demand
const error = ref("");

watch(
  () => props.pair,
  (p) => {
    if (!p) return;
    folders.value = [];
    skip.value = [...(p.skip ?? [])];
    unfolded.value = new Set();
    limit.value = 200;
    error.value = "";
    void run("load", async () => {
      try {
        folders.value = ((await Core.SyncFolders(p.id)) ?? []).filter((f): f is SyncFolder => !!f);
      } catch (e) {
        error.value = e instanceof Error ? e.message : String(e);
      }
    });
  },
  { immediate: true },
);

// The page's tour may start once its devices are found: not over this.
watch(() => !!props.pair, holdTours);
onBeforeUnmount(() => props.pair && holdTours(false));

const rows = computed(() => visible(folders.value, unfolded.value));
const left = computed(() => folders.value.filter((f) => f.here && isSkipped(f.path, skip.value)).length); // left out, still on this device
const tick = (path: string, on: boolean) => (skip.value = setSynced(path, on, skip.value, folders.value));
function unfold(path: string) {
  const next = new Set(unfolded.value);
  if (!next.delete(path)) next.add(path);
  unfolded.value = next;
}
async function save() {
  const p = props.pair;
  if (!p) return;
  await run("save", async () => {
    error.value = "";
    try {
      await Core.EditSync(p.id, { skip: skip.value, ...(props.start ? { enabled: true } : {}) });
      emit("saved");
      emit("close");
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  });
}
</script>

<template>
  <Modal :open="!!pair" :title="String($t('desktop.sync.choose.title'))" size="lg" data-testid="sync-chooser" @update:open="(o: boolean) => !o && emit('close')">
    <form class="flex max-h-[75dvh] flex-col gap-3" @submit.prevent="save">
      <p class="m-0 text-sm text-muted">{{ $t("desktop.sync.choose.hint") }}</p>
      <p v-if="busy === 'load'" class="m-0 text-sm text-muted" role="status">{{ $t("desktop.sync.choose.loading") }}</p>
      <p v-else-if="!folders.length && !error" class="m-0 text-sm text-muted" data-testid="sync-choose-none">{{ $t("desktop.sync.choose.none") }}</p>
      <ul v-else class="chooser m-0 flex min-h-24 flex-1 list-none flex-col overflow-y-auto p-0" :aria-label="String($t('desktop.sync.choose.list'))">
        <li v-for="f in rows.slice(0, limit)" :key="f.path" class="flex min-h-9 items-center gap-2 text-sm" :style="{ paddingInlineStart: `${f.depth * 1.25}rem` }" :data-folder="f.path">
          <button
            v-if="f.parent"
            type="button"
            class="fold grid size-7 shrink-0 cursor-pointer place-items-center rounded-md text-muted"
            :aria-expanded="unfolded.has(f.path)"
            :aria-label="String($t('chooser.unfold', { name: f.name }))"
            @click="unfold(f.path)"
          >
            <ChevronRight :size="16" :stroke-width="1.75" aria-hidden="true" class="chevron" :class="{ 'is-open': unfolded.has(f.path) }" />
          </button>
          <span v-else class="fold size-7 shrink-0" aria-hidden="true" />
          <Folder :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
          <!-- The details go below the name where both don't fit (a phone). -->
          <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 py-1">
            <Checkbox
              size="sm"
              class="min-w-0 grow basis-40"
              :label="f.name"
              :checked="stateOf(f.path, skip) === 'on'"
              :indeterminate="stateOf(f.path, skip) === 'some'"
              :disabled="busy === 'save'"
              @update:checked="(on: boolean) => tick(f.path, on)"
            />
            <span v-if="!f.here" class="text-xs text-muted">{{ $t("desktop.sync.choose.there") }}</span>
            <span class="shrink-0 text-xs text-muted tabular-nums">{{ $t(f.files === 1 ? "desktop.sync.choose.size1" : "desktop.sync.choose.size", { n: f.files, size: formatBytes(f.bytes) }) }}</span>
          </div>
        </li>
        <li v-if="rows.length > limit"><Button variant="ghost" size="sm" type="button" @click="limit += 200">{{ $t("transferList.more") }}</Button></li>
      </ul>
      <p v-if="left" class="m-0 text-sm text-muted" role="status" data-testid="sync-choose-left">{{ $t("desktop.sync.choose.left") }}</p>
      <ErrorMessage v-if="error" :error="error" />
      <div class="flex flex-wrap items-center justify-end gap-3">
        <Button type="button" variant="secondary" :disabled="busy === 'save'" @click="emit('close')">{{ $t("chooser.cancel") }}</Button>
        <Button type="submit" :loading="busy === 'save'" :disabled="!!busy" data-testid="sync-choose-save">{{ $t(start ? "desktop.sync.choose.start" : "desktop.sync.choose.save") }}</Button>
      </div>
    </form>
  </Modal>
</template>

<style scoped>
.chooser :deep(.cn-choice__label) { min-width: 0; overflow-wrap: anywhere; }
.chevron { transition: rotate var(--motion-duration-fast, 150ms) ease; }
.chevron.is-open { rotate: 90deg; }
@media (prefers-reduced-motion: reduce) { .chevron { transition: none; } }
@media (pointer: coarse) { .fold { width: 2.75rem; height: 2.75rem; } }
</style>
