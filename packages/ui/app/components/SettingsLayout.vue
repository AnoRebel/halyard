<script setup lang="ts">
// The Settings page of both apps: a grouped list of sections beside the one
// that is open (a drop-down where there's no room). The open section is the
// address's #hash, so links, Back and reload keep it. Each section is the
// slot named by its id.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed } from "vue";
import { useI18n } from "#imports";
import { Select } from "@crystal-neuo/vue";
import type { SettingsGroup } from "../utils/settings";
import ErrorBoundary from "./ErrorBoundary.vue";

const props = defineProps<{ groups: SettingsGroup[] }>();
const section = defineModel<string>("section", { required: true });
const { $t } = useI18n();
const items = computed(() => props.groups.flatMap((g) => g.items));
const open = computed(() => items.value.find((i) => i.id === section.value) ?? items.value[0]!);
</script>

<template>
  <div class="grid gap-6 md:grid-cols-[13rem_minmax(0,1fr)] md:gap-10" data-testid="settings-layout">
    <!-- The wrapper hides it: Select's own display rule outranks a utility class. -->
    <div class="md:hidden">
      <Select
        :model-value="open.id"
        :label="String($t('settings.section'))"
        :options="items.map((i) => ({ value: i.id, label: i.label }))"
        data-testid="settings-pick"
        @update:model-value="(id: string) => (section = id)"
      />
    </div>
    <nav class="hidden self-start md:sticky md:top-6 md:flex md:flex-col md:gap-5" :aria-label="String($t('settings.title'))" data-tour="settings-nav">
      <div v-for="g in groups" :key="g.label" class="flex flex-col gap-1">
        <p :id="`settings-group-${g.id}`" class="m-0 px-3 text-sm text-muted">{{ g.label }}</p>
        <ul class="m-0 flex list-none flex-col gap-0.5 p-0" :aria-labelledby="`settings-group-${g.id}`">
          <li v-for="i in g.items" :key="i.id">
            <a
              :href="`#${i.id}`"
              :aria-current="i.id === open.id ? 'page' : undefined"
              class="flex min-h-9 items-center gap-2.5 rounded-md border-l-2 border-transparent px-3 text-fg no-underline transition-colors duration-150 hover:bg-surface aria-[current]:border-sail aria-[current]:bg-surface aria-[current]:font-semibold motion-reduce:transition-none"
              :data-testid="`settings-${i.id}`"
              @click.prevent="section = i.id"
            >
              <component :is="i.icon" :size="16" :stroke-width="1.75" aria-hidden="true" class="shrink-0" />{{ i.label }}
            </a>
          </li>
        </ul>
      </div>
    </nav>
    <!-- The scroll margin is taller than what's above, so opening a section goes to the page's top. -->
    <section :id="open.id" :key="open.id" class="flex min-w-0 scroll-mt-64 flex-col gap-5" :aria-label="open.label" data-testid="settings-section">
      <h2 class="m-0 text-xl font-semibold">{{ open.label }}</h2>
      <ErrorBoundary :where="open.label">
        <slot :name="open.id" />
      </ErrorBoundary>
    </section>
  </div>
</template>
