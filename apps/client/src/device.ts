import { useSyncExternalStore } from "react";
import { Platform } from "react-native";

const query =
  typeof matchMedia === "undefined"
    ? undefined
    : matchMedia("(prefers-contrast: more), (forced-colors: active)");

/** True when the device asks for stronger colors. */
export const useHighContrast = () =>
  useSyncExternalStore(
    (tell) => {
      query?.addEventListener("change", tell);
      return () => query?.removeEventListener("change", tell);
    },
    () => query?.matches ?? false,
  );

export const onlyTouch = () => Platform.OS !== "web" || matchMedia("(hover: none)").matches;

/**
 * Call it when a hold opens something. The finger that goes up is also a click,
 * and that click closes what just opened.
 */
export function ignoreLift() {
  if (typeof document === "undefined") return;
  const stop = () => document.removeEventListener("click", ignore, true);
  const ignore = (e: Event) => {
    e.stopPropagation();
    e.preventDefault();
    stop();
  };
  document.addEventListener("click", ignore, true);
  for (const end of ["touchend", "touchcancel", "mouseup"]) {
    document.addEventListener(end, () => setTimeout(stop, 60), { capture: true, once: true });
  }
}

/** A hold with a finger opens the actions of a message. If the browser selects the text, it stops the hold. */
export const textSelect = (): "none" | "text" => (onlyTouch() ? "none" : "text");

/** The country of this device, for a number without its country code. */
export const region = () => new Intl.Locale(navigator.language).maximize().region ?? "";
