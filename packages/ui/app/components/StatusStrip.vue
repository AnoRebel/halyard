<script setup lang="ts">
// One line of facts about what is happening now: how this app is connected,
// what is moving, by which routes, how fast and for how long.
import { useI18n } from "#imports";

defineProps<{ items: { key: string; label: string; value: string }[] }>();
const { $t } = useI18n();
</script>

<template>
  <section class="rounded-lg border border-line-soft bg-surface px-4 py-3" :aria-label="String($t('workspace.status.label'))" data-testid="status-strip">
    <dl class="m-0 flex flex-wrap gap-x-8 gap-y-2 text-sm">
      <div v-for="i in items" :key="i.key" class="flex min-w-0 flex-col" :data-testid="`status-${i.key}`">
        <dt class="text-xs text-muted">{{ i.label }}</dt>
        <dd class="m-0 truncate font-medium tabular-nums">{{ i.value }}</dd>
      </div>
    </dl>
  </section>
</template>
