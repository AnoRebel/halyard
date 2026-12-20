/** This build's version, from its (precached) build.json. */
export function useBuildVersion() {
  const v = useState("build-version", () => "");
  onMounted(async () => {
    if (!v.value) v.value = (await fetch("/build.json").then((r) => r.json()).catch(() => ({ version: "?" }))).version;
  });
  return v;
}
