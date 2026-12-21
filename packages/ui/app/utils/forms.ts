// TanStack Form + Valibot (Standard Schema, no adapter): helpers shared by
// every form. Crystal Neuo inputs show `error` under the field and link it
// with aria-describedby, so a field only needs its first message.

/** The message to show under a field: its first error once it was touched (submitting touches every field). */
export function fieldError(meta: { errors: readonly unknown[]; isTouched: boolean }): string | undefined {
  if (!meta.isTouched) return undefined;
  // A schema validator yields an array of issues per validator; a function yields a string.
  const first = meta.errors.flat().find((e) => e != null && e !== false && e !== "");
  if (first == null) return undefined;
  return typeof first === "string" ? first : String((first as { message?: unknown }).message ?? first);
}

/** Submits form on a native submit (Enter or the submit button) without reloading. */
export const submitWith = (form: { handleSubmit: () => unknown }) => (e: Event) => {
  e.preventDefault();
  void form.handleSubmit();
};
