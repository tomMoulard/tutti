import { createContext, useContext } from "react";
import { TextSize } from "./gen/tutti/v1/tutti_pb";

// The interface is neutral. A color always means a network.
// `networks` colors text and icons on a neutral surface. `fills` are the
// backgrounds that carry white text, for example a sent message.
const light = {
  dark: false,
  canvas: "#F3F4F6",
  surface: "#FFFFFF",
  raised: "#ECEEF1",
  hover: "#F1F2F4",
  line: "#E1E4E8",
  ink: "#15181D",
  muted: "#606772",
  onInk: "#FFFFFF",
  danger: "#C0271D",
  scrim: "#15181D66",
  networks: {
    whatsapp: "#0B7D46",
    sms: "#2460C4",
    telegram: "#08749A",
    email: "#96560A",
    slack: "#8A2F80",
    teams: "#5254C7",
  } as Record<string, string>,
  fills: {
    whatsapp: "#0B7D46",
    sms: "#2460C4",
    telegram: "#08749A",
    email: "#96560A",
    slack: "#8A2F80",
    teams: "#5254C7",
  } as Record<string, string>,
  neutralFill: "#434A55",
};

const dark: typeof light = {
  dark: true,
  canvas: "#101114",
  surface: "#191B1F",
  raised: "#282B31",
  hover: "#212429",
  line: "#2C2F36",
  ink: "#ECEDF0",
  muted: "#9BA1AC",
  onInk: "#101114",
  danger: "#FF8A80",
  scrim: "#000000A6",
  networks: {
    whatsapp: "#4FCB8A",
    sms: "#7FB0FA",
    telegram: "#55C2E6",
    email: "#E5AC55",
    slack: "#E092D6",
    teams: "#A9ABFA",
  },
  fills: {
    whatsapp: "#17683F",
    sms: "#2A59A8",
    telegram: "#0F6480",
    email: "#7D4E12",
    slack: "#77306F",
    teams: "#4B4DA8",
  },
  neutralFill: "#434A55",
};

export type Theme = typeof light & { scale: number };

export function makeTheme(isDark: boolean, size: TextSize): Theme {
  const scale = size === TextSize.SMALL ? 0.9 : size === TextSize.LARGE ? 1.2 : 1;
  return { ...(isDark ? dark : light), scale };
}

export const ThemeContext = createContext<Theme>(makeTheme(false, TextSize.UNSPECIFIED));
export const useTheme = () => useContext(ThemeContext);

/** The color of a network. A relay team has no network, so it stays neutral. */
export function networkColor(t: Theme, network: string): string {
  return t.networks[network] ?? t.muted;
}

/** The background of a network. White text is readable on it. */
export function networkFill(t: Theme, network: string): string {
  return t.fills[network] ?? t.neutralFill;
}

/** The font has one file for each weight, so a weight is a font family. */
export const fonts = {
  regular: "InstrumentSans_400Regular",
  medium: "InstrumentSans_500Medium",
  semibold: "InstrumentSans_600SemiBold",
  bold: "InstrumentSans_700Bold",
};

/** The styles that React Native cannot express. They apply to the web only. */
export function installWebStyles(t: Theme) {
  if (typeof document === "undefined") return;
  const id = "tutti-styles";
  const style = document.getElementById(id) ?? document.head.appendChild(document.createElement("style"));
  style.id = id;
  style.textContent = `
    html { color-scheme: ${t.dark ? "dark" : "light"}; background: ${t.canvas}; }
    :focus-visible { outline: 2px solid ${t.ink}; outline-offset: 2px; }
    input:focus-visible, textarea:focus-visible { outline: none; }
    textarea { field-sizing: content; }
    * { scrollbar-width: thin; scrollbar-color: ${t.line} transparent; }
    @media (prefers-reduced-motion: no-preference) {
      [role="button"], [role="switch"] { transition: background-color 120ms, opacity 120ms; }
    }`;
}
