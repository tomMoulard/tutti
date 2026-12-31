import { createContext, useContext, useLayoutEffect } from "react";

/** Counts the pages that need the complete window. */
export const WholeWindowContext = createContext<(change: 1 | -1) => void>(() => undefined);

/** While the page is on the screen, the chats and the navigation are away. */
export function useWholeWindow(on = true) {
  const count = useContext(WholeWindowContext);
  // Before the browser draws, or the chats are on the screen for an instant.
  useLayoutEffect(() => {
    if (!on) return;
    count(1);
    return () => count(-1);
  }, [on, count]);
}
