// The keys of a keyboard event as the shell takes them ("Ctrl+Alt+S"), or ""
// while they can't be a shortcut: only modifiers yet, a key that can't be
// used, or plain typing. The key's place counts, not what Alt makes of it.
export function shortcutOf(e: Pick<KeyboardEvent, "code" | "ctrlKey" | "altKey" | "shiftKey" | "metaKey">, mac: boolean): string {
  const key = /^(?:Key([A-Z])|Digit(\d)|(F(?:[1-9]|1[0-2])))$/.exec(e.code);
  if (!key || !(e.ctrlKey || e.altKey || e.metaKey)) return "";
  const mods = [e.ctrlKey && "Ctrl", e.altKey && (mac ? "Option" : "Alt"), e.shiftKey && "Shift", e.metaKey && (mac ? "Cmd" : "Super")];
  return [...mods, key[1] ?? key[2] ?? key[3]].filter(Boolean).join("+");
}
