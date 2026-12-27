import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { sectionOf } from "@halyard/ui/app/utils/settings";
import { GROUPS, MOVED, shownGroups } from "../app/utils/sections";

const ids = GROUPS.flatMap((g) => g.sections.map((s) => s.id));
const listed = (caps: string[], open?: string) => shownGroups(caps, open).flatMap((g) => g.sections.map((s) => s.id));

describe("desktop settings sections", () => {
  it("lists a screen only when the core has it, and drops an empty group", () => {
    expect(listed([])).toEqual(["general", "appearance", "workspace", "updates", "receiving", "connections", "devices"]);
    expect(shownGroups([]).map((g) => g.id)).toEqual(["app", "transfers", "folders"]);
    expect(listed(["grants", "stats"])).toEqual([...listed([]), "grants", "stats"]);
  });

  it("leaves out on Android what needs a desktop", () => {
    const all = ["grants", "sync", "plugins", "stats"];
    const iPhone = shownGroups(all, undefined, false, true).flatMap((g) => g.sections.map((s) => s.id));
    expect(iPhone).not.toContain("general");
    expect(iPhone).not.toContain("background");
    expect(iPhone).not.toContain("lock");
    expect(iPhone).toContain("receiving");
    expect(shownGroups(all, undefined, true).flatMap((g) => g.sections.map((s) => s.id))).toEqual(["appearance", "workspace", "updates", "lock", "receiving", "background", "connections", "devices", "grants", "sync", "plugins", "stats"]);
  });

  it("keeps the open section listed, whatever the core has", () => {
    expect(listed([], "plugins")).toContain("plugins");
  });

  it("every section has its content on the page, and every link in lands on one", () => {
    const page = readFileSync(join(process.cwd(), "app/pages/settings.vue"), "utf8");
    for (const id of ids) expect(page).toContain(`<template #${id}>`);
    // 0.1.0's sections, and the tray's "Check for updates".
    for (const old of [...Object.keys(MOVED), "receiving", "workspace", "appearance", "updates"]) expect(sectionOf(`#${old}`, ids, MOVED)).toBeDefined();
    const tray = readFileSync(join(process.cwd(), "app/components/ShellDialogs.vue"), "utf8").match(/\/settings(#\w+)/)![1]!;
    expect(sectionOf(tray, ids, MOVED)).toBe("updates");
  });
});
