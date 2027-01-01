import { createContext, useContext } from "react";

/** True in a row of a card that has a line above it. */
export const Lined = createContext(false);

/** The height of this line. A control that fills the row stays below it. */
export const useLineHeight = () => (useContext(Lined) ? 1 : 0);
