<script setup lang="ts">
// One panel of the workspace: a header to drag it by (and a handle button for
// the keyboard), its menu, its content, and a corner to resize it.
import ErrorBoundary from "./ErrorBoundary.vue";
import { computed, useId } from "vue";
import { useI18n } from "#imports";
import { Menu } from "@crystal-neuo/vue";
import { Ellipsis, GripVertical } from "@lucide/vue";
import type { PanelDef } from "../composables/useWorkspace";

const props = defineProps<{
  panel: PanelDef;
  picked?: boolean; // picked up by the keyboard
  dragging?: boolean; // following the pointer
  narrow?: boolean; // one column: no dragging, Move up/down instead
  first?: boolean;
  last?: boolean;
  solo?: boolean; // shown full size: no handle, no menu (Back returns)
}>();
const emit = defineEmits<{
  move: [e: PointerEvent];
  resize: [e: PointerEvent];
  key: [e: KeyboardEvent];
  hide: [];
  full: [];
  step: [by: -1 | 1];
}>();

const { $t } = useI18n();
const titleId = useId();
const items = computed(() => [
  { label: String($t("workspace.full")), onSelect: () => emit("full") },
  ...(props.narrow
    ? [
        { label: String($t("workspace.up")), disabled: props.first, onSelect: () => emit("step", -1) },
        { label: String($t("workspace.down")), disabled: props.last, onSelect: () => emit("step", 1) },
      ]
    : []),
  { separator: true as const },
  { label: String($t("workspace.hide")), onSelect: () => emit("hide") },
]);

// Dragging starts from the header, but not from its buttons.
function fromHeader(e: PointerEvent) {
  if (props.narrow || e.button !== 0 || (e.target as HTMLElement).closest("button, a, input, [role=menu]")) return;
  emit("move", e);
}
</script>

<template>
  <article
    class="ws-panel flex flex-col overflow-hidden rounded-lg border border-line-soft bg-surface"
    :class="{ 'is-lifted': picked || dragging }"
    :aria-labelledby="titleId"
    :data-panel="panel.id"
  >
    <!-- On touch screens the menu button is 44px high: the header grows with it. -->
    <header class="flex min-h-11 shrink-0 items-center pointer-coarse:py-1 gap-2 border-b border-line-soft pr-1 pl-1.5" :class="{ 'cursor-grab touch-none': !narrow, 'cursor-grabbing': dragging }" @pointerdown="fromHeader">
      <button
        v-if="!narrow"
        type="button"
        class="ws-handle grid size-8 cursor-grab place-items-center rounded-md text-muted active:cursor-grabbing"
        :aria-label="String($t('workspace.move', { panel: panel.title }))"
        :aria-pressed="picked"
        :aria-describedby="`${titleId}-help`"
        data-testid="panel-handle"
        @pointerdown.stop="(e) => emit('move', e)"
        @keydown="(e) => emit('key', e)"
      >
        <GripVertical :size="16" :stroke-width="1.75" aria-hidden="true" />
      </button>
      <component :is="panel.icon" :size="16" :stroke-width="1.75" class="ml-1 text-muted" aria-hidden="true" />
      <h2 :id="titleId" class="m-0 min-w-0 flex-1 truncate text-[0.9375rem] font-semibold tracking-normal">{{ panel.title }}</h2>
      <span :id="`${titleId}-help`" class="sr-only">{{ $t("workspace.keys") }}</span>
      <Menu v-if="!solo" :items="items" trigger-variant="ghost" class="ws-menu" data-testid="panel-menu">
        <template #trigger>
          <Ellipsis :size="16" :stroke-width="1.75" aria-hidden="true" /><span class="sr-only">{{ $t("workspace.panelMenu", { panel: panel.title }) }}</span>
        </template>
      </Menu>
    </header>
    <div class="min-h-0 flex-1 overflow-auto p-4">
      <ErrorBoundary :where="panel.title"><component :is="panel.component" /></ErrorBoundary>
    </div>
    <div v-if="!narrow" class="ws-resize" aria-hidden="true" data-testid="panel-resize" @pointerdown.stop="(e) => emit('resize', e)" />
  </article>
</template>

<style scoped>
.ws-panel {
  position: relative;
  transition: box-shadow var(--motion-duration-base) var(--motion-easing-standard);
}
.ws-panel.is-lifted {
  box-shadow: var(--shadow-lg, 0 12px 32px rgb(0 0 0 / 0.18));
}
.ws-handle:hover,
.ws-handle[aria-pressed="true"] {
  color: var(--color-fg);
  background: color-mix(in oklab, var(--color-fg) 8%, transparent);
}
.ws-menu :deep(.cn-button) {
  padding-inline: 0.5rem;
  color: var(--color-muted);
}
.ws-handle:focus-visible {
  outline: 2px solid var(--color-sail);
  outline-offset: 1px;
}
/* A 24px target (WCAG 2.5.8) around an 18px mark; keyboard users resize with
   Shift and the arrow keys on the handle. */
.ws-resize {
  position: absolute;
  right: 0;
  bottom: 0;
  width: 24px;
  height: 24px;
  cursor: nwse-resize;
  touch-action: none;
  background: linear-gradient(135deg, transparent 55%, color-mix(in oklab, var(--color-muted) 55%, transparent) 55% 62%, transparent 62% 72%, color-mix(in oklab, var(--color-muted) 55%, transparent) 72% 79%, transparent 79%) right bottom / 18px 18px no-repeat;
  opacity: 0;
  transition: opacity var(--motion-duration-fast) var(--motion-easing-standard);
}
.ws-panel:hover .ws-resize,
.ws-panel:focus-within .ws-resize,
.ws-panel.is-lifted .ws-resize {
  opacity: 1;
}
@media (prefers-reduced-motion: reduce) {
  .ws-panel,
  .ws-resize {
    transition: none;
  }
}
</style>
