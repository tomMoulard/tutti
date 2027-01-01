import { readFile } from "node:fs/promises";
import type { Locator } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  messages,
  openActions,
  openMerged,
  openMore,
  openSettings,
  select,
  test,
  unfold,
} from "./hub.ts";

const field = "Message";
const chats = "Chats";
const row = (name: string) => new RegExp(`^${name}`);

test("receipts and the typing signal leave only after the user permits them", async ({ page, hub }) => {
  const signals = async () => (await hub.call("ListSignals")).signals ?? [];
  await openMerged(page, "Sam Rivera");
  // The user reads the messages before the permission, so they never get a receipt.
  await expect(messages(page)).toContainText("The client accepted");
  await expect(page.getByRole("button", { name: /^Sam Rivera/ })).toHaveAccessibleName(/SMS$/);
  await page.getByLabel(field, { exact: true }).fill("quiet");
  await page.getByLabel(field, { exact: true }).fill("");
  expect(await signals()).toEqual([]);

  await openSettings(page, "Chats and messages");
  await unfold(page);
  await page.getByRole("switch", { name: "Tell people that you read their message" }).click();
  await page.getByRole("switch", { name: "Show when you are typing" }).click();
  await button(page, "Rules by network").click();
  await expect(page.getByRole("row", { name: /^Read receipts/ })).toContainText("None");
  await select(page, "Typing signal for WhatsApp", "Off");

  await button(page, chats).click();
  await page.getByRole("button", { name: row("Dan Okafor") }).click();
  await expect.poll(signals).toEqual(["telegram read direct:@dan"]);
  await page.getByLabel(field, { exact: true }).fill("yes");
  await expect.poll(signals).toEqual(["telegram read direct:@dan", "telegram typing direct:@dan"]);
});

test("the chat shows who writes, and who read a message", async ({ page, hub }) => {
  await page.getByRole("button", { name: row("Dan Okafor") }).click();
  await expect(messages(page)).toContainText("Chess tonight?");
  // A person who writes in a different chat does not show here.
  await hub.call("TypeReceived", { network: "sms", fromAddress: "+33600000003" });
  await hub.call("TypeReceived", { network: "telegram", fromAddress: "@dan" });
  await expect(page.getByText("Dan is typing")).toBeVisible();
  await expect(page.getByText(/is typing$/)).toHaveCount(1);
  await hub.call("Receive", { network: "telegram", fromAddress: "@dan", body: "At eight?" });
  await expect(messages(page)).toContainText("At eight?");
  await expect(page.getByText("Dan is typing")).toHaveCount(0);

  await page.getByLabel(field, { exact: true }).fill("Yes, at eight");
  await button(page, "Send by Telegram").click();
  const mine = messages(page).getByRole("article").filter({ hasText: "Yes, at eight" });
  await expect(mine).toHaveAccessibleName(/^You, .*, sent$/);
  const [sent] = (await hub.call("ListSent")).messages;
  await hub.call("ReadReceived", {
    network: "telegram",
    conversationId: sent.conversationId,
    externalId: sent.externalId,
  });
  await expect(mine).toHaveAccessibleName(/^You, .*, read$/);
});

test("a link shows its page, and the option turns it off", async ({ page, hub }) => {
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await page.getByLabel(field, { exact: true }).fill(`Look: ${hub.url}/fake/page`);
  await button(page, "Send by SMS").click();
  const card = page.getByRole("link", { name: "Two rooms, 14 rue Oberkampf, 127.0.0.1" });
  await expect(card).toBeVisible();
  await expect(card).toBeInViewport();
  expect((await card.boundingBox())?.height).toBeCloseTo(179, 0);
  // The card has the page, so the text below it does not repeat the address.
  await expect(messages(page)).toContainText("Look:");
  await expect(messages(page)).not.toContainText("/fake/page");
  // The page comes before the text.
  const top = async (at: Locator) => (await at.boundingBox())?.y ?? 0;
  expect(await top(card)).toBeLessThan(await top(messages(page).getByText("Look:")));
  const picture = card.locator("img");
  await expect.poll(() => picture.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(480);
  await openSettings(page, "Chats and messages");
  await unfold(page);
  await page.getByRole("switch", { name: "Show link previews" }).click();
  await button(page, chats).click();
  await expect(messages(page)).toContainText("/fake/page");
  await expect(card).toHaveCount(0);
});

test("a calendar gives its busy times to a workflow with its own model", async ({ page, hub }) => {
  for (const name of ["named-one", "named-two"]) {
    await hub.call("SaveModel", { model: { name, baseUrl: `${hub.url}/fake/llm/v1`, model: name } });
  }
  await openSettings(page, "Assistant");
  await button(page, "named-two: Use").click();
  await button(page, "Use named-two").click();
  await expect(button(page, "named-one: Use")).toBeVisible();
  await openSettings(page, "Advanced");
  await page.getByLabel("Name of the calendar").fill("Work");
  await page.getByLabel("Private address in the iCal format").fill(`${hub.url}/fake/page`);
  await button(page, "Add the calendar").click();
  await expect(page.getByText("this address does not give a calendar")).toBeVisible();
  await page.getByLabel("Private address in the iCal format").fill(`${hub.url}/fake/calendar.ics`);
  await button(page, "Add the calendar").click();
  await expect(page.getByText(/^Next: Secret meeting/)).toBeVisible();

  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await page.getByLabel("Name", { exact: true }).fill("Propose");
  await button(page, "Chat: Select a chat").click();
  await button(page, "Bob Chen").last().click();
  await button(page, "Calendar").click();
  await expect(page.getByRole("region", { name: "Step" })).toContainText("never the name of an event");
  await button(page, "AI: Write a message").click();
  await page.getByLabel("What it should do").fill("Propose a time");
  await expect(button(page, "named-two")).toHaveAttribute("aria-pressed", "true");
  await button(page, "named-one").click();
  await button(page, "Save").click();
  const card = page.getByRole("region", { name: "Propose", exact: true });
  await button(page, "Details of Propose").click();
  await card.getByRole("button", { name: "Run now" }).click();
  const proposed = page.getByRole("region", { name: "Propose waits" });
  await expect(proposed).toContainText("named-one");
  await expect(proposed).toContainText("I see your calendar");
});

test("a reminder waits on the message, and a translation stays on the screen", async ({ page, hub }) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  const train = messages(page).getByRole("article").filter({ hasText: /train/ });
  const act = async (name: string) => {
    const sheet = await openActions(train);
    await sheet.getByRole("button", { name, exact: true }).click();
  };
  await act("Translate into English");
  await expect(train).toContainText("Translation of: I am in the train");
  // This model did not tell the language of the message.
  await expect(train.getByText("Translated", { exact: true })).toBeVisible();
  await button(page, "Show original").click();
  await expect(train).not.toContainText("Translation of");
  await expect(train.getByText("Original", { exact: true })).toBeVisible();
  // A person who reads two languages selects one for each message.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, languages: ["English", "French"] } });
  await act("Translate into French");
  await expect(train).toContainText("Translation of: I am in the train");
  await act("Remind me");
  await button(page, "Tomorrow morning").click();
  await expect(train).toContainText("reminder");
  await act("Change the reminder");
  await page.getByRole("button", { name: /^Remove the reminder of/ }).click();
  await expect(train).not.toContainText("reminder");
  expect(await hub.sent()).toEqual([]);

  // The hub shows the message again at the time.
  const { chats: all } = await hub.call("ListChats");
  const { personId } = all.find((c: { title: string }) => c.title === "Bob Chen");
  const { messages: list } = await hub.call("GetPersonChat", { personId });
  await hub.call("SetReminder", { messageId: list[0].id, at: new Date(Date.now() + 1500).toISOString() });
  await button(page, "Activity").first().click();
  // The job queue looks for planned jobs each 5 seconds.
  await expect(page.getByRole("list", { name: "Activity" })).toContainText("Reminder: I am in the train", {
    timeout: 15_000,
  });
});

test("a filter is a button above the chats", async ({ page }) => {
  await openSettings(page, "Chats and messages");
  await unfold(page);
  await button(page, "New filter").click();
  await page.getByLabel("Name of the filter").fill("Office");
  await page.getByLabel("Rule", { exact: true }).fill("network:slack colour:red");
  await expect(page.getByText('Tutti does not know "colour:red".')).toBeVisible();
  await page.getByLabel("Rule", { exact: true }).fill("network:slack not:alice");
  await expect(page.getByText("It shows 1 chat now.")).toBeVisible();
  await button(page, "Add the filter").click();
  await button(page, chats).click();
  const list = page.getByRole("list", { name: chats });
  await page.getByLabel("Find a chat").focus();
  await button(page, "Office").click();
  await expect(list.getByRole("button", { name: row("Carol Diaz") })).toBeVisible();
  await expect(list.getByRole("button", { name: row("Bob Chen") })).toHaveCount(0);
  await page.reload();
  await expect(button(page, "Office")).toHaveAttribute("aria-pressed", "true");
  await button(page, "All").click();
  await expect(list.getByRole("button", { name: row("Bob Chen") })).toBeVisible();
});

test("the clock, the emoji, the last chat, and the export follow the user", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, clock: "CLOCK_12", textEmoji: true, openLastChat: true, theme: "THEME_BLACK" },
  });
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await page.getByLabel(field, { exact: true }).fill("See you :) http://a:8/");
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:See you 🙂 http://a:8/"]);
  await expect(messages(page)).toContainText(/\d\d?:\d\d\s?[AP]M/i);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await openSettings(page, "Privacy and data");
  const wait = page.waitForEvent("download");
  await button(page, "Export everything").click();
  const file = await wait;
  expect(file.suggestedFilename()).toMatch(/^tutti-.*\.zip$/);
  expect((await readFile(await file.path())).subarray(0, 2).toString()).toBe("PK");
});

test("the messages in a different language have a translation", async ({ page, hub }) => {
  const receive = (body: string) =>
    hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  const translations = messages(page).getByText("Translated from French");
  await receive("Bonjour *Tom*");
  await openSettings(page, "Chats and messages");
  await unfold(page);
  await page.getByRole("switch", { name: "Translate messages" }).click();
  await button(page, "Chats").click();
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  // The user has no model yet.
  await expect(messages(page).getByText(/^No translation: /)).toHaveCount(1);
  await expect(translations).toHaveCount(0);

  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  await page.reload();
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await expect(translations).toHaveCount(1);
  // The translation takes the place of the text, and one click brings it back.
  const last = messages(page).getByRole("article").last();
  await expect(last).toContainText("Translation of: Bonjour Tom");
  // A copy has the text that the user sees.
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  await openMore(last);
  await button(page, "Copy the text").click();
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe("Translation of: Bonjour *Tom*");
  await button(page, "Show original").click();
  await expect(last).not.toContainText("Translation of");
  await expect(last.getByText("In French")).toBeVisible();
  await button(page, "Translate").click();
  await expect(last).toContainText("Translation of: Bonjour Tom");
  await receive("Bonjour encore");
  await expect(translations).toHaveCount(2);
  await expect(messages(page).getByText(/^No translation: /)).toHaveCount(0);
});

test.describe("with a device in French", () => {
  test.use({ locale: "fr-FR" });
  test("each chat can have its own language, and the list has a search", async ({ page, hub }) => {
    await hub.call("SaveModel", {
      model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    });
    await openSettings(page, "Chats and messages");
    await unfold(page);
    await page.getByRole("switch", { name: "Translate messages" }).click();
    await button(page, "Translate into: English").click();
    const sheet = dialog(page).filter({ hasText: "Translate into" });
    await expect(sheet.getByRole("button", { name: "Done" }).locator("..")).toHaveCSS(
      "border-top-width",
      "0px",
    );
    await expect(button(page, "English")).toHaveAttribute("aria-pressed", "true");
    expect((await button(page, "English").boundingBox())?.height).toBe(48);
    await page.getByLabel("Search a language").fill("klingon");
    await expect(sheet).toContainText("No language has this name.");
    // The search knows the name in English and in the language.
    for (const search of ["japan", "日本"]) {
      await page.getByLabel("Search a language").fill(search);
      await expect(sheet.getByRole("group", { name: "Languages" }).getByRole("button")).toHaveText([
        "日本語",
      ]);
    }
    await page.getByLabel("Search a language").fill("");
    await expect(sheet).toContainText("Français now");
    await button(page, "Same as device").click();
    await button(page, "Done").click();
    await expect(button(page, "Translate into: Same as device")).toBeVisible();
    await expect.poll(async () => (await hub.call("GetSettings")).settings.translateInto).toBe("device");

    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Bonjour Tom" });
    await button(page, "Chats").click();
    await page.getByRole("button", { name: row("Bob Chen") }).click();
    // The hub gets the language of the device, and the message has the same one.
    await expect(messages(page)).toContainText("Bonjour Tom");
    await expect(messages(page).locator('[aria-busy="true"]')).toHaveCount(0);
    await expect(messages(page).getByText(/^Translated/)).toHaveCount(0);

    await button(page, "Chat options").click();
    await button(page, "Translate messages into: As in settings, Français").click();
    await button(page, "Deutsch").click();
    await button(page, "Done").click();
    await expect(button(page, "Translate messages into: Deutsch")).toBeVisible();
    await button(page, "Close").click();
    await expect(messages(page).getByText("Translated from French")).toBeVisible();
    await expect(messages(page)).toContainText("Translation of: Bonjour Tom");

    await button(page, "Chat options").click();
    await button(page, "Translate messages into: Deutsch").click();
    await button(page, "Do not translate").click();
    await button(page, "Done").click();
    await expect(button(page, "Translate messages into: Do not translate")).toBeVisible();
    await button(page, "Close").click();
    await expect(messages(page).getByText(/^Translated/)).toHaveCount(0);
    await expect(messages(page)).toContainText("Bonjour Tom");

    // Without the option for all the chats, this chat has no translation.
    const { settings } = await hub.call("GetSettings");
    await hub.call("UpdateSettings", { settings: { ...settings, autoTranslate: false } });
    await button(page, "Chat options").click();
    await button(page, "Translate messages into: Do not translate").click();
    await button(page, "As in settings").click();
    await button(page, "Done").click();
    await expect(button(page, "Translate messages into: As in settings, off")).toBeVisible();
  });
});

test.describe("with the free translation", () => {
  test.use({ freeTranslation: true });
  test("the messages have a translation without a model", async ({ page, hub }) => {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Bonjour Tom" });
    await openSettings(page, "Chats and messages");
    await unfold(page);
    await expect(page.getByText("the messages stay on the computer of Tutti")).toBeVisible();
    await page.getByRole("switch", { name: "Translate messages" }).click();
    await button(page, "Chats").click();
    // The translation waits, so that the test sees the animation.
    let answer = () => {};
    const wait = () => {
      const ready = new Promise<void>((done) => {
        answer = done;
      });
      return page.route("**/TranslateMessage", (r) => ready.then(() => r.continue()));
    };
    await wait();
    await page.getByRole("button", { name: row("Bob Chen") }).click();
    const translations = messages(page).getByText(/^Translated from /);
    const pulses = messages(page).locator('[aria-busy="true"]');
    await expect(pulses.filter({ hasText: "Bonjour Tom" })).toHaveCSS("animation-name", "tutti-pulse");
    await expect(translations).toHaveCount(0);
    await page.emulateMedia({ reducedMotion: "reduce" });
    await expect(pulses.first()).toHaveCSS("animation-name", "none");
    await page.emulateMedia({ reducedMotion: null });
    answer();
    await expect(translations).toHaveCount(1);
    await expect(pulses).toHaveCount(0);

    await page.unroute("**/TranslateMessage");
    await wait();
    const train = messages(page).getByRole("article").filter({ hasText: "train" });
    await openActions(train);
    await button(page, "Translate into English").click();
    await expect(pulses).toHaveCount(1);
    answer();
    await expect(translations).toHaveCount(2);
    await expect(pulses).toHaveCount(0);
    await expect(messages(page)).toContainText("Free translation of: Bonjour Tom");
    await expect(messages(page)).toContainText("Free translation of: I am in the train");
  });
});

test.describe("with the programs for voice messages", () => {
  test.use({ voiceText: true });
  test("a voice message has its words below it", async ({ page, hub }, info) => {
    const receive = (name: string, content: string) =>
      hub.call("Receive", {
        network: "sms",
        fromAddress: "+33600000003",
        files: [{ name, mediaType: "audio/x-wav", data: Buffer.from(content).toString("base64") }],
      });
    await receive("one.wav", "sound");
    const answer = Promise.withResolvers<void>();
    await page.route("**/TranscribeFile", (r) => answer.promise.then(() => r.continue()));
    await page.getByRole("button", { name: row("Bob Chen") }).click();
    await expect(messages(page).getByText("Writing it as text")).toBeVisible();
    answer.resolve();
    const text = messages(page).getByText("I am at the door, which floor is it?");
    await expect(text).toBeVisible();
    await page.screenshot({ path: info.outputPath("voice.png") });
    await receive("two.wav", "words:[BLANK_AUDIO]");
    await expect(messages(page).getByText("No words in this recording")).toBeVisible();
    await receive("three.wav", "damaged");
    await expect(messages(page).getByText(/this recording is damaged/)).toBeVisible();

    await openSettings(page, "Chats and messages");
    await unfold(page);
    await expect(page.getByText("No other service hears them.")).toBeVisible();
    await page.getByRole("switch", { name: "Voice messages as text" }).click();
    await button(page, "Chats").click();
    await page.getByRole("button", { name: row("Bob Chen") }).click();
    await expect(messages(page).getByRole("group", { name: "one.wav" })).toBeVisible();
    await expect(text).toHaveCount(0);
  });
});
