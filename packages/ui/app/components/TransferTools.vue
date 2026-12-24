<script setup lang="ts">
// The bar above a long list of transfers (composables/useTransferList.ts):
// search, filters and order, clearing finished ones, and the actions for
// the selected ones. On a small panel the filters fold away.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, ref } from "vue";
import { useI18n } from "#imports";
import { Button, Checkbox, Input, Select } from "@crystal-neuo/vue";
import { SlidersHorizontal } from "@lucide/vue";
import { GROUPS, ORDERS, type TransferList } from "../composables/useTransferList";

export interface BulkAction {
  id: string;
  label: string;
  ids: string[]; // the selected ones it applies to
  danger?: boolean;
}
const props = defineProps<{ list: TransferList; actions: BulkAction[]; clearable?: boolean; busy?: string }>();
const emit = defineEmits<{ act: [id: string, ids: string[]]; clear: [] }>();
const { $t } = useI18n();
const t = (k: string) => String($t(`transferList.${k}`));

const open = ref(false);
const on = computed(() => [props.list.view.group !== "all", props.list.view.direction !== "all", props.list.view.device !== "", props.list.view.order !== "newest"].filter(Boolean).length);
const groups = computed(() => GROUPS.map((g) => ({ value: g, label: t(`group.${g}`) })));
const orders = computed(() => ORDERS.map((o) => ({ value: o, label: t(`order.${o}`) })));
const directions = computed(() => ["all", "send", "receive"].map((d) => ({ value: d, label: t(`direction.${d}`) })));
const devices = computed(() => [{ value: "", label: t("anyDevice") }, ...props.list.devices.map((d) => ({ value: d, label: d }))]);
const finished = computed(() => props.list.items.some((i) => i.group === "done"));
const all = computed(() => props.list.matching.length > 0 && props.list.selected.length === props.list.matching.length);
</script>

<template>
  <div class="transfer-tools flex flex-col gap-3" data-testid="transfer-tools">
    <div class="flex flex-wrap items-end gap-2">
      <div class="min-w-48 flex-1"><Input v-model="list.view.query" type="search" size="sm" :label="t('search')" data-testid="list-search" /></div>
      <Button variant="ghost" size="sm" :aria-expanded="open" data-testid="list-filters" @click="open = !open">
        <SlidersHorizontal :size="14" :stroke-width="1.75" aria-hidden="true" />{{ on ? $t("transferList.filtersOn", { n: on }) : t("filters") }}
      </Button>
      <Button variant="ghost" size="sm" :aria-pressed="list.selecting" data-testid="list-select" @click="list.selecting = !list.selecting">{{ t(list.selecting ? "selectDone" : "select") }}</Button>
      <Button v-if="clearable && finished" variant="ghost" size="sm" :loading="busy === 'clear'" :disabled="!!busy" data-testid="list-clear" @click="emit('clear')">{{ t("clear") }}</Button>
    </div>
    <div v-if="open" class="flex flex-wrap gap-3" data-testid="list-filter-fields">
      <Select v-model="list.view.group" size="sm" :label="t('show')" :options="groups" data-testid="list-group" />
      <Select v-model="list.view.direction" size="sm" :label="t('directions')" :options="directions" data-testid="list-direction" />
      <Select v-if="list.devices.length > 1" v-model="list.view.device" size="sm" :label="t('device')" :options="devices" data-testid="list-device" />
      <Select v-model="list.view.order" size="sm" :label="t('sort')" :options="orders" data-testid="list-order" />
    </div>
    <div v-if="list.selecting" class="flex min-h-9 flex-wrap items-center gap-2 border-t border-line-soft pt-3" data-testid="list-selection">
      <Checkbox size="sm" :label="t('selectAll')" :checked="all" :indeterminate="!all && list.selected.length > 0" data-testid="list-all" @update:checked="list.selectAll" />
      <span class="text-sm text-muted" role="status">{{ $t("transferList.selected", { n: list.selected.length }) }}</span>
      <span class="ml-auto flex flex-wrap items-center gap-2">
        <slot name="actions" />
        <Button v-for="a in actions.filter((a) => a.ids.length)" :key="a.id" :variant="a.danger ? 'danger' : 'secondary'" size="sm" :loading="busy === `all:${a.id}`" :disabled="!!busy" :data-testid="`all-${a.id}`" @click="emit('act', a.id, a.ids)">
          {{ $t("transferList.action", { action: a.label, n: a.ids.length }) }}
        </Button>
      </span>
    </div>
    <p v-if="list.filtered" class="m-0 flex flex-wrap items-center gap-2 text-sm text-muted" role="status" data-testid="list-count">
      {{ $t("transferList.count", { n: list.matching.length, all: list.items.length }) }}
      <Button variant="ghost" size="sm" data-testid="list-reset" @click="list.reset()">{{ t("showAll") }}</Button>
    </p>
  </div>
</template>
