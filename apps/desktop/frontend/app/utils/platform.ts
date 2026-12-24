// Android runs this app in its system web view, on a phone: no window, tray,
// folder dialog or self-update. No other system the app runs on says so here.
import { Browser } from "@wailsio/runtime";

export const onAndroid = () => /\bAndroid\b/.test(navigator.userAgent);

/** Opens a web page in the browser. */
export function openURL(url: string) {
  // On Android the app hands every address but its own to the browser
  // (MainActivity.java); Wails' own call does nothing there.
  if (onAndroid()) window.location.href = url;
  else void Browser.OpenURL(url);
}
