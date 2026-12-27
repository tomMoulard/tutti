import { button, expect, type Json, messages, openMerged, test } from "./hub.ts";

test("one friend, two networks: the filter moves the send selector", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  const log = messages(page);
  await expect(log).toContainText("beer on Friday");
  await expect(log).toContainText("send the contract");

  await button(page, "Show only WhatsApp").click();
  await expect(log).not.toContainText("beer on Friday");
  await expect(log).toContainText("send the contract");
  await expect(button(page, "Send with WhatsApp")).toHaveAttribute("aria-pressed", "true");
  await page.getByLabel("Message", { exact: true }).fill("Sent just now");
  await button(page, "Send by WhatsApp").click();
  await expect(log).toContainText("Sent just now");
  await expect(log.getByRole("article").last()).toContainText("· Sent");
  expect(await hub.sent()).toEqual(["whatsapp:Sent just now"]);

  await button(page, "Show only WhatsApp").click();
  await button(page, "Show only SMS").click();
  await expect(log).toContainText("beer on Friday");
  await expect(log).not.toContainText("Sent just now");
  await expect(button(page, "Send with SMS")).toHaveAttribute("aria-pressed", "true");
});

test("a new message from another network does not move a draft", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "Send with SMS").click();
  const field = page.getByLabel("Message", { exact: true });
  await field.fill("private");
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000001",
    fromName: "Sam Rivera",
    body: "urgent work",
  });
  await expect(messages(page)).toContainText("urgent work");
  await expect(button(page, "Send with SMS")).toHaveAttribute("aria-pressed", "true");
  await field.press("Enter");
  await expect.poll(hub.sent).toEqual(["sms:private"]);
  // The draft is gone, so the selector follows the last message again.
  await expect(button(page, "Send with WhatsApp")).toHaveAttribute("aria-pressed", "true");
  // The same is true for a target that the user did not touch.
  await field.fill("the quote");
  await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000001",
    fromName: "Sam Rivera",
    body: "at the bar",
  });
  await expect(messages(page)).toContainText("at the bar");
  await field.press("Enter");
  await expect.poll(hub.sent).toEqual(["sms:private", "whatsapp:the quote"]);
});

test("a failed message shows an error and stays on its network", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await hub.call("SetBehavior", { network: "whatsapp", sendError: "phone offline" });
  await button(page, "Send with WhatsApp").click();
  await page.getByLabel("Message", { exact: true }).fill("contract attached");
  await button(page, "Send by WhatsApp").click();
  await expect(page.getByRole("alert")).toContainText("Not sent by WhatsApp to Sam Rivera: phone offline");
  expect(await hub.sent()).toEqual([]);
  await hub.call("SetBehavior", { network: "whatsapp" });
  await button(page, "Try again by WhatsApp").click();
  await expect.poll(hub.sent).toEqual(["whatsapp:contract attached"]);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("topics filter by rule and by message", async ({ page }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "More").click();
  await button(page, "Person and topics").click();
  await page.getByRole("group", { name: "Topic for WhatsApp" }).getByRole("button", { name: "Work" }).click();
  await button(page, "Close").click();
  await button(page, "Show only the topic Work").click();
  await expect(messages(page)).toContainText("send the contract");
  await expect(messages(page)).not.toContainText("beer on Friday");
  await expect(button(page, "Send with WhatsApp")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Show only the topic Work").click();
  const beer = messages(page).getByRole("article").filter({ hasText: "beer" });
  await beer.getByRole("button", { name: "Topic" }).click();
  await beer.getByRole("button", { name: "Move to Work" }).click();
  await expect(beer).toContainText("· Work ·");
});

test("a relay team connects three networks", async ({ page, hub }) => {
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Trip");
  await button(page, "Member Bob Chen").click();
  await button(page, "Member Carol Diaz").click();
  // Two chats have the name Alice Martin, one for each network.
  await page
    .getByText("WhatsApp", { exact: true })
    .locator("xpath=..")
    .getByRole("button", { name: "Member Alice Martin" })
    .click();
  await button(page, "Preview").click();
  await expect(page.getByText("Messages from Slack leave the company")).toBeVisible();
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send these messages and start").click();
  await expect(page.getByRole("heading", { name: "Trip" })).toBeVisible();
  await expect.poll(async () => (await hub.sent()).length).toBe(3);

  const group = (await hub.call("ListSent")).messages.find(
    (m: Json) => m.network === "whatsapp",
  ).conversationId;
  await hub.call("Receive", {
    network: "whatsapp",
    groupId: group,
    fromAddress: "+33600000002",
    body: "at 8?",
  });
  await expect(messages(page)).toContainText("at 8?");
  await expect
    .poll(async () => (await hub.sent()).slice(3).sort())
    .toEqual(["slack:Alice Martin: at 8?", "sms:[#trip] Alice Martin: at 8?"]);
});

test("groups with the same people on two networks are one chat", async ({ page, hub }) => {
  const groups = page.getByRole("button", { name: /^Climbing/ });
  await expect(groups).toHaveCount(2);
  // Dan wrote on Telegram, and is only a group member on WhatsApp.
  const dan = page.getByRole("button", { name: /^Dan Okafor/ });
  await expect(dan).toHaveCount(1);
  await page.getByLabel("Find a chat").fill("dan");
  await expect(dan).toHaveCount(2);
  await page.getByLabel("Find a chat").fill("");
  const { suggestions } = await hub.call("ListMergeSuggestions");
  // Alice exists on Slack, WhatsApp, and Telegram. Merge all the pairs.
  for (let left = suggestions.length; left > 0; ) {
    const [s] = (await hub.call("ListMergeSuggestions")).suggestions;
    await hub.call("MergePersons", { keepPersonId: s.keep.id, mergePersonId: s.merge.id });
    left = (await hub.call("ListMergeSuggestions")).suggestions?.length ?? 0;
  }
  await expect(groups).toHaveCount(1);
  await groups.click();
  await expect(messages(page)).toContainText("Who comes on Sunday?");
  await expect(messages(page)).toContainText("I have a spare rope.");
  await button(page, "Send with WhatsApp: Climbing").click();
  await page.getByLabel("Message", { exact: true }).fill("I come");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await expect.poll(hub.sent).toEqual(["whatsapp:I come"]);
});

test("people who share a network get a real group", async ({ page, hub }) => {
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Duo");
  for (const name of ["Alice Martin", "Sam Rivera"]) {
    await page
      .getByText("WhatsApp", { exact: true })
      .locator("xpath=..")
      .getByRole("button", { name: `Member ${name}` })
      .click();
  }
  await button(page, "Preview").click();
  await expect(page.getByText("Tutti creates a group on WhatsApp.")).toBeVisible();
  await button(page, "Create group").click();
  await page.getByLabel("Message", { exact: true }).fill("hello");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await expect
    .poll(async () => (await hub.call("ListSent")).messages?.[0])
    .toMatchObject({ group: true, body: "hello" });
});

test("calls: select the provider, talk, end, and answer", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "Call").click();
  await expect(button(page, "Call with Phone")).toBeVisible();
  await button(page, "Call with WhatsApp").click();
  const bar = page.getByRole("region", { name: "Call" });
  await expect(bar).toContainText("Sam Rivera · WhatsApp");
  await expect(bar).toContainText("Connected 0:0");
  await bar.getByRole("button", { name: "End call" }).click();
  await expect(bar).toHaveCount(0);
  await hub.call("ReceiveCall", { network: "telegram", fromAddress: "@dan", fromName: "Dan Okafor" });
  await expect(bar).toContainText("Incoming call");
  await bar.getByRole("button", { name: "Answer" }).click();
  await expect(bar).toContainText("Connected");
});

test("a message can leave later, and can change before that", async ({ page, hub }) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await page.getByLabel("Message", { exact: true }).fill("Happy birthday");
  await button(page, "Send later").click();
  await page.getByLabel("Date and time").fill("2099-02-31 09:30");
  await expect(button(page, "Schedule")).toBeDisabled();
  await page.getByLabel("Date and time").fill("2099-01-31 09:30");
  await button(page, "Schedule").click();
  const scheduled = page.getByRole("region", { name: "Scheduled" });
  await expect(scheduled).toContainText("Happy birthday");
  expect(await hub.sent()).toEqual([]);
  await scheduled.getByRole("button", { name: "Edit" }).click();
  await scheduled.getByLabel("Scheduled text").fill("Happy birthday Bob");
  await scheduled.getByRole("button", { name: "Save" }).click();
  await expect(scheduled).toContainText("Happy birthday Bob");
  await scheduled.getByRole("button", { name: "Send now" }).click();
  await expect(messages(page)).toContainText("Happy birthday Bob");
  await expect.poll(hub.sent).toEqual(["sms:Happy birthday Bob"]);
});

test("the LLM analyzes a chat and writes a message that waits for approval", async ({ page, hub }) => {
  await button(page, "Settings").click();
  await page.getByLabel("Endpoint").fill(`${hub.url}/fake/llm/v1`);
  await page.getByLabel("Model").fill("fake");
  await page.getByLabel("API key").fill("sk-test");
  await button(page, "Save AI settings").click();
  await expect(page.getByText("Saved.", { exact: true })).toBeVisible();
  await button(page, "Close").click();

  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await button(page, "More").click();
  await button(page, "Analyze with AI").click();
  await button(page, "Analyze").click();
  await expect(page.getByText("Fake analysis of 1 messages.")).toBeVisible();
  await button(page, "Close").click();

  await button(page, "More").click();
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await page.getByLabel("Name").fill("Check in");
  await page.getByLabel("Instructions for the LLM").fill("Ask how the day goes");
  await button(page, "Save workflow").click();
  const card = page.getByRole("region", { name: "Check in" });
  await expect(card).toContainText("asks you first");
  await card.getByRole("button", { name: "Run now" }).click();
  await expect(card.getByLabel("Proposed message")).toHaveValue(/I read 1 messages/);
  expect(await hub.sent()).toEqual([]);
  await card.getByLabel("Proposed message").fill("How is your day?");
  await card.getByRole("button", { name: "Approve and send" }).click();
  await expect.poll(hub.sent).toEqual(["sms:How is your day?"]);
});

test("a hidden chat needs the passphrase", async ({ page }) => {
  const bob = page.getByRole("button", { name: /^Bob Chen/ });
  await button(page, "Settings").click();
  await page.getByLabel("New passphrase").fill("open sesame");
  await button(page, "Set passphrase").click();
  await expect(button(page, "Change passphrase")).toBeVisible();
  await button(page, "Close").click();
  await bob.click();
  await expect(messages(page)).toContainText("in the train");
  await button(page, "More").click();
  await button(page, "Hide").click();
  await expect(bob).toHaveCount(0);
  await expect(page.getByText("in the train")).toHaveCount(0);

  await button(page, "Settings").click();
  await page.getByLabel("Passphrase", { exact: true }).fill("wrong one");
  await button(page, "Unlock").click();
  await expect(page.getByRole("alert")).toContainText("the passphrase is wrong");
  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await button(page, "Unlock").click();
  await expect(button(page, "Lock now")).toBeVisible();
  await button(page, "Close").click();
  await bob.click();
  await expect(messages(page)).toContainText("in the train");
  await page.reload();
  await expect(page.getByRole("button", { name: /^Carol Diaz/ })).toBeVisible();
  await expect(bob).toHaveCount(0);
});

test("pin, archive, dark theme, and a phone screen", async ({ page }, info) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await button(page, "More").click();
  await button(page, "Pin").click();
  await expect(button(page, "Unpin")).toBeVisible();
  await button(page, "Close").click();
  await expect(page.getByRole("list", { name: "Chats" }).getByRole("listitem").first()).toContainText(
    "Bob Chen",
  );
  await button(page, "Settings").click();
  await button(page, "Dark").click();
  await expect(button(page, "Dark")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Close").click();
  await page.screenshot({ path: info.outputPath("dark.png") });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(button(page, "Back")).toBeVisible();
  await page.screenshot({ path: info.outputPath("phone.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await button(page, "Back").click();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
});
