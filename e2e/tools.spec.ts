import { readFile } from "node:fs/promises";
import type { Locator } from "@playwright/test";
import { button, expect, messages, openMerged, openSettings, test } from "./hub.ts";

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
  await page.getByRole("switch", { name: "Tell people that you read their message" }).click();
  await page.getByRole("switch", { name: "Show when you are typing" }).click();
  await button(page, "Rules by network").click();
  await expect(page.getByRole("row", { name: /^Read receipts/ })).toContainText("None");
  await button(page, "Typing signal for WhatsApp: Same").click();
  await button(page, "Off").last().click();
  await expect(button(page, "Typing signal for WhatsApp: Off")).toBeVisible();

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
  await expect(page.getByText("Dan Okafor is typing")).toBeVisible();
  await expect(page.getByText(/is typing$/)).toHaveCount(1);
  await hub.call("Receive", { network: "telegram", fromAddress: "@dan", body: "At eight?" });
  await expect(messages(page)).toContainText("At eight?");
  await expect(page.getByText("Dan Okafor is typing")).toHaveCount(0);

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
  await expect(mine).toContainText("read");
});

test("a link shows its page, and the option turns it off", async ({ page, hub }) => {
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await page.getByLabel(field, { exact: true }).fill(`Look: ${hub.url}/fake/page`);
  await button(page, "Send by SMS").click();
  const card = page.getByRole("link", { name: "Two rooms, 14 rue Oberkampf, 127.0.0.1" });
  await expect(card).toBeVisible();
  await expect(card).toBeInViewport();
  // The page comes before the text.
  const top = async (at: Locator) => (await at.boundingBox())?.y ?? 0;
  expect(await top(card)).toBeLessThan(await top(messages(page).getByText("Look:")));
  const picture = card.locator("img");
  await expect.poll(() => picture.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(480);
  await openSettings(page, "Chats and messages");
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
  await button(page, "Use named-two").click();
  await expect(button(page, "Use named-one")).toBeVisible();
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
  await button(page, "Look at the calendar").click();
  await expect(page.getByRole("region", { name: "Step" })).toContainText("never the name of an event");
  await button(page, "AI: Write a message").click();
  await page.getByLabel("Instructions for the LLM").fill("Propose a time");
  await button(page, "Model: In use: named-two").click();
  await button(page, "named-one").last().click();
  await button(page, "Save workflow").click();
  const card = page.getByRole("region", { name: "Propose", exact: true });
  await button(page, "Details of Propose").click();
  await card.getByRole("button", { name: "Run now" }).click();
  const proposed = page.getByLabel("Proposed message");
  await expect(proposed).toHaveValue(/named-one/);
  await expect(proposed).toHaveValue(/I see your calendar/);
});

test("a reminder waits on the message, and a translation stays on the screen", async ({ page, hub }) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  const train = messages(page).getByRole("article").filter({ hasText: "train" });
  const act = async (name: string) => {
    await train.hover();
    await train.getByRole("button", { name: "More actions" }).click();
    await page
      .getByRole("dialog", { name: "Message", exact: true })
      .getByRole("button", { name, exact: true })
      .click();
  };
  await act("Translate into English");
  await expect(train.getByRole("region", { name: "Translation" })).toContainText(
    "Translation of: I am in the train",
  );
  // A person who reads two languages selects one for each message.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, languages: ["English", "French"] } });
  await act("Translate into French");
  await expect(train.getByRole("region", { name: "Translation" })).toContainText("In French");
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
  await button(page, "Reminders").click();
  // The job queue looks for planned jobs each 5 seconds.
  await expect(page.getByRole("list", { name: "Activity" })).toContainText("Reminder: I am in the train", {
    timeout: 15_000,
  });
});

test("a filter is a tab above the chats", async ({ page }) => {
  await openSettings(page, "Chats and messages");
  await button(page, "New filter").click();
  await page.getByLabel("Name of the filter").fill("Office");
  await page.getByLabel("Rule", { exact: true }).fill("network:slack colour:red");
  await expect(page.getByText('Tutti does not know "colour:red".')).toBeVisible();
  await page.getByLabel("Rule", { exact: true }).fill("network:slack not:alice");
  await expect(page.getByText("It shows 1 chat now.")).toBeVisible();
  await button(page, "Add the filter").click();
  await button(page, chats).click();
  const list = page.getByRole("list", { name: chats });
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
  const translations = messages(page).getByRole("region", { name: "Translation" });
  await receive("Bonjour Tom");
  await openSettings(page, "Appearance");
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
  await expect(translations).toContainText("Translation of: Bonjour Tom");
  await expect(translations).toContainText("In English, automatic translation");
  await receive("Bonjour encore");
  await expect(translations).toHaveCount(2);
  await expect(messages(page).getByText(/^No translation: /)).toHaveCount(0);
});

test.describe("with the free translation", () => {
  test.use({ freeTranslation: true });
  test("the messages have a translation without a model", async ({ page, hub }) => {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Bonjour Tom" });
    await openSettings(page, "Appearance");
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
    const translations = messages(page).getByRole("region", { name: "Translation" });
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
    await train.hover();
    await train.getByRole("button", { name: "More actions" }).click();
    await button(page, "Translate into English").click();
    await expect(pulses).toHaveCount(1);
    answer();
    await expect(translations).toHaveCount(2);
    await expect(pulses).toHaveCount(0);
    await expect(translations.last()).toContainText("Free translation of: Bonjour Tom");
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
    await expect(page.getByText("No other service hears them.")).toBeVisible();
    await page.getByRole("switch", { name: "Voice messages as text" }).click();
    await button(page, "Chats").click();
    await page.getByRole("button", { name: row("Bob Chen") }).click();
    await expect(messages(page).getByRole("group", { name: "one.wav" })).toBeVisible();
    await expect(text).toHaveCount(0);
  });
});
