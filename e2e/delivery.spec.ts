import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, type Json, messages, test } from "./hub.ts";

const row = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });
const bubble = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
const typing = (page: Page) => page.getByText(/(is|are) typing$/);

async function chatOf(hub: Hub, title: string): Promise<{ personId?: string; teamId?: string }> {
  const { chats } = await hub.call("ListChats");
  const { personId, teamId } = chats.find((c: Json) => c.title === title);
  return { personId, teamId };
}

/** Sends one message, and gives a function that simulates the receipts of its network. */
async function send(page: Page, hub: Hub, network: { id: string; label: string }, body: string) {
  await page.getByLabel("Message", { exact: true }).fill(body);
  await button(page, `Send by ${network.label}`).click();
  await expect(bubble(page, body)).toHaveAccessibleName(/, sent$/);
  const sent = (await hub.call("ListSent")).messages.at(-1);
  return (receipt: object = {}) =>
    hub.call("ReadReceived", {
      network: network.id,
      conversationId: sent.conversationId,
      externalId: sent.externalId,
      ...receipt,
    });
}

const whatsapp = { id: "whatsapp", label: "WhatsApp" };
const sms = { id: "sms", label: "SMS" };

test("the mark beside the time tells how far a message is", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000050",
    fromName: "Nora Lind",
    body: "Hello",
  });
  await row(page, "Nora Lind").click();
  const reach = await send(page, hub, whatsapp, "See you at ten");
  const mine = bubble(page, "See you at ten");
  await button(page, "Sent. Show when").click();
  const card = dialog(page);
  await expect(card).toHaveText(/^Sent.*mReceivedNot yetReadNot yet$/);
  await reach({ onlyReceived: true });
  await expect(card).toHaveText(/Received.*mReadNot yet$/);
  await expect(mine).toHaveAccessibleName(/, received$/);
  await page.keyboard.press("Escape");
  await expect(card).toHaveCount(0);
  await expect(button(page, "Received. Show when")).toBeVisible();
  await reach();
  await expect(mine).toHaveAccessibleName(/, read$/);
  await button(page, "Read. Show when").click();
  await expect(card).toHaveText(/^Sent.*mReceived.*mRead.*m$/);
});

test("Tutti does not guess that a message is read", async ({ page, hub }) => {
  await row(page, "Bob Chen").click();
  await send(page, hub, sms, "On my way");
  await button(page, "Sent. Show when").click();
  await expect(dialog(page)).toContainText("ReceivedNot yet");
  await expect(dialog(page)).toContainText("SMS does not say when it is read");
});

test("in a team, each person has one line", async ({ page, hub }) => {
  await row(page, "Climbing, ").click();
  const reach = await send(page, hub, { id: "whatsapp", label: "WhatsApp: Climbing" }, "I come");
  await button(page, "Sent. Show when").click();
  const line = (name: string) => dialog(page).getByText(`${name}, WhatsApp`).locator("..");
  await expect(line("Alice Martin")).toContainText(/Sent .*\d?\d:\d\d/);
  await reach({ fromAddress: "+33600000002" });
  await expect(line("Alice Martin")).toContainText(/Read .*\d?\d:\d\d/);
  await expect(line("Dan Okafor")).toContainText(/Sent .*\d?\d:\d\d/);
  await reach({ fromAddress: "+33600000004", onlyReceived: true });
  await expect(line("Dan Okafor")).toContainText(/Received .*\d?\d:\d\d/);
  await expect(bubble(page, "I come")).toHaveAccessibleName(/, received$/);
  await reach({ fromAddress: "+33600000004" });
  await expect(bubble(page, "I come")).toHaveAccessibleName(/, read$/);
});

test("a team tells why a mark stops, and nothing that it does not know", async ({ page, hub, context }) => {
  const members = await Promise.all(
    [
      ["Bob Chen", "sms"],
      ["Alice Martin", "whatsapp"],
    ].map(async ([title = "", network]) => ({ ...(await chatOf(hub, title)), network })),
  );
  const { team } = await hub.call("CreateTeam", { name: "Climbers", acceptRelay: true, members });
  await hub.call("SendTeamMessage", { teamId: team.id, body: "I bring the van." });
  await row(page, "Climbers").click();
  const mark = bubble(page, "the van").getByRole("button", { name: "Sent. Show when" });
  await mark.click();
  await expect(dialog(page)).toContainText(/Bob Chen, SMSSent .*SMS does not say when it is read$/);
  await expect(dialog(page)).not.toContainText("WhatsApp does not say");
  await page.keyboard.press("Escape");
  await context.setOffline(true);
  await mark.click();
  await expect(dialog(page).getByRole("alert")).toBeVisible();
  await expect(dialog(page)).not.toContainText("Not yet");
});

/** Pins and stars the last message of a chat, and sets a reminder on it. */
async function markAll(hub: Hub, title: string) {
  const messageId = (await hub.call("GetPersonChat", await chatOf(hub, title))).messages.at(-1).id;
  await hub.call("PinMessage", { messageId, pinned: true });
  await hub.call("StarMessage", { messageId, starred: true });
  await hub.call("SetReminder", { messageId, at: new Date(Date.now() + 86_400_000).toISOString() });
}

test("three things at a message go behind the dots, and each has its way back", async ({ page, hub }) => {
  await row(page, "Bob Chen").click();
  await send(page, hub, sms, "The keys are here");
  const mine = bubble(page, "The keys are here");
  await expect(mine.getByRole("button", { name: "More about this message" })).toHaveCount(0);
  await markAll(hub, "Bob Chen");
  // The dots are the button, so the mark is only a drawing.
  await expect(mine.getByRole("img", { name: "Sent", exact: true })).toBeVisible();
  await expect(mine.getByRole("button", { name: /Show when$/ })).toHaveCount(0);
  await mine.getByRole("button", { name: "More about this message" }).click();
  await expect(mine.getByText("pinned", { exact: false })).toHaveCount(0);
  await expect(dialog(page)).toContainText("SMS does not say when it is read");
  await button(page, "Unpin").click();
  await expect(dialog(page)).not.toContainText("Pinned");
  await dialog(page).getByRole("button", { name: "Remove", exact: true }).click();
  // The details stay, also when they are few.
  await expect(dialog(page)).not.toContainText("Starred");
  await expect(dialog(page)).toContainText("Reminder");
  await page.keyboard.press("Escape");
  await expect(dialog(page)).toHaveCount(0);
  // Two things have space beside the time again.
  await expect(mine.getByText(/^\d?\d:\d\d.*, reminder/)).toBeVisible();
  await expect(mine.getByRole("button", { name: "More about this message" })).toHaveCount(0);
  const messageOf = async () =>
    (await hub.call("GetPersonChat", await chatOf(hub, "Bob Chen"))).messages.at(-1);
  expect(await messageOf()).toMatchObject({ remindAt: expect.anything() });
  expect(await messageOf()).not.toHaveProperty("pinned");
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("the times open below the message, and many things in a sheet", async ({ page, hub }) => {
    await row(page, "Bob Chen").tap();
    await send(page, hub, sms, "The keys are here");
    const mine = bubble(page, "The keys are here");
    await button(page, "Sent. Show when").tap();
    await expect(mine).toContainText("SMS does not say when it is read");
    await expect(dialog(page)).toHaveCount(0);
    await button(page, "Sent. Show when").tap();
    await expect(mine).not.toContainText("SMS does not say when it is read");
    await markAll(hub, "Bob Chen");
    await button(page, "More about this message").tap();
    const sheet = page.getByRole("dialog", { name: "This message" });
    await expect(sheet).toContainText("Starred");
    await expect(sheet.getByRole("button", { name: "Close" })).toHaveCount(0);
    await sheet.getByRole("button", { name: "Cancel", exact: true }).tap();
    await expect(sheet).not.toContainText("Reminder");
    await expect(sheet).toContainText("Starred");
    await page.keyboard.press("Escape");
    await expect(sheet).toHaveCount(0);
    await expect(mine).toHaveAccessibleName(/, pinned, starred, sent$/);
  });

  test("the sheet tells why a change did not work", async ({ page, hub, context }, info) => {
    await row(page, "Bob Chen").tap();
    await send(page, hub, sms, "The keys are here");
    await markAll(hub, "Bob Chen");
    await button(page, "More about this message").tap();
    const sheet = page.getByRole("dialog", { name: "This message" });
    await context.setOffline(true);
    await sheet.getByRole("button", { name: "Unpin" }).tap();
    await expect(sheet.getByRole("alert")).toBeVisible();
    await expect(sheet).toContainText("Pinned");
    await page.screenshot({ path: info.outputPath("error.png") });
  });
});

test("a person who writes shows in the chat and in the list", async ({ page, hub, context }) => {
  const alice = { network: "whatsapp", fromAddress: "+33600000002" };
  const { groupId } = await hub.call("CreateGroup", {
    network: "whatsapp",
    title: "Hiking",
    members: [
      { address: "+33600000002", name: "Alice Martin" },
      { address: "+33600000004", name: "Dan Okafor" },
      { address: "+33600000003", name: "Bob Chen" },
    ],
  });
  await hub.call("Receive", { ...alice, groupId, body: "Who comes?" });
  await row(page, "Hiking").click();
  await expect(messages(page)).toContainText("Who comes?");

  await hub.call("TypeReceived", { ...alice, groupId });
  await expect(typing(page)).toHaveText("Alice is typing");
  await expect(row(page, "Hiking")).toContainText("Typing");
  await expect(row(page, "Hiking")).not.toContainText("Who comes?");
  await hub.call("TypeReceived", { network: "whatsapp", fromAddress: "+33600000004", groupId });
  await expect(typing(page)).toHaveText("Alice and Dan are typing");
  await hub.call("TypeReceived", { network: "whatsapp", fromAddress: "+33600000003", groupId });
  await expect(typing(page)).toHaveText("Several people are typing");
  // The message of one person ends only the typing of this person.
  await hub.call("Receive", { ...alice, groupId, body: "I bring water." });
  await expect(typing(page)).toHaveText("Dan and Bob are typing");
  await expect(typing(page)).toHaveCount(0, { timeout: 12_000 });
  await expect(row(page, "Hiking")).toContainText("I bring water.");

  // Nobody writes when Tutti has no connection.
  await hub.call("TypeReceived", { ...alice, groupId });
  await expect(typing(page)).toBeVisible();
  await context.setOffline(true);
  await expect(typing(page)).toHaveCount(0);
  await expect(row(page, "Hiking")).not.toContainText("Typing");
});

test("a hidden chat never shows that a person writes", async ({ page, hub }) => {
  // The page follows the hub when the chat goes away. Before that, a signal is lost.
  await expect(row(page, "Bob Chen")).toBeVisible();
  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", { ...(await chatOf(hub, "Bob Chen")), flags: { hidden: true } });
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await hub.call("TypeReceived", { network: "sms", fromAddress: "+33600000003" });
  await hub.call("TypeReceived", { network: "telegram", fromAddress: "@dan" });
  await expect(row(page, "Dan Okafor")).toContainText("Typing");
  await expect(page.getByText("Typing", { exact: true })).toHaveCount(1);
});
