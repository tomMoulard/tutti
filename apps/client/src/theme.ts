import { create } from "@bufbuild/protobuf";
import { createContext, useContext } from "react";
import { colorsOfSet } from "./colorSets";
import {
  type ColorSet,
  type Colors,
  Contrast,
  type Settings,
  SettingsSchema,
  TextSize,
  Theme as Wanted,
} from "./gen/tutti/v1/tutti_pb";

/** The spaces between and around the parts, from a small gap to the side of a page. */
export const spaces = { tight: 4, gap: 8, near: 12, side: 16, sheet: 20, page: 28 };

/** The corners that the user does not change. `radius` of the theme is the one of a card and a message. */
export const corners = { inner: 10, control: 12, bar: 14, menu: 18, dialog: 20, sheet: 22 };

/** The height of what a finger presses, and the size of a text and of an avatar. */
export const sizes = {
  touch: 44,
  row: 60,
  text: { title: 26, header: 17, normal: 15, second: 14, small: 13 },
  avatar: { page: 84, chat: 46, list: 40, message: 36 },
};

// The interface is black, white, and gray. Two colors have one meaning each:
// `signal` marks where the next message goes, and `danger` marks an error or
// a deletion. The user can select other colors, but each color keeps its
// meaning. A network is a white sign on a tile in the color of its network.
// This color only names the network: the icon of the network that gets the next
// message has a line in the color `signal` around it.
const light = {
  dark: false,
  /** The chat list. */
  panel: "#F7F7F6",
  surface: "#FFFFFF",
  /** A field for a long text, which stands out from a dark page. */
  area: "#FFFFFF",
  /** Received messages, soft buttons, and the back of a segmented control. */
  soft: "#EFEFED",
  /** The selected part of a segmented control. */
  thumb: "#FFFFFF",
  /** The back of an avatar and of an icon that has no color. */
  tile: "#E4E4E0",
  selected: "#E6E6E2",
  hover: "#EDEDEA",
  pressed: "#E2E2DE",
  /** The same on a gray part. */
  softPressed: "#D8D8D3",
  /** A button or a field that does nothing now, and its text. */
  disabled: "#F1F1EF",
  onDisabled: "#6B6D71",
  disabledSwitch: "#DEDEDA",
  line: "#E4E4E2",
  /** The border of a field, a menu, and a chip. */
  edge: "#C4C5C2",
  /** The outline of a message on its way. */
  strong: "#8A8C90",
  /** A switch that is off. */
  off: "#85878B",
  ink: "#18191B",
  onInk: "#FFFFFF",
  /** Sent messages and solid buttons. */
  main: "#18191B",
  mainHover: "#36383C",
  mainPressed: "#000000",
  onMain: "#FFFFFF",
  muted: "#5F6165",
  /** What to write in an empty field. */
  hint: "#757575",
  signal: "#FFDD33",
  danger: "#A8231B",
  dangerHover: "#8C1B14",
  onDanger: "#FFFFFF",
  scrim: "#18191B61",
  shadow: "#18191B29",
};

const dark: typeof light = {
  dark: true,
  panel: "#141518",
  surface: "#1C1D20",
  area: "#3B3B3B",
  soft: "#2A2C30",
  thumb: "#4A4D53",
  tile: "#3A3C41",
  selected: "#34363B",
  hover: "#2F3136",
  pressed: "#3A3C41",
  softPressed: "#4A4D53",
  disabled: "#2A2C30",
  onDisabled: "#B4B6BA",
  disabledSwitch: "#3A3C41",
  line: "#3A3C41",
  edge: "#5C5F66",
  strong: "#8A8D94",
  off: "#8A8D94",
  ink: "#F2F2F0",
  onInk: "#18191B",
  main: "#F2F2F0",
  mainHover: "#D6D6D3",
  mainPressed: "#BDBDB8",
  onMain: "#18191B",
  muted: "#B4B6BA",
  hint: "#757575",
  signal: "#FFDD33",
  danger: "#FF9C91",
  dangerHover: "#FFB8B0",
  onDanger: "#18191B",
  scrim: "#00000099",
  shadow: "#00000080",
};

/** Black saves power on an OLED screen. */
const blackPage = { surface: "#000000", panel: "#0A0A0B" };

const black: typeof light = {
  ...dark,
  ...blackPage,
  soft: "#1A1B1D",
  thumb: "#3A3C41",
  tile: "#2A2B2E",
  selected: "#26272A",
  hover: "#1F2023",
  pressed: "#2A2B2E",
  softPressed: "#3A3C41",
  disabled: "#1A1B1D",
  disabledSwitch: "#2A2B2E",
  line: "#333438",
  edge: "#55585E",
  ink: "#FFFFFF",
  onInk: "#000000",
  main: "#FFFFFF",
  onMain: "#000000",
  onDanger: "#000000",
  scrim: "#000000B3",
};

/**
 * The tile of each network, on a light and on a dark page, below a white sign.
 * IRC and the phone belong to no company, so they have the gray tile. Two
 * networks with a similar color have different signs.
 */
const networkColors: Record<string, [light: string, dark: string]> = {
  whatsapp: ["#128C4A", "#1A9C55"],
  sms: ["#5F6165", "#74777D"],
  telegram: ["#1C87BF", "#2A97D0"],
  email: ["#9A5B13", "#B06E22"],
  slack: ["#4A154B", "#83458A"],
  teams: ["#5558C8", "#6B6EDB"],
  linkedin: ["#0A5CAD", "#2474C8"],
  imessage: ["#0A74F0", "#2B86F5"],
  signal: ["#3B45FD", "#5F67FF"],
  instagram: ["#C8256D", "#D9487F"],
  messenger: ["#8F2BE8", "#A855F0"],
  zulip: ["#4A6FDC", "#6283EA"],
  bluesky: ["#0A63E0", "#3A82F0"],
  gvoice: ["#0B7A5C", "#1E9273"],
  x: ["#0F1419", "#4A4D53"],
  googlechat: ["#1E7F37", "#2F954A"],
  discord: ["#5865F2", "#7681F5"],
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

/** Mixes black into a color until the text on it is clear. */
function darken(color: string, text: string, need: number): string {
  let part = 0;
  while (contrastOf(mix(color, "#000000", part), text) < need) part += 0.05;
  return mix(color, "#000000", part);
}

const isDarkColor = (color: string) => luminance(color) < 0.2;

/** A solid button and its states, which move away from the color of its text. */
function solid(surface: string, main: string) {
  const onMain = readable(main);
  const away = onMain === "#FFFFFF" ? "#000000" : "#FFFFFF";
  // An almost black or white button has no place there, so it moves to the page.
  const to = contrastOf(main, away) < 1.4 ? surface : away;
  return { main, mainHover: mix(main, to, 0.15), mainPressed: mix(main, to, 0.3), onMain };
}

/** The part of the text in each gray, on a light and on a dark page. */
const grays = {
  soft: [0.08, 0.12],
  area: [0, 0.18],
  thumb: [0, 0.26],
  tile: [0.12, 0.18],
  hover: [0.06, 0.1],
  selected: [0.11, 0.16],
  pressed: [0.14, 0.2],
  softPressed: [0.17, 0.24],
  disabled: [0.06, 0.12],
  onDisabled: [0.7, 0.68],
  disabledSwitch: [0.14, 0.18],
  line: [0.13, 0.16],
  edge: [0.28, 0.4],
  strong: [0.55, 0.6],
  off: [0.55, 0.6],
  muted: [0.76, 0.68],
  hint: [0.72, 0.5],
} as const;

/** A complete theme from its page, its text, and the color of its buttons. */
function themeFrom(surface: string, ink: string, main: string): typeof light {
  const base = isDarkColor(surface) ? dark : light;
  const at = (part: number) => mix(surface, ink, part);
  const own = Object.fromEntries(
    Object.entries(grays).map(([name, [onLight, onDark]]) => [name, at(base.dark ? onDark : onLight)]),
  ) as Record<keyof typeof grays, string>;
  return {
    ...base,
    ...own,
    surface,
    panel: base.dark ? mix(surface, "#000000", 0.28) : at(0.03),
    ink,
    onInk: readable(ink),
    ...solid(surface, main),
  };
}

/** Black or white text, stronger lines, and stronger grays. A text that the user selected stays. */
function withContrast(t: typeof light, ownInk?: string): typeof light {
  const ink = ownInk || (t.dark ? "#FFFFFF" : "#000000");
  const at = (part: number) => mix(t.surface, ink, part);
  return {
    ...t,
    ink,
    onInk: readable(ink),
    ...solid(t.surface, t.main === t.ink ? ink : darken(t.main, t.onMain, 7)),
    muted: at(0.85),
    hint: at(0.85),
    onDisabled: at(0.85),
    line: at(0.4),
    edge: at(0.6),
    strong: at(0.75),
    off: at(0.75),
    danger: t.dark ? "#FFB3AC" : "#8A1610",
    dangerHover: t.dark ? "#FFCBC6" : "#6E100B",
  };
}

/** A white sign is clear on each tile, and has the contrast of a text with high contrast. */
const networkTiles = (isDark: boolean, high: boolean): Record<string, string> =>
  Object.fromEntries(
    Object.entries(networkColors).map(([id, pair]) => {
      const tile = pair[isDark ? 1 : 0];
      return [id, high ? darken(tile, "#FFFFFF", 4.5) : tile];
    }),
  );

/** The fonts at the start, for all the texts and for the code. */
export const textFont = "Geist";
export const codeFont = "JetBrains Mono";

export type Theme = typeof light & {
  scale: number;
  /** The round corners of a message and of a card. */
  radius: number;
  /** The font of this text. The others are for what people write, and for a code. */
  font: string;
  messageFont: string;
  emailFont: string;
  codeFont: string;
  /** The text on `signal`. */
  onSignal: string;
  /** Around `signal` when the page has almost the same color. */
  signalEdge: string;
  mine: string;
  onMine: string;
  theirs: string;
  onTheirs: string;
  /** What the user or the device selects, before the own colors of the user. */
  version: Version;
  /** True above a background picture. */
  picture: boolean;
  /**
   * The tile of each network that has a color, by the ID of the network. It is
   * empty when the user wants all the icons in one color. Use `Net` to show a
   * network, and never these colors for another meaning.
   */
  networks: Record<string, string>;
};

/** The size of the normal text in pixels, from the present option or the old one. */
export const textPx = (s: Settings) =>
  s.textPx || (s.textSize === TextSize.SMALL ? 13.5 : s.textSize === TextSize.LARGE ? 18 : 15);

export const contrastWanted = (s: Settings) =>
  s.contrast || (s.highContrast ? Contrast.HIGH : Contrast.UNSPECIFIED);

type Version = "light" | "dark" | "black";

function versionOf(wanted: Wanted, deviceIsDark: boolean): Version {
  if (wanted === Wanted.BLACK) return "black";
  if (wanted === Wanted.UNSPECIFIED) return deviceIsDark ? "dark" : "light";
  return wanted === Wanted.DARK ? "dark" : "light";
}

/** A version of a set of colors, without the own colors of the user. */
export function themeOfSet(set: ColorSet, version: Version): typeof light {
  const colors = colorsOfSet(set, version !== "light");
  if (!colors) return { light, dark, black }[version];
  const theme = { ...themeFrom(colors.surface, colors.ink, colors.main), ...colors };
  return version === "black" ? { ...theme, ...blackPage } : theme;
}

/**
 * The own background and text of the user in a theme. The buttons follow the
 * text. The other colors stay when they are clear on the background.
 */
function withOwnPage(t: typeof light, own: Partial<Colors> = {}): typeof light {
  if (!own.background && !own.text) return t;
  const surface = own.background || t.surface;
  const clear = (color: string, need: number) =>
    contrastOf(color, surface) >= need ? color : readable(surface);
  const ink = own.text || clear(t.ink, 4.5);
  return { ...themeFrom(surface, ink, own.text || clear(t.main, 2.5)), signal: t.signal };
}

export function makeTheme(s: Settings, device: { dark: boolean; high: boolean }): Theme {
  const { colors } = s;
  const contrast = contrastWanted(s);
  const high = contrast === Contrast.UNSPECIFIED ? device.high : contrast === Contrast.HIGH;
  const version = versionOf(s.theme, device.dark);
  const themeWith = (own?: Partial<Colors>) => {
    const normal = withOwnPage(themeOfSet(s.colorSet, version), own);
    return high ? withContrast(normal, own?.text) : normal;
  };
  const t = themeWith(colors);
  // The sent messages of Tutti have the color of the text. The ones of a set have their own color.
  const sent = s.colorSet ? themeWith({ ...colors, text: "" }) : t;
  const signal = colors?.highlight || t.signal;
  const mine = colors?.myMessages || sent.main;
  const theirs = colors?.otherMessages || t.soft;
  return {
    ...t,
    panel: colors?.list || t.panel,
    signal,
    onSignal: readable(signal),
    signalEdge: contrastOf(signal, t.surface) < (high ? 3 : 1.1) ? t.strong : "transparent",
    mine,
    onMine: colors?.myMessages ? readable(mine) : sent.onMain,
    theirs,
    onTheirs: colors?.otherMessages ? readable(theirs) : t.ink,
    font: s.font || textFont,
    messageFont: s.messageFont || textFont,
    emailFont: s.emailFont || textFont,
    codeFont: s.codeFont || codeFont,
    networks: s.networkIconsOneColor ? {} : networkTiles(t.dark, high),
    version,
    picture: false,
    scale: textPx(s) / 15,
    radius: s.corners ?? 16,
  };
}

export const ThemeContext = createContext<Theme>(
  makeTheme(create(SettingsSchema, { theme: Wanted.LIGHT }), { dark: false, high: false }),
);
export const useTheme = () => useContext(ThemeContext);

function writeStyles(id: string, css: string) {
  const style = document.getElementById(id) ?? document.head.appendChild(document.createElement("style"));
  style.id = id;
  style.textContent = css;
}

/** Adds the CSS of the user. The address ends with "?plain" when the user cannot use Tutti with it. */
export function installOwnCSS(css: string) {
  if (typeof document === "undefined") return;
  writeStyles("tutti-own-css", new URLSearchParams(location.search).has("plain") ? "" : css);
}

/** The styles that React Native cannot express. They apply to the web only. */
export function installWebStyles(t: Theme, still = false) {
  if (typeof document === "undefined") return;
  writeStyles(
    "tutti-styles",
    `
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
    /* The longest text that a button can show gives it its width. */
    [data-texts]::after { content: attr(data-texts); display: block; height: 0; visibility: hidden; white-space: pre; }
    /* The menu of a section, and the network of a message. A touch screen always shows them. */
    @media (hover: hover) {
      [data-reveal] { opacity: 0; }
      *:hover > [data-reveal], [role="article"]:hover [data-reveal], [data-reveal]:focus-within { opacity: 1; }
    }
    /* The toolbar of a message covers the message above it. */
    [role="toolbar"] { opacity: 0; pointer-events: none; }
    [role="log"] > :hover, [role="log"] > :focus-within { z-index: 1; }
    [role="article"]:hover [role="toolbar"], [role="article"]:focus-within [role="toolbar"],
    [role="toolbar"][data-stays] {
      opacity: 1; pointer-events: auto;
    }
    @media (hover: none) { [role="toolbar"] { display: none !important; } }
    /* The text of a message while its translation is not ready. */
    [role="log"] [aria-busy="true"] { opacity: 0.6; }
    /* The three points of a person who writes. */
    [data-typing] > * { opacity: 0.6; }
    @keyframes tutti-typing { 0%, 60%, 100% { opacity: 0.3; } 30% { opacity: 1; } }
    @keyframes tutti-turn { to { transform: rotate(360deg); } }
    @keyframes tutti-pulse { from { opacity: 1; } to { opacity: 0.35; } }
    @media (prefers-reduced-motion: no-preference) {
      [role="log"] [aria-busy="true"] { opacity: 1; animation: tutti-pulse 450ms ease-in-out infinite alternate; }
      [data-turns] { animation: tutti-turn 1s linear infinite; }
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
    ${still ? "*, *::before, *::after { animation: none !important; transition: none !important; }" : ""}`,
  );
}
