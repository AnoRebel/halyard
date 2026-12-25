// For HalyardActivity.java, which asks the page first when Back is pressed.
import { goBack } from "../utils/back";

export default defineNuxtPlugin(() => {
  (window as unknown as { halyardBack: () => boolean }).halyardBack = () => goBack();
});
