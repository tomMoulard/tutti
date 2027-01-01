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

const connectionType = () => (navigator as { connection?: { type?: string } }).connection?.type;

/** False on a phone whose browser does not tell the kind of its connection, as on each iPhone. */
export const tellsWifi = () => !onlyTouch() || connectionType() !== undefined;

/** False on mobile data, and where the device does not tell it. */
export const onWifi = () => tellsWifi() && connectionType() !== "cellular";

/** The word for this device in a sentence. */
export const thisDevice = () => (onlyTouch() ? "phone" : "computer");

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

/**
 * Opens something with a right click, in place of the menu of the browser. A selected text
 * keeps that menu. It returns what ends this.
 */
export function onRightClick(node: HTMLElement, open: () => void): () => void {
  const events = new AbortController();
  const { signal } = events;
  let selected = false;
  // A Mac selects the word below the pointer before it tells the right click.
  const press = () => {
    selected = getSelection()?.isCollapsed === false;
  };
  const click = (e: Event) => {
    if (onlyTouch() || selected) return;
    e.preventDefault();
    getSelection()?.removeAllRanges();
    open();
  };
  node.addEventListener("mousedown", press, { signal });
  node.addEventListener("contextmenu", click, { signal });
  return () => events.abort();
}

/** A hold with a finger opens the actions of a message. If the browser selects the text, it stops the hold. */
export const textSelect = (): "none" | "text" => (onlyTouch() ? "none" : "text");

/** The country of this device, for a number without its country code. */
export const region = () => new Intl.Locale(navigator.language).maximize().region ?? "";

let chooserIsOpen = false;

/** Opens the file window or the camera for this field, and knows when it is closed again. */
export function openChooser(input: HTMLInputElement) {
  const events = new AbortController();
  const { signal } = events;
  const end = () => {
    chooserIsOpen = false;
    events.abort();
  };
  chooserIsOpen = true;
  input.addEventListener("change", end, { signal });
  input.addEventListener("cancel", end, { signal });
  document.addEventListener("visibilitychange", () => document.visibilityState === "visible" && end(), {
    signal,
  });
  input.click();
}

/** True when the user left the page. A phone also hides it below a chooser, and then the user comes back with a file. */
export const hasLeft = () => document.visibilityState === "hidden" && !chooserIsOpen;
