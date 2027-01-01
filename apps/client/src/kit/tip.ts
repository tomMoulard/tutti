import { type RefObject, useEffect } from "react";

/** Shows a text below the pointer of a mouse. React Native has no "title". */
export function useTip(ref: RefObject<unknown>, tip = "") {
  useEffect(() => {
    const el = ref.current as HTMLElement | null;
    if (el && el.title !== tip) el.title = tip;
  });
}
