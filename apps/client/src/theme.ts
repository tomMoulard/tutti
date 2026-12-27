import { createContext, useContext } from "react";
import { TextSize } from "./gen/tutti/v1/tutti_pb";

// The interface is neutral. A color always means a network.
const light = {
  dark: false,
  page: "#E9EDF1",
  surface: "#FFFFFF",
  sunken: "#F3F5F8",
  line: "#D3DAE1",
  ink: "#141C24",
  muted: "#5A6875",
  onInk: "#FFFFFF",
  danger: "#B3261E",
  networks: {
    whatsapp: "#12804A",
    sms: "#1F63B5",
    telegram: "#0B7A99",
    email: "#96610A",
    slack: "#7A2A72",
    teams: "#4A4DB0",
  } as Record<string, string>,
};

const dark: typeof light = {
  dark: true,
  page: "#0D1318",
  surface: "#172027",
  sunken: "#111920",
  line: "#2B3842",
  ink: "#E8EDF1",
  muted: "#9AA8B4",
  onInk: "#0D1318",
  danger: "#FF8A80",
  networks: {
    whatsapp: "#55C98B",
    sms: "#76AEF5",
    telegram: "#56C4E3",
    email: "#E2AC50",
    slack: "#DB8DD2",
    teams: "#A3A6F7",
  },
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
