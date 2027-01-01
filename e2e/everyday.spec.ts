import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, openHidden, openSettings, select, test } from "./hub.ts";

const passphrase = "open sesame";
const settings = async (hub: Hub) => (await hub.call("GetSettings")).settings;
const flip = (page: Page, name: string) => page.getByRole("switch", { name, exact: true }).click();
const lock = (page: Page) => page.getByRole("region", { name: "Lock", exact: true });
const undone = (page: Page) => page.getByRole("status").filter({ hasText: "Notify me" });

/** Hides or shows the page, as a change of the tab does. */
const setVisible = (page: Page, state: "hidden" | "visible") =>
  page.evaluate((now) => {
    Object.defineProperty(document, "visibilityState", { value: now, configurable: true });
    document.dispatchEvent(new Event("visibilitychange"));
  }, state);

test("the settings open on the everyday page, and its options are the ones of the other pages", async ({
  page,
  hub,
}, info) => {
  await page.setViewportSize({ width: 1360, height: 1080 });
  await button(page, "Settings").click();
  await expect(page.getByRole("heading", { name: "Everyday settings", exact: true })).toBeVisible();
  await page.screenshot({ path: info.outputPath("everyday.png") });
  await button(page, "Dark").click();
  await button(page, "Roomy").click();
  await flip(page, "Write a draft when a message arrives");
  await flip(page, "Suggest chats of the same person");
  await flip(page, "Build threads from quotes");
  await flip(page, "Tell people I read their message");
  await button(page, "Command and Enter").click();
  await expect
    .poll(() => settings(hub))
    .toMatchObject({
      theme: "THEME_DARK",
      density: "DENSITY_ROOMY",
      assistant: { level: "ASSISTANT_LEVEL_ASK" },
      noMergeSuggestions: true,
      quotesInChat: true,
      readReceipts: true,
    });

  // A value opens the option on its page.
  for (const [line, title, option] of [
    ["Text size: As on this device", "Appearance", "Text"],
    ["Language of Tutti: English", "Appearance", "Language"],
    ["Undo send: Off", "Chats and messages", "Undo send"],
    ["Quiet hours: As on this device", "Notifications", "Also every night"],
  ] as const) {
    await button(page, "Everyday settings").click();
    await button(page, line).click();
    await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
    await expect(page.getByRole("group", { name: option, exact: true })).toHaveCSS("outline-style", "solid");
  }
  await select(page, "Also every night", "22:00 to 07:00");
  await button(page, "Everyday settings").click();
  await expect(button(page, "Quiet hours: 22:00 to 07:00")).toBeVisible();
  await page.getByRole("button", { name: /^Who can still reach you: / }).click();
  await expect(dialog(page)).toContainText("These chats tell you in every space");
  await dialog(page)
    .getByRole("button", { name: /^Bob Chen/ })
    .click();
  await page.keyboard.press("Escape");
  await expect(button(page, "Who can still reach you: Bob Chen")).toBeVisible();
});

test("a phone also shows the language of Tutti", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Everyday settings");
  await button(page, "Language of Tutti: English").click();
  await expect(page.getByRole("heading", { name: "Appearance", exact: true })).toBeVisible();
  const language = page.getByRole("group", { name: "Language", exact: true });
  await expect(language).toHaveCSS("outline-style", "solid");
  await expect(language).toContainText("English");
});

test("one choice changes what tells the user", async ({ page, hub }) => {
  await button(page, "Settings").click();
  const ways = async () => (await settings(hub)).notifications?.ways ?? {};
  await expect(button(page, "People")).toHaveCount(2); // Also the page in the menu.
  const amount = (name: string) =>
    page.getByRole("group", { name: "Notify me" }).getByRole("button", { name, exact: true });
  await expect(amount("People")).toHaveAttribute("aria-pressed", "true");
  await amount("Nothing").click();
  await expect(amount("Nothing")).toHaveAttribute("aria-pressed", "true");
  // A message that did not leave always tells the user.
  await expect.poll(async () => Object.keys(await ways()).includes("failed")).toBe(false);
  await expect.poll(async () => (await ways()).person).toBeDefined();
  expect((await ways()).person.banner ?? false).toBe(false);
  await expect(undone(page)).toHaveCount(0);
  await amount("People").click();
  await expect(amount("People")).toHaveAttribute("aria-pressed", "true");
  await amount("Everything").click();
  await expect.poll(async () => (await ways()).team?.banner).toBe(true);

  // A table of the user is none of the three.
  await button(page, "Notifications").click();
  await page.getByRole("checkbox", { name: "A team writes: sound" }).click();
  await button(page, "Everyday settings").click();
  for (const name of ["Everything", "People", "Nothing"])
    await expect(amount(name)).toHaveAttribute("aria-pressed", "false");
});

test("Tutti locks one minute after the user leaves", async ({ page, hub }) => {
  await page.clock.install();
  await button(page, "Settings").click();
  const option = page.getByRole("switch", { name: "Lock Tutti when I leave" });
  await expect(option).not.toBeChecked();
  // Without a passphrase nobody can open the lock, so the option asks for one.
  await option.click();
  await dialog(page).getByLabel("New passphrase", { exact: true }).fill(passphrase);
  await dialog(page).getByLabel("New passphrase again").fill(passphrase);
  await button(page, "Save the passphrase").click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(option).toBeChecked();
  await expect(option).toBeDisabled();
  await expect(page.getByText("Unlock the hidden chats to change it")).toBeVisible();
  await expect(button(page, "Hidden chats: Locked")).toBeVisible();
  expect((await settings(hub)).lockOnLeave).toBe(true);

  await setVisible(page, "hidden");
  await page.clock.runFor(50_000);
  await setVisible(page, "visible");
  await page.clock.runFor(30_000); // The time starts again at each leave.
  await setVisible(page, "hidden");
  await page.clock.runFor(50_000);
  await expect(lock(page)).toHaveCount(0);
  await page.clock.runFor(20_000);
  await setVisible(page, "visible");
  await expect(lock(page)).toBeVisible();
  await page.reload();
  await expect(lock(page)).toBeVisible();
  await page.getByLabel("Passphrase", { exact: true }).fill(passphrase);
  await button(page, "Unlock").click();
  await expect(lock(page)).toHaveCount(0);

  // The person who knows the passphrase can turn it off.
  await openSettings(page, "Privacy and data");
  await openHidden(page, passphrase);
  await button(page, "Everyday settings").click();
  await expect(option).toBeEnabled();
  await option.click();
  await expect(option).not.toBeChecked();
  await setVisible(page, "hidden");
  await page.clock.runFor(120_000);
  await setVisible(page, "visible");
  await expect(lock(page)).toHaveCount(0);
});

test("a page that opens after a long time away is locked", async ({ page }) => {
  await page.clock.install();
  await button(page, "Settings").click();
  await flip(page, "Lock Tutti when I leave");
  await dialog(page).getByLabel("New passphrase", { exact: true }).fill(passphrase);
  await dialog(page).getByLabel("New passphrase again").fill(passphrase);
  await button(page, "Save the passphrase").click();
  await expect(dialog(page)).toHaveCount(0);
  await setVisible(page, "hidden");
  await page.clock.setSystemTime(Date.now() + 120_000);
  await page.reload();
  await expect(lock(page)).toBeVisible();
});

test("a phone has the everyday settings in one column", async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Settings").click();
  await expect(page.getByText("The 20 that most people change")).toBeVisible();
  await page.screenshot({ path: info.outputPath("menu-phone.png") });
  await page.getByRole("button", { name: /^Everyday settings/ }).click();
  await page.setViewportSize({ width: 390, height: 1900 });
  const titles = await page.getByRole("heading").allTextContents();
  expect(titles.slice(-5)).toEqual(["Look", "Chats", "Writing", "Notifications", "Privacy"]);
  await page.screenshot({ path: info.outputPath("everyday-phone.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});
