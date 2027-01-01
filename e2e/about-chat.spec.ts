import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, type Json, messages, test } from "./hub.ts";

const about = (page: Page) => page.getByRole("heading", { name: "About this chat" }).first();
/** One line of the facts. */
const fact = (page: Page, name: string) => page.getByText(name, { exact: true }).locator("..");

/** Opens a chat of the list, then the page about it. */
async function openAbout(page: Page, name: string) {
  await page.getByRole("list", { name: "Chats" }).getByRole("button", { name }).first().click();
  await page.getByRole("link", { name: /\. About this chat$/ }).click();
  await expect(about(page)).toBeVisible();
}

async function spaces(hub: Hub) {
  const { accounts } = await hub.call("ListAccounts");
  const isWork = (a: Json) => ["slack", "email"].includes(a.network);
  const save = (name: string, list: Json[]) =>
    hub.call("SaveSpace", { space: { name, accountIds: list.map((a) => a.id) } });
  await save("Work", accounts.filter(isWork));
  await save(
    "Private",
    accounts.filter((a: Json) => !isWork(a)),
  );
}

test("the page about a person tells what Tutti has of the chat", async ({ page, hub }) => {
  await spaces(hub);
  await openAbout(page, "Carol Diaz");
  await expect(page.getByText(/^Last message at \d?\d:\d\d/)).toBeVisible();
  await expect(fact(page, "First message")).toContainText(/\d{4}, by Slack$/);
  await expect(fact(page, "Messages")).toContainText("1, and 1 file");
  await expect(fact(page, "Threads").last()).toContainText("1");
  await expect(fact(page, "Space")).toContainText("Work");
  await expect(fact(page, "Section")).toContainText("Everything else");
  await expect(fact(page, "Kept")).toContainText("Always, on your server");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, keepDays: 365 } });
  await expect(fact(page, "Kept")).toContainText("1 year, on your server");
});

test("the page about a person tells what is different on each network", async ({ page, hub }) => {
  await spaces(hub);
  // Alice is on Slack, WhatsApp, and Telegram.
  for (;;) {
    const [next] = (await hub.call("ListMergeSuggestions")).suggestions ?? [];
    if (!next) break;
    await hub.call("MergePersons", { keepPersonId: next.keep.id, mergePersonId: next.merge.id });
  }
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, networkRules: { slack: { keepDays: 365 } } },
  });
  await openAbout(page, "Alice Martin");
  await expect(fact(page, "Space")).toContainText("Slack in Work");
  await expect(fact(page, "Kept")).toContainText("1 year for Slack");
  await expect(fact(page, "Kept")).toContainText(/Always for WhatsApp.*, on your server$/);
});

test("the page about a person names the networks when one is in no space", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const idOf = (title: string) => chats.find((c: Json) => c.title === title).personId;
  await hub.call("MergePersons", { keepPersonId: idOf("Carol Diaz"), mergePersonId: idOf("Bob Chen") });
  const { accounts } = await hub.call("ListAccounts");
  const slack = accounts.filter((a: Json) => a.network === "slack").map((a: Json) => a.id);
  await hub.call("SaveSpace", { space: { name: "Work", accountIds: slack } });
  await openAbout(page, "Carol Diaz");
  await expect(fact(page, "Space")).toHaveText("SpaceSlack in Work");
});

test("the page about a sender tells that it reads no answer", async ({ page, hub }) => {
  await hub.call("Receive", { network: "sms", fromAddress: "MYBANK", body: "Your code is on its way." });
  await openAbout(page, "MYBANK");
  await expect(page.getByText("An SMS sender. You cannot reply")).toBeVisible();
});

test("the page about a person merges a chat, and goes to the options of the chat", async ({ page }) => {
  await openAbout(page, "Carol Diaz");
  await button(page, "Merge a chat").click();
  await expect(dialog(page)).toHaveAccessibleName(/Merge/);
  await page.keyboard.press("Escape");
  await button(page, "Chat options").click();
  await expect(dialog(page)).toHaveAccessibleName("Chat options");
  await dialog(page).getByRole("button", { name: /^Pin/ }).click();
  await page.keyboard.press("Escape");
  await expect(fact(page, "Section")).toContainText("Pinned");
  await button(page, "Back").click();
  await expect(messages(page)).toBeVisible();
});

test("the page about a group shows its people, its files, and what it is", async ({ page, hub }) => {
  const [alice, erin] = [
    { address: "+33600000002", name: "Alice Martin" },
    { address: "+33600000009", name: "Erin Blake" },
  ];
  const { groupId } = await hub.call("CreateGroup", {
    network: "whatsapp",
    title: "Boat",
    members: [alice, erin],
  });
  const png =
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: alice?.address,
    fromName: alice?.name,
    groupId,
    body: "The boat",
    files: [{ name: "boat.png", mediaType: "image/png", data: png }],
  });
  await openAbout(page, "Boat");
  await expect(page.getByText("A WhatsApp group, 2 people and you")).toBeVisible();
  await expect(fact(page, "First message")).toContainText("from Alice Martin");
  await expect(fact(page, "Messages")).toContainText("1, and 1 file");
  await expect(
    page.getByText("What each one uses. Select a person to see your chat together."),
  ).toBeVisible();
  await expect(button(page, "Open boat.png")).toBeVisible();
  await button(page, "Open the chat with Erin Blake").click();
  await expect(page.getByRole("link", { name: "Erin Blake. About this chat" })).toBeVisible();
});

test("a team of Tutti tells when you made it", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const members = ["Bob Chen", "Emma Rossi"].map((name) => ({
    personId: chats.find((c: Json) => c.title === name).personId,
  }));
  await hub.call("CreateTeam", { name: "Lunch", members, acceptRelay: true });
  await openAbout(page, "Lunch");
  await expect(page.getByText("A team in Tutti, 2 people and you")).toBeVisible();
  await expect(fact(page, "Made by")).toContainText(/You, on \w+ \d+, \d{4}/);
});

test("a search in a chat finds only its messages, and opens one", async ({ page }) => {
  await openAbout(page, "Carol Diaz");
  await button(page, "Search in this chat").click();
  const field = page.getByRole("textbox", { name: "Search in this chat" });
  await field.fill("the");
  await expect(button(page, /^Messages [1-9]/)).toBeVisible();
  await expect(page.getByText("Did you see the photos from Lisbon?")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^People/ })).toHaveCount(0);
  await field.fill("pushed");
  await page.getByRole("button", { name: /I pushed the new mockups/ }).click();
  await expect(messages(page)).toContainText("I pushed the new mockups.");
});

test("a search in a chat opens the thread of a reply", async ({ page }) => {
  await openAbout(page, "Carol Diaz");
  await button(page, "Search in this chat").click();
  await page.getByRole("textbox", { name: "Search in this chat" }).fill("first page");
  await page
    .getByRole("button", { name: /Here is the first page/ })
    .last()
    .click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toBeVisible();
});

test("the threads of a chat are only its threads, and the way back is the page about it", async ({
  page,
}) => {
  await openAbout(page, "Bob Chen");
  await button(page, "Threads in this chat").click();
  await expect(page.getByRole("heading", { name: "Threads in this chat" })).toBeVisible();
  await expect(page.getByText("I pushed the new mockups.")).toHaveCount(0);
  await button(page, "Back").click();
  await expect(about(page)).toBeVisible();
  await openAbout(page, "Carol Diaz");
  await button(page, "Threads in this chat").click();
  await expect(page.getByText("I pushed the new mockups.")).toBeVisible();
  await button(page, "Open the chat Carol Diaz").click();
  await expect(messages(page)).toBeVisible();
});
