import type { Locator, Page } from "@playwright/test";
import { type OptionInfo, optionsOn } from "../apps/client/src/options.ts";
import {
  button,
  dialog,
  expect,
  type Hub,
  lockAgain,
  messages,
  openHidden,
  openSettings,
  select,
  sendWith,
  setPassphrase,
  test,
  unfold,
} from "./hub.ts";

const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
/** Selects a choice of a menu that opens a sheet. */
const choose = async (page: Page, menu: string, name: string) => {
  await page.getByRole("button", { name: new RegExp(`^${menu}: `) }).click();
  await page.getByRole("menu").getByRole("button", { name, exact: true }).click();
};
const optionsOf = async (hub: Hub, title: string) => {
  const { chats } = await hub.call("ListChats");
  return chats.find((c: { title: string }) => c.title === title).options;
};

test("a person has values that win over the network", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 1200 });
  await openSettings(page, "Rules by network");
  // "Always" deletes nothing. The next time asks.
  await select(page, "Keep messages for Slack", "Always");
  await button(page, "Keep messages for Slack: Always").click();
  await expect(dialog(page)).toHaveAttribute("aria-label", "Keep messages for 1 year?");
  await button(page, "Delete, then keep 1 year").click();
  await expect(button(page, "Keep messages for Slack: 1 year")).toBeVisible();
  await page.screenshot({ path: info.outputPath("rules.png") });

  await choose(page, "Add a person or a team", "Bob Chen");
  const sheet = page.getByRole("dialog", { name: "Chat options" });
  await sheet.getByRole("button", { name: "More", exact: true }).click();
  const more = page.getByRole("dialog", { name: "More", exact: true });
  await more.getByRole("switch", { name: "Always tell me" }).click();
  await select(page, "Size of the text", "22 px");
  await expect(button(page, "Size of the text: 22 px")).toBeVisible();
  await select(page, "Undo send in this chat", "Off");
  await button(page, "Reply language in this chat: Same").click();
  const menu = page.getByRole("menu", { name: "Reply language in this chat" });
  await menu.getByRole("button", { name: "French" }).click();
  await menu.getByRole("button", { name: "German" }).click();
  await page.keyboard.press("Escape");
  await expect(button(page, "Reply language in this chat: French or German")).toBeVisible();
  // A longer time than the wider rule deletes nothing now, but later it does.
  await choose(page, "Keep messages in this chat", "90 days");
  const question = page.getByRole("dialog", { name: "Keep messages for 90 days?" });
  await question.getByRole("button", { name: "Delete, then keep 90 days" }).click();
  await expect(button(page, "Keep messages in this chat: 90 days")).toBeVisible();
  // "Always" deletes nothing, so it asks nothing.
  await select(page, "Keep messages in this chat", "Always");
  await expect(button(page, "Keep messages in this chat: Always")).toBeVisible();
  await page.screenshot({ path: info.outputPath("person.png") });
  await more.getByRole("button", { name: "Close" }).click();
  await sheet.getByRole("button", { name: "Close" }).click();
  await expect(
    page.getByText("Always rings. Text 22 px. No undo send. French or German. Keep all messages."),
  ).toBeVisible();
  expect(await optionsOf(hub, "Bob Chen")).toMatchObject({
    alwaysNotify: true,
    textPx: 22,
    undoSendSeconds: 0,
    replyLanguages: ["French", "German"],
    keepDays: 0,
  });

  // A network with files also has the choices for them.
  await choose(page, "Add a person or a team", "Carol Diaz");
  const carol = page.getByRole("dialog", { name: "Chat options" });
  await carol.getByRole("button", { name: "Do not save" }).click();
  await carol.getByRole("button", { name: "More", exact: true }).click();
  await select(page, "Save files by itself", "Photos only");
  await more.getByRole("button", { name: "Close" }).click();
  await carol.getByRole("button", { name: "Close" }).click();
  await expect(page.getByText("Save files: photos only. Does not save photos.")).toBeVisible();

  // The text of the messages has this size, and a message leaves at once.
  await button(page, "Chats").click();
  await row(page, "Bob Chen").click();
  const text = messages(page).getByText("in the train");
  await expect(text).toHaveCSS("font-size", "22px");
  await row(page, "Carol Diaz").click();
  await expect(messages(page).getByRole("article").first()).toBeVisible();
  await row(page, "Bob Chen").click();
  await sendWith(page, "SMS");
  await page.getByLabel("Message", { exact: true }).fill("Now");
  await page.keyboard.press("Enter");
  await expect.poll(async () => (await hub.sent()).length).toBe(1);
});

test("the table of the rules tells when more networks follow", async ({ page }) => {
  const table = page.getByRole("table", { name: "Values by network" });
  const more = page.getByText(/^Scroll sideways for all the \d+ networks\.$/);
  await page.setViewportSize({ width: 1000, height: 1100 });
  await openSettings(page, "Rules by network");
  await expect(more).toBeInViewport();
  await expect(table.getByText("WhatsApp", { exact: true })).toHaveCSS("font-size", "13px");
  await expect(table.getByText("Read receipts", { exact: true })).toHaveCSS("font-size", "14px");
  await page.setViewportSize({ width: 2200, height: 1100 });
  await expect(more).toHaveCount(0);
});

test("the reset of the rules also clears the language of the replies", async ({ page, hub }) => {
  await openSettings(page, "Rules by network");
  await select(page, "Reply language everywhere", "French");
  await button(page, "Reset this page").click();
  await expect(button(page, "Reply language everywhere: Theirs")).toBeVisible();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  expect((await hub.call("GetSettings")).settings.replyLanguage ?? "").toBe("");
});

test("a phone shows the values of one network at a time", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Settings").click();
  await page.getByRole("button", { name: /^Rules by network/ }).click();
  await expect(page.getByRole("table")).toHaveCount(0);
  await expect(button(page, "Undo send everywhere: Off")).toBeVisible();
  await button(page, "SMS").click();
  await expect(button(page, "SMS")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("group", { name: "Read receipts" })).toContainText("SMS has none");
  await select(page, "Undo send for SMS", "10 s");
  await expect(button(page, "Undo send for SMS: 10 s")).toBeVisible();
  await expect(button(page, "Quiet hours for SMS: Same, Device")).toBeVisible();
  await page.screenshot({ path: info.outputPath("rules-phone.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  const { settings } = await hub.call("GetSettings");
  expect(settings.networkRules).toEqual({ sms: { undoSendSeconds: 10 } });
  await button(page, "Everywhere").click();
  await expect(button(page, "Undo send everywhere: Off")).toBeVisible();
});

test.describe("with a registration at Google and Apple", () => {
  // These accounts of the user are options only then.
  test.use({ google: true, withAppleLogin: true });

  test("the search of a phone has only the options of a phone", async ({ page, hub }) => {
    test.slow(); // A page without an option costs three seconds.
    await setAll(page, hub);
    await page.setViewportSize({ width: 390, height: 844 });
    await button(page, "Back").click();
    const back = () => button(page, "Back").click();
    // The page of the networks starts with their list, and the options are one step further.
    const options = optionsOn(true, false).filter((o) => o.tab !== "networks");
    expect(await missingOptions(page, options, back)).toEqual([]);
  });

  test("the search knows each option, and opens its page", async ({ page, hub }, info) => {
    await setAll(page, hub);
    const allOptions = optionsOn(false, false);
    expect(await missingOptions(page, allOptions)).toEqual([]);

    const search = page.getByLabel("Search the settings");
    await expect(search).toHaveAttribute("placeholder", `Search ${allOptions.length} settings`);
    await search.fill("enter key");
    const options = page.getByRole("list", { name: "Options" });
    await expect(options.getByRole("listitem")).toHaveCount(1);
    await page.screenshot({ path: info.outputPath("search.png") });
    await button(page, "Send with, in Chats and messages").click();
    const found = page.getByRole("group", { name: "Send with", exact: true });
    await expect(found).toBeInViewport();
    await expect(found).toHaveCSS("outline-style", "solid");
    await expect(found).toHaveCSS("outline-style", "none", { timeout: 6000 });
    await search.fill("nothing like this");
    await expect(options).toHaveCount(0);
  });
});

test("the reset of the networks asks before it deletes messages", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, keepDays: 90, networkRules: { slack: { keepDays: 0 } } },
  });
  await openSettings(page, "Rules by network");
  // The example data has no message that is old enough.
  let asked: unknown;
  await page.route("**/GetStorage", (r) => {
    asked = r.request().postDataJSON();
    return r.fulfill({ json: { oldMessages: "7" } });
  });
  const reset = button(page, "Reset this page");
  const question = page.getByRole("dialog", { name: "Keep messages as the wider rule says?" });
  await reset.click();
  await expect(question).toContainText("Tutti deletes 7 messages.");
  expect(asked).toEqual({ check: { resetNetworks: true } });
  await question.getByRole("button", { name: "Keep all messages" }).click();
  await expect(question).toHaveCount(0);
  await expect(button(page, "Keep messages for Slack: Always")).toBeVisible();
  expect((await hub.call("GetSettings")).settings.networkRules).toEqual({ slack: { keepDays: 0 } });
  await reset.click();
  await question.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(reset).toHaveCount(0);
  expect((await hub.call("GetSettings")).settings.networkRules).toBeUndefined();

  // Without a message to delete, there is no question.
  await page.unroute("**/GetStorage");
  await select(page, "Undo send for SMS", "10 s");
  await reset.click();
  await expect(reset).toHaveCount(0);
  await expect(question).toHaveCount(0);
});

/** The options of the search that are not on their page. */
async function missingOptions(page: Page, options: OptionInfo[], next = async () => {}): Promise<string[]> {
  const missing: string[] = [];
  const folded = page.getByRole("button", { name: "More options", exact: true, expanded: false });
  for (const tab of new Set(options.map((o) => o.tab))) {
    await page.getByLabel("Search the settings").fill("");
    await page.getByRole("button", { name: names[tab], exact: true }).click();
    await expect(page.getByRole("heading", { name: names[tab], exact: true }).first()).toBeVisible();
    for (const { title } of options.filter((o) => o.tab === tab)) {
      const group = page.getByRole("group", { name: title, exact: true });
      const one = group
        .or(page.getByRole("row", { name: title, exact: true }))
        .or(button(page, title)) // A row that opens something.
        .first();
      const isThere = (part: Locator) =>
        part.waitFor({ state: "attached", timeout: 3000 }).then(
          () => true,
          () => false,
        );
      // An option can be behind "More options", which the search opens by itself.
      if ((await isThere(one.or(folded).first())) && (await folded.count()) > 0) await unfold(page);
      if (!(await isThere(one))) missing.push(`${tab}: ${title}`);
    }
    await next();
  }
  return missing;
}

/** Opens the hidden options too, so that each page shows all its rows. */
async function setAll(page: Page, hub: Hub) {
  await page.addInitScript(() => Object.defineProperty(Notification, "permission", { get: () => "granted" }));
  await hub.call("SaveSpace", { space: { name: "Work", hours: { weekdays: [1], endMinute: 60 } } });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, archiveAfterDays: 30 } });
  await hub.call("AddCalendar", { name: "Work", url: `${hub.url}/fake/calendar.ics` });
  await page.reload();
  await openSettings(page, "Privacy and data");
  await setPassphrase(page, "open sesame");
  await openHidden(page, "open sesame");
  await expect(button(page, lockAgain)).toBeVisible();
}

const names: Record<string, string> = {
  everyday: "Everyday settings",
  account: "Account",
  networks: "Networks",
  spaces: "Spaces",
  look: "Appearance",
  chats: "Chats and messages",
  notifications: "Notifications",
  gestures: "Gestures",
  rules: "Rules by network",
  assistant: "Assistant",
  privacy: "Privacy and data",
  advanced: "Advanced",
  version: "Version",
  people: "People",
};

test("the menu of the settings tells the state of the networks", async ({ page }) => {
  await button(page, "Settings").click();
  const networks = page.getByRole("button", { name: "Networks", exact: true });
  await expect(networks).toContainText(/\d+ networks$/);
  await page.route("**/ListAccounts", async (r) => {
    const answer = await r.fetch();
    const body = await answer.json();
    body.accounts[0].state = "ACCOUNT_STATE_FAILED";
    await r.fulfill({ response: answer, json: body });
  });
  await page.reload();
  await button(page, "Settings").click();
  await expect(networks).toContainText(/\d+ networks, 1 needs you$/);
});

test("the pinned chats can be quiet at night, and a failed message stays", async ({ page, hub }) => {
  await openSettings(page, "Chats and messages");
  const fails = page.getByRole("group", { name: "If sending fails" });
  await expect(fails.getByRole("button")).toHaveText("Keep it here and ask me");
  await button(page, "Organise the sections").click();
  await button(page, "Mute Pinned").click();
  await expect(button(page, "Delete section")).toHaveCount(0);
  await button(page, "Mute at night and on weekends").click();
  await expect.poll(async () => (await hub.call("GetSettings")).settings.quietPinned).toBe(true);
  await button(page, "Mute Pinned").click();
  await button(page, "Unmute at night and on weekends").click();
  await expect.poll(async () => (await hub.call("GetSettings")).settings.quietPinned).toBeUndefined();
});

test("a key locks Tutti now, and a new page is locked too", async ({ page, hub }) => {
  await hub.call("SetPassphrase", { new: "open sesame" });
  await page.reload();
  await expect(row(page, "Bob Chen")).toBeVisible();
  await page.keyboard.press("Alt+Shift+K");
  const lock = page.getByRole("region", { name: "Lock", exact: true });
  await expect(lock).toBeVisible();
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await page.reload();
  await expect(lock).toBeVisible();
  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await button(page, "Unlock").click();
  await expect(row(page, "Bob Chen")).toBeVisible();
  await page.reload();
  await expect(row(page, "Bob Chen")).toBeVisible();
});

test("each press on a rule takes its next value", async ({ page, hub }) => {
  await openSettings(page, "Rules by network");
  const value = page.getByRole("button", { name: /^Undo send for SMS: / });
  const start = await value.getAttribute("aria-label");
  await value.click();
  await expect(value).not.toHaveAttribute("aria-label", start ?? "");
  await expect(page.getByRole("menu")).toHaveCount(0);
  for (let press = 0; press < 10 && (await button(page, start ?? "").count()) === 0; press++) {
    const now = (await value.getAttribute("aria-label")) ?? "";
    await value.press("Enter");
    await expect(value).not.toHaveAttribute("aria-label", now);
  }
  await expect(value).toHaveAttribute("aria-label", start ?? "");
  expect((await hub.call("GetSettings")).settings.networkRules?.sms?.undoSendSeconds).toBeUndefined();

  // A level can send a message, so it stays a list.
  await expect(page.getByRole("button", { name: /^Assistant for SMS: / })).toHaveAttribute(
    "aria-haspopup",
    "menu",
  );
});
