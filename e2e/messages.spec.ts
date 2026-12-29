import type { Page } from "@playwright/test";
import { button, dialog, expect, type Json, messages, test } from "./hub.ts";

const row = (name: string) => new RegExp(`^${name}`);

const bubble = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
const open = (page: Page, name: string) => page.getByRole("button", { name: row(name) }).click();

/** Opens all the actions of a message with the mouse. */
async function actions(page: Page, text: string) {
  await bubble(page, text).hover();
  await bubble(page, text).getByRole("button", { name: "More actions" }).click();
  const sheet = page.getByRole("dialog", { name: "Message", exact: true });
  await expect(sheet).toBeVisible();
  return sheet;
}

test("the toolbar of a message has the actions of the design", async ({ page }) => {
  await open(page, "Carol Diaz");
  const mockups = bubble(page, "I pushed the new mockups");
  await mockups.hover();
  const names = await mockups
    .getByRole("toolbar")
    .getByRole("button")
    .evaluateAll((all) => all.map((b) => b.getAttribute("aria-label")));
  expect(names).toEqual([
    "React with 👌",
    "React with ❤️",
    "React with 👀",
    "Other reaction",
    "Reply in a thread",
    "Forward",
    "Remind me",
    "More actions",
  ]);
  await mockups.getByRole("button", { name: "Reply in a thread" }).click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toBeVisible();
  await button(page, "Close the thread").click();
  const sheet = await actions(page, "I pushed the new mockups");
  await expect(sheet.getByRole("button", { name: /^React with/ })).toHaveCount(5);
  await sheet.getByRole("button", { name: "React with 👌" }).click();
  await expect(button(page, "👌 from You")).toBeVisible();
});

test("a search finds each emoji, and the list keeps the frequent ones", async ({ page }) => {
  await open(page, "Dan Okafor");
  await bubble(page, "Chess").hover();
  await bubble(page, "Chess").getByRole("button", { name: "Other reaction" }).click();
  const menu = page.getByRole("menu", { name: "Emoji" });
  await expect(menu.getByRole("group", { name: "You use these often" })).toHaveCount(0);
  const search = menu.getByLabel("Search emojis");
  await search.fill("no such thing");
  await expect(menu).toContainText("No emoji has this name.");
  await search.fill("giraffe");
  await menu.getByRole("group", { name: "Found" }).getByRole("button", { name: "🦒" }).click();
  await expect(button(page, "🦒 from You")).toBeVisible();
  await button(page, "Emoji").click();
  await menu.getByRole("group", { name: "You use these often" }).getByRole("button", { name: "🦒" }).click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("🦒");
});

test("a pinned message stays at the top of its chat", async ({ page, hub }) => {
  for (let i = 1; i <= 30; i++) {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Line ${i}.` });
  }
  // The messages arrive one after the other, and an open chat follows them to its end.
  await expect(page.getByRole("button", { name: row("Bob Chen") })).toContainText("Line 30.");
  await open(page, "Bob Chen");
  await (await actions(page, "I am in the train")).getByRole("button", { name: "Pin", exact: true }).click();
  await expect(bubble(page, "I am in the train")).toContainText("pinned");
  await button(page, "Go to the last message").click();
  await expect(bubble(page, "I am in the train")).not.toBeInViewport();
  await button(page, "Pinned message").click();
  await expect(bubble(page, "I am in the train")).toBeInViewport();
  // The same click works a second time.
  await button(page, "Go to the last message").click();
  await expect(bubble(page, "Line 30.")).toBeInViewport();
  await button(page, "Pinned message").click();
  await expect(bubble(page, "I am in the train")).toBeInViewport();

  await button(page, "Go to the last message").click();
  await (await actions(page, "Line 29.")).getByRole("button", { name: "Pin", exact: true }).click();
  await button(page, "2 pinned messages").click();
  const list = page.getByRole("dialog", { name: "Pinned messages" });
  await list.getByRole("button", { name: "Unpin Line 29." }).click();
  // The list moves up.
  await expect(list).not.toContainText("Line 29.");
  await list
    .getByRole("button", { name: /I am in the train/ })
    .first()
    .click();
  await expect(list).toHaveCount(0);
  await expect(bubble(page, "I am in the train")).toBeInViewport();
  await (await actions(page, "I am in the train"))
    .getByRole("button", { name: "Unpin", exact: true })
    .click();
  await expect(button(page, "Pinned message")).toHaveCount(0);
});

test("a pinned reply opens its thread", async ({ page, hub }) => {
  await open(page, "Carol Diaz");
  await bubble(page, "I pushed the new mockups").hover();
  await bubble(page, "I pushed the new mockups").getByRole("button", { name: "Reply in a thread" }).click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByLabel("Reply in this thread").fill("Very good");
  await thread.getByRole("button", { name: /^Reply by Slack/ }).click();
  const answer = thread.getByRole("article").filter({ hasText: "Very good" });
  await answer.hover();
  await answer.getByRole("button", { name: "More actions" }).click();
  await dialog(page).getByRole("button", { name: "Pin", exact: true }).click();
  await button(page, "Close the thread").click();
  await button(page, "Pinned message").click();
  await expect(answer).toBeVisible();

  // An unread reply closes the thread, and it stays unread.
  const { messages: list } = await hub.call("ListSent");
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0CAROL",
    body: "Thank you",
    replyTo: list[0].replyTo,
  });
  const thanks = thread.getByRole("article").filter({ hasText: "Thank you" });
  await thanks.hover();
  await thanks.getByRole("button", { name: "More actions" }).click();
  await dialog(page).getByRole("button", { name: "Mark as unread" }).click();
  await expect(thread).toHaveCount(0);
  await expect(button(page, "4 replies, 1 new")).toBeVisible();
});

test("a message becomes unread again", async ({ page, hub }) => {
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Are you there?" });
  await open(page, "Bob Chen");
  const bob = page.getByRole("button", { name: row("Bob Chen") });
  await expect(bob).toHaveAccessibleName(/SMS$/);
  await (await actions(page, "Are you there?")).getByRole("button", { name: "Mark as unread" }).click();
  await expect(bob).toHaveAccessibleName(/, 1 unread$/);
  await expect(messages(page).getByText("New", { exact: true })).toBeVisible();
  // It stays unread until the user opens the chat again.
  await open(page, "Carol Diaz");
  await expect(bob).toHaveAccessibleName(/, 1 unread$/);
  await open(page, "Bob Chen");
  await expect(bob).toHaveAccessibleName(/SMS$/);
});

test("many messages leave together", async ({ page, hub }) => {
  await hub.call("Receive", { network: "slack", fromAddress: "U0CAROL", body: "And the price list." });
  await open(page, "Carol Diaz");
  await (await actions(page, "And the price list.")).getByRole("button", { name: "Select" }).click();
  const bar = page.getByRole("region", { name: "Selection" });
  await expect(bar).toContainText("1 selected");
  await page.getByRole("checkbox", { name: "Select And the price list." }).click();
  await expect(button(page, "Forward the selected messages")).toBeDisabled();
  await page.getByRole("checkbox", { name: "Select And the price list." }).click();
  await page.getByRole("checkbox", { name: "Select I pushed the new mockups." }).click();
  await expect(bar).toContainText("2 selected");
  await button(page, "Forward the selected messages").click();
  const sheet = page.getByRole("dialog", { name: "Forward" });
  await expect(sheet).toContainText("I pushed the new mockups.");
  await expect(sheet).toContainText("Say that Carol Diaz wrote it");
  await sheet.getByRole("checkbox", { name: /^Bob Chen/ }).click();
  await button(page, "Forward the messages").click();
  await expect(sheet).toHaveCount(0);
  await expect(bar).toHaveCount(0);
  await expect.poll(async () => (await hub.sent()).length).toBe(2);
  const sent = (await hub.sent()).join();
  expect(sent.indexOf("mockups")).toBeLessThan(sent.indexOf("price list"));

  // The button of the bar stops the selection, and the text of the field is still there.
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await (await actions(page, "And the price list.")).getByRole("button", { name: "Select" }).click();
  await expect(page.getByLabel("Message", { exact: true })).toBeHidden();
  await button(page, "Stop the selection").click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("Hello");
});

test("a search shows a message and leaves the older ones unread", async ({ page, hub }) => {
  for (let i = 1; i <= 60; i++) {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Line ${i}.` });
  }
  const bob = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: row("Bob Chen") });
  await expect(bob).toHaveAccessibleName(/, 61 unread$/);
  // The results of the search are in the place of the list.
  const unread = async () => {
    const { chats } = await hub.call("ListChats");
    return chats.find((c: Json) => c.title === "Bob Chen").unread ?? 0;
  };
  await page.getByLabel("Find a chat").fill("Line 40.");
  await page.getByRole("button", { name: /Line 40\./ }).click();
  await expect(bubble(page, "Line 40.")).toBeInViewport();
  await expect(button(page, "Go to the last message")).toHaveText("Last message, 61 new");
  // A report takes 250 ms.
  await page.waitForTimeout(600);
  expect(await unread()).toBe(61);
  await button(page, "Go to the last message").click();
  await expect.poll(unread).toBe(0);
});
