import { useSyncExternalStore } from "react";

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
