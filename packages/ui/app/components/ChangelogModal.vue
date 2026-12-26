<script setup lang="ts">
// The changelog modal the web and desktop apps share. mode "full": the
// whole changelog with search and filters. mode "update": the versions an
// update brings (after `current`, up to `next`), required actions first; when
// there are any, "apply" stays disabled until the user acknowledges them
// (not with preview: a first look, before anything is downloaded).
import { Button, Checkbox, Input, Modal, Select } from "@crystal-neuo/vue";
import { SlidersHorizontal } from "@lucide/vue";
import { computed, getCurrentInstance, ref, watch } from "vue";
import { COMPONENTS, TYPES, filterChangelog, highlight, plain, updateRange, type Changelog } from "../utils/changelog";
import { formatDayKeyLong } from "../utils/dates";

const props = defineProps<{
  changelog: Changelog;
  mode: "full" | "update";
  current?: string;
  next?: string;
  applyLabel?: string; // instead of "Update now"
  preview?: boolean;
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
// On a small screen the filters fold away, so the changes have the room.
const filters = ref(false);
const active = computed(() => types.value.length + components.value.length + [since.value, until.value, actionsOnly.value].filter(Boolean).length);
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
const canApply = computed(() => props.preview || !update.value.actions.length || acknowledged.value);

// $t from the instance: the app's i18n, or a test's mock.
const proxy = getCurrentInstance()!.proxy!;
const t = (key: string, params?: Record<string, string>) => String(proxy.$t(key, params));
const versionOptions = computed(() => [{ value: "", label: t("changelog.any") }, ...versionNames.value.map((v) => ({ value: v, label: v }))]);
const title = computed(() => (props.mode === "update" ? t("changelog.updateTitle", { current: props.current ?? "", next: props.next ?? "" }) : t("changelog.title")));
function toggle(list: string[], value: string, on: boolean) {
  const i = list.indexOf(value);
  if (on && i < 0) list.push(value);
  else if (!on && i >= 0) list.splice(i, 1);
}

function apply() {
  if (!canApply.value) return;
  emit("apply");
  open.value = false;
}
</script>

<template>
  <Modal v-model:open="open" :title="title" size="lg" data-testid="changelog-modal">
    <div class="flex max-h-[75dvh] flex-col gap-4 max-md:h-[75dvh] max-md:gap-3">
      <p class="text-sm text-muted" :class="{ 'max-md:hidden': mode === 'full' }">
        {{ mode === "update" ? $t("changelog.updateDescription") : $t("changelog.description") }}
      </p>

      <form v-if="mode === 'full'" class="flex flex-col gap-2" role="search" @submit.prevent>
        <Input v-model="search" type="search" size="sm" :label="String($t('changelog.search'))" data-testid="changelog-search" />
        <Button class="self-start md:hidden" type="button" variant="ghost" size="sm" :aria-expanded="filters" data-testid="changelog-filters" @click="filters = !filters">
          <SlidersHorizontal :size="14" :stroke-width="1.75" aria-hidden="true" />{{ active ? $t("changelog.filtersActive", { n: active }) : $t("changelog.filters") }}
        </Button>
        <div class="flex flex-col gap-2" :class="{ 'max-md:hidden': !filters }" data-testid="changelog-filter-fields">
        <fieldset class="flex flex-wrap gap-x-3 gap-y-1">
          <legend class="sr-only">{{ $t("changelog.types") }}</legend>
          <Checkbox v-for="ty in TYPES" :key="ty" size="sm" :label="String($t(`changelog.type.${ty}`))" :checked="types.includes(ty)" :data-testid="`type-${ty}`" @update:checked="(on) => toggle(types, ty, on)" />
        </fieldset>
        <fieldset class="flex flex-wrap gap-x-3 gap-y-1">
          <legend class="sr-only">{{ $t("changelog.components") }}</legend>
          <Checkbox v-for="c in COMPONENTS" :key="c" size="sm" :label="String($t(`changelog.component.${c}`))" :checked="components.includes(c)" :data-testid="`component-${c}`" @update:checked="(on) => toggle(components, c, on)" />
        </fieldset>
        <div class="flex flex-wrap items-end gap-3">
          <Select v-model="since" size="sm" :label="String($t('changelog.since'))" :options="versionOptions" data-testid="changelog-since" />
          <Select v-model="until" size="sm" :label="String($t('changelog.until'))" :options="versionOptions" data-testid="changelog-until" />
          <Checkbox v-model:checked="actionsOnly" size="sm" :label="String($t('changelog.actionsOnly'))" data-testid="changelog-actions-only" />
        </div>
        </div>
        <p class="text-sm" aria-live="polite" data-testid="changelog-count">{{ $t("changelog.count", { n: full.count }) }}</p>
      </form>

      <div class="min-h-0 flex-1 overflow-y-auto" tabindex="0" role="region" :aria-label="String($t('changelog.list'))">
        <section v-if="mode === 'update' && update.actions.length" class="mb-4 rounded-md border-2 border-warning p-3" data-testid="changelog-actions">
          <h3 class="font-semibold">{{ $t("changelog.actionsTitle") }}</h3>
          <ul class="list-disc pl-5">
            <li v-for="(a, i) in update.actions" :key="i">
              <span class="font-mono text-xs">{{ a.version }}</span> {{ plain(a.text) }}
            </li>
          </ul>
        </section>
        <section v-for="v in mode === 'full' ? full.versions : update.versions" :key="v.version" class="mb-4" :data-version="v.version">
          <h3 class="font-semibold">
            {{ v.version }} <span v-if="v.date" class="text-sm font-normal text-muted">{{ formatDayKeyLong(v.date) || v.date }}</span>
          </h3>
          <ul class="flex flex-col gap-1 pl-1">
            <li v-for="(e, i) in mode === 'full' ? v.actions : []" :key="`a${i}`" class="border-l-4 border-warning pl-2" data-testid="changelog-entry">
              <strong>{{ $t("changelog.actionRequired") }}</strong>
              <template v-for="(s, j) in highlight(plain(e.text), term)" :key="j"><mark v-if="s.match">{{ s.text }}</mark><span v-else>{{ s.text }}</span></template>
            </li>
            <li v-for="(e, i) in v.entries" :key="i" data-testid="changelog-entry">
              <span class="mr-1 rounded-sm border border-line px-1 text-xs">{{ $t(`changelog.type.${e.type}`) }}</span>
              <span v-if="e.component" class="mr-1 text-xs text-muted">{{ $t(`changelog.component.${e.component}`) }}</span>
              <template v-for="(s, j) in highlight(plain(e.text), term)" :key="j"><mark v-if="s.match">{{ s.text }}</mark><span v-else>{{ s.text }}</span></template>
            </li>
          </ul>
        </section>
        <p v-if="mode === 'full' && !full.count" class="text-muted">{{ $t("changelog.none") }}</p>
      </div>

      <div class="flex flex-wrap items-center justify-end gap-3">
        <Checkbox v-if="mode === 'update' && !preview && update.actions.length" v-model:checked="acknowledged" class="mr-auto" :label="String($t('changelog.acknowledge'))" data-testid="changelog-ack" />
        <Button variant="secondary" @click="open = false">{{ mode === "update" ? $t("changelog.later") : $t("changelog.close") }}</Button>
        <Button v-if="mode === 'update'" variant="primary" :disabled="!canApply" data-testid="changelog-apply" @click="apply">{{ applyLabel || $t("changelog.apply") }}</Button>
      </div>
    </div>
  </Modal>
</template>
