// What a problem report needs from the app around it: which app, its
// version, and how to open the issue link (the desktop app opens the system
// browser). Each app provides it once, at its root.
import { inject, ref, type InjectionKey, type Ref } from "vue";

export interface ReportContext {
  app: "web" | "desktop";
  version: Ref<string>;
  open: (url: string) => void;
}

export const reportKey: InjectionKey<ReportContext> = Symbol("report");

export function useReport(): ReportContext {
  return inject(reportKey, { app: "web", version: ref(""), open: (url) => window.open(url, "_blank", "noopener") });
}
