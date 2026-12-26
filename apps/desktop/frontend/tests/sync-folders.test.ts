import { describe, expect, it } from "vitest";
import { setSynced, stateOf, visible } from "../app/utils/sync-folders";

const folders = ["A", "A/B", "A/B/C", "A/B/C/In", "A/B/D", "A/E", "AB", "Z"].map((path) => ({ path, files: 1, bytes: 1, here: true }));
const set = (path: string, on: boolean, skip: string[]) => setSynced(path, on, skip, folders).sort();

describe("choosing folders", () => {
  it("leaves out a folder with everything inside it, by whole names", () => {
    const skip = set("A", false, ["A/B/C", "Z"]);
    expect(skip).toEqual(["A", "Z"]);
    expect([stateOf("A/B/C", skip), stateOf("AB", skip)]).toEqual(["off", "on"]);
    expect(set("A/B", false, ["A"])).toEqual(["A"]); // already
  });

  it("brings back one folder without the others around it", () => {
    const skip = set("A/B/C", true, ["A", "Z"]);
    expect(skip).toEqual(["A/B/D", "A/E", "Z"]);
    expect([stateOf("A", skip), stateOf("A/B/C", skip), stateOf("A/B/C/In", skip)]).toEqual(["some", "on", "on"]);
    expect(set("A", true, skip)).toEqual(["Z"]);
  });

  it("shows what is in unfolded folders only", () => {
    expect(visible(folders, new Set()).map((f) => f.path)).toEqual(["A", "AB", "Z"]);
    expect(visible(folders, new Set(["A", "A/B/C"])).map((f) => [f.name, f.depth, f.parent])).toEqual([["A", 0, true], ["B", 1, true], ["E", 1, false], ["AB", 0, false], ["Z", 0, false]]);
  });
});
