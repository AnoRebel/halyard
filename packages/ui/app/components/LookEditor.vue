<script setup lang="ts">
// Edit a custom look (or view a built-in, read-only): colour roles for light
// and dark, corner radius, type face; previewed live in both modes and held
// to Crystal Neuo's gates (below AA blocks saving; AAA misses are notes).
import { Alert, Button, Collapsible, Input, Modal, Select, Slider } from "@crystal-neuo/vue";
import { MATERIALS } from "@crystal-neuo/tokens/runtime";
import { computed, getCurrentInstance, onBeforeUnmount, ref, toRaw, watch } from "vue";
import { FONTS, ROLES, compile, type CustomLook, type Role } from "../utils/custom-looks";

const props = defineProps<{ draft: Omit<CustomLook, "css">; readonly?: boolean }>();
const open = defineModel<boolean>("open", { default: false });
const emit = defineEmits<{ save: [look: CustomLook]; duplicate: [] }>();
const proxy = getCurrentInstance()!.proxy!;
const t = (key: string, params?: Record<string, string>) => String(proxy.$t(key, params));

const look = ref(structuredClone(toRaw(props.draft)));
watch(() => props.draft, (d) => (look.value = structuredClone(toRaw(d))));

// The base material's own values, shown where the look doesn't override them.
type Tokens = { roles: Record<string, { extends?: string; light: Record<string, string>; dark: Record<string, string> }>; semantic: { radius: Record<string, { value: Record<string, string> }> } };
const tokens = ref<Tokens | null>(null);
void import("@crystal-neuo/tokens/tokens.json").then((m) => (tokens.value = (m.default ?? m) as unknown as Tokens));
const baseRole = (scheme: "light" | "dark", role: Role) => {
  const r = tokens.value?.roles[look.value.base];
  return (r?.[scheme]?.[role] ?? (r?.extends ? tokens.value?.roles[r.extends]?.[scheme]?.[role] : undefined) ?? "#000000").slice(0, 7);
};
const baseRadius = computed(() => Number(/(\d+(?:\.\d+)?)px/.exec(tokens.value?.semantic.radius["radius-md"]?.value[look.value.base] ?? "")?.[1] ?? 12));
const color = (scheme: "light" | "dark", role: Role) => look.value[scheme][role] ?? baseRole(scheme, role);
const setColor = (scheme: "light" | "dark", role: Role, v: string) => (look.value[scheme][role] = v);

const css = ref("");
const errors = ref<string[]>([]);
const warnings = ref<string[]>([]);
const checking = ref(false);
let timer: ReturnType<typeof setTimeout> | undefined;
watch(
  look,
  () => {
    checking.value = true;
    clearTimeout(timer);
    timer = setTimeout(async () => {
      try {
        const c = await compile(look.value);
        [css.value, errors.value, warnings.value] = [c.css, [], c.warnings];
      } catch (e) {
        errors.value = (e as { errors?: string[] }).errors ?? [String(e)];
      }
      checking.value = false;
    }, 150);
  },
  { deep: true, immediate: true },
);

// The preview's stylesheet: the last version that passed.
const style = document.createElement("style");
document.head.appendChild(style);
watch(css, (c) => (style.textContent = c), { immediate: true });
onBeforeUnmount(() => style.remove());

const fontOptions = computed(() => [{ value: "", label: t("appearance.editor.fontBase") }, ...Object.keys(FONTS).map((f) => ({ value: f, label: t(`appearance.font.${f}`) }))]);
const font = computed({ get: () => look.value.font ?? "", set: (v: string) => (look.value.font = (v || undefined) as CustomLook["font"]) });
const radius = computed({ get: () => look.value.radius ?? baseRadius.value, set: (v: number) => (look.value.radius = v) });
const canSave = computed(() => !props.readonly && !checking.value && !errors.value.length && look.value.label.trim() !== "");
function save() {
  if (canSave.value) emit("save", { ...look.value, label: look.value.label.trim(), css: css.value });
}
</script>

<template>
  <Modal v-model:open="open" :title="readonly ? draft.label : t('appearance.editor.title')" size="lg" data-testid="look-editor">
    <div class="flex max-h-[75dvh] flex-col gap-4 overflow-y-auto">
      <div class="flex flex-wrap gap-3">
        <Input v-model="look.label" class="flex-1" :label="t('appearance.editor.name')" :disabled="readonly" data-testid="look-name" />
        <Select v-model="look.base" :label="t('appearance.editor.base')" :options="MATERIALS.map((m) => ({ value: m, label: m[0]!.toUpperCase() + m.slice(1) }))" :disabled="readonly" data-testid="look-base" />
      </div>
      <div class="grid grid-cols-2 gap-3" aria-hidden="true">
        <div v-for="scheme in ['light', 'dark'] as const" :key="scheme" :data-material="look.id" :data-theme="scheme" class="flex flex-col gap-2 rounded-lg border border-line bg-canvas p-3 text-fg" :data-testid="`look-preview-${scheme}`">
          <span class="font-semibold">{{ t(`appearance.mode.${scheme}`) }}</span>
          <span class="text-sm text-muted">{{ t("appearance.editor.sample") }}</span>
          <span class="cn-button cn-button--primary cn-button--size-sm self-start">{{ t("appearance.editor.button") }}</span>
        </div>
      </div>
      <fieldset v-for="scheme in ['light', 'dark'] as const" :key="scheme" class="flex flex-col gap-2">
        <legend class="font-semibold">{{ t("appearance.editor.colours", { mode: t(`appearance.mode.${scheme}`) }) }}</legend>
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
          <label v-for="role in ROLES" :key="role" class="flex items-center gap-2 text-sm">
            <input type="color" :value="color(scheme, role)" :disabled="readonly" :data-testid="`look-${scheme}-${role}`" @input="setColor(scheme, role, ($event.target as HTMLInputElement).value)" >
            {{ t(`appearance.role.${role}`) }}
          </label>
        </div>
      </fieldset>
      <div class="flex flex-wrap items-end gap-4">
        <Slider v-model="radius" class="min-w-48 flex-1" :min="0" :max="32" :step="1" :label="t('appearance.editor.radius')" :value-text="`${radius}px`" :disabled="readonly" data-testid="look-radius" />
        <Select v-model="font" :label="t('appearance.editor.font')" :options="fontOptions" :disabled="readonly" data-testid="look-font" />
      </div>
      <Alert v-if="errors.length" variant="danger" live :title="t('appearance.editor.errors')" data-testid="look-errors">
        <ul class="list-disc pl-5 text-sm">
          <li v-for="e in errors" :key="e">{{ e }}</li>
        </ul>
      </Alert>
      <Collapsible v-if="warnings.length" :label="t('appearance.editor.warnings', { n: String(warnings.length) })">
        <ul class="list-disc pl-5 text-sm">
          <li v-for="w in warnings" :key="w">{{ w }}</li>
        </ul>
      </Collapsible>
    </div>
    <div class="mt-4 flex flex-wrap justify-end gap-3">
      <Button variant="secondary" @click="open = false">{{ readonly ? t("appearance.close") : t("appearance.cancel") }}</Button>
      <Button v-if="readonly" variant="primary" data-testid="look-duplicate" @click="emit('duplicate')">{{ t("appearance.duplicate") }}</Button>
      <Button v-else variant="primary" :disabled="!canSave" data-testid="look-save" @click="save">{{ t("appearance.save") }}</Button>
    </div>
  </Modal>
</template>
