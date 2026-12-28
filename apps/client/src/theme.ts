import { createContext, useContext } from "react";
import { TextSize, Theme as Wanted } from "./gen/tutti/v1/tutti_pb";

// The interface is black, white, and gray. Two colors have one meaning each:
// `signal` marks where the next message goes, and `danger` marks an error or
// a deletion. A network is an icon, never a color.
const light = {
  dark: false,
  /** The chat list. */
  panel: "#F7F7F6",
  surface: "#FFFFFF",
  /** Received messages, soft buttons, and the back of a segmented control. */
  soft: "#EFEFED",
  /** The selected part of a segmented control. */
  thumb: "#FFFFFF",
  /** The back of an avatar and of a network icon. */
  tile: "#E4E4E0",
  selected: "#E6E6E2",
  hover: "#EDEDEA",
  pressed: "#E2E2DE",
  line: "#E4E4E2",
  /** The border of a field, a menu, and a chip. */
  edge: "#C4C5C2",
  /** A switch that is off, and the outline of a message on its way. */
  strong: "#85878B",
  ink: "#18191B",
  inkHover: "#36383C",
  onInk: "#FFFFFF",
  muted: "#5F6165",
  signal: "#FFDD33",
  danger: "#A8231B",
  dangerFill: "#A8231B",
  scrim: "#18191B61",
  shadow: "#18191B29",
};

const dark: typeof light = {
  dark: true,
  panel: "#151617",
  surface: "#1C1D1F",
  soft: "#2B2C2F",
  thumb: "#4A4C50",
  tile: "#37393C",
  selected: "#2F3134",
  hover: "#26272A",
  pressed: "#37393C",
  line: "#2E3033",
  edge: "#4B4D51",
  strong: "#7C7E83",
  ink: "#F2F2F0",
  inkHover: "#D9D9D5",
  onInk: "#18191B",
  muted: "#A6A8AC",
  signal: "#FFDD33",
  danger: "#FF9087",
  dangerFill: "#B3271E",
  scrim: "#000000A6",
  shadow: "#00000080",
};

/** Black saves power on an OLED screen. */
const black: typeof light = {
  ...dark,
  panel: "#000000",
  surface: "#000000",
  soft: "#1C1D1F",
  hover: "#151617",
  selected: "#26272A",
};

/** Stronger lines and stronger gray text. */
const contrast = (t: typeof light): Partial<typeof light> =>
  t.dark
    ? {
        muted: "#D6D7D9",
        line: "#6B6D72",
        edge: "#96989D",
        strong: "#B4B6BA",
        ink: "#FFFFFF",
        danger: "#FFB3AC",
      }
    : {
        muted: "#3A3C40",
        line: "#9A9B9D",
        edge: "#6B6D70",
        strong: "#4C4E52",
        ink: "#000000",
        danger: "#8A1610",
      };

/** The icon on `signal`, in both themes. */
export const onSignal = "#18191B";

export type Theme = typeof light & { scale: number };

export function makeTheme(wanted: Wanted, deviceIsDark: boolean, size: TextSize, high = false): Theme {
  const isDark = wanted === Wanted.UNSPECIFIED ? deviceIsDark : wanted !== Wanted.LIGHT;
  const colors = wanted === Wanted.BLACK ? black : isDark ? dark : light;
  const scale = size === TextSize.SMALL ? 0.9 : size === TextSize.LARGE ? 1.2 : 1;
  return { ...colors, ...(high ? contrast(colors) : {}), scale };
}

export const ThemeContext = createContext<Theme>(makeTheme(Wanted.LIGHT, false, TextSize.UNSPECIFIED));
export const useTheme = () => useContext(ThemeContext);

/** The font has one file for each weight, so a weight is a font family. */
export const fonts = {
  regular: "Geist_400Regular",
  medium: "Geist_500Medium",
  semibold: "Geist_600SemiBold",
};

/** The styles that React Native cannot express. They apply to the web only. */
export function installWebStyles(t: Theme) {
  if (typeof document === "undefined") return;
  const id = "tutti-styles";
  const style = document.getElementById(id) ?? document.head.appendChild(document.createElement("style"));
  style.id = id;
  style.textContent = `
    html { color-scheme: ${t.dark ? "dark" : "light"}; background: ${t.surface}; }
    :focus-visible { outline: 2px solid ${t.ink}; outline-offset: 2px; }
    input:focus-visible, textarea:focus-visible { outline: none; }
    textarea { field-sizing: content; }
    * { scrollbar-width: thin; scrollbar-color: ${t.edge} transparent; }
    /* The toolbar of a message covers the message above it. */
    [role="toolbar"] { opacity: 0; pointer-events: none; }
    [role="log"] > :hover, [role="log"] > :focus-within { z-index: 1; }
    [role="article"]:hover [role="toolbar"], [role="article"]:focus-within [role="toolbar"] {
      opacity: 1; pointer-events: auto;
    }
    @media (hover: none) { [role="toolbar"] { display: none !important; } }
    @media (prefers-reduced-motion: no-preference) {
      [role="button"], [role="switch"], [role="link"] { transition: background-color 120ms; }
    }`;
}
