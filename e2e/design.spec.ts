import type { Locator, Page } from "@playwright/test";
import { record } from "./coverage.ts";
import {
  button,
  deviceKey,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  messages,
  openActions,
  openChat,
  openHidden,
  openMerged,
  openRareOptions,
  openSettings,
  quotesInChat,
  select,
  sendWith,
  setPassphrase,
  test,
  unfold,
} from "./hub.ts";

const field = "Message";
const row = (name: string) => new RegExp(`^${name}`);
const chats = "Chats";

async function useLlm(hub: Hub, level = "ASSISTANT_LEVEL_DRAFT") {
  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, assistant: { level } } });
}

test("the list counts the new messages, and a look at the chat clears them", async ({ page, hub }) => {
  const bob = page.getByRole("list", { name: chats }).getByRole("button", { name: row("Bob Chen") });
  await expect(bob).toHaveAccessibleName(/, 1 unread$/);
  await bob.click();
  await expect(bob).toHaveAccessibleName(/SMS$/);
  await button(page, "Mute").count();
  await button(page, "Chat options").click();
  await button(page, "Mute").click();
  await expect(button(page, "Unmute")).toBeVisible();
  await button(page, "Close").click();
  // The filter hides the new message, so it stays unread.
  await openMerged(page, "Sam Rivera");
  await button(page, "Show only WhatsApp").click();
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000001", body: "are you there?" });
  const sam = page.getByRole("list", { name: chats }).getByRole("button", { name: row("Sam Rivera") });
  await expect(sam).toHaveAccessibleName(/, 1 unread$/);
  await button(page, "Show only WhatsApp").click();
  await expect(sam).not.toHaveAccessibleName(/unread/);
});

test("a search finds a message in an old chat", async ({ page }) => {
  await page.getByLabel("Find a chat").fill("train");
  await button(page, "Search messages and files").click();
  const found = page.getByRole("list", { name: "Messages" });
  await found.getByRole("button", { name: "Bob Chen: I am in the train, call me later." }).click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await expect(messages(page)).toContainText("in the train");
});

test("an answer in WhatsApp stays on WhatsApp and shows the question", async ({ page, hub }) => {
  await quotesInChat(hub);
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "SMS");
  const question = messages(page).getByRole("article").filter({ hasText: "send the contract" }).first();
  await question.hover();
  await question.getByRole("button", { name: "Reply", exact: true }).click();
  await expectTarget(page, "WhatsApp");
  await page.getByLabel(field, { exact: true }).fill("Yes, today");
  await button(page, "Send by WhatsApp").click();
  const answer = messages(page).getByRole("article").filter({ hasText: "Yes, today" });
  await expect(answer).toContainText("The client accepted the quote");
  await expect.poll(async () => (await hub.call("ListSent")).messages?.[0]?.replyTo).toBeTruthy();
  // A different network cannot carry the answer.
  await question.hover();
  await question.getByRole("button", { name: "Reply", exact: true }).click();
  await expect(page.getByRole("group", { name: "Answers" })).toBeVisible();
  await sendWith(page, "SMS");
  await expect(page.getByRole("group", { name: "Answers" })).toHaveCount(0);
});

test("a reaction goes to the network, and its card removes it", async ({ page }) => {
  await page.getByRole("button", { name: row("Dan Okafor") }).click();
  const chess = messages(page).getByRole("article").filter({ hasText: "Chess" });
  await chess.hover();
  await chess.getByRole("button", { name: "React with 👀" }).click();
  const mine = chess.getByRole("button", { name: "👀, You. See who reacted" });
  await mine.click();
  await page
    .getByRole("dialog", { name: "Who reacted" })
    .getByRole("button", { name: "Remove your 👀" })
    .click();
  await expect(mine).toHaveCount(0);
  // SMS has no reactions, so the emoji is a message. messages.spec.ts sends it.
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  const train = messages(page).getByRole("article").filter({ hasText: "train" });
  await train.hover();
  await expect(train.getByRole("button", { name: "Remind me" })).toBeVisible();
  await train.getByRole("button", { name: "React with 👌" }).click();
  await expect(page.getByRole("dialog", { name: "Send 👌 as a reply?" })).toBeVisible();
});

test("files: send, look at a photo, and refuse a network without files", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  const choose = async (name: string, mimeType: string) => {
    const chooser = page.waitForEvent("filechooser");
    await button(page, "Attach").click();
    await button(page, "File").click();
    await (await chooser).setFiles({ name, mimeType, buffer: Buffer.from("content") });
  };
  await choose("plan.pdf", "application/pdf");
  await button(page, "Close").click();
  const files = page.getByRole("list", { name: "Files" });
  await expect(files).toContainText("plan.pdf");
  await sendWith(page, "SMS");
  await expect(page.getByText("SMS cannot carry files")).toBeVisible();
  await expect(button(page, "Send by SMS")).toBeDisabled();
  await sendWith(page, "WhatsApp");
  await button(page, "Send by WhatsApp").click();
  await expect(files).toHaveCount(0);
  await expect(button(page, "Open plan.pdf")).toBeVisible();
  await expect.poll(async () => (await hub.call("ListSent")).messages?.[0]?.fileNames).toEqual(["plan.pdf"]);
  const download = page.waitForEvent("download");
  await button(page, "Download plan.pdf").click();
  expect((await download).suggestedFilename()).toBe("plan.pdf");

  const photo = Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
    "base64",
  ).toString("base64");
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000001",
    files: [{ name: "cat.png", mediaType: "image/png", data: photo }],
  });
  await button(page, "Open cat.png").click();
  const viewer = page.getByRole("dialog", { name: "cat.png" });
  await expect(viewer.getByRole("img")).toBeVisible();
  await viewer.getByRole("button", { name: "Back" }).click();
  await expect(viewer).toHaveCount(0);
});

test("a voice message", async ({ page, context, hub }) => {
  await context.grantPermissions(["microphone"]);
  await page.getByRole("button", { name: row("Dan Okafor") }).click();
  await button(page, "Record a voice message").click();
  await expect(page.getByRole("group", { name: "Recording" })).toContainText("0:01");
  await button(page, "Stop the recording").click();
  await expect(page.getByRole("group", { name: "Your recording" })).toBeVisible();
  await button(page, "Send by Telegram").click();
  const voice = messages(page).getByRole("group", { name: "Voice message" });
  await voice.getByRole("button", { name: "Play" }).click();
  await expect(voice.getByRole("button", { name: "Pause" })).toBeVisible();
  await expect
    .poll(async () => (await hub.call("ListSent")).messages?.[0]?.fileNames?.[0])
    .toMatch(/^voice\./);
});

test("a voice message that failed can leave by a different network", async ({ page, context, hub }) => {
  await context.grantPermissions(["microphone"]);
  await hub.call("Receive", { network: "instagram", fromAddress: "7", fromName: "Martin", body: "hi" });
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000077",
    fromName: "Martin",
    body: "yo",
  });
  const people = async (): Promise<string[]> =>
    (await hub.call("ListChats")).chats
      .filter((c: Json) => c.title === "Martin")
      .map((c: Json) => c.personId);
  await expect.poll(async () => (await people()).length).toBe(2);
  const [keepPersonId, mergePersonId] = await people();
  await hub.call("MergePersons", { keepPersonId, mergePersonId });
  await hub.call("SetBehavior", { network: "instagram", sendError: "refused" });
  await page.reload();
  await page.getByRole("button", { name: row("Martin") }).click();
  await sendWith(page, "Instagram");
  await button(page, "Record a voice message").click();
  await expect(page.getByRole("group", { name: "Recording" })).toContainText("0:01");
  await button(page, "Stop the recording").click();
  await button(page, "Send by Instagram").click();
  await button(page, "Send by WhatsApp instead").click();
  await expect
    .poll(async () =>
      (await hub.call("ListSent")).messages?.map((m: Json) => [m.network, m.fileNames.length]),
    )
    .toEqual([["whatsapp", 1]]);
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(messages(page).getByRole("group", { name: "Voice message" })).toBeVisible();
});

test("a Slack thread opens beside the chat, and an answer stays in it", async ({ page, hub }) => {
  await button(page, "Threads").click();
  const card = page.getByRole("region", { name: "Thread in Carol Diaz" });
  await expect(card).toContainText("Here is the first page");
  await page.getByRole("button", { name: row("Carol Diaz") }).click();
  await expect(messages(page)).toContainText("I pushed the new mockups.");
  await expect(messages(page)).not.toContainText("Here is the first page");
  await messages(page)
    .getByRole("button", { name: /^2 replies/ })
    .click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await expect(thread).toContainText("Here is the first page");
  await thread.getByLabel("Reply in this thread").fill("It is fine");
  await thread.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  await expect(thread.getByRole("log")).toContainText("It is fine");
  await expect(messages(page)).not.toContainText("It is fine");
  await expect(messages(page).getByRole("button", { name: /^3 replies/ })).toBeVisible();
  await expect.poll(async () => (await hub.call("ListSent")).messages?.[0]?.replyTo).toBeTruthy();
  await thread.getByRole("checkbox", { name: "Also show in Carol Diaz" }).click();
  await thread.getByLabel("Reply in this thread").fill("Everyone sees this");
  await thread.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  await expect(messages(page)).toContainText("Everyone sees this");
  await button(page, "Close the thread").click();
  await expect(thread).toHaveCount(0);
});

test("the activity shows what is new and opens it", async ({ page, hub }) => {
  const nav = page.getByRole("navigation");
  await nav.getByRole("button", { name: "Activity" }).click();
  const list = page.getByRole("list", { name: "Activity" });
  await expect(list).toContainText("I am in the train");
  const { callId } = await hub.call("ReceiveCall", {
    network: "telegram",
    fromAddress: "@dan",
    fromName: "Dan Okafor",
  });
  await expect(page.getByRole("region", { name: "Call" })).toContainText("Dan calls you");
  await hub.call("MissCall", { network: "telegram", callId });
  await expect(list).toContainText("Missed call");
  await button(page, "Threads").last().click();
  await expect(list).toContainText("Here is the first page");
  await expect(list).not.toContainText("I am in the train");
  await list.getByRole("button", { name: /first page/ }).click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toContainText("new mockups");
  await button(page, "Close the thread").click();
  await button(page, "Mark all as read").click();
  await expect(button(page, "Mark all as read")).toBeDisabled();
  await button(page, "Unread").click();
  await expect(list.getByRole("listitem")).toHaveCount(0);
});

test("a forward goes only to the selected chats, with the name of the author", async ({ page, hub }) => {
  await page.getByRole("button", { name: row("Dan Okafor") }).click();
  const chess = messages(page).getByRole("article").filter({ hasText: "Chess" });
  await chess.hover();
  await chess.getByRole("button", { name: "Forward" }).click();
  const sheet = page.getByRole("dialog", { name: "Forward" });
  await sheet.getByLabel("Find a person or a team").fill("bob");
  await sheet.getByRole("checkbox", { name: "Bob Chen, SMS" }).click();
  await expect(sheet).toContainText("Bob by SMS");
  await sheet.getByLabel("Add a message").fill("Do you play?");
  await sheet.getByRole("button", { name: "Forward the message" }).click();
  await expect(sheet).toHaveCount(0);
  await expect.poll(async () => (await hub.sent()).length).toBe(2);
  const sent = await hub.sent();
  expect(sent.every((m) => m.startsWith("sms:"))).toBe(true);
  expect(sent.join()).toContain("Dan Okafor");
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await expect(messages(page)).toContainText("Written by Dan Okafor");
});

test("undo stops a message, and its text comes back", async ({ page, hub }) => {
  await openSettings(page, "Chats and messages");
  await page.getByRole("slider", { name: "Undo send" }).fill("30");
  await expect.poll(async () => (await hub.call("GetSettings")).settings.undoSendSeconds).toBe(30);
  await button(page, "Chats").click();
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await page.getByLabel(field, { exact: true }).fill("Oops");
  await button(page, "Send by SMS").click();
  await expect(messages(page)).toContainText("Oops");
  await button(page, "Undo the message").click();
  await expect(messages(page)).not.toContainText("Oops");
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("Oops");
  expect(await hub.sent()).toEqual([]);
});

test("a failed message has two buttons, and its menu has the other networks", async ({ page, hub }, info) => {
  await openMerged(page, "Sam Rivera");
  await hub.call("Receive", { network: "telegram", fromAddress: "@samr", fromName: "Sam R", body: "Me too" });
  const people = async () => (await hub.call("ListChats")).chats as Json[];
  await expect.poll(async () => (await people()).some((c) => c.title === "Sam R")).toBe(true);
  const id = async (title: string) => (await people()).find((c) => c.title === title)?.personId;
  await hub.call("MergePersons", { keepPersonId: await id("Sam Rivera"), mergePersonId: await id("Sam R") });
  await hub.call("SetBehavior", { network: "sms", sendError: "phone offline" });
  await sendWith(page, "SMS");
  await page.getByLabel(field, { exact: true }).fill("on my way");
  await button(page, "Send by SMS").click();
  const failed = messages(page).getByRole("article").filter({ hasText: "on my way" });
  await expect(failed.getByRole("alert")).toBeVisible();
  // The network of the last message of Sam comes first.
  await expect(button(page, "Retry by SMS")).toHaveText("Retry");
  await expect(button(page, "Send by Telegram instead")).toHaveText("Send");
  await expect(button(page, "Send by WhatsApp instead")).toHaveCount(0);
  // A later message leaves, and the list still tells the one that did not.
  await hub.call("SetBehavior", { network: "sms" });
  await page.getByLabel(field, { exact: true }).fill("See you");
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:See you"]);
  await expect(messages(page)).toContainText("See you");
  // A filter hides the message of Telegram, and changes no button.
  await button(page, "Show only SMS").click();
  await expect(messages(page)).not.toContainText("Me too");
  await expect(failed.getByRole("button", { name: "Send by Telegram instead" })).toBeVisible();
  await button(page, "Show all").click();
  // The list shows the network that failed, also after a message on a different one.
  await expect(page.getByRole("list", { name: chats })).toContainText("Not sent. Open to retry.");
  await expect(
    page.getByRole("list", { name: chats }).getByRole("button", { name: row("Sam Rivera") }),
  ).toHaveAccessibleName(/SMS/);
  await page.setViewportSize({ width: 390, height: 844 });
  const top = async (name: string) => (await button(page, name).boundingBox())?.y ?? Number.NaN;
  // The page draws again after the change of its size.
  await expect
    .poll(async () => (await top("Retry by SMS")) - (await top("Send by Telegram instead")))
    .toBe(0);
  await page.screenshot({ path: info.outputPath("failed.png") });
  await page.setViewportSize({ width: 1280, height: 720 });
  await openActions(failed);
  await button(page, "Send by WhatsApp instead").click();
  await expect.poll(hub.sent).toEqual(["sms:See you", "whatsapp:on my way"]);
});

test("the icons of the header filter by network", async ({ page }) => {
  await openMerged(page, "Sam Rivera");
  await expect(button(page, "Show all")).toHaveCount(0);
  await button(page, "Show only SMS").click();
  await expect(messages(page)).toContainText("beer on Friday");
  await expect(messages(page)).not.toContainText("send the contract");
  await expect(page.getByText("Only SMS", { exact: true })).toBeVisible();
  // The icons of the header add a network, and do not open the page of the person.
  await button(page, "Show only WhatsApp").press("Enter");
  await expect(page.getByText("Only SMS and WhatsApp", { exact: true })).toBeVisible();
  await expect(messages(page)).toContainText("send the contract");
  await button(page, "Show all").click();
  await expect(button(page, "Show only SMS")).toHaveAttribute("aria-pressed", "false");
});

test("a failed message can leave by a different network, after a click", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await hub.call("SetBehavior", { network: "whatsapp", sendError: "phone offline" });
  await sendWith(page, "WhatsApp");
  await page.getByLabel(field, { exact: true }).fill("on my way");
  await button(page, "Send by WhatsApp").click();
  await expect(page.getByRole("list", { name: chats })).toContainText("Not sent. Open to retry.");
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send by SMS instead").click();
  await expect.poll(hub.sent).toEqual(["sms:on my way"]);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("sections group the chats", async ({ page }, info) => {
  await openSettings(page, "Chats and messages");
  await button(page, "Organise the sections").click();
  const sheet = page.getByRole("dialog", { name: "Sections" });
  // Without a name, the button asks for it.
  await sheet.getByRole("button", { name: "Add the section" }).click();
  await expect(sheet.getByLabel("Name of a new section")).toBeFocused();
  for (const name of ["Job", "Family"]) {
    await sheet.getByLabel("Name of a new section").fill(name);
    await sheet.getByRole("button", { name: "Add the section" }).click();
    await expect(button(page, `Change ${name}`)).toBeVisible();
  }
  await button(page, "Move Family up").click();
  const order = () =>
    sheet
      .getByRole("button", { name: /^Change (Job|Family)$/ })
      .evaluateAll((all) => all.map((x) => x.getAttribute("aria-label")));
  await expect.poll(order).toEqual(["Change Family", "Change Job"]);
  await button(page, "Change Job").click();
  await button(page, "Add a network").click();
  await button(page, "Chats from Slack").click();
  await page.keyboard.press("Escape");
  await expect(sheet).toContainText("New Slack chats go here.");
  await expect(sheet.getByRole("group", { name: "Mute at night and on weekends" })).toHaveText(
    "Mute at night and on weekends",
  );
  // The first section cannot go up, and its arrow is as clear as the others.
  await expect(button(page, "Move Pinned up")).toBeDisabled();
  await expect(button(page, "Move Pinned up").locator("[stroke]").first()).toHaveAttribute(
    "stroke",
    "#18191B",
  );
  await page.screenshot({ path: info.outputPath("sections.png") });
  await sheet.getByRole("button", { name: "Close" }).click();
  await button(page, "Chats").click();
  await expect(page.getByRole("button", { name: /^Job/ })).toBeVisible();
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await button(page, "Chat options").click();
  await button(page, "Section: Everything else").click();
  await button(page, "Family").click();
  await expect(button(page, "Section: Family")).toBeVisible();
  await button(page, "Close").click();
  const names = await page
    .getByRole("list", { name: chats })
    .getByRole("listitem")
    .evaluateAll((all) => all.map((x) => x.textContent ?? ""));
  expect(names[0]).toContain("Bob Chen");
});

/** The titles of the groups in the chat list, in their order. */
const titles = (page: Page) =>
  page
    .getByRole("list", { name: chats })
    .getByRole("button", { name: / chats(,|$)/ })
    .evaluateAll((all) => all.map((x) => x.getAttribute("aria-label")));

/** Moves the mouse slowly, as a person does. */
async function dragTo(page: Page, from: Locator, to: Locator | { dy: number }, drop = true) {
  const a = await from.boundingBox();
  if (!a) throw new Error("nothing to drag");
  const at = { x: a.x + a.width / 2, y: a.y + a.height / 2 };
  await page.mouse.move(at.x, at.y);
  await page.mouse.down();
  await page.mouse.move(at.x, at.y + 12);
  // The empty sections appear now, so the target has a new place.
  const b = "dy" in to ? undefined : await to.boundingBox();
  const end = "dy" in to ? { x: at.x, y: at.y + to.dy } : b && { x: b.x + 60, y: b.y + b.height / 2 };
  if (!end) throw new Error("no place to drop");
  await page.mouse.move(end.x, end.y, { steps: 8 });
  if (drop) await page.mouse.up();
}

test("the mouse moves chats and sections", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 1300 }); // All the rows are visible.
  await hub.call("SaveSection", { section: { name: "Work", emoji: "💼", networks: ["slack"] } });
  await hub.call("SaveSection", { section: { name: "Family", emoji: "🏠" } });
  await expect.poll(() => titles(page)).toEqual(["Work chats", "Everything else chats"]);
  const bob = page.getByRole("button", { name: row("Bob Chen") });
  const group = (name: string) => page.getByRole("button", { name: `${name} chats` });
  // Escape stops the drag, and nothing moves.
  await dragTo(page, bob, group("Work"), false);
  await expect(group("Family")).toBeVisible();
  // A line is around the complete row of the section, also around its menu.
  const head = (name: string) => group(name).locator("..");
  await expect(head("Work")).toHaveCSS("box-shadow", "rgb(24, 25, 27) 0px 0px 0px 2px");
  await expect(head("Work").getByRole("button", { name: "Menu of Work" })).toBeAttached();
  await expect(head("Family")).toHaveCSS("box-shadow", "none");
  await page.screenshot({ path: info.outputPath("drag.png") });
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(group("Family")).toHaveCount(0);

  await dragTo(page, bob, group("Family"));
  await expect.poll(() => titles(page)).toEqual(["Work chats", "Family chats", "Everything else chats"]);
  await dragTo(page, bob, group("Pinned"));
  await expect.poll(() => titles(page)).toEqual(["Pinned chats", "Work chats", "Everything else chats"]);
  await dragTo(page, bob, group("Everything else"));
  await expect.poll(() => titles(page)).toEqual(["Work chats", "Everything else chats"]);
  await dragTo(page, bob, group("Family"));
  await expect(group("Family")).toBeVisible();
  // The drag did not open the chat.
  await expect(page.getByRole("log")).toHaveCount(0);

  await group("Family").hover();
  await button(page, "Menu of Family").click();
  await button(page, "Move up").click();
  await expect.poll(() => titles(page)).toEqual(["Family chats", "Work chats", "Everything else chats"]);
  await group("Family").hover();
  await button(page, "Menu of Family").click();
  await button(page, "Move down").click();
  await expect.poll(() => titles(page)).toEqual(["Work chats", "Family chats", "Everything else chats"]);

  await group("Family").hover();
  await button(page, "Menu of Family").click();
  await button(page, "Organise sections").click();
  const sheet = page.getByRole("dialog", { name: "Sections" });
  await expect(sheet).toContainText("A chat you move by hand stays where you put it.");
  await expect(sheet).toContainText("Bob Chen");
  const rows = sheet.getByRole("list").getByRole("button", { name: /^Change / });
  await expect(rows).toHaveText([/Pinned/, /Work/, /Family/]);
  const grip = sheet.getByRole("listitem").filter({ hasText: "Family" }).locator("[aria-hidden]").first();
  await dragTo(page, grip, { dy: -130 }, false);
  await page.screenshot({ path: info.outputPath("panel.png") });
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(rows).toHaveText([/Pinned/, /Work/, /Family/]);
  await dragTo(page, grip, { dy: -130 });
  await expect(rows).toHaveText([/Family/, /Pinned/, /Work/]);
  await dragTo(page, grip, { dy: 70 });
  await expect(rows).toHaveText([/Pinned/, /Family/, /Work/]);

  await button(page, "Change the chats").click();
  const pick = page.getByRole("dialog", { name: "Chats in Family" });
  await pick.getByLabel("Find a chat for the section").fill("carol");
  await button(page, "Put Carol Diaz here").click();
  await expect(button(page, "Put Carol Diaz here")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Put Carol Diaz here").click();
  await expect(button(page, "Put Carol Diaz here")).toHaveAttribute("aria-pressed", "false");
  await pick.getByRole("button", { name: "Close" }).click();
  await page.getByRole("switch", { name: "Mute at night and on weekends" }).click();
  await expect(page.getByRole("switch", { name: "Mute at night and on weekends" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await button(page, "Rename, mute or delete Family").click();
  await button(page, "Unmute at night and on weekends").click();
  await expect(page.getByRole("switch", { name: "Mute at night and on weekends" })).toHaveAttribute(
    "aria-checked",
    "false",
  );
  await button(page, "Change Pinned").click();
  await button(page, "Change the chats").click();
  await button(page, "Put Dan Okafor here").click();
  await expect(button(page, "Put Dan Okafor here")).toHaveAttribute("aria-pressed", "true");
});

test("a closed section tells what is new", async ({ page, hub }) => {
  await hub.call("SaveSection", { section: { name: "Work", networks: ["slack"] } });
  await page.getByRole("button", { name: "Work chats" }).click();
  await expect(page.getByRole("button", { name: /^Work chats, \d+ unread$/ })).toBeVisible();
  const { chats: all } = await hub.call("ListChats");
  const carol = all.find((c: Json) => c.title === "Carol Diaz").personId;
  await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
  await hub.call("SendMessage", { personId: carol, network: "slack", body: "Hello" });
  await expect(page.getByRole("button", { name: /^Work chats, not sent/ })).toBeVisible();
});

test("notifications and rules by network", async ({ page, hub }) => {
  await openSettings(page, "Notifications");
  const team = page.getByRole("checkbox", { name: "A team writes: banner" });
  await expect(team).toHaveAttribute("aria-checked", "false");
  await team.click();
  await expect(team).toHaveAttribute("aria-checked", "true");
  await button(page, "Also every night: Never").click();
  await button(page, "22:00 to 07:00").click();
  await expect(button(page, "Also every night: 22:00 to 07:00")).toBeVisible();
  await button(page, "Add a word").click();
  await page.getByLabel("Words", { exact: true }).fill("urgent");
  await button(page, "Save").click();
  await expect(button(page, "Edit urgent")).toBeVisible();
  await button(page, "Pause for 1 hour").click();
  await expect(page.getByRole("button", { name: /^Paused until/ })).toBeVisible();

  await button(page, "Rules by network").click();
  await select(page, "Undo send for Email", "30 s");
  await button(page, "Reply language for Slack: Same").click();
  await button(page, "German").click();
  await expect(button(page, "Reply language for Slack: German")).toBeVisible();
  const { settings } = await hub.call("GetSettings");
  expect(settings.notifications).toMatchObject({
    ways: { team: { banner: true } },
    quiet: { startMinute: 1320, endMinute: 420 },
    wordRules: [{ words: ["urgent"] }],
  });
  expect(settings.networkRules).toEqual({
    email: { undoSendSeconds: 30 },
    slack: { replyLanguage: "German" },
  });
  expect(settings.timeZone).toBeTruthy();
  await button(page, "Reset this page").click();
  await expect(button(page, "Undo send for Email: Same")).toBeVisible();
});

test("a banner shows only while the user looks at a different window", async ({ page, hub }) => {
  await page.addInitScript(() => {
    const shown: string[] = [];
    class Fake {
      static permission = "granted";
      static requestPermission = async () => "granted";
      constructor(title: string, options: { body: string }) {
        shown.push(`${title}: ${options.body}`);
      }
      close() {}
    }
    // Tutti asks a browser without a click for its sound, so each request is one sound.
    class Audio {
      state = "suspended";
      resume = async () => void (window as Json).sounds++;
    }
    Object.assign(window, { Notification: Fake, AudioContext: Audio, shown, sounds: 0, looks: true });
    document.hasFocus = () => (window as Json).looks;
  });
  await page.reload();
  await expect(page.getByRole("button", { name: row("Bob Chen") })).toBeVisible();
  const send = (body: string) => hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  await send("one");
  await expect(page.getByRole("list", { name: chats })).toContainText("one");
  // The notification can arrive after the list. While the user looks, it is a sound only.
  await expect.poll(() => page.evaluate(() => (window as Json).sounds)).toBe(1);
  await page.evaluate(() => Object.assign(window, { looks: false }));
  await send("two");
  await expect.poll(() => page.evaluate(() => (window as Json).shown)).toEqual(["Bob Chen: two"]);
});

test.describe("workflows between 08:00 and 20:00", () => {
  // In this time zone it is about noon, so the test also works in the evening.
  const hours = 12 - new Date().getUTCHours();
  test.use({ timezoneId: `Etc/GMT${hours > 0 ? "-" : "+"}${Math.abs(hours)}` });

  test("the assistant answers, drafts, and stops", async ({ page, hub }) => {
    await button(page, "Assistant").click();
    await button(page, "Open the settings").click();
    await expect(button(page, "Claude: Add a key")).toBeVisible();
    await useLlm(hub);
    // useLlm sets the level of an older version. It wrote nothing by itself.
    await expect(button(page, "Assistant everywhere: Do nothing")).toHaveAttribute("aria-pressed", "true");
    await button(page, "Assistant everywhere: Write a draft").click();
    await expect(button(page, "Assistant everywhere: Write a draft")).toHaveAttribute("aria-pressed", "true");
    await useLlm(hub);
    await button(page, "Chats").click();
    await button(page, "Assistant").click();
    await page.getByLabel("Ask the assistant").fill("make a workflow for Bob Chen");
    await button(page, "Send to the assistant").click();
    const proposal = page.getByRole("region", { name: "Workflow Fake workflow" });
    await expect(proposal).toContainText("Off until you turn it on");
    await expect(proposal).toContainText("Bob Chen writes");
    await proposal.getByRole("button", { name: "Turn it on" }).click();
    await expect(proposal).toContainText("It is on");
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "What is the plan?" });
    const waits = page.getByRole("region", { name: "Fake workflow waits" });
    await expect(waits).toContainText("Fake workflow wants to answer Bob Chen");
    await expect(button(page, "Assistant")).toHaveAccessibleDescription("1 new");
    expect(await hub.sent()).toEqual([]);
    await waits.getByRole("button", { name: "Do not send" }).click();
    await expect(waits).toHaveCount(0);
    await proposal.getByRole("button", { name: "Change the steps" }).click();
    await expect(button(page, "AI: The plan")).toBeVisible();
    await button(page, "Back").click();

    await page.getByRole("button", { name: row("Bob Chen") }).click();
    const text = page.getByLabel(field, { exact: true });
    await button(page, "Draft a reply").click();
    await expect(text).toHaveValue("Fake draft from 2 messages.");
    await button(page, "Change the draft").click();
    await button(page, "Shorter").click();
    await expect(text).toHaveValue("Fake draft, shorter.");
    await button(page, "Clear the draft").click();
    await expect(text).toHaveValue("");
    expect(await hub.sent()).toEqual([]);

    await openSettings(page, "Assistant");
    await button(page, "Stop the assistant").click();
    await expect(page.getByText("You stopped the assistant")).toBeVisible();
    await button(page, "Chats").click();
    await expect(button(page, "Attach")).toBeVisible();
    await expect(button(page, "Draft a reply")).toHaveCount(0);
  });

  test("the workflow editor adds steps, and the log shows each one", async ({ page, hub }) => {
    await useLlm(hub);
    await button(page, "Workflows").click();
    await button(page, "New workflow").click();
    await button(page, "Save").click();
    await expect(page.getByText("Give the workflow a name.")).toBeVisible();
    await page.getByLabel("Name", { exact: true }).fill("Meetings");
    await button(page, "Chat: Select a chat").click();
    await button(page, "Bob Chen").last().click();
    await button(page, "Message arrives").click();
    await page.getByLabel("Only when the message is about").fill("a meeting");
    await button(page, "Read and find").click();
    await page.getByLabel("What to find").fill("the date");
    await button(page, "If, else").click();
    await page.getByLabel("Question", { exact: true }).fill("Is it impossible?");
    await page.getByLabel("If no, what to write").fill("Ask for a date");
    await button(page, "AI: Write an answer").click();
    await page.getByLabel("What it should do").fill("Say yes");
    await button(page, "Save").click();
    await expect(page.getByRole("region", { name: "Meetings" })).toContainText(
      "Bob Chen writes about a meeting",
    );

    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Can we meet?" });
    await expect(page.getByRole("region", { name: "Meetings waits" })).toBeVisible();
    await button(page, "Run log").click();
    const run = page.getByRole("region", { name: "Run of Meetings" });
    await expect(run).toContainText("Found the date");
    await expect(run).toContainText("No: Ask for a date");
    await run.getByRole("button", { name: "Do not send" }).click();
    await expect(run).toContainText("You did not send it");
    await button(page, "Stop all workflows").click();
    await button(page, "Back").click();
    await expect(page.getByRole("switch", { name: "Meetings is on" })).toHaveAttribute(
      "aria-checked",
      "false",
    );
  });
});

test("a passkey unlocks the hidden chats", async ({ page, context, hub }) => {
  // A passkey needs a name in place of an IP address.
  await page.goto(hub.url.replace("127.0.0.1", "localhost"));
  const cdp = await context.newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
  await openSettings(page, "Privacy and data");
  await setPassphrase(page, "open sesame");
  await openHidden(page, "open sesame");
  await button(page, "Add a passkey").click();
  await page.getByLabel("Name of this device").fill("my Mac");
  await button(page, "Add").click();
  await expect(button(page, "Remove my Mac")).toBeVisible();
  await button(page, "Chats").click();
  const bob = page.getByRole("button", { name: row("Bob Chen") });
  await bob.click();
  await button(page, "Chat options").click();
  await button(page, "Hide").click();
  await button(page, "Close").click();
  // The bar floats above the navigation.
  const bar = page.getByRole("status").filter({ hasText: "Hidden chats are visible" });
  await expect(bar).toHaveCSS("border-radius", "16px");
  const [place, nav] = [
    await bar.boundingBox(),
    await page.getByRole("navigation", { name: "Main" }).boundingBox(),
  ];
  expect(place?.x).toBe(8);
  expect(Math.round((nav?.y ?? 0) - (place?.y ?? 0) - (place?.height ?? 0))).toBe(12);
  await button(page, "Lock now").click();
  await expect(bob).toHaveCount(0);
  await button(page, "Show hidden chats").click();
  const sheet = page.getByRole("dialog", { name: "Show hidden chats" });
  await expect(sheet).toContainText("They lock again after 5 minutes, or when you close Tutti.");
  await expect(sheet).toContainText("Tutti never sees your face or your fingerprint.");
  await expect(sheet.getByLabel("Passphrase", { exact: true })).toHaveCount(0);
  await button(page, "Use your passphrase").click();
  await expect(sheet.getByLabel("Passphrase", { exact: true })).toBeFocused();
  // Each way starts without the error of the other one.
  await page.keyboard.type("a wrong passphrase");
  await page.keyboard.press("Enter");
  await expect(sheet.getByRole("alert")).toContainText("This passphrase is not right.");
  await button(page, "Back to the other ways").click();
  await expect(sheet.getByRole("alert")).toHaveCount(0);
  await button(page, deviceKey).click();
  await expect(bob).toBeVisible();
  await expect(bob).toHaveAccessibleName(/, hidden$/);
  await openSettings(page, "Privacy and data");
  await expect(page.getByText("Added today. Used today")).toBeVisible();
  // The same key opens the screen.
  await button(page, "Lock Tutti now").click();
  const lock = page.getByRole("region", { name: "Lock", exact: true });
  await expect(lock).toContainText("Messages still arrive. Failed messages wait for you.");
  await expect(lock).toContainText("Logged in as Tom");
  await button(page, "Use a passkey").click();
  await expect(lock).toHaveCount(0);
});

test("the new pages fit a phone", async ({ page, hub }) => {
  await useLlm(hub);
  // The test clicks faster than a person, and two clicks at one place are a double tap.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, chatDoubleTap: "CHAT_ACTION_NONE" } });
  await page.setViewportSize({ width: 390, height: 844 });
  const fits = async () =>
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  for (const name of ["Assistant", "Threads"]) {
    await button(page, name).click();
    await expect(page.getByRole("heading", { name })).toBeVisible();
    await fits();
    await button(page, "Back").click();
  }
  await page.getByRole("button", { name: row("Carol Diaz") }).click();
  await fits();
  await messages(page)
    .getByRole("button", { name: /^2 replies/ })
    .click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toBeVisible();
  await fits();
  await button(page, "Back").click();
  await button(page, "Back").click();
  for (const name of ["Notifications", "Rules by network", "Assistant"]) {
    await button(page, "Settings").click();
    await page.getByRole("button", { name: row(name) }).click();
    await expect(page.getByRole("heading", { name, exact: true })).toBeVisible();
    await fits();
    await button(page, "Back").click();
  }
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await button(page, "Build it myself").click();
  await fits();
});

/** A small picture with two colors. */
const picture = (page: Page) =>
  page.evaluate(() => {
    const c = document.createElement("canvas");
    c.width = c.height = 64;
    const x = c.getContext("2d");
    if (!x) return "";
    x.fillStyle = "#1177AA";
    x.fillRect(0, 0, 64, 64);
    x.fillStyle = "#EE8844";
    x.fillRect(0, 32, 64, 32);
    return c.toDataURL("image/png").split(",")[1] ?? "";
  });

test("a chat has its own font and picture, and the app has its own colors", async ({ page, hub }, info) => {
  const style = (name: string) =>
    messages(page)
      .getByRole("article")
      // A sentence is what a person wrote, and not a name or a time.
      .getByText(/[.?!]$/)
      .first()
      .evaluate((e, n) => getComputedStyle(e).getPropertyValue(n), name);
  await openMerged(page, "Sam Rivera");
  await expect.poll(() => style("font-family")).toContain("Geist");
  await button(page, "Chat options").click();
  await button(page, "Font in this chat: As in settings").click();
  await expect(button(page, "As in settings")).toContainText("The Messages font");
  // The fonts of the hub come after the first rows.
  await expect(dialog(page).last().getByRole("button", { name: "Geist", exact: true })).toBeVisible();
  const fonts = page.getByRole("group", { name: "Fonts" }).getByRole("button");
  const names = await fonts.evaluateAll((all) => all.slice(1, 14).map((e) => e.ariaLabel));
  expect(names).toEqual([
    "Geist",
    "Inter",
    "Atkinson Hyperlegible Next",
    "IBM Plex Sans",
    "Nunito",
    "Source Serif 4",
    "Lora",
    "Literata",
    "Fira Code",
    "JetBrains Mono",
    "Caveat",
    "Comic Neue",
    "Font of the device",
  ]);
  await expect(button(page, "Done").locator("..")).toHaveCSS("border-top-width", "0px");
  // The sheet keeps its height while the list is short.
  const height = async () => (await dialog(page).last().boundingBox())?.height;
  const full = await height();
  await page.getByLabel("Find a font in Google Fonts").fill("lora");
  await expect(button(page, "As in settings")).toHaveCount(0);
  expect(await height()).toBe(full);
  await button(page, "Lora").click();
  await button(page, "Done").click();
  await button(page, "Close").click();
  await openRareOptions(page, "Sam Rivera");
  const chooser = page.waitForEvent("filechooser");
  await button(page, "Select a background picture").click();
  const buffer = Buffer.from(await picture(page), "base64");
  await (await chooser).setFiles({ name: "sea.png", mimeType: "image/png", buffer });
  await button(page, "Faint").click();
  await expect(button(page, "Faint")).toHaveAttribute("aria-pressed", "true");
  await page
    .getByRole("dialog", { name: "More", exact: true })
    .getByRole("button", { name: "Close" })
    .click();
  await button(page, "Close").click();
  await button(page, "Chats").click();
  await openChat(page, "Sam Rivera");
  await expect(page.getByRole("img", { name: "Background" })).toBeVisible();
  await expect.poll(() => style("font-family")).toContain("Lora");
  await page.screenshot({ path: info.outputPath("picture.png") });
  // The other chats do not change.
  await page
    .getByRole("list", { name: chats })
    .getByRole("button", { name: row("Bob Chen") })
    .click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await expect(page.getByRole("img", { name: "Background" })).toHaveCount(0);
  await expect.poll(() => style("font-family")).toContain("Geist");

  await openSettings(page, "Appearance");
  await button(page, "Colours Ocean").click();
  await expect(button(page, "Colours Ocean")).toHaveAttribute("aria-pressed", "true");
  await page.screenshot({ path: info.outputPath("colors.png"), fullPage: true });
  await unfold(page);
  const mine = page.getByLabel("Color code: My messages");
  await mine.fill("#aa0066");
  await page.getByLabel("Color code: Text and buttons").fill("#F5FAFD");
  await expect(page.getByText("The text is hard to read")).toBeVisible();
  await expect
    .poll(async () => (await hub.call("GetSettings")).settings.colors)
    .toMatchObject({ myMessages: "#AA0066", text: "#F5FAFD" });
  await button(page, "Colours Midnight").click();
  await expect(page.getByText("The text is hard to read")).toHaveCount(0);
  await button(page, "Chats").click();
  await page
    .getByRole("list", { name: chats })
    .getByRole("button", { name: row("Sam Rivera") })
    .click();
  await sendWith(page, "WhatsApp");
  await page.getByLabel(field, { exact: true }).fill("In my colors");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(messages(page)).toContainText("In my colors");
  await page.screenshot({ path: info.outputPath("midnight.png") });
});

test("a background stays on the devices, and moves when two of them are online", async ({
  page,
  hub,
  browser,
}) => {
  test.slow(); // The hub waits for a device.
  const first = page.context();
  await openSettings(page, "Appearance");
  await unfold(page);
  const chooser = page.waitForEvent("filechooser");
  await button(page, "Select a background picture").click();
  const buffer = Buffer.from(await picture(page), "base64");
  await (await chooser).setFiles({ name: "sea.png", mimeType: "image/png", buffer });
  await expect(button(page, "Remove the background picture")).toBeVisible();
  const openBob = async (p: Page) => {
    await p.goto(hub.url);
    await p
      .getByRole("list", { name: chats })
      .getByRole("button", { name: row("Bob Chen") })
      .click();
    await expect(messages(p)).toContainText("in the train");
    return p.getByRole("img", { name: "Background" });
  };
  // The first device goes offline, so the second one cannot have the picture.
  await page.goto("about:blank");
  const second = await browser.newContext();
  await hub.logIn(second);
  const other = await second.newPage();
  const saveOther = record(other);
  const shown = await openBob(other);
  await expect(shown).toHaveCount(0);
  await openSettings(other, "Appearance");
  await unfold(other);
  await expect(other.getByText("The picture is on your other device.")).toBeVisible();
  await button(other, "Chats").click();
  // Both are online now.
  const back = await first.newPage();
  const saveBack = record(back);
  await expect(await openBob(back)).toBeVisible();
  await expect(shown).toBeVisible();
  // The second device has its own copy, also without the first one.
  await saveBack();
  await first.close();
  await expect(await openBob(other)).toBeVisible();
  await saveOther();
  await second.close();
});

test("a chat with new messages opens at the first new one", async ({ page, hub }) => {
  test.slow(); // It receives 260 messages.
  // The test clicks faster than a person, and two clicks at one place are a double tap.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, chatDoubleTap: "CHAT_ACTION_NONE" } });
  const list = page.getByRole("list", { name: chats });
  const bob = list.getByRole("button", { name: row("Bob Chen") });
  const newLine = messages(page).getByRole("separator", { name: /^New messages start here/ });
  const say = async (from: number, to: number) => {
    for (let i = from; i <= to; i++) {
      await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Line ${i}.` });
    }
  };
  await say(1, 30);
  await expect(bob).toHaveAccessibleName(/, 31 unread$/);
  await bob.click();
  // All of them are new, so the view starts at the first message.
  await expect(newLine).toBeInViewport();
  await expect(messages(page).getByText("I am in the train")).toBeInViewport();
  let delay = 1000;
  await page.route("**/GetPersonChat", async (r) => {
    await new Promise((done) => setTimeout(done, delay));
    await r.continue().catch(() => undefined); // The test can be at its end.
  });
  // Only the messages on the screen are read.
  await expect(bob).toHaveAccessibleName(/, \d+ unread$/);
  const count = async () =>
    Number(/(\d+) unread$/.exec((await bob.getAttribute("aria-label")) ?? "")?.[1] ?? 0);
  await expect.poll(count).toBeLessThan(31);
  const left = await count();
  expect(left).toBeGreaterThan(5);
  // The chat opens again at the first one that is left, also after a quick look at a different
  // chat, when the hub did not send the chat again yet.
  await list.getByRole("button", { name: row("Carol Diaz") }).click();
  await bob.click();
  await expect(newLine).toBeInViewport();
  await expect(messages(page).getByText(`Line ${31 - left}.`, { exact: true })).toBeInViewport();
  await expect(messages(page).getByText("I am in the train")).not.toBeInViewport();
  delay = 0;
  // A scroll reads the messages that it shows.
  await messages(page).hover();
  await page.mouse.wheel(0, 200);
  await expect.poll(count).toBeLessThan(left);
  await button(page, /^Go to the last message$/).click();
  await expect(bob).toHaveAccessibleName(/SMS$/);
  await list.getByRole("button", { name: row("Carol Diaz") }).click();
  await expect(page.getByRole("heading", { name: "Carol Diaz" })).toBeVisible();
  // More than one page of messages. Only the order of the first and the last is important.
  await say(31, 31);
  // A Mac queues 128 new connections, and refuses the next ones.
  for (let from = 32; from < 260; from += 40) {
    const some = Array.from({ length: Math.min(40, 260 - from) }, (_, i) => from + i);
    await Promise.all(some.map((i) => say(i, i)));
  }
  await say(260, 260);
  await expect(bob).toHaveAccessibleName(/, 230 unread$/, { timeout: 45_000 });
  await bob.click();
  await expect(newLine).toBeInViewport();
  await expect(messages(page).getByText("Line 31.", { exact: true })).toBeInViewport();
  await expect(messages(page).getByText("Line 260.", { exact: true })).not.toBeInViewport();
  // A new message does not move the view.
  await say(261, 261);
  await expect(messages(page).getByText("Line 261.", { exact: true })).toHaveCount(1);
  await expect(messages(page).getByText("Line 31.", { exact: true })).toBeInViewport();
  await button(page, "Go to the last message").click();
  await expect(messages(page).getByText("Line 261.", { exact: true })).toBeInViewport();
  await expect(button(page, "Go to the last message")).toHaveCount(0);
  // At the end, a new message moves the view.
  await say(262, 262);
  await expect(messages(page).getByText("Line 262.", { exact: true })).toBeInViewport();
});
