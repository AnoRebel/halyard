// On a phone the app runs in the system's web view: no window, tray or place
// for dropped files. Only phones and tablets say so here.
import { Browser } from "@wailsio/runtime";

export const onAndroid = () => /\bAndroid\b/.test(navigator.userAgent);
/** iPhone and iPad. An iPad says it is a Mac, but no Mac has a touch screen. */
export const onIOS = () => /\biP(hone|ad|od)\b/.test(navigator.userAgent) || (/\bMacintosh\b/.test(navigator.userAgent) && navigator.maxTouchPoints > 1);
export const onPhone = () => onAndroid() || onIOS();

/** Opens a web page in the browser. */
export function openURL(url: string) {
  // On phones the app hands every address but its own to the browser
  // (MainActivity.java, native_ios.m); Wails' own call does nothing there.
  if (onPhone()) window.location.href = url;
  else void Browser.OpenURL(url);
}
