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
 * and that click closes what just opened. A slow phone sends it late, but each
 * other click comes after a new press.
 */
export function ignoreLift() {
  if (typeof document === "undefined") return;
  const events = new AbortController();
  const { signal } = events;
  const stop = () => events.abort();
  const ignore = (e: Event) => {
    e.stopPropagation();
    e.preventDefault();
    stop();
  };
  document.addEventListener("click", ignore, { capture: true, signal });
  for (const press of ["pointerdown", "keydown"]) {
    document.addEventListener(press, stop, { capture: true, signal });
  }
}

/** A hold with a finger opens the actions of a message. If the browser selects the text, it stops the hold. */
export const textSelect = (): "none" | "text" => (onlyTouch() ? "none" : "text");

/** The country of this device, for a number without its country code. */
export const region = () => new Intl.Locale(navigator.language).maximize().region ?? "";
