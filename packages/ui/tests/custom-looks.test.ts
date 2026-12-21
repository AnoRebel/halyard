import { beforeEach, describe, expect, it } from "vitest";
import { PREPAINT, deleteLook, readAppearance, saveLook, setLook } from "../app/utils/appearance";
import { adoptLook, compile, customLooks, duplicate, exportLook, importLook, type CustomLook } from "../app/utils/custom-looks";
import { onLookChange, quietly } from "../app/utils/appearance";
import { BRANDS } from "../app/utils/looks";

const html = document.documentElement;
beforeEach(() => {
  localStorage.clear();
  for (const k of Object.keys(html.dataset)) delete html.dataset[k];
  document.getElementById("halyard-look")?.remove();
});

async function make(from: string, label: string, change: (l: Omit<CustomLook, "css">) => void = () => {}): Promise<CustomLook> {
  const d = duplicate(from, label);
  change(d);
  return { ...d, css: (await compile(d)).css };
}

describe("custom looks", () => {
  it("duplicating Kelp copies its overrides; editing the copy leaves Kelp unchanged", async () => {
    const kelp = structuredClone(BRANDS.find((b) => b.name === "kelp")!);
    const look = await make("kelp", "My kelp", (d) => {
      d.light.accent = "#14532D";
      d.radius = 4;
    });
    expect(look).toMatchObject({ base: "folio", label: "My kelp", radius: 4 });
    expect(look.light.accent).toBe("#14532D");
    expect(look.css).toContain(`[data-material="${look.id}"]`);
    expect(look.css).toContain("calc(4px * var(--platform-radius-scale))");
    expect(BRANDS.find((b) => b.name === "kelp")).toEqual(kelp);
  });

  it("is saved, applied with its stylesheet, restored before first paint, and deleting it while active switches to the default look", async () => {
    const look = await make("harbor", "Mine");
    saveLook(look);
    setLook(look.id);
    expect(html.dataset.material).toBe(look.id);
    expect(document.getElementById("halyard-look")!.textContent).toBe(look.css);
    expect(readAppearance().look).toBe(look.id);

    document.getElementById("halyard-look")!.remove();
    delete html.dataset.material;
    new Function(PREPAINT)();
    expect(html.dataset.material).toBe(look.id);
    expect(document.getElementById("halyard-look")!.textContent).toBe(look.css);

    deleteLook(look.id);
    expect(customLooks()).toEqual([]);
    expect(readAppearance().look).toBe("halyard");
    expect(html.dataset.material).toBe("halyard");
    expect(document.getElementById("halyard-look")).toBeNull();
  });

  it("below AA cannot be compiled: the error names the pair and its ratio", async () => {
    const d = duplicate("refraction", "Grey");
    d.light.ink = "#C8C8C8"; // on Refraction's near-white canvas
    const err = await compile(d).catch((e) => e);
    expect(err.name).toBe("BrandError");
    expect(err.errors.join("\n")).toMatch(/--content-primary on --surface-app[\w-]*: \d+(\.\d+)?:1/);
  });
});

describe("import and export", () => {
  it("round-trips every value", async () => {
    const look = await make("ember", "Warm", (d) => {
      d.dark.canvas = "#1A1010";
      d.font = "serif";
      d.radius = 8;
    });
    const back = await importLook(exportLook(look), []);
    const { id: _a, css: _b, ...want } = look;
    const { id: _c, css: _d, ...got } = back;
    expect(got).toEqual(want);
    expect(back.css.replaceAll(back.id, "X")).toBe(look.css.replaceAll(look.id, "X"));
  });

  it("drops unknown keys and renames on a name clash", async () => {
    const look = await make("harbor", "Sea");
    const file = JSON.parse(exportLook(look));
    file.light.sparkle = "#FFFFFF";
    file.extra = true;
    const got = await importLook(JSON.stringify(file), [look]);
    expect(got.label).toBe("Sea (2)");
    expect(got.light).not.toHaveProperty("sparkle");
  });

  const bad = async (change: (f: Record<string, unknown>) => void) => {
    const file = JSON.parse(exportLook(await make("harbor", "X")));
    change(file);
    return importLook(JSON.stringify(file), []).then(
      () => "accepted",
      (e) => String(e.message),
    );
  };
  it("refuses an invalid colour, naming the field", async () => {
    expect(await bad((f) => ((f.light as Record<string, string>).accent = "blue"))).toMatch(/^light\.accent: /);
  });
  it("refuses CSS smuggled in a value", async () => {
    expect(await bad((f) => ((f.dark as Record<string, string>).canvas = "#000000;} body{background:url(//x)"))).toMatch(/^dark\.canvas: /);
    expect(await bad((f) => (f.font = "x;} *{color:red"))).toMatch(/^font: /);
    expect(await bad((f) => (f.radius = "1px;}"))).toMatch(/^radius: /);
  });
  it("refuses another version, a missing or long name, and what isn't a look", async () => {
    expect(await bad((f) => (f.version = 2))).toBe("version: 2 is not supported");
    expect(await bad((f) => (f.label = "   "))).toBe("label: missing or too long");
    expect(await bad((f) => (f.label = "x".repeat(61)))).toBe("label: missing or too long");
    expect(await bad((f) => (f.radius = 41))).toBe("radius: must be 0 to 40");
    expect(await bad((f) => (f.light = "#000000"))).toMatch(/^light: (?!missing)/);
    expect(await bad((f) => delete f.base)).toBe("base: missing");
    for (const text of ["[]", "null", "7", '"look"']) await expect(importLook(text, [])).rejects.toThrow("format: not a Halyard look");
    await expect(importLook("{", [])).rejects.toThrow("not JSON");
  });
  it("trims the name and fills missing schemes", async () => {
    const file = JSON.parse(exportLook(await make("harbor", "X")));
    file.label = "  Sea  ";
    delete file.dark;
    const got = await importLook(JSON.stringify(file), []);
    expect(got.label).toBe("Sea");
    expect(got.dark).toEqual({});
  });
  it("refuses an unknown material, another format, and a look below AA", async () => {
    expect(await bad((f) => (f.base = "glass"))).toMatch(/^base: /);
    expect(await bad((f) => (f.format = "other"))).toMatch(/^format: /);
    expect(await bad((f) => ((f.light as Record<string, string>).ink = "#EEEEEE"))).toMatch(/^contrast: /);
  });
});

describe("synced looks", () => {
  it("adopts another device's look under its own ID, checked like an import", async () => {
    const look = await make("harbor", "Tide");
    const got = await adoptLook(look.id, JSON.parse(exportLook(look)));
    expect(got.id).toBe(look.id);
    expect(got.css).toBe(look.css);
    const evil = JSON.parse(exportLook(look));
    evil.dark.canvas = "#000000;} body{background:url(//x)";
    await expect(adoptLook(look.id, evil)).rejects.toThrow(/^dark\.canvas: /);
    await expect(adoptLook("../x", JSON.parse(exportLook(look)))).rejects.toThrow(/^id: /);
  });

  it("tells listeners about the user's changes, not quiet ones", async () => {
    const seen: string[] = [];
    const off = onLookChange((c) => seen.push(c.kind === "save" ? `save ${c.look.label}` : `${c.kind} ${c.id}`));
    const look = await make("harbor", "Tide");
    saveLook(look);
    setLook(look.id);
    quietly(() => saveLook({ ...look, label: "From the laptop" }));
    deleteLook(look.id);
    off();
    setLook("kelp");
    expect(seen).toEqual([`save Tide`, `active ${look.id}`, `delete ${look.id}`, "active halyard"]);
  });
});

describe("stored looks", () => {
  it("leaves out a damaged entry and keeps the rest; a damaged list reads as none", () => {
    const good = { id: "custom-ok1", label: "Mine", base: "refraction", light: {}, dark: {}, css: "x" };
    localStorage.setItem("halyard.looks", JSON.stringify([good, { id: "custom-bad", css: 3 }, { id: "nope", label: "x", base: "refraction", light: {}, dark: {}, css: "" }, null]));
    expect(customLooks().map((l) => l.id)).toEqual(["custom-ok1"]);
    localStorage.setItem("halyard.looks", "{not json");
    expect(customLooks()).toEqual([]);
    localStorage.setItem("halyard.looks", '{"id":"custom-a"}');
    expect(customLooks()).toEqual([]);
  });
});
