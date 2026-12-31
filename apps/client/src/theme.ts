import { create } from "@bufbuild/protobuf";
import { createContext, useContext } from "react";
import {
  Contrast,
  type Font,
  type Settings,
  SettingsSchema,
  TextSize,
  Theme as Wanted,
} from "./gen/tutti/v1/tutti_pb";

/** The spaces between and around the parts, from a small gap to the side of a page. */
export const spaces = { tight: 4, gap: 8, near: 12, side: 16, sheet: 20, page: 28 };

/** The corners that the user does not change. `radius` of the theme is the one of a card and a message. */
export const corners = { inner: 10, control: 12, bar: 14, menu: 18, sheet: 20 };

/** The height of what a finger presses, and the size of a text and of an avatar. */
export const sizes = {
  touch: 44,
  row: 60,
  text: { title: 26, header: 17, normal: 15, second: 14, small: 13 },
  avatar: { page: 84, chat: 46, list: 40 },
};

// The interface is black, white, and gray. Two colors have one meaning each:
// `signal` marks where the next message goes, and `danger` marks an error or
// a deletion. The user can select other colors, but each color keeps its
// meaning. A network is an icon with the color of its network. This color only
// names the network: the icon of the network that gets the next message is on
// `signal`, and has the color of the text on it.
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
  /** A soft button while pressed: one step after `selected`, its hover. */
  softPressed: "#D8D8D3",
  line: "#E4E4E2",
  /** The border of a field, a menu, and a chip. */
  edge: "#C4C5C2",
  /** A switch that is off, and the outline of a message on its way. */
  strong: "#85878B",
  ink: "#18191B",
  inkHover: "#36383C",
  /** A solid button while pressed. */
  inkPressed: "#000000",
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
  softPressed: "#404246",
  line: "#2E3033",
  edge: "#4B4D51",
  strong: "#7C7E83",
  ink: "#F2F2F0",
  inkHover: "#D9D9D5",
  inkPressed: "#BDBDB8",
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
        // The text is black here, so the press goes to gray, after the hover.
        inkPressed: "#5A5C61",
        danger: "#8A1610",
      };

/**
 * The color of each network, on a light and on a dark background. Email, SMS,
 * IRC, and the phone are not the product of one company, so they have the color
 * of the text. Two networks with a similar color have different shapes.
 */
const networkColors: Record<string, [light: string, dark: string]> = {
  whatsapp: ["#25D366", "#25D366"],
  telegram: ["#229ED9", "#2AABEE"],
  signal: ["#3A76F0", "#5B8DF5"],
  slack: ["#4A154B", "#CE8AD1"],
  teams: ["#5B5FC7", "#7B83EB"],
  instagram: ["#D62976", "#E4588F"],
  messenger: ["#A033FF", "#B56CFF"],
  linkedin: ["#0A66C2", "#4C93DB"],
  imessage: ["#34C759", "#34C759"],
  zulip: ["#6492FE", "#6492FE"],
  bluesky: ["#006AFF", "#4C96FF"],
  gvoice: ["#0F9D58", "#34B87A"],
  x: ["#0F1419", "#E7E9EA"],
  googlechat: ["#00AC47", "#2BC46A"],
};

const channels = (hex: string) => [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16));

/** Mixes a part of `b` (0 to 1) into `a`. */
export function mix(a: string, b: string, part: number): string {
  const to = channels(b);
  const out = channels(a).map((x, i) => Math.round(x + ((to[i] ?? 0) - x) * part));
  return `#${out.map((x) => x.toString(16).padStart(2, "0")).join("")}`;
}

/** The brightness of a color, 0 to 1, as WCAG defines it. */
function luminance(hex: string): number {
  const [r = 0, g = 0, b = 0] = channels(hex).map((x) => {
    const v = x / 255;
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The contrast of two colors, 1 to 21. A text needs 4.5. */
export function contrastOf(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** Black or white, the one that is easier to read on a color. */
const readable = (on: string) =>
  contrastOf(on, light.ink) >= contrastOf(on, "#FFFFFF") ? light.ink : "#FFFFFF";

/** A solid button while pressed. On a light page it goes to black, as the hover goes to gray. */
function pressedInk(surface: string, ink: string): string {
  const blacker = mix(ink, "#000000", 0.6);
  // On a dark page, or when the text is almost black, the press goes after the hover.
  return luminance(surface) < 0.2 || contrastOf(blacker, ink) < 1.1 ? mix(surface, ink, 0.72) : blacker;
}

/**
 * The color of each network icon on its tile. A color that is too near to the
 * tile moves to the color of the text until the icon is clear: 3 to 1 as WCAG
 * asks for a picture, and 4.5 to 1 with high contrast.
 */
function networksOn(tile: string, ink: string, isDark: boolean, high: boolean): Record<string, string> {
  const need = high ? 4.5 : 3;
  const clear = (color: string) => {
    let part = 0;
    while (part < 1 && contrastOf(mix(color, ink, part), tile) < need) part += 0.05;
    return mix(color, ink, Math.min(part, 1));
  };
  return Object.fromEntries(
    Object.entries(networkColors).map(([id, pair]) => [id, clear(pair[isDark ? 1 : 0])]),
  );
}

/** All the grays of the app, from its background and its text. */
function shades(surface: string, ink: string, high: boolean) {
  const at = (part: number) => mix(surface, ink, part);
  return {
    dark: luminance(surface) < 0.2,
    surface,
    ink,
    panel: at(0.03),
    soft: at(0.08),
    thumb: at(luminance(surface) < 0.2 ? 0.22 : 0),
    tile: at(0.13),
    hover: at(0.06),
    selected: at(0.12),
    pressed: at(0.15),
    softPressed: at(0.17),
    line: at(high ? 0.4 : 0.12),
    edge: at(high ? 0.65 : 0.27),
    strong: at(high ? 0.8 : 0.55),
    muted: at(high ? 0.88 : 0.7),
    inkHover: at(0.85),
    inkPressed: pressedInk(surface, ink),
    onInk: readable(ink),
  };
}

export type Theme = typeof light & {
  scale: number;
  /** The round corners of a message and of a card. */
  radius: number;
  font: Font;
  /** The text on `signal`. */
  onSignal: string;
  mine: string;
  onMine: string;
  theirs: string;
  onTheirs: string;
  /** True above a background picture. */
  picture: boolean;
  /**
   * The color of the icon of each network that has one, by the ID of the
   * network. It is empty when the user wants all the icons in one color. Use
   * `Net` to show a network, and never these colors for another meaning.
   */
  networks: Record<string, string>;
};

/** The size of the normal text in pixels, from the present option or the old one. */
export const textPx = (s: Settings) =>
  s.textPx || (s.textSize === TextSize.SMALL ? 13.5 : s.textSize === TextSize.LARGE ? 18 : 15);

export const contrastWanted = (s: Settings) =>
  s.contrast || (s.highContrast ? Contrast.HIGH : Contrast.UNSPECIFIED);

export function makeTheme(s: Settings, device: { dark: boolean; high: boolean }): Theme {
  const { theme: wanted, colors, font } = s;
  const isDark = wanted === Wanted.UNSPECIFIED ? device.dark : wanted !== Wanted.LIGHT;
  const contrastNow = contrastWanted(s);
  const high = contrastNow === Contrast.UNSPECIFIED ? device.high : contrastNow === Contrast.HIGH;
  let t = wanted === Wanted.BLACK ? black : isDark ? dark : light;
  if (high) t = { ...t, ...contrast(t) };
  if (colors?.background || colors?.text) {
    const surface = colors.background || t.surface;
    const own = shades(surface, colors.text || (colors.background ? readable(surface) : t.ink), high);
    // The two reds and the shadow follow the brightness of the background.
    t = { ...(own.dark ? dark : light), ...own };
  }
  const signal = colors?.highlight || t.signal;
  const mine = colors?.myMessages || t.ink;
  const theirs = colors?.otherMessages || t.soft;
  return {
    ...t,
    panel: colors?.list || t.panel,
    signal,
    onSignal: readable(signal),
    mine,
    onMine: colors?.myMessages ? readable(mine) : t.onInk,
    theirs,
    onTheirs: colors?.otherMessages ? readable(theirs) : t.ink,
    font,
    networks: s.networkIconsOneColor ? {} : networksOn(t.tile, t.ink, t.dark, high),
    picture: false,
    scale: textPx(s) / 15,
    radius: s.corners ?? 16,
  };
}

export const ThemeContext = createContext<Theme>(
  makeTheme(create(SettingsSchema, { theme: Wanted.LIGHT }), { dark: false, high: false }),
);
export const useTheme = () => useContext(ThemeContext);

/** The styles that React Native cannot express. They apply to the web only. */
export function installWebStyles(t: Theme, still = false) {
  if (typeof document === "undefined") return;
  const id = "tutti-styles";
  const style = document.getElementById(id) ?? document.head.appendChild(document.createElement("style"));
  style.id = id;
  style.textContent = `
    input[type="range"] { appearance: none; height: 28px; margin: 0; background: none; cursor: pointer; }
    input[type="range"]::-webkit-slider-runnable-track {
      height: 8px; border-radius: 4px; border: 1px solid ${t.edge};
      background: linear-gradient(to right, ${t.ink} var(--part), ${t.soft} var(--part));
    }
    input[type="range"]::-webkit-slider-thumb {
      appearance: none; width: 16px; height: 16px; margin-top: -5px; border-radius: 8px; background: ${t.ink};
    }
    input[type="range"]::-moz-range-track { height: 6px; border-radius: 4px; border: 1px solid ${t.edge}; background: ${t.soft}; }
    input[type="range"]::-moz-range-progress { height: 6px; border-radius: 4px; background: ${t.ink}; }
    input[type="range"]::-moz-range-thumb { width: 16px; height: 16px; border: 0; border-radius: 8px; background: ${t.ink}; }
    html { color-scheme: ${t.dark ? "dark" : "light"}; background: ${t.surface}; }
    :focus-visible { outline: 2px solid ${t.ink}; outline-offset: 2px; }
    input:not([type="range"]):focus-visible, textarea:focus-visible { outline: none; }
    textarea { field-sizing: content; }
    * { scrollbar-width: thin; scrollbar-color: ${t.edge} transparent; }
    /* The menu of a section, and the network of a message. A touch screen always shows them. */
    @media (hover: hover) {
      [data-reveal] { opacity: 0; }
      *:hover > [data-reveal], [data-reveal]:focus-within { opacity: 1; }
    }
    /* The toolbar of a message covers the message above it. */
    [role="toolbar"] { opacity: 0; pointer-events: none; }
    [role="log"] > :hover, [role="log"] > :focus-within { z-index: 1; }
    [role="article"]:hover [role="toolbar"], [role="article"]:focus-within [role="toolbar"] {
      opacity: 1; pointer-events: auto;
    }
    @media (hover: none) { [role="toolbar"] { display: none !important; } }
    /* The text of a message while its translation is not ready. */
    [role="log"] [aria-busy="true"] { opacity: 0.6; }
    /* The three points of a person who writes. */
    [data-typing] > * { opacity: 0.6; }
    @keyframes tutti-typing { 0%, 60%, 100% { opacity: 0.3; } 30% { opacity: 1; } }
    @keyframes tutti-pulse { from { opacity: 1; } to { opacity: 0.35; } }
    @media (prefers-reduced-motion: no-preference) {
      [role="log"] [aria-busy="true"] { opacity: 1; animation: tutti-pulse 450ms ease-in-out infinite alternate; }
      [data-typing] > * { animation: tutti-typing 1.2s infinite; }
      [data-typing] > :nth-child(2) { animation-delay: 150ms; }
      [data-typing] > :nth-child(3) { animation-delay: 300ms; }
      [role="button"], [role="switch"], [role="link"] { transition: background-color 120ms; }
      [data-sheet] { transition: opacity 200ms; }
      [data-sheet="slide"] > [role="dialog"] { transition: transform 250ms cubic-bezier(0.2, 0.6, 0.35, 1); }
      @starting-style {
        [data-sheet] { opacity: 0; }
        [data-sheet="slide"] > [role="dialog"] { transform: translateY(100%); }
      }
    }
    ${still ? "*, *::before, *::after { animation: none !important; transition: none !important; }" : ""}`;
}
