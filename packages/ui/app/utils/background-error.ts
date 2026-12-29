import { shallowRef } from "vue";

// The first failure not shown in place: BackgroundErrors shows it in the
// corner until dismissed.
export const backgroundError = shallowRef<unknown>(null);
