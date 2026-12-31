import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openMerged, sendWith, test } from "./hub.ts";

// Each option is in the menu of the thing that it changes, with a way back.

const settings = async (hub: Hub) => (await hub.call("GetSettings")).settings;
const change = async (hub: Hub, values: object) =>
  hub.call("UpdateSettings", { settings: { ...(await settings(hub)), ...values } });
const chat = async (hub: Hub, title: string): Promise<Json> =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === title);
const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const bar = (page: Page, text: string) => page.getByRole("status").filter({ hasText: text });
const undo = (page: Page, text: string) => bar(page, text).getByRole("button", { name: "Undo" }).click();
const item = (page: Page, name: string) => page.getByRole("menu").getByRole("button", { name, exact: true });
const option = (page: Page, name: string) =>
  page.getByRole("menu").getByRole("switch", { name, exact: true });
const bobWrites = (hub: Hub, body: string) =>
  hub.call("Receive", { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen", body });

test("the menu of the networks fixes one for the person", async ({ page, hub }, info) => {
  await openMerged(page, "Sam Rivera");
  const replyBy = async () => (await chat(hub, "Sam Rivera")).options?.replyBy ?? "";
  await sendWith(page, "WhatsApp");
  await page.getByRole("button", { name: /^Next message: / }).click();
  await expect(page.getByRole("menu")).toContainText("Now: the network of the last message");
  await page.screenshot({ path: info.outputPath("networks.png") });
  await option(page, "Always use WhatsApp for Sam").click();
  await expect(bar(page, "WhatsApp is now fixed for Sam")).toBeVisible();
  await expect.poll(replyBy).toBe("whatsapp");
  await undo(page, "WhatsApp is now fixed for Sam");
  await expect.poll(replyBy).toBe("");
});

test("the menu of a translation changes the languages", async ({ page, hub }, info) => {
  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  await change(hub, { autoTranslate: true });
  await bobWrites(hub, "Bonjour Tom");
  await page.reload();
  await row(page, "Bob Chen").click();
  const last = messages(page).getByRole("article").last();
  const line = last.getByRole("button", { name: "Translated from French. Options" });
  await line.click();
  await page.screenshot({ path: info.outputPath("translation.png") });
  await item(page, "Show original").click();
  await expect(last).not.toContainText("Translation of");
  await last.getByRole("button", { name: "In French. Options" }).click();
  await item(page, "Show the translation").click();
  await line.click();
  await item(page, "Translate into").click();
  await page.getByRole("dialog", { name: "Translate into" }).getByRole("button", { name: "Deutsch" }).click();
  await expect.poll(async () => (await settings(hub)).translateInto).toBe("German");
  await undo(page, "Tutti translates into Deutsch");
  await expect.poll(async () => (await settings(hub)).translateInto ?? "").toBe("");
  await line.click();
  await item(page, "Never translate French").click();
  await expect.poll(async () => (await settings(hub)).languages).toEqual(["English", "French"]);
  await expect(last).not.toContainText("Translation of");
  await undo(page, "Tutti never translates French");
  await expect.poll(async () => (await settings(hub)).languages ?? []).toEqual([]);
});

test("the menu of a thread follows it, and changes where it opens", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 900 });
  const { externalId } = await inesAsks(hub);
  await hub.call("Receive", { ...ines, body: "It is 4412", replyTo: externalId });
  await row(page, "Inès Carrel").click();
  const menu = button(page, "Options of this thread");
  await menu.click();
  await page.screenshot({ path: info.outputPath("thread.png") });
  await expect(option(page, "Follow this thread")).toBeChecked();
  await option(page, "Follow this thread").click();
  await expect(bar(page, "You no longer follow this thread")).toBeVisible();
  const followed = async () => {
    const { messages: all } = await hub.call("GetPersonChat", {
      personId: (await chat(hub, "Inès Carrel")).personId,
    });
    return all.find((m: Json) => m.thread)?.thread.followed ?? false;
  };
  await expect.poll(followed).toBe(false);
  await undo(page, "You no longer follow this thread");
  await expect.poll(followed).toBe(true);

  const thread = page.getByRole("region", { name: "Thread", exact: true });
  const open = page.getByRole("button", { name: /^1 reply/ });
  await menu.click();
  await item(page, "Open in the place of the chat").click();
  await open.click();
  await expect(thread).toBeVisible();
  await expect(open).toHaveCount(0);
  await page.keyboard.press("Escape");
  await change(hub, { threadsFull: false });
  await page.reload();
  await row(page, "Inès Carrel").click();
  await open.click();
  await expect(thread).toBeVisible();
  await expect(open).toBeVisible();

  await menu.click();
  await option(page, "Build threads from quotes").click();
  await expect(menu).toHaveCount(0);
  await undo(page, "The quotes stay in the chat");
  await expect(menu).toBeVisible();
});

const ines = { network: "whatsapp", fromAddress: "+33600000071", fromName: "Inès Carrel" };
const inesAsks = (hub: Hub) => hub.call("Receive", { ...ines, body: "What is the door code?" });

test("the line of the new messages stays until the user leaves", async ({ page, hub }, info) => {
  await bobWrites(hub, "One");
  await row(page, "Bob Chen").click();
  const line = messages(page).getByRole("separator", { name: /^New messages start here/ });
  await line.getByRole("button", { name: "Options of this line" }).click();
  await page.screenshot({ path: info.outputPath("new.png") });
  await expect(item(page, "When I answer")).toHaveAttribute("aria-pressed", "true");
  await item(page, "When I leave the chat").click();
  await expect(bar(page, "The line goes away when you leave the chat")).toBeVisible();
  await expect.poll(async () => (await settings(hub)).newLineStays).toBe(true);
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await button(page, "Send by SMS").click();
  await expect(messages(page).getByText("Hello", { exact: true })).toBeVisible();
  await expect(line).toBeVisible();
  await row(page, "Carol Diaz").click();
  await row(page, "Bob Chen").click();
  await expect(messages(page).getByText("Hello", { exact: true })).toBeVisible();
  await expect(line).toHaveCount(0);
});

test("a message that did not leave has the choice for its network", async ({ page, hub }, info) => {
  await hub.call("SetBehavior", { network: "sms", sendError: "no network" });
  await row(page, "Bob Chen").click();
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await button(page, "Send by SMS").click();
  await button(page, "If sending by SMS fails").click();
  await page.screenshot({ path: info.outputPath("failed.png") });
  await expect(item(page, "Keep it here and ask me")).toHaveAttribute("aria-pressed", "true");
  await item(page, "Try again by itself, 3 times").click();
  const rules = async () => (await settings(hub)).networkRules?.sms?.sendTries;
  await expect.poll(rules).toBe(3);
  await undo(page, "The choice for SMS is changed");
  await expect.poll(rules).toBeUndefined();
  await hub.call("SetBehavior", { network: "sms" });
});

test("a section shows without a chat when the user wants it", async ({ page, hub }, info) => {
  const { section } = await hub.call("SaveSection", { section: { name: "Work" } });
  const { personId } = await chat(hub, "Bob Chen");
  await hub.call("SetChatSection", { personId, sectionId: section.id });
  await button(page, "Work chats").hover();
  await button(page, "Menu of Work").click();
  await page.screenshot({ path: info.outputPath("section.png") });
  await option(page, "Hide when empty").click();
  await expect(bar(page, "Work always shows")).toBeVisible();
  await hub.call("SetChatSection", { personId });
  await expect(row(page, "Bob Chen")).toBeVisible();
  await expect(button(page, "Work chats")).toBeVisible();
  await undo(page, "Work always shows");
  await expect(button(page, "Work chats")).toHaveCount(0);
});

test("a change in the options of a chat has a way back", async ({ page, hub }, info) => {
  await row(page, "Bob Chen").click();
  await button(page, "More").click();
  const mute = page.getByRole("switch", { name: "Mute for 1 hour" });
  await mute.click();
  await expect(mute).toBeChecked();
  const until = async () => (await chat(hub, "Bob Chen")).options?.mutedUntil;
  await expect.poll(until).toBeDefined();
  // The bar is above the sheet.
  await page.screenshot({ path: info.outputPath("options.png") });
  await undo(page, "Changed for Bob Chen");
  await expect(mute).not.toBeChecked();
  await expect.poll(until).toBeUndefined();
  await button(page, "Pin").click();
  await expect(row(page, "Bob Chen")).toHaveCount(1);
  await expect.poll(async () => (await chat(hub, "Bob Chen")).flags?.pinned).toBe(true);
  await undo(page, "This chat is changed");
  await expect.poll(async () => (await chat(hub, "Bob Chen")).flags?.pinned ?? false).toBe(false);
});

test.describe("on a phone", () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

  test("a double tap reacts with the emoji that the user uses most", async ({ page, hub }) => {
    await inesAsks(hub);
    await expect(row(page, "Inès Carrel")).toBeVisible();
    const { personId } = await chat(hub, "Inès Carrel");
    const { messages: all } = await hub.call("GetPersonChat", { personId });
    await hub.call("SetReaction", { messageId: all[0].id, emoji: "🎉" });
    await hub.call("Receive", { ...ines, body: "I passed the exam" });
    await page.reload();
    await row(page, "Inès Carrel").tap();
    const last = messages(page).getByRole("article").last();
    const box = await last.getByText("I passed the exam").boundingBox();
    if (!box) throw new Error("no message");
    // A double tap has a limit of time, so it goes to the page without the checks of a locator.
    for (let i = 0; i < 2; i++) await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
    await expect(last.getByRole("button", { name: "🎉, You. See who reacted" })).toBeVisible();
  });
});

test("a notification mutes its chat for an hour, or a team until someone names the user", async ({
  page,
  hub,
}) => {
  await expect(row(page, "Bob Chen")).toBeVisible();
  // The button of a notification, as the service worker tells it.
  const press = (target: string, name: string) =>
    page.evaluate((data) => navigator.serviceWorker.dispatchEvent(new MessageEvent("message", { data })), {
      target,
      button: name,
    });
  const bobChat = await chat(hub, "Bob Chen");
  await press(`personId/${bobChat.personId}`, "mutehour");
  await expect(bar(page, "Bob Chen is muted for 1 hour")).toBeVisible();
  const until = async () => (await chat(hub, "Bob Chen")).options?.mutedUntil;
  expect(Date.parse(await until()) - Date.now()).toBeGreaterThan(3_500_000);
  await bar(page, "Bob Chen is muted").getByRole("button", { name: "Undo the gesture" }).click();
  await expect.poll(until).toBeUndefined();

  const team = (await hub.call("ListChats")).chats.find((c: Json) => c.teamId);
  const muted = async () => (await chat(hub, team.title)).flags?.muted ?? false;
  await press(`teamId/${team.teamId}`, "onlynamed");
  const text = `${team.title} tells you only when someone names you`;
  await expect(bar(page, text)).toBeVisible();
  expect(await muted()).toBe(true);
  await bar(page, text).getByRole("button", { name: "Undo the gesture" }).click();
  await expect.poll(muted).toBe(false);
});
