import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openActions, openMore, test } from "./hub.ts";

const row = (name: string) => new RegExp(`^${name}`);

const bubble = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
const open = (page: Page, name: string) => page.getByRole("button", { name: row(name) }).click();

/** The person of a chat, for a call to the hub. */
const place = async (hub: Hub, name: string) => ({
  personId: (await hub.call("ListChats")).chats.find((c: Json) => c.title === name)?.personId as string,
});

/** Opens the actions of a message with the mouse. */
async function actions(page: Page, text: string) {
  return openActions(bubble(page, text));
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
    "Add a reaction",
    "Forward",
    "Remind me",
    "More actions",
  ]);
  // The toolbar ends where the message starts, so it covers no text of it.
  const bar = await box(mockups.getByRole("toolbar"));
  const text = await box(mockups.getByText("I pushed the new mockups"));
  expect(bar.y + bar.height).toBeLessThanOrEqual(text.y);
  const all = await actions(page, "I pushed the new mockups");
  await all.getByRole("button", { name: "Reply in a thread" }).click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toBeVisible();
  await button(page, "Close the thread").click();
  const sheet = await actions(page, "I pushed the new mockups");
  await expect(sheet.getByRole("button", { name: /^React with/ })).toHaveCount(5);
  await sheet.getByRole("button", { name: "React with 👌" }).click();
  await expect(button(page, "👌, You. See who reacted")).toBeVisible();
});

test("a search finds each emoji, and the list keeps the frequent ones", async ({ page }) => {
  await open(page, "Dan Okafor");
  await (await actions(page, "Chess")).getByRole("button", { name: "Add a reaction" }).click();
  const menu = page.getByRole("menu", { name: "Emoji" });
  await expect(menu.getByRole("group", { name: "You use these often" })).toHaveCount(0);
  const search = menu.getByLabel("Search emojis");
  const field = search.locator("..");
  await expect(field).toHaveCSS("border-top-color", "rgb(228, 228, 226)");
  await expect(field.locator("svg")).toHaveAttribute("stroke", "#5F6165");
  await search.fill("no such thing");
  await expect(menu).toContainText("No emoji has this name.");
  await search.fill("giraffe");
  await menu.getByRole("group", { name: "Found" }).getByRole("button", { name: "🦒" }).click();
  await expect(button(page, "🦒, You. See who reacted")).toBeVisible();
  await button(page, "Emoji").click();
  await menu.getByRole("group", { name: "You use these often" }).getByRole("button", { name: "🦒" }).click();
  // A message can have many emojis, so the list stays.
  await menu.getByRole("group", { name: "You use these often" }).getByRole("button", { name: "🦒" }).click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("🦒🦒");
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
});

/** Opens the page about the chat, which has the pinned messages. */
async function openPinned(page: Page) {
  await button(page, "Chat options").click();
  await button(page, "Person and topics").click();
  await expect(page.getByText("Pinned messages", { exact: true })).toBeVisible();
}

test("the page about a chat has its pinned messages", async ({ page, hub }, info) => {
  for (let i = 1; i <= 30; i++) {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Line ${i}.` });
  }
  // The messages arrive one after the other, and an open chat follows them to its end.
  await expect(page.getByRole("button", { name: row("Bob Chen") })).toContainText("Line 30.");
  await open(page, "Bob Chen");
  for (const text of ["I am in the train", "Line 29."]) {
    await (await openMore(bubble(page, text))).getByRole("button", { name: "Pin", exact: true }).click();
    await expect(page.getByRole("status").filter({ hasText: "Pinned in this chat" })).toBeVisible();
    await expect(bubble(page, text)).toContainText("pinned");
  }
  await openPinned(page);
  await page.screenshot({ path: info.outputPath("pinned.png") });
  await button(page, "Unpin Line 29.").click();
  await expect(button(page, /^(Unpin )?Line 29\./)).toHaveCount(0);
  await button(page, /^I am in the train/)
    .last()
    .click();
  await expect(bubble(page, "I am in the train")).toBeInViewport();
  await (await openMore(bubble(page, "I am in the train")))
    .getByRole("button", { name: "Unpin", exact: true })
    .click();
  await expect(bubble(page, "I am in the train")).not.toContainText("pinned");
});

test("a pinned reply opens its thread", async ({ page, hub }) => {
  await open(page, "Carol Diaz");
  const sheet = await actions(page, "I pushed the new mockups");
  await sheet.getByRole("button", { name: "Reply in a thread" }).click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByLabel("Reply in this thread").fill("Very good");
  await thread.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  const answer = thread.getByRole("article").filter({ hasText: "Very good" });
  await (await openMore(answer)).getByRole("button", { name: "Pin", exact: true }).click();
  await button(page, "Close the thread").click();
  await openPinned(page);
  await button(page, /^Very good/).click();
  await expect(answer).toBeVisible();

  // An unread reply closes the thread, and it stays unread.
  // The page shows the reply before the network has it.
  await expect.poll(async () => (await hub.call("ListSent")).messages?.[0]?.replyTo).toBeTruthy();
  const { messages: list } = await hub.call("ListSent");
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0CAROL",
    body: "Thank you",
    replyTo: list[0].replyTo,
  });
  const thanks = thread.getByRole("article").filter({ hasText: "Thank you" });
  await (await openMore(thanks)).getByRole("button", { name: "Mark as unread" }).click();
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
  await expect(messages(page).getByRole("separator", { name: /^New messages start here/ })).toBeVisible();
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
  await expect(sheet).toContainText("Say that Carol wrote it");
  await sheet.getByLabel("Find a person or a team").fill("bob");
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
  const unread = async () => {
    const { chats } = await hub.call("ListChats");
    return chats.find((c: Json) => c.title === "Bob Chen").unread ?? 0;
  };
  await page.getByLabel("Find a chat").fill("Line 40.");
  await page.getByLabel("Find a chat").press("Enter");
  await page.getByRole("button", { name: /Line 40\./ }).click();
  await expect(bubble(page, "Line 40.")).toBeInViewport();
  await expect(button(page, "Go to the last message")).toHaveText("Last message, 61 new");
  // A report takes 250 ms.
  await page.waitForTimeout(600);
  expect(await unread()).toBe(61);
  await button(page, "Go to the last message").click();
  await expect.poll(unread).toBe(0);
});

/** The part of the page that scrolls the messages. */
const viewOf = (page: Page) =>
  messages(page).evaluateHandle((log) => {
    let view = log.parentElement;
    while (view && !/auto|scroll/.test(getComputedStyle(view).overflowY)) view = view.parentElement;
    if (!view) throw new Error("nothing scrolls the messages");
    return view;
  });
/** How far the list of the messages is from its end. */
const fromEnd = async (page: Page) =>
  (await viewOf(page)).evaluate((view) => view.scrollHeight - view.scrollTop - view.clientHeight);

test("the list stays at its end after a jump, when a message becomes longer", async ({ page, hub }) => {
  for (let i = 1; i <= 60; i++) {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Line ${i}.` });
  }
  const last = await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "The end." });
  const bob = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: row("Bob Chen") });
  await expect(bob).toHaveAccessibleName(/, 62 unread$/);
  await page.getByLabel("Find a chat").fill("Line 20.");
  await page.getByLabel("Find a chat").press("Enter");
  await page.getByRole("button", { name: /Line 20\./ }).click();
  await expect(bubble(page, "Line 20.")).toBeInViewport();
  await button(page, "Go to the last message").click();
  await expect(bubble(page, "The end.")).toBeInViewport();
  await expect.poll(() => fromEnd(page)).toBeLessThan(2);
  // The same message grows, as it does when its picture or its link card arrives.
  const body = Array.from({ length: 12 }, (_, i) => `Part ${i + 1}.`).join("\n");
  await hub.call("EditReceived", { network: "sms", ...last, body });
  await expect(bubble(page, "Part 12.")).toHaveCount(1);
  await expect.poll(() => fromEnd(page)).toBeLessThan(2);
  // The browser can tell the end of the jump after a message grew, and before the list knows it.
  const view = await viewOf(page);
  await messages(page).evaluate((log, view) => {
    log.style.paddingBottom = "300px";
    view.dispatchEvent(new Event("scroll"));
  }, view);
  await expect.poll(() => fromEnd(page)).toBeLessThan(2);
});

test("older messages arrive above the view, and the view stays where it is", async ({ page, hub }) => {
  test.slow(); // It sends 240 messages.
  const bob = await place(hub, "Bob Chen");
  const say = (i: number) => hub.call("SendMessage", { ...bob, network: "sms", body: `Line ${i}.` });
  await say(1);
  // A Mac queues 128 new connections, and refuses the next ones.
  for (let from = 2; from < 240; from += 40) {
    await Promise.all(Array.from({ length: Math.min(40, 240 - from) }, (_, i) => say(from + i)));
  }
  await say(240);
  await expect.poll(async () => (await hub.sent()).length, { timeout: 45_000 }).toBe(240);
  await open(page, "Bob Chen");
  await expect(bubble(page, "Line 240.")).toBeInViewport();
  await expect(bubble(page, "Line 1.")).toHaveCount(0);
  const rows = messages(page).locator('[id^="message-"]');
  const top = `#${await rows.first().getAttribute("id")}`;
  await button(page, "Show older messages").scrollIntoViewIfNeeded();
  await expect(page.locator(top)).toBeInViewport();
  await page.getByLabel("Message", { exact: true }).fill("I write during the load");
  await button(page, "Show older messages").click();
  // All the 240 messages, and the one that Bob sent before them. Line 1 is far above the view.
  await expect(rows).toHaveCount(241);
  // The message that was the first one is still on the screen, with the older ones above it.
  await expect(page.locator(top)).toBeInViewport();
  await expect(bubble(page, "Line 240.")).not.toBeInViewport();
  expect(await rows.first().getAttribute("id")).not.toBe(top.slice(1));
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("I write during the load");
  await rows.first().scrollIntoViewIfNeeded();
  await expect(bubble(page, "Line 1.")).toHaveCount(1);
});

test("a jump to a message that is not loaded asks for more one time for each answer", async ({
  page,
  hub,
}) => {
  test.slow(); // It sends 240 messages.
  const bob = await place(hub, "Bob Chen");
  const say = (body: string) => hub.call("SendMessage", { ...bob, network: "sms", body });
  await say("The oldest one.");
  // A Mac queues 128 new connections, and refuses the next ones.
  for (let from = 2; from <= 240; from += 40) {
    await Promise.all(Array.from({ length: Math.min(40, 241 - from) }, (_, i) => say(`Line ${from + i}.`)));
  }
  await expect.poll(async () => (await hub.sent()).length, { timeout: 45_000 }).toBe(240);
  const limits: number[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/GetPersonChat")) limits.push(r.postDataJSON().limit ?? 0);
  });
  await page.getByLabel("Find a chat").fill("The oldest one.");
  await page.getByLabel("Find a chat").press("Enter");
  await page.getByRole("button", { name: /The oldest one\./ }).click();
  await expect(bubble(page, "The oldest one.")).toBeInViewport();
  // The first 200 messages do not have it. A jump doubles the number, one time here.
  expect(Math.max(...limits)).toBe(400);
  // A list that stays on the screen must not ask again and again.
  await page.waitForTimeout(500);
  expect(Math.max(...limits)).toBe(400);
});

const signals = async (hub: Hub) => ((await hub.call("ListSignals")).signals ?? []) as string[];
const write = async (page: Page, text: string) => {
  await page.getByLabel("Message", { exact: true }).fill(text);
  // Nothing leaves while the chat loads.
  await expect(button(page, /^Send by [^.]*$/)).toBeEnabled();
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await expect(bubble(page, text)).toHaveAccessibleName(/^You, .*, sent$/);
};

test("you change your message, and then delete it for everyone", async ({ page, hub }, info) => {
  await open(page, "Carol Diaz");
  await write(page, "See you at nien");
  await (await actions(page, "at nien")).getByRole("button", { name: "Edit", exact: true }).click();
  const edit = page.getByRole("dialog", { name: "Edit the message" });
  await edit.getByLabel("New text").fill(" ");
  await expect(edit.getByRole("button", { name: "Save" })).toBeDisabled();
  await edit.getByLabel("New text").fill("See you at nine");
  await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(edit).toContainText("Slack refused: offline.");
  await hub.call("SetBehavior", { network: "slack" });
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(edit).toHaveCount(0);
  await expect(bubble(page, "See you at nine")).toContainText("edited");
  expect((await signals(hub)).at(-1)).toMatch(/^slack edit .* See you at nine$/);

  await (await actions(page, "See you at nine")).getByRole("button", { name: "Delete" }).click();
  const ask = page.getByRole("dialog", { name: "Delete this message?" });
  await expect(ask).toContainText("See you at nine");
  await page.screenshot({ path: info.outputPath("delete.png") });
  await ask.getByRole("button", { name: "Delete" }).click();
  await expect(ask).toHaveCount(0);
  await expect(messages(page)).toContainText("You deleted this message");
  await expect(
    bubble(page, "You deleted this message").getByRole("button", { name: /Show when$/ }),
  ).toBeVisible();
  await expect(messages(page)).not.toContainText("See you at nine");
  const list = page.getByRole("list", { name: "Chats" });
  await expect(list.getByRole("button", { name: row("Carol Diaz") })).toContainText("You: Deleted message");
  await expect.poll(async () => (await signals(hub)).at(-1), { timeout: 10_000 }).toMatch(/^slack delete /);
});

test("a message goes away only in Tutti", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  const sheet = await actions(page, "I am in the train");
  await expect(sheet.getByRole("button", { name: "Edit", exact: true })).toHaveCount(0);
  await sheet.getByRole("button", { name: "Delete" }).click();
  const ask = page.getByRole("dialog", { name: "Delete this message?" });
  await expect(ask).toContainText("Only the person who wrote it can delete it for everyone.");
  await expect(ask.getByRole("radio")).toHaveCount(0);
  await ask.getByRole("button", { name: "Cancel" }).click();
  await expect(bubble(page, "I am in the train")).toBeVisible();
  await (await actions(page, "I am in the train")).getByRole("button", { name: "Delete" }).click();
  await ask.getByRole("button", { name: "Delete" }).click();
  await expect(bubble(page, "I am in the train")).toHaveCount(0);
  expect(await signals(hub)).toEqual([]);
});

test("a star keeps a message in one list", async ({ page }, info) => {
  await open(page, "Bob Chen");
  await (await actions(page, "I am in the train")).getByRole("button", { name: "Star", exact: true }).click();
  await expect(bubble(page, "I am in the train")).toContainText("starred");
  await open(page, "Carol Diaz");
  await page.keyboard.press("Alt+Shift+S");
  const list = page.getByRole("dialog", { name: "Starred messages" });
  await expect(list).toContainText("I am in the train");
  await page.screenshot({ path: info.outputPath("starred.png") });
  await list.getByRole("button", { name: /^I am in the train/ }).click();
  await expect(list).toHaveCount(0);
  await expect(bubble(page, "I am in the train")).toBeInViewport();
  await page.keyboard.press("ControlOrMeta+k");
  await button(page, "Starred messages").click();
  await list.getByRole("button", { name: /^Remove the star of I am in the train/ }).click();
  await expect(list).toContainText("Give a message a star");
});

test("a list of messages shows the number of a person without a name with its spaces", async ({
  page,
  hub,
}) => {
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000901", body: "Who am I?" });
  await page.getByRole("button", { name: /^\+33 ?6 ?00 ?00 ?09 ?01/ }).click();
  await (await actions(page, "Who am I?")).getByRole("button", { name: "Star", exact: true }).click();
  await expect(bubble(page, "Who am I?")).toContainText("starred");
  await page.keyboard.press("Alt+Shift+S");
  await expect(page.getByRole("dialog", { name: "Starred messages" })).toContainText(
    "+33 6 00 00 09 01, Today",
  );
});

test("an emoji on a network without reactions asks first", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  await bubble(page, "I am in the train").hover();
  await bubble(page, "I am in the train").getByRole("button", { name: "React with 👌" }).click();
  const ask = page.getByRole("dialog", { name: "Send 👌 as a reply?" });
  await expect(ask).toContainText("There are no reactions on SMS.");
  await ask.getByRole("button", { name: "Cancel" }).click();
  await expect(ask).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
  await (await actions(page, "I am in the train")).getByRole("button", { name: "React with 👌" }).click();
  await ask.getByRole("button", { name: "Send 👌 by SMS" }).click();
  await expect(ask).toHaveCount(0);
  await expect.poll(async () => (await hub.sent()).length).toBe(1);
  expect((await hub.sent())[0]).toMatch(/^sms:.*👌$/s);
});

test("an emoji leaves one time when the answer of the hub is lost", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  await bubble(page, "I am in the train").hover();
  await bubble(page, "I am in the train").getByRole("button", { name: "React with 👌" }).click();
  await page.route("**/SendMessage", async (r) => {
    await r.fetch();
    await r.abort();
  });
  const ask = page.getByRole("dialog", { name: "Send 👌 as a reply?" });
  const send = ask.getByRole("button", { name: "Send 👌 by SMS" });
  await send.click();
  await expect(ask).toContainText("Tutti cannot reach the hub.");
  await page.unroute("**/SendMessage");
  await send.click();
  await expect(ask).toHaveCount(0);
  await hub.call("SendMessage", { ...(await place(hub, "Bob Chen")), network: "sms", body: "the end" });
  await expect.poll(async () => (await hub.sent()).at(-1)).toBe("sms:the end");
  expect(await hub.sent()).toHaveLength(2);
});

test("an emoji in a relay team tells all its networks and people", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "imessage",
    fromAddress: "+33644444444",
    fromName: "Dana",
    body: "hi",
  });
  await expect(page.getByRole("button", { name: row("Dana") })).toBeVisible();
  const team = async (name: string, other: string) => {
    const members = [await place(hub, "Bob Chen"), await place(hub, other)];
    const { team } = await hub.call("CreateTeam", { name, members, acceptRelay: true });
    const from = { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen" };
    await hub.call("Receive", { ...from, body: `#${team.tag} hello ${name}` });
    await open(page, name);
    await bubble(page, `hello ${name}`).hover();
  };
  await team("Trip", "Dana");
  await bubble(page, "hello Trip").getByRole("button", { name: "React with 👌" }).click();
  const ask = page.getByRole("dialog", { name: "Send 👌 as a reply?" });
  await expect(ask).toContainText("There are no reactions on SMS and Apple Messages.");
  await expect(ask).toContainText("Tutti sends the emoji as a message to 2 people.");
  await ask.getByRole("button", { name: "Send 👌 to 2 people" }).click();
  await expect(ask).toHaveCount(0);
  const networks = async () =>
    (await hub.sent())
      .filter((m) => m.endsWith("👌"))
      .map((m) => m.split(":")[0])
      .sort();
  await expect.poll(networks).toEqual(["imessage", "sms"]);
  // An email with one emoji helps nobody.
  await team("Bills", "Emma Rossi");
  await expect(bubble(page, "hello Bills").getByRole("button", { name: "Forward" })).toBeVisible();
  await expect(bubble(page, "hello Bills").getByRole("button", { name: /React/ })).toHaveCount(0);
});

test("a login code has a button, and its sender takes no answer", async ({ page, context, hub }, info) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const from = { network: "sms", fromAddress: "Northbank", fromName: "Northbank" };
  await hub.call("Receive", { ...from, body: "482 913 is your Northbank code. It is valid for 5 minutes." });
  await open(page, "Northbank");
  await button(page, "Copy 482 913").click();
  await expect(button(page, "Copied. Copy 482 913 again")).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("482913");
  await expect(button(page, "Copied. Copy 482 913 again")).toHaveText("Copied");
  await expect(messages(page)).toContainText("Valid until");
  // The times start where the text of the message starts, and 12 after the button.
  const code = bubble(page, "482 913");
  const copy = await box(button(page, "Copied. Copy 482 913 again"));
  expect((await box(code.getByText(/^Valid until/))).x).toBeCloseTo(copy.x + copy.width + 12, 0);
  expect((await box(code.getByText(/^\d+:\d\d/))).x).toBeCloseTo(copy.x + 4, 0);
  const noReply = page.getByText("You cannot reply to this sender.");
  await expect(noReply).toHaveCSS("font-size", "14px");
  await expect(noReply.locator("..")).toHaveCSS("padding", /^14px \d+px 34px$/);
  await expect(page.getByLabel("Message", { exact: true })).toBeHidden();
  await expect(button(page, "Call")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("code.png") });
  const sheet = await actions(page, "482 913");
  await expect(sheet.getByRole("button", { name: /^(Reply|React)/ })).toHaveCount(0);
  await button(page, "Close").click();
  // Without a connection to the clock of the hub, the page moves its own clock.
  await page.clock.install({ time: Date.now() + 6 * 60_000 });
  await page.reload();
  await open(page, "Northbank");
  await expect(messages(page)).toContainText("code expired");
  await expect(button(page, "Copy 482 913")).toHaveCount(0);
});

test("a thread tells that a reply did not leave", async ({ page, hub }) => {
  await open(page, "Carol Diaz");
  const sheet = await actions(page, "I pushed the new mockups");
  await sheet.getByRole("button", { name: "Reply in a thread" }).click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
  await thread.getByLabel("Reply in this thread").fill("Nice work");
  await thread.getByLabel("Reply in this thread").press("Enter");
  await expect(thread).toContainText("Not sent. Offline.");
  await button(page, "Close the thread").click();
  await expect(messages(page)).toContainText("Not sent. Open to retry.");
  await hub.call("SetBehavior", { network: "slack" });
  await page.getByRole("button", { name: /reply, not sent$|replies, not sent$/ }).click();
  await button(page, "Retry by Slack").click();
  await button(page, "Close the thread").click();
  await expect(messages(page)).toContainText("Last reply at");
  const link = await box(page.getByRole("button", { name: /^\d+ repl(y|ies)$/ }));
  expect([link.width, link.height]).toEqual([300, 44]);
});

test("a phone number has spaces on each screen, and a message keeps its text", async ({ page, hub }) => {
  const number = "+33655504118";
  await hub.call("Receive", { network: "sms", fromAddress: number, body: number });
  await page.getByRole("button", { name: /^\+33 6 55 50 41 18, SMS/ }).click();
  await expect(page.getByRole("link", { name: "+33 6 55 50 41 18" })).toBeVisible();
  await expect(messages(page).getByText(number, { exact: true })).toBeVisible();
  await expect(page.getByPlaceholder("Message to +33 6 55 50 41 18")).toBeVisible();
});

test("a team shows the first names of its people", async ({ page }) => {
  await page.getByRole("button", { name: /^Climbing gear/ }).click();
  await expect(page.getByText("Telegram group. Dan, Alice and you", { exact: true })).toBeVisible();
});

test("a picture in a chat shows all of it, and stays small", async ({ page, hub }) => {
  const picture = (name: string, data: string) => ({ name, mediaType: "image/png", data });
  const files = [
    picture(
      "tall.png",
      "iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAIAAAA2iEnWAAAAEElEQVR42mNwaDgARAwoFABblQkBBj8AJwAAAABJRU5ErkJggg==",
    ),
    picture(
      "wide.png",
      "iVBORw0KGgoAAAANSUhEUgAAAAQAAAACCAIAAADwyuo0AAAAEElEQVR42mNwaDgARwzIHACYGgwBI6fxiAAAAABJRU5ErkJggg==",
    ),
    picture(
      "long.png",
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAAoCAIAAACw1AcgAAAAD0lEQVR42mNwaDjAMIgxAK2uPAGm8ofBAAAAAElFTkSuQmCC",
    ),
  ];
  for (const file of files)
    await hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33677777777",
      fromName: "Vic",
      body: file.name,
      files: [file],
    });
  await open(page, "Vic");
  const size = async (name: string) => {
    // A picture loads when the user sees it.
    await button(page, `Open ${name}`).scrollIntoViewIfNeeded();
    const box = await button(page, `Open ${name}`).boundingBox();
    return `${Math.round(box?.width ?? 0)} x ${Math.round(box?.height ?? 0)}`;
  };
  // 2 by 3, and 4 by 2.
  await expect.poll(() => size("tall.png")).toBe("95 x 142");
  await expect.poll(() => size("wide.png")).toBe("220 x 110");
  // 1 by 40: a finger still finds it, so it shows its middle part.
  await expect.poll(() => size("long.png")).toBe("44 x 142");
});

const box = async (at: Locator) => {
  const b = await at.boundingBox();
  if (!b) throw new Error("it is not on the screen");
  return b;
};

test("two pictures of a message are two equal cells, and one picture has the corners of a message", async ({
  page,
  hub,
}) => {
  const data =
    "iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAIAAAA2iEnWAAAAEElEQVR42mNwaDgARAwoFABblQkBBj8AJwAAAABJRU5ErkJggg==";
  const from = { network: "whatsapp", fromAddress: "+33677777777", fromName: "Vic" };
  const picture = (name: string) => ({ name, mediaType: "image/png", data });
  await hub.call("Receive", { ...from, body: "one", files: [picture("one.png")] });
  await hub.call("Receive", { ...from, body: "two", files: [picture("left.png"), picture("right.png")] });
  await open(page, "Vic");
  const [left, right] = [await box(button(page, "Open left.png")), await box(button(page, "Open right.png"))];
  expect([left.height, right.height]).toEqual([118, 118]);
  expect(right.width).toBe(left.width);
  expect(right.x - left.x - left.width).toBe(4);
  const frame = button(page, "Open one.png").locator("xpath=..");
  await expect(frame).toHaveCSS("border-radius", "16px");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, corners: 4 } });
  await expect(frame).toHaveCSS("border-radius", "4px");
});

test("a message that one person did not get stays solid, and one that nobody got has a red line in place of its time", async ({
  page,
  hub,
}) => {
  const { chats } = await hub.call("ListChats");
  const id = (n: string) => chats.find((c: Json) => c.title === n).personId;
  const { team } = await hub.call("CreateTeam", {
    name: "Climbers",
    acceptRelay: true,
    members: [
      { personId: id("Bob Chen"), network: "sms" },
      { personId: id("Carol Diaz"), network: "slack" },
    ],
  });
  await hub.call("SetBehavior", { network: "sms", sendError: "no signal" });
  await hub.call("SendTeamMessage", { teamId: team.id, body: "I bring the van." });
  await open(page, "Climbers");
  const back = (text: string) =>
    bubble(page, text)
      .getByText(text, { exact: true })
      .locator("xpath=ancestor::*[contains(@style, 'background-color')][1]");
  await expect(bubble(page, "the van")).toContainText("1 of 2 people");
  await expect(bubble(page, "the van").getByRole("button", { name: /Show when$/ })).toHaveCount(0);
  await expect(back("I bring the van.")).toHaveCSS("background-color", "rgb(24, 25, 27)");
  // Only the end of the chat tells the reason, and the list keeps the last message.
  await expect(bubble(page, "the van").getByRole("alert")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Retry for Bob Chen/ })).toHaveCount(1);
  await expect(page.getByRole("alert")).toHaveText("Bob did not get this. Your phone has no signal.");
  await expect(page.getByRole("list", { name: "Chats" })).not.toContainText("Not sent.");
  await hub.call("SetBehavior", { network: "sms" });
  await button(page, "Retry for Bob Chen by SMS: I bring the van.").click();
  await expect.poll(hub.sent).toContain("sms:[#climbers] I bring the van.");
  await expect(page.getByRole("alert")).toHaveCount(0);
  await hub.call("SetBehavior", { network: "sms", sendError: "no signal" });

  await hub.call("SendMessage", { personId: id("Bob Chen"), network: "sms", body: "I am late." });
  await open(page, "Bob Chen");
  const late = bubble(page, "I am late.");
  const reason = late.getByText("Not sent. Your phone has no signal.");
  await expect(reason).toBeVisible();
  await expect(back("I am late.")).toHaveCSS("background-color", "rgb(255, 255, 255)");
  await expect(late.getByText(/\d?\d:\d\d/)).toHaveCount(0);
  await expect(late).toHaveAccessibleName(/^You, \d?\d:\d\d/);
  const above = await box(back("I am late."));
  expect(Math.round((await box(reason)).y - above.y - above.height)).toBe(5);
  // The lines of a long reason end where the message ends.
  await expect(reason).toHaveCSS("text-align", "right");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, messageLines: true } });
  await expect(reason).toHaveCSS("text-align", "left");
});

test("each message that a part of a team missed has one quiet button", async ({ page, hub }) => {
  await hub.call("Receive", { network: "slack", fromAddress: "U0NOOR", fromName: "Noor Haddad", body: "Hi" });
  await expect(page.getByRole("list", { name: "Chats" })).toContainText("Noor Haddad");
  const { chats } = await hub.call("ListChats");
  const id = (n: string) => chats.find((c: Json) => c.title === n).personId;
  const { team } = await hub.call("CreateTeam", {
    name: "Climbers",
    acceptRelay: true,
    members: [
      { personId: id("Bob Chen"), network: "sms" },
      { personId: id("Carol Diaz"), network: "slack" },
      { personId: id("Noor Haddad"), network: "slack" },
    ],
  });
  const send = async (body: string, broken: string, got: number) => {
    for (const network of ["sms", "slack"])
      await hub.call("SetBehavior", { network, sendError: network === broken ? "no signal" : "" });
    await hub.call("SendTeamMessage", { teamId: team.id, body });
    await expect(bubble(page, body)).toContainText(`${got} of 3 people`);
  };
  await open(page, "Climbers");
  await send("I bring the van.", "sms", 2);
  await expect(bubble(page, "the van").getByRole("alert")).toHaveCount(0);
  // Bob gets the next message, so the end of the chat is not about him any more.
  await send("I bring the food.", "slack", 1);
  await expect(bubble(page, "the van").getByRole("alert")).toHaveCount(0);
  const retry = bubble(page, "the van").getByRole("button", { name: /^Retry for Bob Chen by SMS\./ });
  await expect(retry).toHaveText("Retry for Bob");
  // The icon tells the network of the retry.
  await expect(retry.locator("svg")).toHaveCount(1);
  await expect(retry).toHaveAccessibleName(/Your phone has no signal\.$/);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

for (const [name, width, height] of [
  ["computer", 1440, 900],
  ["phone", 390, 844],
] as const) {
  test(`a long thread opens at its last reply, and follows the end, on a ${name}`, async ({ page, hub }) => {
    await page.setViewportSize({ width, height });
    const from = { network: "slack", fromAddress: "U0NOOR", fromName: "Noor Haddad" };
    const { groupId } = await hub.call("CreateGroup", {
      network: "slack",
      title: "Studio move",
      members: [{ address: "U0NOOR", name: "Noor Haddad" }],
    });
    const say = (body: string, replyTo = "") => hub.call("Receive", { ...from, groupId, body, replyTo });
    const { externalId } = await say("The van is booked.");
    for (let i = 1; i <= 12; i++) await say(`Reply number ${i}.`, externalId);
    await open(page, "Studio move");
    await messages(page)
      .getByRole("button", { name: /^12 replies/ })
      .click();
    const thread = page.getByRole("region", { name: "Thread", exact: true });
    // The end of the message holds its time.
    const end = (text: string) =>
      thread
        .getByRole("article")
        .filter({ hasText: text })
        .getByText(/\d?\d:\d\d/);
    await expect(end("Reply number 12.")).toBeInViewport({ ratio: 1 });
    await expect(end("Reply number 1.")).not.toBeInViewport();
    await say("Reply number 13.", externalId);
    await expect(end("Reply number 13.")).toBeInViewport({ ratio: 1 });

    // A new reply does not move the view of a user who reads the start.
    await thread.getByText("Reply number 1.", { exact: true }).scrollIntoViewIfNeeded();
    await expect(end("Reply number 1.")).toBeInViewport();
    await say("Reply number 14.", externalId);
    await expect(end("Reply number 14.")).toBeAttached();
    await expect(end("Reply number 1.")).toBeInViewport();
    await expect(end("Reply number 14.")).not.toBeInViewport();

    // The own reply always shows.
    await thread.getByLabel("Reply in this thread").fill("I am here.");
    await thread.getByLabel("Reply in this thread").press("Enter");
    await expect(end("I am here.")).toBeInViewport({ ratio: 1 });
  });
}

test("the field of a thread fills its card on the page of the threads", async ({ page }) => {
  await button(page, "Threads").click();
  const card = page.getByRole("region", { name: /^Thread in / }).first();
  const field = card
    .getByLabel("Reply in this thread")
    .locator("xpath=ancestor::*[contains(@style, 'border')][1]");
  const [list, own] = [await box(card.getByRole("log")), await box(field)];
  expect([own.x, own.width]).toEqual([list.x, list.width]);
  const whole = await box(card);
  // 18 and the border of the card.
  expect(Math.round(whole.y + whole.height - own.y - own.height)).toBe(19);
});

test("the actions of a message are short, and the rare ones come after a scroll", async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await open(page, "Bob Chen");
  const sheet = await actions(page, "I am in the train");
  await expect(sheet.getByRole("button", { name: "Delete" })).toBeInViewport({ ratio: 1 });
  // The start of the next card tells that there is more below.
  await expect(sheet.getByRole("button", { name: "Star" })).not.toBeInViewport({ ratio: 0.5 });
  // As in the mockup, the first actions end above the bar of the system.
  const end = async () => {
    const last = await box(sheet.getByRole("button", { name: "Delete" }));
    return Math.round(844 - last.y - last.height);
  };
  await expect.poll(end).toBe(35);
  await page.screenshot({ path: info.outputPath("actions.png") });
  await expect(sheet.getByRole("button", { name: "More", exact: true })).toHaveCount(0);
  const rows = [/^Reply/, "Forward", "Remind me", "Pin", "Copy the text", "Mark as unread", "Delete"];
  const tops = await Promise.all(
    rows.map(async (name) => (await box(sheet.getByRole("button", { name, exact: true }))).y),
  );
  // Each row has the same height, with its line inside.
  for (const [i, y] of tops.entries()) expect(y - (tops[0] ?? 0)).toBe(i * 60);
  // A message of today has only its time.
  await expect(sheet.getByText(/^Bob, \d?\d:\d\d/)).toBeVisible();
  await sheet.getByRole("button", { name: "Delete" }).hover();
  await page.mouse.wheel(0, 1000);
  for (const name of ["Star", "Select", "Topic"])
    await expect(sheet.getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 });
});

test("a forward shows few chats without the open one, and a search finds each chat", async ({ page }) => {
  await open(page, "Carol Diaz");
  const forward = async () => {
    const mockups = bubble(page, "I pushed the new mockups");
    await mockups.hover();
    await mockups.getByRole("button", { name: "Forward" }).click();
  };
  await forward();
  const sheet = page.getByRole("dialog", { name: "Forward" });
  const chats = sheet.getByRole("checkbox");
  await expect(chats).toHaveCount(5);
  await expect(sheet.getByRole("checkbox", { name: /^Carol Diaz/ })).toHaveCount(0);
  await sheet.getByLabel("Find a person or a team").fill("carol");
  await sheet.getByRole("checkbox", { name: /^Carol Diaz/ }).click();
  await expect(sheet.getByText("Slack, @Carol Diaz in Northlight")).toBeVisible();
  await sheet.getByRole("button", { name: "Close" }).click();
  await page.setViewportSize({ width: 390, height: 844 });
  await forward();
  await expect(chats).toHaveCount(3);
});

for (const [width, height, count] of [
  [390, 844, 3],
  [1360, 960, 5],
] as const)
  test(`the chats of a forward keep the order of the selection, at ${width}`, async ({ page }, info) => {
    await page.setViewportSize({ width, height });
    await open(page, "Carol Diaz");
    await bubble(page, "I pushed the new mockups").hover();
    await bubble(page, "I pushed the new mockups").getByRole("button", { name: "Forward" }).click();
    const sheet = page.getByRole("dialog", { name: "Forward" });
    const chats = sheet.getByRole("checkbox");
    const second = (await chats.nth(1).getAttribute("aria-label")) ?? "";
    const first = (await chats.nth(0).getAttribute("aria-label")) ?? "";
    await sheet.getByRole("checkbox", { name: second }).click();
    await sheet.getByRole("checkbox", { name: first }).click();
    await expect(chats).toHaveCount(count);
    await expect(chats.nth(0)).toHaveAccessibleName(second);
    await expect(chats.nth(1)).toHaveAccessibleName(first);
    const name = (label: string) => label.split(/[ ,]/)[0];
    await expect(sheet.getByText(new RegExp(`^${name(second)}.*, ${name(first)}`))).toBeVisible();
    await expect(sheet.getByLabel("Add a message")).toBeInViewport({ ratio: 1 });
    await expect(sheet.getByRole("switch")).toBeInViewport({ ratio: 1 });
    // The line between two rows has its own pixel.
    const tops = await chats.evaluateAll((all) => all.map((x) => x.getBoundingClientRect().top));
    expect((tops[1] ?? 0) - (tops[0] ?? 0)).toBe(61);
    const search = sheet.getByLabel("Find a person or a team").locator("..");
    expect((await box(search)).height).toBe(46);
    await sheet.getByLabel("Find a person or a team").fill("bob");
    await sheet.getByRole("checkbox", { name: /^Bob Chen/ }).click();
    const network = sheet.getByRole("button", { name: "Network for Bob Chen" });
    const edge = await box(network);
    const [mark, arrow] = [
      await box(network.locator("> *").first()),
      await box(network.locator("svg").last()),
    ];
    expect(mark.x - edge.x).toBe(10.5);
    expect(arrow.width).toBe(14);
    await page.screenshot({ path: info.outputPath("forward.png") });
  });

test("the emojis open above the message field", async ({ page }) => {
  await open(page, "Carol Diaz");
  await button(page, "Emoji").click();
  const menu = page.getByRole("menu", { name: "Emoji" });
  await expect(menu.getByRole("group", { name: "All" }).getByRole("button")).toHaveCount(36);
  const window = await box(menu);
  const field = await box(page.getByLabel("Message", { exact: true }));
  expect(window.y + window.height).toBeLessThanOrEqual(field.y);
});

/** The right edge and the lower edge of a part of the page. */
const ends = async (part: Locator) => {
  const { x, y, width, height } = await box(part);
  return { right: x + width, bottom: y + height };
};

test("the menu and the reactions of the toolbar open at the message", async ({ page }, info) => {
  await open(page, "Carol Diaz");
  const mockups = bubble(page, "I pushed the new mockups");
  const menu = await openMore(mockups);
  await expect(menu.getByRole("button")).toHaveText(["Pin", "Copy the text", "Mark as unread", "Delete"]);
  expect((await box(menu)).width).toBe(200);
  expect((await box(menu.getByRole("button", { name: "Pin" }))).height).toBe(44);
  await expect(mockups.getByRole("toolbar")).toBeVisible();
  await page.screenshot({ path: info.outputPath("more.png") });
  await page.keyboard.press("Escape");

  await mockups.hover();
  await mockups.getByRole("button", { name: "Add a reaction" }).click();
  const strip = page.getByRole("menu", { name: "Add a reaction" });
  await expect(strip.getByRole("button")).toHaveText(["👍", "❤️", "😂", "🎉", "🙏", "😮"]);
  expect((await box(strip.getByRole("button", { name: "🎉" }))).width).toBe(44);
  await expect(mockups.getByRole("toolbar")).toBeVisible();
  await strip.getByRole("button", { name: "🎉" }).click();
  await expect(strip).toHaveCount(0);
  await expect(button(page, "🎉, You. See who reacted")).toBeVisible();
});

test("a right click opens all the actions, and a selected text keeps the menu of the browser", async ({
  page,
}) => {
  await open(page, "Carol Diaz");
  const sheet = page.getByRole("dialog", { name: "Message", exact: true });
  const text = messages(page).getByText("I pushed the new mockups");
  await text.click({ button: "right" });
  await expect(sheet).toBeVisible();
  expect(await page.evaluate(() => String(getSelection()))).toBe("");
  await page.keyboard.press("Escape");

  await text.selectText();
  await text.click({ button: "right" });
  await expect(sheet).toHaveCount(0);
});

test("an own message makes the later messages of the other person unread", async ({ page, hub }) => {
  const say = (body: string) => hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  await open(page, "Bob Chen");
  await write(page, "On my way");
  const mine = bubble(page, "On my way");
  await expect((await openMore(mine)).getByRole("button")).toHaveText(["Pin", "Copy the text", "Delete"]);
  await page.keyboard.press("Escape");

  await say("Good");
  await say("I wait at the door");
  await expect(bubble(page, "I wait at the door")).toBeVisible();
  await (await openMore(mine)).getByRole("button", { name: "Mark as unread" }).click();
  const line = messages(page).getByRole("separator", { name: /^New messages start here/ });
  await expect(line).toHaveText("2 new");
  expect((await box(line)).y).toBeLessThan((await box(mine)).y);
  expect((await box(line)).y).toBeGreaterThan((await box(bubble(page, "I am in the train"))).y);
  await expect(page.getByRole("button", { name: row("Bob Chen") })).toHaveAccessibleName(/, 2 unread$/);
});

test("the message below the new line shows its sender again", async ({ page, hub }, info) => {
  const say = (body: string) => hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  await open(page, "Bob Chen");
  await say("One");
  await expect(bubble(page, "One")).toBeVisible();
  const photo = (text: string) => bubble(page, text).getByRole("button", { name: "Add a photo of Bob Chen" });
  await expect(photo("One")).toHaveCount(0);
  const inList = page.getByRole("button", { name: row("Bob Chen") });
  await expect(inList).toHaveAccessibleName(/SMS$/);
  await open(page, "Carol Diaz");
  await say("Two");
  await say("Three");
  await expect(inList).toHaveAccessibleName(/, 2 unread$/);
  await inList.click();
  await expect(photo("Two")).toBeVisible();
  await expect(photo("Three")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("line.png") });
});

test("the bar of an action stands in the middle above the message field", async ({ page }, info) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await open(page, "Carol Diaz");
  await (await openMore(bubble(page, "I pushed the new mockups")))
    .getByRole("button", { name: "Pin" })
    .click();
  const bar = page.getByRole("status").filter({ hasText: "Pinned in this chat" });
  await page.screenshot({ path: info.outputPath("bar.png") });
  const { x, y, width, height } = await box(bar);
  expect(x + width / 2).toBeCloseTo(680, 0);
  expect(y + height).toBeCloseTo(820, 0);
  expect(height).toBeCloseTo(50, 0);
});

test("one press reminds you tomorrow at 08:00, and the next one changes it", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  const train = bubble(page, "I am in the train");
  await train.hover();
  await train.getByRole("button", { name: "Remind me" }).click();
  await expect(
    page.getByRole("status").filter({ hasText: /^Tutti reminds you tomorrow at 0?8:00/ }),
  ).toBeVisible();
  await expect(train).toContainText(", reminder");
  const { messages: all } = await hub.call("GetPersonChat", await place(hub, "Bob Chen"));
  expect(new Date(all.at(-1).remindAt).getHours()).toBe(8);
  await train.hover();
  await train.getByRole("button", { name: "Remind me" }).click();
  await expect(page.getByRole("button", { name: /^Remove the reminder of/ })).toBeVisible();
});

test("a double click with the mouse reacts with the most used emoji", async ({ page }) => {
  await open(page, "Carol Diaz");
  await bubble(page, "I pushed the new mockups").getByText("I pushed the new mockups").dblclick();
  await expect(button(page, /, You\. See who reacted$/)).toBeVisible();
});

test("the toolbar of a message that did not leave has no answer", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  await hub.call("SetBehavior", { network: "sms", sendError: "no signal" });
  await page.getByLabel("Message", { exact: true }).fill("On my way");
  await button(page, "Send by SMS").click();
  const mine = bubble(page, "On my way");
  await expect(mine).toContainText("Not sent.");
  await mine.hover();
  const tools = mine.getByRole("toolbar");
  await expect(tools.getByRole("button", { name: "Remind me" })).toBeVisible();
  await expect(tools.getByRole("button", { name: /^(Reply|Forward)/ })).toHaveCount(0);
});

test("the cards of a reaction and of the mark open at their line", async ({ page }) => {
  await open(page, "Carol Diaz");
  const mockups = bubble(page, "I pushed the new mockups");
  await mockups.hover();
  await mockups.getByRole("button", { name: "React with 👌" }).click();
  const chip = button(page, "👌, You. See who reacted");
  await chip.click();
  const who = await box(page.getByRole("dialog", { name: "Who reacted" }));
  expect(who.x).toBeCloseTo((await box(chip)).x, 0);
  expect(who.y).toBeCloseTo((await ends(chip)).bottom + 6, 0);
  await page.keyboard.press("Escape");

  await write(page, "Good");
  const mark = bubble(page, "Good").getByRole("button", { name: /Show when$/ });
  await mark.click();
  const card = page.getByRole("dialog", { name: "This message" });
  expect((await box(card)).width).toBeGreaterThanOrEqual(250);
  const bubbleEnd = await ends(
    bubble(page, "Good")
      .getByText("Good")
      .locator("xpath=ancestor::*[contains(@style, 'background-color')][1]"),
  );
  expect((await ends(card)).right).toBeCloseTo(bubbleEnd.right, 0);
});
