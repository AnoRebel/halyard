<script setup lang="ts">
// A name with a pencil: the pencil turns it into a field. Enter or leaving
// the field keeps the new name, Escape the old one. check says what is wrong
// with a name (""): the field stays open then, and its form can't be sent.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { nextTick, ref, useTemplateRef } from "vue";
import { useI18n } from "#imports";
import { Input } from "@crystal-neuo/vue";
import { Pencil } from "@lucide/vue";

const props = defineProps<{ name: string; disabled?: boolean; check?: (name: string) => string }>();
const emit = defineEmits<{ rename: [name: string] }>();
const { $t } = useI18n();
const editing = ref(false);
const draft = ref("");
const problem = ref("");
const root = useTemplateRef<HTMLElement>("root");
const field = () => root.value?.querySelector("input");

async function edit() {
  draft.value = props.name;
  problem.value = "";
  editing.value = true;
  await nextTick();
  const dot = props.name.lastIndexOf(".");
  field()?.focus();
  field()?.setSelectionRange(0, dot > 0 ? dot : props.name.length); // not the ending: it says what opens the file
}
async function close(focus: boolean) {
  editing.value = false;
  if (!focus) return;
  await nextTick();
  root.value?.querySelector<HTMLElement>("[data-testid=rename]")?.focus();
}
function type(v: string) {
  draft.value = v;
  problem.value = "";
  field()?.setCustomValidity("");
}
function keep(focus: boolean) {
  if (!editing.value) return;
  const name = draft.value.trim();
  problem.value = name === props.name ? "" : (props.check?.(name) ?? "");
  field()?.setCustomValidity(problem.value);
  if (problem.value) return;
  if (name !== props.name) emit("rename", name);
  void close(focus);
}
function key(e: KeyboardEvent) {
  if (e.isComposing || (e.key !== "Enter" && e.key !== "Escape")) return;
  e.preventDefault(); // neither sends the form nor closes the window it is in
  e.stopPropagation();
  if (e.key === "Enter") keep(true);
  else void close(true);
}
</script>

<template>
  <div ref="root" class="flex min-w-0 flex-1 items-center gap-1">
    <div v-if="editing" class="min-w-0 flex-1 py-1" @keydown="key" @focusout="keep(false)">
      <Input size="sm" autocomplete="off" :aria-label="String($t('rename.field', { name }))" :model-value="draft" :error="problem || undefined" data-testid="rename-field" @update:model-value="type" />
    </div>
    <template v-else>
      <slot />
      <button v-if="!disabled" type="button" class="rename-pencil grid size-7 shrink-0 cursor-pointer place-items-center rounded-md text-muted" :aria-label="String($t('rename.button', { name }))" :title="String($t('rename.button', { name }))" data-testid="rename" @click="edit">
        <Pencil :size="14" :stroke-width="1.75" aria-hidden="true" />
      </button>
    </template>
  </div>
</template>

<style scoped>
.rename-pencil { transition: color var(--motion-duration-fast, 150ms); }
.rename-pencil:hover { color: var(--content-primary); }
.rename-pencil:focus-visible { outline: 2px solid var(--accent-primary-base); outline-offset: 1px; }
@media (pointer: coarse) { .rename-pencil { width: 2.75rem; height: 2.75rem; } }
@media (prefers-reduced-motion: reduce) { .rename-pencil { transition: none; } }
</style>
