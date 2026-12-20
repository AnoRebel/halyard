<script setup lang="ts">
// The changelog modal the web and desktop apps share. mode "full": the
// whole changelog with search and filters. mode "update": the versions an
// update brings (after `current`, up to `next`), required actions first; when
// there are any, "apply" stays disabled until the user acknowledges them.
import { DialogClose, DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from "reka-ui";
import { computed, ref, watch } from "vue";
import { COMPONENTS, TYPES, filterChangelog, highlight, updateRange, type Changelog } from "../utils/changelog";

const props = defineProps<{
  changelog: Changelog;
  mode: "full" | "update";
  current?: string;
  next?: string;
  // Where focus goes on close, when the opener is gone (a menu item, say).
  returnFocus?: HTMLElement | null;
}>();
const open = defineModel<boolean>("open", { default: false });
const emit = defineEmits<{ apply: [] }>();

const search = ref("");
const types = ref<string[]>([]);
const components = ref<string[]>([]);
const since = ref("");
const until = ref("");
const actionsOnly = ref(false);
const acknowledged = ref(false);
watch(open, (o) => o && (acknowledged.value = false));

const versionNames = computed(() => props.changelog.versions.map((v) => v.version));
const full = computed(() =>
  filterChangelog(props.changelog, {
    search: search.value,
    types: types.value,
    components: components.value,
    since: since.value || undefined,
    until: until.value || undefined,
    actionsOnly: actionsOnly.value,
  }),
);
const update = computed(() => updateRange(props.changelog, props.current ?? "", props.next ?? ""));
const term = computed(() => (props.mode === "full" ? search.value : ""));
const canApply = computed(() => !update.value.actions.length || acknowledged.value);

function onCloseAutoFocus(e: Event) {
  if (!props.returnFocus) return;
  e.preventDefault();
  props.returnFocus.focus();
}

function apply() {
  if (!canApply.value) return;
  emit("apply");
  open.value = false;
}
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 bg-black/40" />
      <DialogContent
        class="fixed inset-4 m-auto flex max-h-[90dvh] max-w-2xl flex-col gap-4 overflow-hidden rounded-xl bg-white p-6 text-black shadow-xl dark:bg-neutral-900 dark:text-white"
        data-testid="changelog-modal"
        @close-auto-focus="onCloseAutoFocus"
      >
        <DialogTitle class="text-xl font-semibold">
          {{ mode === "update" ? $t("changelog.updateTitle", { current: current ?? "", next: next ?? "" }) : $t("changelog.title") }}
        </DialogTitle>
        <DialogDescription class="text-sm opacity-75">
          {{ mode === "update" ? $t("changelog.updateDescription") : $t("changelog.description") }}
        </DialogDescription>

        <form v-if="mode === 'full'" class="flex flex-col gap-2" role="search" @submit.prevent>
          <label class="flex flex-col gap-1 text-sm">
            <span>{{ $t("changelog.search") }}</span>
            <input v-model="search" type="search" class="rounded border px-2 py-1" data-testid="changelog-search" >
          </label>
          <fieldset class="flex flex-wrap gap-x-3 gap-y-1 text-sm">
            <legend class="sr-only">{{ $t("changelog.types") }}</legend>
            <label v-for="ty in TYPES" :key="ty" class="flex items-center gap-1">
              <input v-model="types" type="checkbox" :value="ty" :data-testid="`type-${ty}`" >{{ $t(`changelog.type.${ty}`) }}
            </label>
          </fieldset>
          <fieldset class="flex flex-wrap gap-x-3 gap-y-1 text-sm">
            <legend class="sr-only">{{ $t("changelog.components") }}</legend>
            <label v-for="c in COMPONENTS" :key="c" class="flex items-center gap-1">
              <input v-model="components" type="checkbox" :value="c" :data-testid="`component-${c}`" >{{ $t(`changelog.component.${c}`) }}
            </label>
          </fieldset>
          <div class="flex flex-wrap items-center gap-3 text-sm">
            <label class="flex items-center gap-1">
              {{ $t("changelog.since") }}
              <select v-model="since" class="rounded border px-1" data-testid="changelog-since">
                <option value="">{{ $t("changelog.any") }}</option>
                <option v-for="v in versionNames" :key="v" :value="v">{{ v }}</option>
              </select>
            </label>
            <label class="flex items-center gap-1">
              {{ $t("changelog.until") }}
              <select v-model="until" class="rounded border px-1" data-testid="changelog-until">
                <option value="">{{ $t("changelog.any") }}</option>
                <option v-for="v in versionNames" :key="v" :value="v">{{ v }}</option>
              </select>
            </label>
            <label class="flex items-center gap-1">
              <input v-model="actionsOnly" type="checkbox" data-testid="changelog-actions-only" >{{ $t("changelog.actionsOnly") }}
            </label>
          </div>
          <p class="text-sm" aria-live="polite" data-testid="changelog-count">{{ $t("changelog.count", { n: full.count }) }}</p>
        </form>

        <div class="flex-1 overflow-y-auto" tabindex="0" :aria-label="String($t('changelog.list'))">
          <section v-if="mode === 'update' && update.actions.length" class="mb-4 rounded border-2 border-amber-500 p-3" data-testid="changelog-actions">
            <h3 class="font-semibold">{{ $t("changelog.actionsTitle") }}</h3>
            <ul class="list-disc pl-5">
              <li v-for="(a, i) in update.actions" :key="i">
                <span class="font-mono text-xs">{{ a.version }}</span> {{ a.text }}
              </li>
            </ul>
          </section>
          <section v-for="v in mode === 'full' ? full.versions : update.versions" :key="v.version" class="mb-4" :data-version="v.version">
            <h3 class="font-semibold">
              {{ v.version }} <span v-if="v.date" class="text-sm font-normal opacity-75">{{ v.date }}</span>
            </h3>
            <ul class="flex flex-col gap-1 pl-1">
              <li v-for="(e, i) in mode === 'full' ? v.actions : []" :key="`a${i}`" class="border-l-4 border-amber-500 pl-2" data-testid="changelog-entry">
                <strong>{{ $t("changelog.actionRequired") }}</strong>
                <template v-for="(s, j) in highlight(e.text, term)" :key="j"><mark v-if="s.match">{{ s.text }}</mark><span v-else>{{ s.text }}</span></template>
              </li>
              <li v-for="(e, i) in v.entries" :key="i" data-testid="changelog-entry">
                <span class="mr-1 rounded bg-neutral-200 px-1 text-xs dark:bg-neutral-700">{{ $t(`changelog.type.${e.type}`) }}</span>
                <span v-if="e.component" class="mr-1 text-xs opacity-75">{{ $t(`changelog.component.${e.component}`) }}</span>
                <template v-for="(s, j) in highlight(e.text, term)" :key="j"><mark v-if="s.match">{{ s.text }}</mark><span v-else>{{ s.text }}</span></template>
              </li>
            </ul>
          </section>
          <p v-if="mode === 'full' && !full.count" class="opacity-75">{{ $t("changelog.none") }}</p>
        </div>

        <div class="flex flex-wrap items-center justify-end gap-3">
          <label v-if="mode === 'update' && update.actions.length" class="mr-auto flex items-center gap-2 text-sm">
            <input v-model="acknowledged" type="checkbox" data-testid="changelog-ack" >{{ $t("changelog.acknowledge") }}
          </label>
          <DialogClose class="rounded border px-3 py-1">{{ mode === "update" ? $t("changelog.later") : $t("changelog.close") }}</DialogClose>
          <button v-if="mode === 'update'" type="button" class="rounded bg-sail px-3 py-1 text-sail-ink disabled:opacity-50" :disabled="!canApply" data-testid="changelog-apply" @click="apply">
            {{ $t("changelog.apply") }}
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
