import type { Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  leaveFirstScreen,
  openSettings,
  select,
  test,
  unfold,
} from "./hub.ts";

const settingsOf = async (hub: Hub): Promise<Json> => (await hub.call("GetSettings")).settings;
const row = (page: Page, name: string) => page.getByRole("group", { name, exact: true });
const toggle = (page: Page, name: string) => page.getByRole("switch", { name, exact: true });
const box = async (part: Locator) => {
  const found = await part.boundingBox();
  if (!found) throw new Error("the part is not on the page");
  return found;
};

test.describe("with the values of a new user", () => {
  test.use({ startValues: true });

  test("the chats page starts as its mockup", async ({ page, hub }) => {
    await openSettings(page, "Chats and messages");
    for (const name of ["Keep the order while you look", "Archive quiet chats", "Ask before a first message"])
      await expect(toggle(page, name)).toHaveAttribute("aria-checked", "true");
    await expect(row(page, "Archive quiet chats")).toContainText("After 30 days without a message");
    await expect(button(page, "Open Tutti on: Last chat")).toBeVisible();
    await expect(row(page, "Undo send")).toContainText("5 s");
    // These are the start values, so the page has nothing to reset.
    await expect(button(page, "Reset this page")).toHaveCount(0);
    await expect(page.getByRole("button", { name: /^Changed by you/ })).toHaveCount(0);
    await toggle(page, "Archive quiet chats").click();
    await expect.poll(async () => (await settingsOf(hub)).archiveAfterDays ?? 0).toBe(0);
    await button(page, "Reset this page").click();
    await expect.poll(async () => (await settingsOf(hub)).archiveAfterDays).toBe(30);
  });
});

test("the options that few people change wait behind one row", async ({ page }) => {
  await openSettings(page, "Chats and messages");
  await expect(button(page, "More options")).toHaveAttribute("aria-expanded", "false");
  await expect(row(page, "Quick reactions")).toHaveCount(0);
  await button(page, "More options").click();
  for (const name of ["Open a thread", "Quick reactions", "Where Tutti translates", "Save files by itself"])
    await expect(row(page, name)).toBeVisible();
  await expect(page.getByText("What other people see", { exact: true })).toBeVisible();
  await button(page, "More options").click();
  await expect(row(page, "Quick reactions")).toHaveCount(0);

  // The search of the settings opens the row by itself.
  await page.getByLabel("Search the settings").fill("quick reactions");
  await page
    .getByRole("list", { name: "Options" })
    .getByRole("button", { name: /^Quick reactions/ })
    .click();
  await expect(row(page, "Quick reactions")).toHaveCSS("outline-style", "solid");
});

test("the two keys that send have the sizes of the mockup", async ({ page }) => {
  await openSettings(page, "Chats and messages");
  const keys = row(page, "Send with");
  expect((await box(keys.getByRole("button", { name: "Enter", exact: true }))).width).toBe(40);
  expect((await box(keys.getByRole("button", { name: "Command and Enter" }))).width).toBe(56);
  await button(page, "Everyday settings").click();
  expect((await box(keys.getByRole("button", { name: "Enter", exact: true }))).width).toBe(38);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(button(page, "Back")).toBeVisible();
  const [one, two] = [
    await box(keys.getByRole("button", { name: "Enter", exact: true })),
    await box(keys.getByRole("button", { name: "Command and Enter" })),
  ];
  expect(one.width).toBe(two.width);
  expect(one.width).toBeGreaterThan(140);
});

test("a selected language has a check, and no gray background", async ({ page }) => {
  await openSettings(page, "Chats and messages");
  await button(page, "Languages you read: English").click();
  const english = dialog(page).getByRole("button", { name: "English", exact: true });
  await expect(english).toHaveAttribute("aria-pressed", "true");
  await expect(english.locator("svg")).toHaveCount(1);
  await expect(english).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  await expect(dialog(page).getByRole("button", { name: "Deutsch" }).locator("svg")).toHaveCount(0);
});

test("the fonts of the mockup are first, and a phone shows only them before a search", async ({ page }) => {
  await openSettings(page, "Everyday settings");
  await button(page, "Fonts: 2 in use").click();
  const fonts = page.getByRole("group", { name: "Fonts", exact: true }).getByRole("button");
  await expect(fonts.nth(0)).toContainText("Geist");
  await expect(fonts.nth(1)).toContainText("Inter");
  await expect(fonts.nth(11)).toContainText("Comic Neue");
  expect((await box(fonts.nth(1))).height).toBe(60);
  expect(await fonts.count()).toBeGreaterThan(20);
  const [first, second] = [
    await box(page.getByRole("radio", { name: "Tutti itself: Geist" })),
    await box(page.getByRole("radio", { name: "Messages: Geist" })),
  ];
  expect(Math.round(first.width)).toBe(Math.round(second.width));
  await expect(page.getByRole("radio", { name: "Tutti itself: Geist" })).toHaveCSS(
    "border-top-left-radius",
    "16px",
  );

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(fonts).toHaveCount(13); // The font of the device too.
  await expect(page.getByText("Where fonts come from")).toHaveCount(0);
  await page.getByLabel("Find a font in Google Fonts").fill("roboto mono");
  await expect(fonts).toHaveCount(1);
});

test("the gestures of a phone fit beside their names, and the rare ones wait", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Gestures");
  const pin = button(page, "Long swipe right: Pin");
  const title = await box(page.getByText("Long swipe right", { exact: true }).first());
  const menu = await box(pin);
  expect(Math.abs(menu.y + menu.height / 2 - (title.y + title.height / 2))).toBeLessThan(2);
  expect(menu.width).toBeLessThan((await box(button(page, "Swipe right: Draft a reply"))).width);
  expect((await box(button(page, "Tap once: Hide or show the buttons"))).width).toBe(170);
  await expect(page.getByRole("button", { name: /^Two fingers up: / })).toHaveCount(0);
  await unfold(page);
  await select(page, "Two fingers up", "Nothing");
  await expect.poll(async () => (await settingsOf(hub)).twoFingersUp).toBe("CHAT_ACTION_NONE");
});

test("the distance of a swipe goes over all the slider, but never to nothing", async ({ page, hub }) => {
  await openSettings(page, "Gestures");
  const distance = page.getByRole("slider", { name: "Swipe distance" });
  await distance.fill("0");
  await expect.poll(async () => (await settingsOf(hub)).swipeDistance).toBe(5);
  // The value is 5 already, and the slider shows nothing else.
  await distance.fill("0");
  await expect(distance).toHaveValue("5");
  await expect(row(page, "Swipe distance")).toContainText("5%");
  await distance.fill("100");
  await expect.poll(async () => (await settingsOf(hub)).swipeDistance).toBe(100);
});

test("the sliders and the choices of the page Appearance are as in its mockup", async ({ page, hub }) => {
  await openSettings(page, "Appearance");
  const top = async (name: string) => (await box(row(page, name))).y;
  // A choice, a slider, and a switch give their height to the row, with the line above it.
  expect((await top("Clock")) - (await top("Network names"))).toBe(63);
  expect((await top("Chat list width")) - (await top("Corners"))).toBe(61);
  expect((await top("Longest line of a message")) - (await top("Fold it by itself"))).toBe(61);
  for (const name of ["Dark", "Roomy", "My size", "Lines", "12 h"])
    expect((await box(button(page, name).locator(".."))).height).toBe(46);
  const fonts = page.getByRole("button", { name: /^Fonts, / });
  expect((await box(fonts)).height).toBe(46);

  for (const [name, from, to, option] of [
    ["Text size", 13, 20, "textPx"],
    ["Corners", 0, 22, "corners"],
    ["Chat list width", 260, 480, "listWidth"],
    ["Longest line", 320, 900, "lineWidth"],
  ] as const) {
    const slider = page.getByRole("slider", { name });
    await expect(slider).toHaveAttribute("min", `${from}`);
    await expect(slider).toHaveAttribute("max", `${to}`);
    for (const end of [from, to]) {
      await slider.fill(`${end}`);
      await expect.poll(async () => (await settingsOf(hub))[option] ?? 0).toBe(end);
    }
  }
  await fonts.click();
  const end = async (part: Locator) => (await box(part)).y + (await box(part)).height;
  const places = page.getByRole("radiogroup", { name: "Where the font goes" });
  expect((await box(button(page, "Use one font everywhere"))).y - (await end(places))).toBe(20);
  const kind = button(page, "Serif");
  const list = page.getByRole("group", { name: "Fonts", exact: true });
  expect((await box(list)).y - (await end(kind))).toBe(12);
});

test("the rows of the chats have their height on a phone, and a compact one has no number", async ({
  page,
  hub,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "New for you" });
  const chats = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: /^[^:]+, / });
  const bob = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: /^Bob Chen, .*unread/ });
  await expect(bob.getByText(/^\d+$/)).toHaveCount(1);
  const step = async () => (await box(chats.nth(1))).y - (await box(chats.nth(0))).y;
  expect(await step()).toBe(68);
  for (const [density, height] of [
    ["DENSITY_COMPACT", 38],
    ["DENSITY_ROOMY", 84],
  ] as const) {
    await hub.call("UpdateSettings", { settings: { ...(await settingsOf(hub)), density } });
    await expect.poll(step).toBe(height);
    await expect(bob.getByText(/^\d+$/)).toHaveCount(density === "DENSITY_COMPACT" ? 0 : 1);
  }
});

test("a clock with 12 hours writes small letters", async ({ page, hub }) => {
  await hub.call("UpdateSettings", { settings: { ...(await settingsOf(hub)), clock: "CLOCK_12" } });
  await openSettings(page, "Appearance");
  await expect(page.getByText("9:42 am", { exact: true })).toBeVisible();
  await hub.call("UpdateSettings", { settings: { ...(await settingsOf(hub)), clock: "CLOCK_24" } });
  await expect(page.getByText("09:42", { exact: true })).toBeVisible();
});

test.describe("with real accounts", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("SMS asks where the messages come from, after the name of the account", async ({ page }) => {
    await leaveFirstScreen(page);
    await openSettings(page, "Networks");
    await button(page, "Add an account").first().click();
    await dialog(page).getByRole("button", { name: /^SMS/ }).click();
    await page.getByLabel("Name in Tutti").fill("Work");
    await button(page, "Next").click();
    await expect(dialog(page)).toContainText("Choose where your SMS come from.");
    await dialog(page)
      .getByRole("button", { name: /^Your Android phone/ })
      .click();
    await expect(dialog(page)).toContainText("Open the Tutti app on your Android phone.");
  });
});
