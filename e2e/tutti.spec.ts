import {
  button,
  dialog,
  disconnect,
  expect,
  expectTarget,
  type Json,
  leaveFirstScreen,
  messages,
  nextMessage,
  openActions,
  openDatabase,
  openMerged,
  openNetwork,
  openSettings,
  quotesInChat,
  sendWith,
  setPassphrase,
  startMailServer,
  test,
} from "./hub.ts";

test("a hub that stopped during the test still ends the test", async ({ page, hub }) => {
  // The end of the test must not wait for a hub that is not there. Before,
  // it waited until the time limit, and the log of the hub was lost.
  process.kill(hub.pid, "SIGTERM");
  await expect
    .poll(() =>
      hub.call("GetSession").then(
        () => true,
        () => false,
      ),
    )
    .toBe(false);
  await expect(page.getByText("Tutti cannot reach the hub")).toBeVisible();
});

test("one connection to the database does many statements, and tells its problem", async () => {
  const { sql, close } = openDatabase();
  expect(await sql("SELECT 1")).toEqual(["1"]);
  expect(await sql("SELECT generate_series(1, 2)")).toEqual(["1", "2"]);
  await expect(sql("SELECT nothing_here")).rejects.toThrow('column "nothing_here" does not exist');
  // A later statement fails too. It does not wait for an answer.
  await expect(sql("SELECT 1")).rejects.toThrow("the test database");
  await close();
});

test("one friend, two networks: the filter moves the send selector", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  const log = messages(page);
  await expect(log).toContainText("beer on Friday");
  await expect(log).toContainText("send the contract");

  await button(page, "Show only WhatsApp").click();
  await expect(log).not.toContainText("beer on Friday");
  await expect(log).toContainText("send the contract");
  await expectTarget(page, "WhatsApp");
  await page.getByLabel("Message", { exact: true }).fill("Sent just now");
  await button(page, "Send by WhatsApp").click();
  await expect(log).toContainText("Sent just now");
  await expect(log.getByRole("article").last()).toHaveAccessibleName(/^You, .*, sent$/);
  expect(await hub.sent()).toEqual(["whatsapp:Sent just now"]);

  await button(page, "Show all").click();
  await button(page, "Show only SMS").click();
  await expect(log).toContainText("beer on Friday");
  await expect(log).not.toContainText("Sent just now");
  await expectTarget(page, "SMS");
});

test("a new message from another network does not move a draft", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "SMS");
  const field = page.getByLabel("Message", { exact: true });
  await field.fill("private");
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000001",
    fromName: "Sam Rivera",
    body: "urgent work",
  });
  await expect(messages(page)).toContainText("urgent work");
  await expectTarget(page, "SMS");
  await field.press("Enter");
  await expect.poll(hub.sent).toEqual(["sms:private"]);
  // The draft is gone, but the last message is now the one that just left.
  await expectTarget(page, "SMS");
  await hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000001", body: "please" });
  await expectTarget(page, "WhatsApp");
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
  await sendWith(page, "WhatsApp");
  await page.getByLabel("Message", { exact: true }).fill("contract attached");
  await button(page, "Send by WhatsApp").click();
  await expect(page.getByRole("alert")).toContainText("Not sent. Phone offline.");
  expect(await hub.sent()).toEqual([]);
  await hub.call("SetBehavior", { network: "whatsapp" });
  await button(page, "Retry by WhatsApp").click();
  await expect.poll(hub.sent).toEqual(["whatsapp:contract attached"]);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("the selector follows an answer that arrives together with my message", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await expectTarget(page, "WhatsApp");
  await sendWith(page, "SMS");
  // The screen gets nothing until both messages are in the hub.
  let release = () => {};
  const both = new Promise<void>((done) => {
    release = done;
  });
  await page.route("**/GetPersonChat", async (r) => {
    await both;
    await r.continue();
  });
  const field = page.getByLabel("Message", { exact: true });
  await field.fill("private");
  await field.press("Enter");
  await expect(field).toHaveValue("");
  await expect.poll(hub.sent).toEqual(["sms:private"]);
  await hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000001", body: "please" });
  await expect(page.getByRole("list", { name: "Chats" })).toContainText("please");
  await expectTarget(page, "SMS");
  release();
  await expect(messages(page)).toContainText("please");
  await expectTarget(page, "WhatsApp");
});

test("topics filter by rule and by message", async ({ page }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "Chat options").click();
  await button(page, "Person and topics").click();
  await button(page, "Change the topics").click();
  await button(page, "Topic for WhatsApp: No topic").click();
  await button(page, "Work").click();
  await expect(button(page, "Topic for WhatsApp: Work")).toBeVisible();
  await button(page, "Close").click();
  await button(page, "Open the topic Work, 1 message").click();
  await expect(page.getByText("Only Work", { exact: true })).toBeVisible();
  await expect(messages(page)).toContainText("send the contract");
  await expect(messages(page)).not.toContainText("beer on Friday");
  await expectTarget(page, "WhatsApp");
  await button(page, "Show all").click();
  const beer = messages(page).getByRole("article").filter({ hasText: "beer" });
  await openActions(beer);
  await button(page, "Topic").click();
  // The mouse is on the next message now, and its toolbar covers the topics.
  await beer.hover();
  await beer.getByRole("button", { name: "Move to Work" }).click();
  await expect(beer).toContainText(", Work");
});

test("a relay team connects three networks", async ({ page, hub }) => {
  await button(page, "New").click();
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Trip");
  await button(page, "Add a person").click();
  await button(page, "Member Bob Chen, SMS").click();
  await button(page, "Member Carol Diaz, Slack").click();
  // Two chats have the name Alice Martin, one for each network.
  await button(page, "Member Alice Martin, WhatsApp").click();
  await button(page, "Done").click();
  await button(page, "Create team").click();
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

  // Your message shows each network that carries it.
  await page.getByLabel("Message", { exact: true }).fill("At nine");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  const mine = messages(page).getByRole("article").filter({ hasText: "At nine" });
  await expect(mine.getByRole("img", { name: "Slack, SMS, WhatsApp" })).toBeVisible();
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
  await sendWith(page, "WhatsApp: Climbing");
  await page.getByLabel("Message", { exact: true }).fill("I come");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  await expect.poll(hub.sent).toEqual(["whatsapp:I come"]);
});

test("people who share a network get a real group", async ({ page, hub }) => {
  await button(page, "New").click();
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Duo");
  await button(page, "Add a person").click();
  for (const name of ["Alice Martin", "Sam Rivera"]) {
    await button(page, `Member ${name}, WhatsApp`).click();
  }
  await button(page, "Done").click();
  await expect(page.getByText("Tutti creates a group on WhatsApp.")).toBeVisible();
  await button(page, "Create team").click();
  // The app sends nothing before it knows the network.
  await expectTarget(page, "WhatsApp: Duo");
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
  await expect(bar).toContainText("Sam Rivera");
  await expect(bar).toContainText("WhatsApp, 00:0");
  await bar.getByRole("button", { name: "End call" }).click();
  await expect(bar).toHaveCount(0);
  await hub.call("SetBehavior", { network: "whatsapp", sendError: "phone offline" });
  await button(page, "Call").click();
  await button(page, "Call with WhatsApp").click();
  await expect(page.getByRole("alert")).toContainText("No call by WhatsApp: phone offline");
  await hub.call("ReceiveCall", { network: "telegram", fromAddress: "@dan", fromName: "Dan Okafor" });
  await expect(bar).toContainText("Dan calls you");
  await bar.getByRole("button", { name: "Answer" }).click();
  await expect(bar).toContainText("Telegram, 00:0");
});

test("a message can leave later, and can change before that", async ({ page, hub }) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await page.getByLabel("Message", { exact: true }).fill("Happy birthday");
  await nextMessage(page, "SMS").click();
  await button(page, "Send later").click();
  // The day of a near date is clear without its year.
  await expect(button(page, "Tomorrow morning")).toContainText(
    /(Mon|Tue|Wed|Thu|Fri|Sat|Sun) (\d+ [A-Z][a-z]+|[A-Z][a-z]+ \d+), 0?8:00/,
  );
  await button(page, "Pick a date and time").click();
  await expect(button(page, "Select a future time")).toBeDisabled();
  await page.getByLabel("Date and time", { exact: true }).fill("2099-01-31T09:30");
  await expect(dialog(page)).toContainText(
    "Goes to +33 6 00 00 00 03. If you write to Bob before then, Tutti asks again.",
  );
  await button(page, /^Send by SMS, .*2099/).click();
  const scheduled = page.getByRole("region", { name: "Scheduled" });
  await expect(scheduled).toContainText("Happy birthday");
  expect(await hub.sent()).toEqual([]);
  await expect(scheduled.getByRole("button")).toHaveText(["Send now", "Cancel"]);
  // Cancel gives the text back, and the user can change it.
  await scheduled.getByRole("button", { name: "Cancel" }).click();
  await expect(scheduled).toHaveCount(0);
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("Happy birthday");
  await page.getByLabel("Message", { exact: true }).fill("Happy birthday Bob");
  await nextMessage(page, "SMS").click();
  await button(page, "Send later").click();
  await button(page, /^Send by SMS, /).click();
  await expect(scheduled).toContainText("Happy birthday Bob");
  await scheduled.getByRole("button", { name: "Send now" }).click();
  await expect(messages(page)).toContainText("Happy birthday Bob");
  await expect.poll(hub.sent).toEqual(["sms:Happy birthday Bob"]);
});

test("the LLM analyzes a chat and writes a message that waits for approval", async ({ page, hub }) => {
  await openSettings(page, "Assistant");
  await button(page, "Add a different model").click();
  await page.getByLabel("Name", { exact: true }).fill("Fake");
  await page.getByLabel("Endpoint").fill(`${hub.url}/fake/llm/v1`);
  // The endpoint refuses a wrong key, so the name of the model is a text.
  await page.getByLabel("API key").fill("wrong");
  await page.getByLabel("API key").press("Enter");
  await expect(page.getByText("cannot get the list of models")).toBeVisible();
  await expect(page.getByLabel("Model", { exact: true })).toBeVisible();
  await page.getByLabel("API key").fill("sk-0123456789-7Q2A");
  await page.getByLabel("API key").press("Enter");
  await button(page, "Model: Select a model").click();
  await expect(page.getByRole("menu", { name: "Model" })).toContainText("named-large");
  await button(page, "fake").click();
  await page.getByRole("switch", { name: "Write a draft when a message arrives" }).click();
  await button(page, "Save and test").click();
  await expect(page.getByText(/^Saved\. The model answers: Fake/)).toBeVisible();
  await button(page, "Save the model").click();
  await expect(page.getByText("fake. Your key ends in 7Q2A.")).toBeVisible();
  await button(page, "Chats").click();

  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await button(page, "Chat options").click();
  await button(page, "More").click();
  await button(page, "Analyze with AI").click();
  await button(page, "Analyze").click();
  await expect(page.getByText("Fake analysis of 1 messages.")).toBeVisible();
  await button(page, "Close").click();

  await button(page, "Chat options").click();
  await button(page, "More").click();
  await dialog(page).getByRole("button", { name: "Workflows" }).click();
  await button(page, "New workflow").click();
  await button(page, "Build it myself").click();
  await page.getByLabel("Name", { exact: true }).fill("Check in");
  await button(page, "AI: Write a message").click();
  await page.getByLabel("What it should do").fill("Ask how the day goes");
  await button(page, "Save").click();
  const card = page.getByRole("region", { name: "Check in", exact: true });
  await expect(card).toContainText("Asks you first");
  await button(page, "Details of Check in").click();
  await card.getByRole("button", { name: "Run now" }).click();
  await expect(page.getByRole("region", { name: "Check in waits" })).toContainText("I read 1 messages");
  expect(await hub.sent()).toEqual([]);
  // The chat list shows that a message waits, and opens it.
  await expect(button(page, "Assistant")).toHaveAccessibleDescription("1 new");
  await button(page, "Assistant").click();
  const waiting = page.getByRole("region", { name: "Check in waits" });
  await expect(waiting).toContainText("Check in wants to write to Bob Chen");
  await waiting.getByRole("button", { name: "Edit" }).click();
  await waiting.getByLabel("Proposed message").fill("How is your day?");
  await waiting.getByRole("button", { name: "Send by SMS" }).click();
  await expect.poll(hub.sent).toEqual(["sms:How is your day?"]);
  await expect(waiting).toHaveCount(0);
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expect(messages(page)).toContainText("by the workflow Check in");

  await button(page, "Analysis").click();
  await button(page, "Chat: Select a chat").click();
  await button(page, "Carol Diaz").click();
  await button(page, "Analyze").click();
  await expect(page.getByText(/^Fake analysis of/)).toBeVisible();
});

test("a hidden chat needs the passphrase", async ({ page }) => {
  const bob = page.getByRole("button", { name: /^Bob Chen/ });
  await openSettings(page, "Privacy and data");
  await setPassphrase(page, "open sesame");
  await button(page, "Chats").click();
  await bob.click();
  await expect(messages(page)).toContainText("in the train");
  await button(page, "Chat options").click();
  await button(page, "Hide").click();
  await expect(bob).toHaveCount(0);
  await expect(page.getByText("in the train")).toHaveCount(0);

  await button(page, "Show hidden chats").click();
  await page.getByLabel("Passphrase", { exact: true }).fill("wrong one");
  await button(page, "Unlock").click();
  await expect(page.getByRole("alert")).toHaveText("This passphrase is not right. You can try 4 more times.");
  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await button(page, "Unlock").click();
  await expect(button(page, "Lock now")).toBeVisible();
  await expect(page.getByText("Hidden chats are visible for 5 minutes")).toBeVisible();
  // The row tells that it goes away with the lock.
  await expect(bob).toHaveAccessibleName(/, hidden/);
  await expect(page.getByRole("button", { name: /^Carol Diaz/ })).not.toHaveAccessibleName(/hidden/);
  await bob.click();
  await expect(messages(page)).toContainText("in the train");
  await page.reload();
  await expect(page.getByRole("button", { name: /^Carol Diaz/ })).toBeVisible();
  await expect(bob).toHaveCount(0);
});

test("pin, archive, dark theme, and a phone screen", async ({ page }, info) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await button(page, "Chat options").click();
  await button(page, "Pin").click();
  await expect(button(page, "Unpin")).toBeVisible();
  await button(page, "Close").click();
  await expect(page.getByRole("list", { name: "Chats" }).getByRole("listitem").first()).toContainText(
    "Bob Chen",
  );
  await openSettings(page, "Appearance");
  await button(page, "Dark").click();
  await expect(button(page, "Dark")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Chats").click();
  await page.screenshot({ path: info.outputPath("dark.png") });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(button(page, "Back")).toBeVisible();
  await page.screenshot({ path: info.outputPath("phone.png") });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await button(page, "Back").click();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
});

test("the command palette opens a chat and runs an action", async ({ page }) => {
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
  await field.fill("pin");
  await field.press("Enter");
  await expect(page.getByRole("list", { name: "Chats" }).getByRole("listitem").first()).toContainText(
    "Carol Diaz",
  );
});

test("shortcuts select the network, and the user can change them", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  const field = page.getByLabel("Message", { exact: true });
  // The shortcut needs the networks of the chat.
  await expectTarget(page, "WhatsApp");
  await field.fill("on my way");
  await page.keyboard.press("Alt+2");
  await expectTarget(page, "SMS");
  await page.keyboard.press("Alt+1");
  await expectTarget(page, "WhatsApp");
  await expect(field).toHaveValue("on my way");

  await page.keyboard.press("ControlOrMeta+,");
  await button(page, "Shortcuts").click();
  await button(page, /^All \d+$/).click();
  await button(page, "Change the keys of Send with SMS").click();
  await page.keyboard.press("Alt+k");
  await expect(button(page, "Reset this page")).toBeVisible();
  await button(page, "Chats").click();
  await page.keyboard.press("Alt+2");
  await expectTarget(page, "WhatsApp");
  await page.keyboard.press("Alt+k");
  await expectTarget(page, "SMS");
  expect((await hub.call("GetSettings")).settings.shortcuts).toEqual({ "send:sms": "alt+k" });
  expect(await hub.sent()).toEqual([]);
});

test("a swipe on a chat does the action that the user selected", async ({ page }) => {
  const bob = page.getByRole("button", { name: /^Bob Chen/ });
  const swipe = async (by: number, steps = 8) => {
    await bob.scrollIntoViewIfNeeded();
    const box = await bob.boundingBox();
    if (!box) throw new Error("no chat");
    await page.mouse.move(box.x + 150, box.y + 20);
    await page.mouse.down();
    await page.mouse.move(box.x + 150 + by, box.y + 22, { steps });
    await page.mouse.up();
  };
  await swipe(260); // A long swipe.
  await expect(page.getByRole("list", { name: "Chats" }).getByRole("listitem").first()).toContainText(
    "Bob Chen",
  );
  await expect(page.getByText("Select a chat")).toBeVisible();
  await swipe(60); // Too short.
  await swipe(-130);
  await expect(bob).toHaveCount(0);
  await button(page, "Archived chats").click();
  await expect(bob).toBeVisible();

  await openSettings(page, "Gestures");
  await button(page, "Swipe left: Archive").click();
  await button(page, "Nothing").click();
  await expect(button(page, "Swipe left: Nothing")).toBeVisible();
  await button(page, "Chats").click();
  await swipe(130, 1); // A quick finger makes one jump.
  await expect(page.getByLabel("Message", { exact: true })).toBeFocused();
  await swipe(-130);
  await expect(bob).toBeVisible();
});

test("a double tap copies a message, and a swipe answers it", async ({ page, context, hub }) => {
  await quotesInChat(hub);
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, messageDoubleTap: "MESSAGE_ACTION_COPY" } });
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  const text = messages(page).getByText("in the train");
  await expect(text).toBeVisible();
  const place = await text.boundingBox();
  if (!place) throw new Error("no message");
  const cdp = await context.newCDPSession(page);
  // The page is busy between the two clicks, for longer than the limit of a double tap.
  await page.evaluate(() => {
    const busy = (e: MouseEvent) => {
      if (e.detail < 2) return;
      const end = performance.now() + 500;
      while (performance.now() < end);
    };
    document.addEventListener("mousedown", busy, true);
  });
  // The clicks have the times of a person, also on a slow computer.
  const start = Date.now() / 1000;
  const mouse = (type: "mousePressed" | "mouseReleased", clickCount: number, after: number) =>
    cdp.send("Input.dispatchMouseEvent", {
      type,
      x: place.x + place.width / 2,
      y: place.y + place.height / 2,
      button: "left",
      clickCount,
      timestamp: start + after,
    });
  await Promise.all([
    mouse("mousePressed", 1, 0),
    mouse("mouseReleased", 1, 0.08),
    mouse("mousePressed", 2, 0.16),
  ]);
  // The browser selects the word before the end of the second click.
  await expect.poll(() => page.evaluate(() => `${getSelection()}`)).not.toBe("");
  await mouse("mouseReleased", 2, 0.24);
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe("I am in the train, call me later.");

  const box = await text.boundingBox();
  if (!box) throw new Error("no message");
  const touch = (type: "touchStart" | "touchMove" | "touchEnd", x?: number) =>
    cdp.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: x === undefined ? [] : [{ x: box.x + x, y: box.y + 8 }],
    });
  await touch("touchStart", 20);
  for (const x of [35, 50, 90, 120, 150, 180]) await touch("touchMove", x);
  await touch("touchEnd");
  const field = page.getByLabel("Message", { exact: true });
  await expect(page.getByRole("group", { name: "Answers" })).toContainText(
    "I am in the train, call me later.",
  );
  await expect(field).toHaveValue("");
  await expect(field).toBeFocused();
  expect(await hub.sent()).toEqual([]);
});

test("the options are also a file", async ({ page }) => {
  await openSettings(page, "Advanced");
  const field = page.getByRole("textbox", { name: "Config file" });
  const text = await field.inputValue();
  await field.fill("[ no");
  await expect(page.getByRole("alert")).toBeVisible();
  await field.fill(
    text.replace(/^(density += ).*$/m, '$1"compact"').replace(/^(hide_previews += ).*$/m, "$1true"),
  );
  await button(page, "Save").click();
  await expect(button(page, "Cancel")).toHaveCount(0);
  await button(page, "Chats").click();
  await expect(page.getByRole("list", { name: "Chats" })).not.toContainText("in the train");
  // A compact chat has the icon of its network, and a screen reader says the name.
  await expect(page.getByRole("button", { name: /^Bob Chen, SMS/ })).toBeVisible();
});

test("the settings suggest a merge, and the user can undo it", async ({ page }) => {
  const sam = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: /^Sam Rivera/ });
  await expect(sam).toHaveCount(2);
  await openMerged(page, "Sam Rivera");
  await expect(sam).toHaveCount(1);
  await openSettings(page, "People");
  await button(page, "Undo the merge of Sam Rivera").click();
  const card = page.getByRole("region", { name: "Same person: Sam Rivera" });
  await card.getByRole("button", { name: "Not the same" }).click();
  await expect(card).toHaveCount(0);
  await button(page, "Chats").click();
  await expect(sam).toHaveCount(2);
});

test("the user selects which of two accounts sends the message", async ({ page, hub }, info) => {
  await hub.call("AddAccount", { network: "email", address: "me@work.example" });
  const receive = (network: string, body: string) =>
    hub.call("Receive", { network, fromAddress: "eve@example.com", fromName: "Eve Stone", body });
  await receive("email", "To your home address");
  await receive("email:me@work.example", "To your work address");
  await page.getByRole("button", { name: /^Eve Stone/ }).click();
  // The selector starts on the account of the latest message.
  await expect(messages(page)).toContainText("to your first account");
  await expect(messages(page)).toContainText("to me@work.example");
  const account = nextMessage(page, "Email");
  await expect(account).toHaveText("me@work.exampleEmail, eve@example.com");
  const send = async (body: string) => {
    await page.getByLabel("Message", { exact: true }).fill(body);
    await button(page, "Send by Email").click();
    await expect(messages(page)).toContainText(body);
  };
  await send("from work");
  await nextMessage(page).click();
  await page.screenshot({ path: info.outputPath("accounts.png") });
  await page.getByRole("button", { name: "Send with Email from your first account" }).click();
  await expect(account).toHaveText("Your first accountEmail, eve@example.com");
  await send("from home");
  await expect.poll(hub.sent).toEqual(["email:me@work.example:from work", "email:from home"]);
});

test.describe("with a sign-in at Google", () => {
  test.use({ simulated: false, google: true });

  test("the user signs in with Google, and enters the code of the page", async ({
    page,
    context,
    mail,
  }, info) => {
    const account = page.getByRole("region", { name: "Email", exact: true });
    await account.getByRole("button", { name: "Connect Email" }).click();
    await page.screenshot({ path: info.outputPath("google.png") });
    const signIn = async (link: string) => {
      const [google] = await Promise.all([
        page.waitForEvent("popup"),
        button(page, "Sign in with Google").click(),
      ]);
      await google.getByRole("link", { name: link }).click();
      return google;
    };
    const refused = await signIn("Refuse");
    await expect(refused.getByRole("heading")).toHaveText("The account is not connected");
    await expect(page.getByRole("alert")).toContainText("you did not permit the access");
    await refused.close();

    // A browser with the session of the user connects the account alone.
    const known = await signIn("Allow");
    await expect(known.getByRole("heading")).toHaveText("Connected");
    await known.close();
    await expect(account).toContainText("Connected");
    await expect(dialog(page)).toHaveCount(0);
    await leaveFirstScreen(page);
    await openNetwork(page, "Email");
    await disconnect(page, String(mail?.address));
    await button(page, "Add an address").click();

    // Google opens the hub with the name of this computer. Without a session
    // there, as for an app that opens a browser, the page shows a code.
    await context.clearCookies({ domain: "localhost" });
    // A phone also stops the requests of Tutti while that browser is in front.
    let requests = 0;
    await page.route("**/ConnectAccount", (r) => (++requests === 2 ? r.abort() : r.continue()));
    const google = await signIn("Allow");
    const code = google.getByRole("heading");
    await expect(code).toHaveText(/^\d{4} \d{4}$/);
    const field = page.getByLabel("The code on the page of Google");
    await field.fill("12345");
    await expect(button(page, "Connect account")).toBeDisabled();
    await field.fill(String(await code.textContent()));
    await button(page, "Connect account").click();
    await expect(page.getByRole("group", { name: mail?.address })).toBeVisible();
    await button(page, "Chats").click();
    await page.getByRole("button", { name: /^Sam Rivera/ }).click();
    await page.getByLabel("Message", { exact: true }).fill("Yes, at noon");
    await button(page, "Send by Email").click();
    await expect(messages(page)).toContainText("I got your mail.");
  });
});

test.describe("with real accounts", () => {
  test.use({ simulated: false });

  test("the user connects an email account, gets an answer, and disconnects", async ({ page }) => {
    const mail = await startMailServer();
    try {
      await expect(page.getByRole("heading", { name: "Connect your first network" })).toBeVisible();
      const account = page.getByRole("region", { name: "Email", exact: true });
      await account.getByRole("button", { name: "Connect Email" }).click();
      await page.getByLabel("Name in Tutti").fill("Home");
      await page.getByLabel("Email address", { exact: true }).fill(mail.address);
      await page.getByLabel("App password").fill("wrong");
      await button(page, "Enter the servers").click();
      await page.getByLabel("IMAP server").fill(mail.imap);
      await page.getByLabel("SMTP server").fill(mail.smtp);
      await button(page, "Connect account").click();
      await expect(page.getByRole("alert")).toContainText("app password");
      await page.getByLabel("App password").fill(mail.password);
      await button(page, "Connect account").click();
      await expect(account).toContainText("Connected");
      await button(page, "Open Tutti").click();

      await page.getByRole("button", { name: /^Sam Rivera/ }).click();
      await expect(messages(page)).toContainText("Are you free on Friday?");
      await page.getByLabel("Message", { exact: true }).fill("Yes, at noon");
      await button(page, "Send by Email").click();
      await expect(messages(page)).toContainText("I got your mail.");
      // The answer shows this text too, as its question.
      const mine = messages(page).getByRole("article").filter({ hasText: "Yes, at noon" });
      await expect(mine.filter({ hasNotText: "I got your mail." })).toHaveCount(1);

      await openNetwork(page, "Email");
      await expect(page.getByRole("group", { name: "Home", exact: true })).toContainText(mail.address);
      await disconnect(page, "Home");
      await expect(page.getByRole("button", { name: "Email. Not connected" })).toBeVisible();
      await button(page, "Chats").click();
      await page.getByRole("button", { name: /^Sam Rivera/ }).click();
      await expect(messages(page)).toContainText("I got your mail.");
    } finally {
      mail.stop();
    }
  });

  test("the user connects two email accounts, and removes one", async ({ page }) => {
    const [first, second] = [await startMailServer(), await startMailServer("me@work.example")];
    try {
      const connect = async (mail: typeof first) => {
        await page.getByLabel("Email address", { exact: true }).fill(mail.address);
        await page.getByLabel("App password").fill(mail.password);
        await button(page, "Enter the servers").click();
        await page.getByLabel("IMAP server").fill(mail.imap);
        await page.getByLabel("SMTP server").fill(mail.smtp);
        await button(page, "Connect account").click();
      };
      await button(page, "Connect Email").click();
      await connect(first);
      await expect(dialog(page)).toHaveCount(0);
      await leaveFirstScreen(page);
      await openNetwork(page, "Email");
      await button(page, "Add another address").click();
      await expect(page.getByLabel("Email address", { exact: true })).toHaveValue("");
      await connect(second);
      await expect(page.getByRole("button", { name: /^Email\. 2 addresses/ })).toBeVisible();
      await disconnect(page, "me@example.com");
      await expect(page.getByRole("group", { name: "me@work.example" })).toBeVisible();
    } finally {
      first.stop();
      second.stop();
    }
  });

  test("the Telegram form needs the three values before it asks for a code", async ({ page }) => {
    await button(page, "Connect Telegram").click();
    await expect(button(page, "Send the code")).toBeDisabled();
    await page.getByLabel("API ID").fill("12345");
    await page.getByLabel("API hash").fill("0123456789abcdef");
    await expect(button(page, "Send the code")).toBeDisabled();
    await page.getByLabel("Phone number").fill("+33600000000");
    // No click here, because the hub then calls the real Telegram.
    await expect(button(page, "Send the code")).toBeEnabled();
  });
});

test.describe("with a network in a separate program", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user scans a QR code, gets a message, and answers", async ({ page }) => {
    const account = dialog(page);
    await button(page, "Connect WhatsApp").click();
    await expect(account).toContainText("This connection is not official.");
    // Each code stays for less than a second, so the page itself keeps what it shows.
    const codes = await page.evaluateHandle(() => {
      const seen = new Set<string>();
      new MutationObserver(() => {
        const code = document.querySelector<HTMLImageElement>('[aria-label="QR code"] img');
        if (code) seen.add(code.src);
      }).observe(document.body, { subtree: true, childList: true, attributes: true });
      return seen;
    });
    await button(page, "Show the code").click();
    await expect.poll(() => codes.evaluate((seen) => seen.size)).toBe(2);
    await expect(account).toHaveCount(0);
    await button(page, "Open Tutti").click();
    await page.getByRole("button", { name: /^Sam Rivera/ }).click();
    await expect(messages(page)).toContainText("Hello from the phone");
    await page.getByLabel("Message", { exact: true }).fill("Hello Tutti");
    await button(page, "Send by WhatsApp").click();
    await expect(messages(page)).toContainText("You wrote: Hello Tutti");
    await openNetwork(page, "WhatsApp");
    await disconnect(page, "+33 7 00 00 00 00");
    await expect(page.getByRole("button", { name: "WhatsApp. Not connected" })).toBeVisible();
  });
});

test("a simulated hub accepts no real account", async ({ page }) => {
  await openSettings(page, "Networks");
  await expect(page.getByText("These networks are simulated")).toBeVisible();
  await expect(page.getByRole("button", { name: /^(Add|Connect) / })).toHaveCount(0);
});

test("the contacts of the computer make one chat of one person", async ({ page, hub }) => {
  const message = { network: "email", fromAddress: "bob@chen.example", fromName: "R. C.", body: "See you" };
  await hub.call("Receive", message);
  await expect(page.getByRole("button", { name: /^R\. C\./ })).toBeVisible();
  await openSettings(page, "People");
  const card = page.getByRole("region", { name: "Same person: Bob Chen and R. C." });
  await expect(page.getByRole("region", { name: /^Same person: Alice/ }).first()).toBeVisible();
  await expect(card).toHaveCount(0);
  await button(page, "Use my contacts").click();
  await button(page, "Remove contacts").click();
  await expect(button(page, "Use my contacts")).toBeVisible();
  await button(page, "Chats").click();
  await expect(page.getByRole("button", { name: /^Bob Chen, .* and / })).toBeVisible();
});

test("the list folds, and a draft stays when a different page opens", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "SMS");
  const field = page.getByLabel("Message", { exact: true });
  await field.fill("See you");
  await button(page, "Emoji").click();
  await button(page, "🎉").click();
  await page.keyboard.press("Escape");
  await expect(field).toHaveValue("See you🎉");
  await button(page, "Workflows").click();
  await expect(field).toHaveCount(0);
  await button(page, "Chats").click();
  await expect(field).toHaveValue("See you🎉");
  await expectTarget(page, "SMS");

  await button(page, "Fold the chat list").click();
  await expect(page.getByLabel("Find a chat")).toHaveCount(0);
  await button(page, /^Bob Chen/).click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await page.reload();
  await button(page, "Open the chat list").click();
  await expect(page.getByLabel("Find a chat")).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("the next message goes where the last message went", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  const field = page.getByLabel("Message", { exact: true });
  await expectTarget(page, "WhatsApp");
  await sendWith(page, "SMS");
  for (const body of ["one", "two"]) {
    await field.fill(body);
    await field.press("Enter");
    await expect(messages(page).getByText(body, { exact: true })).toBeVisible();
    await expectTarget(page, "SMS");
  }
  // The choice also stays when the user comes back.
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expectTarget(page, "SMS");
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  await expectTarget(page, "Slack");
  await page.getByRole("button", { name: /^Sam Rivera/ }).click();
  await expectTarget(page, "SMS");
  // A new message on a different network moves the selector.
  await hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000001", body: "And the contract?" });
  await expectTarget(page, "WhatsApp");
  await expect.poll(hub.sent).toEqual(["sms:one", "sms:two"]);
});

test.describe("with the build of the product", () => {
  test.use({ web: "apps/client/dist" });
  test("the client starts and sends a message", async ({ page, hub }) => {
    await page.getByRole("button", { name: /^Bob Chen/ }).click();
    await page.getByLabel("Message", { exact: true }).fill("Hello");
    await button(page, "Send by SMS").click();
    await expect.poll(hub.sent).toEqual(["sms:Hello"]);
  });
});

test("a chat starts with a phone number", async ({ page, hub }) => {
  await button(page, "New").click();
  await button(page, "New chat").click();
  const number = page.getByLabel("Name, phone number, or email address");
  await number.fill("12");
  await button(page, "Write with WhatsApp").click();
  await expect(page.getByRole("alert")).toContainText("country code");
  await number.fill("+33 6 00 00 04 04");
  await button(page, "Write with WhatsApp").click();
  await expect(page.getByRole("alert")).toContainText("does not use WhatsApp");
  await expect(button(page, "Write with Slack")).toHaveCount(0);

  await number.fill("+33 6 00 00 07 77");
  await button(page, "Write with Signal").click();
  await expect(page.getByRole("heading", { name: "+33 6 00 00 07 77" })).toBeVisible();
  await expectTarget(page, "Signal");
  expect(await hub.sent()).toEqual([]);
  await page.getByLabel("Message", { exact: true }).fill("Hello, it is me");
  await button(page, "Send by Signal").click();
  await expect.poll(hub.sent).toEqual(["signal:Hello, it is me"]);

  // The search accepts a number too, and a person that Tutti knows keeps the chat.
  await page.getByLabel("Find a chat").fill("+33 6 00 00 00 03");
  await button(page, "Write to +33 6 00 00 00 03").click();
  await expect(number).toHaveValue("+33 6 00 00 00 03");
  await button(page, "Write with WhatsApp").click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await expectTarget(page, "WhatsApp");
});
