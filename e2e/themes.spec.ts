import type { Page } from "@playwright/test";
import { colorSets } from "../apps/client/src/colorSets.ts";
import { contrastOf, makeTheme, type Theme } from "../apps/client/src/theme.ts";
import { button, expect, type Hub, type Json, nextMessage, openSettings, test, unfold } from "./hub.ts";

const change = async (hub: Hub, values: Json) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...values } });
};
const saved = async (hub: Hub) => (await hub.call("GetSettings")).settings;

/** The number of each value in the settings, in the order of `tutti.proto`. */
const themes = { light: 1, dark: 2, black: 3 };
const highContrast = 1;
const looks = colorSets.flatMap((set) =>
  Object.entries(themes).map(([version, theme]) => ({
    name: `${set.name}, ${version}`,
    values: { theme, colorSet: set.value },
  })),
);
const themeOf = (values: Json) => makeTheme(values as never, { dark: false, high: false });

/** Each color of a text, and the backgrounds that can be below it. */
function texts(t: Theme): [name: string, color: string, back: string][] {
  const backs = ["surface", "panel", "soft", "hover", "selected", "tile"] as const;
  return [
    ...(["ink", "muted", "danger"] as const).flatMap((color) =>
      backs.map((back): [string, string, string] => [`${color} on ${back}`, t[color], t[back]]),
    ),
    ["hint on surface", t.hint, t.surface],
    ["ink on thumb", t.ink, t.thumb],
    ["ink on pressed", t.ink, t.pressed],
    ["ink on softPressed", t.ink, t.softPressed],
    ["onInk on ink", t.onInk, t.ink],
    ["onMain on main", t.onMain, t.main],
    ["onMain on mainHover", t.onMain, t.mainHover],
    ["onMain on mainPressed", t.onMain, t.mainPressed],
    ["onMine on mine", t.onMine, t.mine],
    ["onTheirs on theirs", t.onTheirs, t.theirs],
    ["muted on theirs", t.muted, t.theirs],
    ["onSignal on signal", t.onSignal, t.signal],
    ["onDanger on danger", t.onDanger, t.danger],
    ["onDanger on dangerHover", t.onDanger, t.dangerHover],
  ];
}

/** The one value of the mockups that is below 4. They have the same hint in the light and the dark theme. */
const faintest: Record<string, string[]> = { "Tutti, dark": ["hint on surface"] };

/** The values of the mockups that are below 4.5, but above 4. High contrast repairs them. */
const faint: Record<string, string[]> = {
  ...faintest,
  "Midnight, light": ["muted on tile"],
  "Plum, light": ["muted on tile"],
  "Forest, dark": ["muted on tile"],
  "Forest, black": ["muted on tile"],
  "Monokai, dark": ["muted on tile", "danger on tile"],
  "Monokai, black": ["muted on tile", "danger on tile"],
};

for (const { name, values } of looks) {
  test(`each text is easy to read in the colors ${name}`, () => {
    const below = (t: Theme, need: number) =>
      texts(t)
        .filter(([, color, back]) => contrastOf(color, back) < need)
        .map(([pair]) => pair);
    const high = themeOf({ ...values, contrast: highContrast });
    expect(below(themeOf(values), 4)).toEqual(faintest[name] ?? []);
    expect(below(themeOf(values), 4.5)).toEqual(faint[name] ?? []);
    expect(below(high, 4.5)).toEqual([]);
    for (const back of [high.surface, high.panel, high.soft, high.selected]) {
      expect(contrastOf(high.ink, back)).toBeGreaterThanOrEqual(7);
      expect(contrastOf(high.muted, back)).toBeGreaterThanOrEqual(7);
    }
    expect(contrastOf(high.onMain, high.main)).toBeGreaterThanOrEqual(7);
  });

  test(`the sign of each network is clear in the colors ${name}`, () => {
    for (const [contrast, need] of [
      [0, 3],
      [highContrast, 4.5],
    ] as const) {
      const tiles = Object.entries(themeOf({ ...values, contrast }).networks);
      expect(tiles.length).toBeGreaterThan(10);
      const hard = tiles.filter(([, tile]) => contrastOf("#FFFFFF", tile) < need);
      expect(hard).toEqual([]);
    }
  });
}

test("black has the dark values of a set on a black page", () => {
  const [dark, black] = [themes.dark, themes.black].map((theme) => themeOf({ theme, colorSet: 1 }));
  expect(black).toEqual({ ...dark, surface: "#000000", panel: "#0A0A0B", version: "black" });
});

const rose = { theme: themes.light, colorSet: 4 };

test("an own background keeps the colors of the set that are clear on it", () => {
  const set = themeOf(rose);
  const near = themeOf({ ...rose, colors: { background: "#FFF0F4" } });
  expect(near).toMatchObject({ surface: "#FFF0F4", ink: set.ink, main: set.main, mine: set.mine });
  expect(near.signal).toBe(set.signal);
  // The text of the set is not clear on black, and its buttons are not visible on their own color.
  expect(themeOf({ ...rose, colors: { background: "#000000" } }).ink).toBe("#FFFFFF");
  expect(themeOf({ ...rose, colors: { background: set.main } })).toMatchObject({
    ink: "#FFFFFF",
    main: "#FFFFFF",
  });
  expect(themeOf({ theme: themes.light, colors: { background: "#101010" } })).toMatchObject({
    ink: "#FFFFFF",
    main: "#FFFFFF",
    mine: "#FFFFFF",
  });
});

test("the page of a set as an own background changes no text and no button", () => {
  for (const { name, values } of looks) {
    const { surface, ink, main, mine } = themeOf(values);
    const same = themeOf({ ...values, colors: { background: surface } });
    expect(same, name).toMatchObject({ ink, main, mine });
  }
});

test("an own text changes the buttons, and the sent messages of Tutti only", () => {
  const text = "#401020";
  for (const contrast of [0, highContrast]) {
    const set = themeOf({ ...rose, contrast });
    expect(themeOf({ ...rose, contrast, colors: { text } })).toMatchObject({
      ink: text,
      main: text,
      mine: set.mine,
      onMine: set.onMine,
    });
  }
  expect(themeOf({ theme: themes.light, colors: { text } }).mine).toBe(text);
});

/** The colors of the icon of a network, as the browser paints them. */
const iconOf = (page: Page, network: string) =>
  page
    .locator(`[data-network="${network}"]`)
    .first()
    .evaluate((tile) => ({
      tile: getComputedStyle(tile).backgroundColor,
      sign: getComputedStyle(tile.querySelector("svg") as Element).stroke,
    }));
const white = "rgb(255, 255, 255)";
const ink = "rgb(24, 25, 27)";
const gray = "rgb(228, 228, 224)";

test("a network is a white sign on a tile in its color, and a yellow line marks the destination", async ({
  page,
  hub,
}) => {
  await openSettings(page, "Rules by network");
  await expect.poll(() => iconOf(page, "slack")).toEqual({ tile: "rgb(74, 21, 75)", sign: white });
  expect(await iconOf(page, "irc")).toEqual({ tile: gray, sign: ink });
  await change(hub, { theme: "THEME_DARK" });
  await expect.poll(() => iconOf(page, "slack")).toEqual({ tile: "rgb(131, 69, 138)", sign: white });
  await change(hub, { theme: "THEME_LIGHT" });

  await button(page, "Chats").click();
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Sam Rivera, WhatsApp/ })
    .click();
  const next = nextMessage(page, "WhatsApp").locator('[data-network="whatsapp"]');
  await expect(next).toHaveCSS("background-color", "rgb(18, 140, 74)");
  await expect(next).toHaveCSS("box-shadow", /^rgb\(255, 221, 51\) 0px 0px 0px 3px, rgba\(0, 0, 0, 0\)/);
  // White is not visible on a white page, so it has a thin edge.
  await change(hub, { colors: { highlight: "#FFFFFF" } });
  await expect(next).toHaveCSS("box-shadow", /^rgb\(255, 255, 255\) 0px 0px 0px 3px, rgb\(138, 140, 144\)/);

  await change(hub, { networkIconsOneColor: true });
  await expect(next).toHaveCSS("background-color", gray);
});

test("the number of people who get the next message has an edge when its color is the one of the page", async ({
  page,
  hub,
}) => {
  const { chats } = await hub.call("ListChats");
  const id = (name: string) => chats.find((c: Json) => c.title === name).personId;
  await hub.call("CreateTeam", {
    name: "Climbers",
    acceptRelay: true,
    members: [
      { personId: id("Bob Chen"), network: "sms" },
      { personId: id("Carol Diaz"), network: "slack" },
    ],
  });
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Climbers/ })
    .click();
  const count = nextMessage(page).getByText("2", { exact: true }).locator("..");
  await expect(count).toHaveCSS("box-shadow", /^rgba\(0, 0, 0, 0\)/);
  await change(hub, { colors: { highlight: "#FFFFFF" } });
  await expect(count).toHaveCSS("box-shadow", "rgb(138, 140, 144) 0px 0px 0px 1px");
});

test("the theme selects the version of a set, and a set has its own destination color", async ({
  page,
  hub,
}) => {
  const surface = () => page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor);
  const set = (name: string) => button(page, `Colours ${name}`);
  const theme = (name: string) => button(page, name).click();
  await openSettings(page, "Appearance");
  await theme("Light");
  await expect(set("Tutti")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Destination colour Blue").click();
  await set("Monokai").click();
  await expect(set("Monokai")).toHaveAttribute("aria-pressed", "true");
  await expect.poll(surface).toBe("rgb(250, 250, 245)");
  await expect(button(page, "Destination colour Yellow")).toHaveAttribute("aria-pressed", "true");
  await theme("Dark");
  await expect.poll(surface).toBe("rgb(39, 40, 34)");
  await theme("Black");
  await expect.poll(surface).toBe("rgb(0, 0, 0)");
  await expect.poll(() => saved(hub)).toMatchObject({ colorSet: "COLOR_SET_MONOKAI", theme: "THEME_BLACK" });

  // The destination color is an option of its own.
  await button(page, "Destination colour Orange").click();
  await expect.poll(() => saved(hub)).toMatchObject({ colors: { highlight: "#FFB37A" } });
  await expect(set("Monokai")).toHaveAttribute("aria-pressed", "true");

  // The colors of the user go over the set, and a set removes them.
  await unfold(page);
  await page.getByLabel("Color code: Background").fill("#FFFFFF");
  await expect.poll(surface).toBe(white);
  await expect(set("Monokai")).toHaveAttribute("aria-pressed", "false");
  await theme("Light");
  await set("Ocean").click();
  await expect.poll(surface).toBe("rgb(246, 250, 253)");
});

test("the page has the theme and the contrast of the device until the user selects them", async ({
  page,
  hub,
}) => {
  const look = () =>
    page
      .getByRole("heading")
      .first()
      .evaluate((e) => ({
        page: getComputedStyle(document.documentElement).backgroundColor,
        scheme: getComputedStyle(document.documentElement).colorScheme,
        ink: getComputedStyle(e).color,
      }));
  await change(hub, { theme: "THEME_UNSPECIFIED" });
  await page.emulateMedia({ colorScheme: "light" });
  await expect.poll(look).toEqual({ page: white, scheme: "light", ink });
  await page.emulateMedia({ colorScheme: "dark" });
  await expect.poll(look).toEqual({ page: "rgb(28, 29, 32)", scheme: "dark", ink: "rgb(242, 242, 240)" });
  await page.emulateMedia({ colorScheme: "light", contrast: "more" });
  await expect.poll(look).toEqual({ page: white, scheme: "light", ink: "rgb(0, 0, 0)" });
  await change(hub, { contrast: "CONTRAST_NORMAL" });
  await expect.poll(look).toEqual({ page: white, scheme: "light", ink });
  await change(hub, { contrast: "CONTRAST_HIGH", theme: "THEME_BLACK" });
  await expect.poll(look).toEqual({ page: "rgb(0, 0, 0)", scheme: "dark", ink: white });
});
