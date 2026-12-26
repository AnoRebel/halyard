<script setup lang="ts">
// What one device can reach: the folders shared and synced with it, with a
// way to the page that changes them.
import { computed } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { FolderKey, FolderSync } from "@lucide/vue";
import type { GrantInfo, SyncInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";

const props = defineProps<{ peer: string; name: string; grants: readonly GrantInfo[] | null; syncs: readonly SyncInfo[] | null }>(); // null: the core doesn't offer it
const emit = defineEmits<{ manage: [section: "grants" | "sync"] }>();
const { $t } = useI18n();
const base = (root: string) => root.split(/[\\/]/).filter(Boolean).pop() ?? root;
const lists = computed(() =>
  [
    props.grants && {
      id: "grants" as const,
      icon: FolderKey,
      items: props.grants.filter((g) => g.peer === props.peer && !g.code && g.state === "active").map((g) => ({ id: g.id, name: g.name || base(g.root), root: g.root, note: String($t(g.write ? "desktop.devices.folders.write" : "desktop.devices.folders.read")) })),
    },
    props.syncs && {
      id: "sync" as const,
      icon: FolderSync,
      items: props.syncs
        .filter((p) => p.peer === props.peer)
        .map((p) => ({ id: p.id, name: base(p.root), root: p.root, note: p.enabled ? (p.skip?.length ? String($t("desktop.sync.choose.some", { n: p.skip.length })) : "") : String($t("desktop.devices.folders.off")) })),
    },
  ].filter((l) => !!l),
);
</script>

<template>
  <div v-if="lists.length" class="flex flex-col gap-2 border-l border-line pl-3" data-tour="device-folders">
    <section v-for="l in lists" :key="l.id" class="flex flex-col gap-1 text-xs" :aria-label="String($t(`desktop.devices.folders.${l.id}Label`, { name }))" :data-testid="`device-${l.id}`">
      <div class="flex items-center gap-2">
        <component :is="l.icon" :size="14" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
        <span class="font-medium">{{ $t(`desktop.devices.folders.${l.id}`) }}</span>
        <Button class="ml-auto" variant="ghost" size="sm" :aria-label="String($t(`desktop.devices.folders.${l.id}Manage`, { name }))" :data-testid="`device-${l.id}-manage`" @click="emit('manage', l.id)">
          {{ $t(l.items.length ? "desktop.devices.folders.manage" : "desktop.devices.folders.add") }}
        </Button>
      </div>
      <p v-if="!l.items.length" class="m-0 pl-6 text-muted">{{ $t("desktop.devices.folders.none") }}</p>
      <ul v-else class="m-0 flex list-none flex-col gap-1 p-0 pl-6">
        <li v-for="f in l.items" :key="f.id" class="flex flex-wrap gap-x-2">
          <span class="min-w-0 truncate" :title="f.root">{{ f.name }}</span>
          <span v-if="f.note" class="text-muted">{{ f.note }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>
