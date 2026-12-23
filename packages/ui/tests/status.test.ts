import { describe, expect, it } from "vitest";
import { useRouteName } from "../app/composables/useRouteName";
import { statusItems } from "../app/utils/status";

describe("route names", () => {
  it("translates a known route and keeps an unknown one as it is", () => {
    const name = useRouteName();
    expect(name("lan")).toBe("route.lan");
    expect(name("carrier-pigeon")).toBe("carrier-pigeon");
    expect(name(undefined)).toBe("");
  });

  it("names every route the engine reports, including hole-punched (quic), drops and plugins", async () => {
    const { route } = (await import("../locales/en.json")).default as { route: Record<string, string> };
    for (const r of ["lan", "tailscale", "netbird", "manual", "punched", "quic", "relay", "webrtc", "http", "loopback", "drop", "plugin"]) expect(route[r], r).toBeTruthy();
  });
});

describe("status strip", () => {
  const t = (k: string) => k;
  it("sums what is moving: routes once each, total speed, the longest time left", () => {
    const items = statusItems(t, (r) => r.toUpperCase(), "Local engine", [
      { routes: ["lan", "relay"], bytesPerSecond: 1000, etaSeconds: 30 },
      { routes: ["lan"], bytesPerSecond: 500, etaSeconds: 90 },
    ]);
    const v = Object.fromEntries(items.map((i) => [i.key, i.value]));
    expect(v).toEqual({ connection: "Local engine", running: "2", routes: "LAN, RELAY", speed: "1.5 KB/s", left: "1:30" });
  });
  it("says nothing is moving", () => {
    const v = Object.fromEntries(statusItems(t, (r) => r, "", []).map((i) => [i.key, i.value]));
    expect(v).toEqual({ connection: "workspace.status.none", running: "workspace.status.idle", routes: "workspace.status.none", speed: "workspace.status.none", left: "workspace.status.none" });
  });
});
