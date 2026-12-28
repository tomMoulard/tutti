import { button, expect, type Json, messages, openMerged, startMailServer, test } from "./hub.ts";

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
  await button(page, "Member Bob Chen, SMS").click();
  await button(page, "Member Carol Diaz, Slack").click();
  // Two chats have the name Alice Martin, one for each network.
  await button(page, "Member Alice Martin, WhatsApp").click();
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
    await button(page, `Member ${name}, WhatsApp`).click();
  }
  await button(page, "Preview").click();
  await expect(page.getByText("Tutti creates a group on WhatsApp.")).toBeVisible();
  await button(page, "Create group").click();
  // The app sends nothing before it knows the network.
  await expect(button(page, "Send with WhatsApp: Duo")).toHaveAttribute("aria-pressed", "true");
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
  await hub.call("SetBehavior", { network: "whatsapp", sendError: "phone offline" });
  await button(page, "Call").click();
  await button(page, "Call with WhatsApp").click();
  await expect(page.getByRole("alert")).toContainText("No call by WhatsApp: phone offline");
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
  await button(page, "Expert").click();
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
  await button(page, "Privacy").click();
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
  await button(page, "Privacy").click();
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

test("quick access opens a chat and runs an action", async ({ page }) => {
  await expect(page.getByRole("button", { name: /^Carol Diaz/ })).toBeVisible();
  await page.keyboard.press("ControlOrMeta+k");
  const field = page.getByLabel("Find a person or an action");
  await field.fill("crl");
  await field.press("Enter");
  await expect(page.getByRole("heading", { name: "Carol Diaz" })).toBeVisible();
  await page.keyboard.press("ControlOrMeta+k");
  await field.fill("chat");
  await field.press("ArrowDown");
  await field.press("ArrowUp");
  await field.fill("pin or");
  await field.press("Enter");
  await expect(page.getByRole("list", { name: "Chats" }).getByRole("listitem").first()).toContainText(
    "Carol Diaz",
  );
});

test("shortcuts select the network, and the user can change them", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  const field = page.getByLabel("Message", { exact: true });
  // The shortcut needs the networks of the chat.
  await expect(button(page, "Send with SMS")).toBeVisible();
  await field.fill("on my way");
  await page.keyboard.press("Alt+2");
  await expect(button(page, "Send with SMS")).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Alt+1");
  await expect(button(page, "Send with WhatsApp")).toHaveAttribute("aria-pressed", "true");
  await expect(field).toHaveValue("on my way");

  await page.keyboard.press("ControlOrMeta+,");
  await button(page, "Keys").click();
  await button(page, "Change the keys of Send with SMS").click();
  await page.keyboard.press("Alt+1");
  await expect(page.getByRole("alert")).toContainText('"Send with WhatsApp" uses these keys');
  await button(page, "Change the keys of Send with SMS").click();
  await page.keyboard.press("Alt+j");
  await expect(button(page, "Use the default keys")).toBeVisible();
  await button(page, "Close").click();
  await page.keyboard.press("Alt+2");
  await expect(button(page, "Send with WhatsApp")).toHaveAttribute("aria-pressed", "true");
  await page.keyboard.press("Alt+j");
  await expect(button(page, "Send with SMS")).toHaveAttribute("aria-pressed", "true");
  expect((await hub.call("GetSettings")).settings.shortcuts).toEqual({ "send:sms": "alt+j" });
  expect(await hub.sent()).toEqual([]);
});

test("a swipe on a chat does the action that the user selected", async ({ page }) => {
  const bob = page.getByRole("button", { name: /^Bob Chen/ });
  const swipe = async (by: number) => {
    const box = await bob.boundingBox();
    if (!box) throw new Error("no chat");
    await page.mouse.move(box.x + 150, box.y + 20);
    await page.mouse.down();
    await page.mouse.move(box.x + 150 + by, box.y + 22, { steps: 8 });
    await page.mouse.up();
  };
  await swipe(100);
  await expect(page.getByRole("list", { name: "Chats" }).getByRole("listitem").first()).toContainText(
    "Bob Chen",
  );
  await expect(page.getByText("Select a chat")).toBeVisible();
  await swipe(30); // Too short.
  await swipe(-100);
  await expect(bob).toHaveCount(0);
  await button(page, "Archived chats").click();
  await expect(bob).toBeVisible();

  await button(page, "Settings").click();
  await button(page, "Touch").click();
  await page.getByRole("group", { name: "Swipe left" }).getByRole("button", { name: "Nothing" }).click();
  await expect(
    page.getByRole("group", { name: "Swipe left" }).getByRole("button", { name: "Nothing" }),
  ).toHaveAttribute("aria-pressed", "true");
  await button(page, "Close").click();
  await swipe(-100);
  await expect(bob).toBeVisible();
});

test("a double tap copies a message, and a swipe quotes it", async ({ page, context, hub }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  const text = messages(page).getByText("in the train");
  await text.dblclick();
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe("I am in the train, call me later.");

  const box = await text.boundingBox();
  if (!box) throw new Error("no message");
  const cdp = await context.newCDPSession(page);
  const touch = (type: "touchStart" | "touchMove" | "touchEnd", x?: number) =>
    cdp.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: x === undefined ? [] : [{ x: box.x + x, y: box.y + 8 }],
    });
  await touch("touchStart", 20);
  for (const x of [35, 50, 70, 90, 110]) await touch("touchMove", x);
  await touch("touchEnd");
  const field = page.getByLabel("Message", { exact: true });
  await expect(field).toHaveValue("> I am in the train, call me later.\n");
  await expect(field).toBeFocused();
  expect(await hub.sent()).toEqual([]);
});

test("the options are also text", async ({ page }) => {
  const settings = async () => {
    await button(page, "Settings").click();
    await button(page, "Expert").click();
  };
  await settings();
  const field = page.getByLabel("Configuration", { exact: true });
  const text = JSON.parse(await field.inputValue());
  await field.fill("{ no");
  await button(page, "Apply").click();
  await expect(page.getByRole("alert")).toBeVisible();
  await field.fill(JSON.stringify({ ...text, density: "DENSITY_COMPACT", hidePreviews: true }));
  await button(page, "Apply").click();
  await expect(page.getByRole("alert")).toHaveCount(0);
  await button(page, "Close").click();
  await expect(page.getByRole("list", { name: "Chats" })).not.toContainText("in the train");
  await expect(page.getByRole("button", { name: /^Bob Chen/ })).toContainText("SMS");
});

test("the settings suggest a merge, and the user can undo it", async ({ page }) => {
  const sam = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: /^Sam Rivera/ });
  await expect(sam).toHaveCount(2);
  await expect(page.getByText("Same person")).toHaveCount(0);
  await openMerged(page, "Sam Rivera");
  await expect(sam).toHaveCount(1);
  await button(page, "Settings").click();
  await button(page, "People").click();
  await button(page, "Undo the merge of Sam Rivera").click();
  const card = page.getByRole("region", { name: "Same person: Sam Rivera" });
  await card.getByRole("button", { name: "Not the same" }).click();
  await expect(card).toHaveCount(0);
  await button(page, "Close").click();
  await expect(sam).toHaveCount(2);
});

test.describe("with real accounts", () => {
  test.use({ simulated: false });

  test("the user connects an email account, gets an answer, and disconnects", async ({ page }) => {
    const mail = await startMailServer();
    try {
      await button(page, "Connect an account").click();
      const account = page.getByRole("region", { name: "Email account" });
      await account.getByRole("button", { name: "Connect Email" }).click();
      await page.getByLabel("Email address").fill(mail.address);
      await page.getByLabel("App password").fill("wrong");
      await button(page, "Enter the servers").click();
      await page.getByLabel("IMAP server").fill(mail.imap);
      await page.getByLabel("SMTP server").fill(mail.smtp);
      await button(page, "Connect account").click();
      await expect(page.getByRole("alert")).toContainText("app password");
      await page.getByLabel("App password").fill(mail.password);
      await button(page, "Connect account").click();
      await expect(account).toContainText(`Connected as ${mail.address}`);
      await button(page, "Close").click();

      await page.getByRole("button", { name: /^Sam Rivera/ }).click();
      await expect(messages(page)).toContainText("Are you free on Friday?");
      await page.getByLabel("Message", { exact: true }).fill("Yes, at noon");
      await button(page, "Send by Email").click();
      await expect(messages(page)).toContainText("I got your mail.");
      await expect(messages(page).getByText("Yes, at noon")).toHaveCount(1);

      await button(page, "Settings").click();
      await button(page, "Accounts").click();
      await account.getByRole("button", { name: "Disconnect Email" }).click();
      await expect(account).toContainText("Not connected");
      await button(page, "Close").click();
      await expect(messages(page)).toContainText("I got your mail.");
    } finally {
      mail.stop();
    }
  });
});

test("a simulated hub accepts no real account", async ({ page }) => {
  await button(page, "Settings").click();
  await button(page, "Accounts").click();
  await expect(page.getByRole("region", { name: "Email account" })).toContainText("Simulated");
  await expect(page.getByRole("button", { name: /^Connect/ })).toHaveCount(0);
});

test("the contacts of the computer suggest a merge", async ({ page, hub }) => {
  const message = { network: "email", fromAddress: "bob@chen.example", fromName: "R. C.", body: "See you" };
  await hub.call("Receive", message);
  await expect(page.getByRole("button", { name: /^R\. C\./ })).toBeVisible();
  await button(page, "Settings").click();
  await button(page, "People").click();
  const card = page.getByRole("region", { name: "Same person: Bob Chen and R. C." });
  await expect(page.getByRole("region", { name: /^Same person: Alice/ }).first()).toBeVisible();
  await expect(card).toHaveCount(0);
  await button(page, "Use my contacts").click();
  await expect(card).toContainText("one person in your contacts: Robert Chen");
  await card.getByRole("button", { name: "Merge", exact: true }).click();
  await expect(card).toHaveCount(0);
  await button(page, "Remove contacts").click();
  await expect(button(page, "Use my contacts")).toBeVisible();
  await button(page, "Close").click();
  await expect(page.getByRole("button", { name: /^Bob Chen, .* and / })).toBeVisible();
});
