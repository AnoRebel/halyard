// Every locale has exactly the keys of the English one.
export type Messages = { [k: string]: string | Messages };

/** Dotted keys in base that other lacks (or has with another shape). */
export function missingKeys(base: Messages, other: Messages, prefix = ""): string[] {
  return Object.entries(base).flatMap(([k, v]) => {
    const o = other[k];
    const key = prefix + k;
    if (typeof v === "string") return typeof o === "string" ? [] : [key];
    return o && typeof o === "object" ? missingKeys(v, o, key + ".") : [key];
  });
}
