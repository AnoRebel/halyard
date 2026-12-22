import * as v from "valibot";

const BuildInfo = v.looseObject({ version: v.pipe(v.string(), v.minLength(1)) });

/** Reads a build.json (this build's precached one, or a new build's with a query). */
export async function fetchBuildVersion(query = ""): Promise<string> {
  const r = await fetch("/build.json" + query);
  return v.parse(BuildInfo, await r.json()).version;
}

let loading: Promise<string> | null = null;
/** This build's version, once; "?" when build.json can't be read. */
export const loadBuildVersion = () => (loading ??= fetchBuildVersion().catch(() => "?"));

/** This build's version as state: "" until it has loaded. */
export function useBuildVersion() {
  const ver = useState("build-version", () => "");
  onMounted(async () => {
    if (!ver.value) ver.value = await loadBuildVersion();
  });
  return ver;
}
