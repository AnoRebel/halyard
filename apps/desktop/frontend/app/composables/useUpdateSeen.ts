// The newest version whose changes the user has been shown, so its notice
// opens by itself only once.
import { useCheckedStorage } from "@halyard/ui/app/utils/stored";
import * as v from "valibot";

export const useUpdateSeen = () => useCheckedStorage("halyard.update-seen", v.string(), "");
