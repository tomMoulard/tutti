import type { Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  leaveFirstScreen,
  messages,
  nextMessage,
  openMerged,
  openNetwork,
  openSettings,
  quotesInChat,
  select,
  startMailServer,
  test,
  unfold,
} from "./hub.ts";

const rows = (page: Page) => page.locator('[id^="network-"]');
const order = (page: Page) =>
  rows(page).evaluateAll((all) => all.map((x) => x.id.replace("network-", "")).slice(0, 3));
const saved = (page: Page) => page.waitForResponse((r) => r.url().endsWith("/UpdateSettings") && r.ok());
const menu = async (page: Page, account: string, action: string) => {
  await button(page, `Options for ${account}`).click();
  await button(page, action).click();
};
const write = async (page: Page, network: string, body: string) => {
  await page.getByLabel("Message", { exact: true }).fill(body);
  await button(page, `Send by ${network}`).click();
};
const signature = async (page: Page, text: string) => {
  await page.getByRole("button", { name: /^Signature: / }).click();
  await dialog(page).getByRole("textbox").fill(text);
  await button(page, "Save").click();
  await expect(dialog(page)).toHaveCount(0);
};

test("the list shows each network, and what needs the user", async ({ page, hub }, info) => {
  await hub.call("AddAccount", { network: "slack", address: "me@atelier.example" });
  await openSettings(page, "Networks");
  await expect(button(page, /^WhatsApp\. Connected\. Last sync \d/)).toBeVisible();
  await expect(button(page, /^Slack\. 2 workspaces\. Last sync \d/)).toBeVisible();
  await expect(button(page, "Networks")).toContainText("18 networks");

  await hub.call("SetBehavior", { network: "linkedin", linkError: "a new phone", signedOut: true });
  await hub.call("SetBehavior", { network: "imessage", linkError: "no route" });
  await hub.call("SetBehavior", { network: "slack", linkError: "a timeout" });
  await expect(button(page, "Slack. No answer from Slack")).toBeVisible();
  await expect(button(page, "Networks")).toContainText("18 networks, 3 need you");
  await button(page, "LinkedIn. Signed out").click();
  await expect(button(page, "LinkedIn. Signed out")).toHaveAttribute("aria-pressed", "true");
  const out = page.getByRole("region", { name: "LinkedIn signed you out" });
  await expect(out).toContainText("New messages wait on LinkedIn until you sign in.");
  // The technical text of the network is not for the user.
  await expect(out).not.toContainText("a new phone");
  await page.screenshot({ path: info.outputPath("signed-out.png") });
  await button(page, "Slack. No answer from Slack").click();
  await expect(page.getByRole("region", { name: "Tutti cannot reach Slack" })).toContainText("First account");

  await button(page, "Apple Messages. No answer from your Mac").click();
  const mac = page.getByRole("region", { name: "Tutti cannot reach your Mac" });
  await expect(mac).toContainText(/Last answer today at .*\. Your messages wait on the Mac\./);
  await page.screenshot({ path: info.outputPath("no-answer.png") });
  // Tutti also connects again by itself, and then the button goes away. So the
  // press comes before the Mac answers again.
  const retry = page.waitForResponse((r) => r.url().endsWith("/RetryAccount"));
  await mac.getByRole("button", { name: "Try again" }).click();
  expect((await retry).ok()).toBe(true);
  await hub.call("SetBehavior", { network: "imessage" });
  await expect(mac).toHaveCount(0, { timeout: 15_000 });
  await expect(button(page, /^Apple Messages\. Connected/)).toBeVisible();
});

test("an account has a name, and the user selects the one for new chats", async ({ page, hub }, info) => {
  await hub.call("AddAccount", { network: "email", address: "me@work.example" });
  await openNetwork(page, "Email");
  const email = page.getByRole("region", { name: "Email", exact: true });
  await expect(email).toContainText("A reply goes from the one that got the message.");
  await expect(email).toContainText("The same for all your addresses");
  await unfold(page);
  await button(page, "Name of me@work.example in Tutti").click();
  await expect(dialog(page)).toContainText(
    "The composer shows this name when a network has more than one account.",
  );
  await page.getByLabel("Name in Tutti").fill("Work");
  await button(page, "Save").click();
  await expect(dialog(page)).toHaveCount(0);
  const work = page.getByRole("group", { name: "Work", exact: true });
  await expect(work).toContainText("me@work.example");
  await expect(page.getByRole("group", { name: "First account" })).toContainText("New chats");
  await menu(page, "Work", "Start new chats here");
  await expect(work).toContainText("New chats");
  await expect(page.getByRole("group", { name: "First account" })).not.toContainText("New chats");
  await page.screenshot({ path: info.outputPath("accounts.png") });

  await button(page, "Chats").click();
  await button(page, "New").click();
  await button(page, "New chat").click();
  await page.getByLabel("Name, phone number, or email address").fill("zoe@example.com");
  await expect(page.getByRole("button", { name: /^Write with Email/ }).first()).toHaveAccessibleName(
    "Write with Email, from Work",
  );
});

async function drag(page: Page, from: Locator, to: Locator) {
  const [a, b] = [await from.boundingBox(), await to.boundingBox()];
  if (!a || !b) throw new Error("nothing to drag");
  await page.mouse.move(a.x + 90, a.y + a.height / 2);
  await page.mouse.down();
  await page.mouse.move(a.x + 90, a.y + a.height / 2 - 12);
  await page.mouse.move(a.x + 90, b.y + b.height / 2, { steps: 8 });
}

test("the user drags the networks into an order", async ({ page, hub }, info) => {
  await openSettings(page, "Networks");
  await expect(rows(page)).toHaveCount(18);
  const before = await order(page);
  const telegram = page.locator("#network-telegram");
  await drag(page, telegram, rows(page).first());
  await page.screenshot({ path: info.outputPath("drag.png") });
  // Escape puts it back.
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect.poll(() => order(page)).toEqual(before);

  await drag(page, telegram, rows(page).first());
  const done = saved(page);
  await page.mouse.up();
  await done;
  const [first, second] = before;
  await expect.poll(() => order(page)).toEqual(["telegram", first, second]);
  const ids = async () => (await hub.call("ListNetworks")).networks.map((n: { id: string }) => n.id);
  expect((await ids())[0]).toBe("telegram");

  // The page of a network has buttons for the keyboard.
  await telegram.getByRole("button").click();
  await unfold(page);
  await expect(button(page, "Move Telegram up")).toBeDisabled();
  await button(page, "Move Telegram down").click();
  await expect.poll(() => order(page)).toEqual([first, "telegram", second]);
  await button(page, "Reset this page").click();
  await expect.poll(() => order(page)).toEqual(before);
  await expect(button(page, "Reset this page")).toHaveCount(0);
});

test("a hidden network is not in the composer, but it can answer", async ({ page, hub }) => {
  await quotesInChat(hub);
  await openNetwork(page, "WhatsApp");
  const off = saved(page);
  await page.getByRole("switch", { name: "Show in the composer" }).click();
  await off;
  await openMerged(page, "Sam Rivera");
  await nextMessage(page).click();
  await expect(page.getByRole("button", { name: /^Send with / }).first()).toBeVisible();
  await expect(button(page, "Send with WhatsApp")).toHaveCount(0);
  await page.keyboard.press("Escape");
  // An answer goes on the network of its message.
  const question = messages(page).getByRole("article").filter({ hasText: "send the contract" }).first();
  await question.hover();
  await question.getByRole("button", { name: "Reply", exact: true }).click();
  await expectTarget(page, "WhatsApp");
  await write(page, "WhatsApp", "Yes, today");
  await expect.poll(hub.sent).toEqual(["whatsapp:Yes, today"]);
  await expectTarget(page, "SMS");

  await openSettings(page, "Networks");
  await button(page, "Reset this page").click();
  await expect(page.getByRole("switch", { name: "Show in the composer" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
});

test("a signature goes below each message of its network", async ({ page, hub }) => {
  await openNetwork(page, "SMS");
  await signature(page, "Sent with care");
  await expect(button(page, "Signature: Sent with care")).toBeVisible();
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expectTarget(page, "SMS");
  const note = page.getByRole("note", { name: "Your signature" });
  await expect(note).toHaveCount(0);
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await expect(note).toHaveText("Sent with care");
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:Hello\n\nSent with care"]);

  await openNetwork(page, "SMS");
  await button(page, "Signature: Sent with care").click();
  await page.keyboard.press("Escape");
  await expect(dialog(page)).toHaveCount(0);
  await button(page, "Signature: Sent with care").click();
  await button(page, "Remove").click();
  await expect(button(page, "Signature: None")).toBeVisible();
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await write(page, "SMS", "Again");
  await expect.poll(hub.sent).toContain("sms:Again");
});

const old = async (hub: Hub, daysAgo: number, body: string) =>
  hub.call("Receive", { network: "sms", fromAddress: "+33600000777", fromName: "Zoe Lind", body, daysAgo });

test("a short chat gets its older messages by itself, and has a button when this fails", async ({
  page,
  hub,
}, info) => {
  await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000777",
    fromName: "Zoe Lind",
    body: "New",
  });
  await old(hub, 50, "From the last month");
  await old(hub, 200, "From the last year");
  await hub.call("SetBehavior", { network: "sms", linkError: "no route" });
  await page.getByRole("button", { name: /^Zoe Lind/ }).click();
  await expect(messages(page)).toContainText("New");
  await expect(page.getByRole("alert")).toHaveCount(0);
  await button(page, "Show older messages").click();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(messages(page)).not.toContainText("From the last");
  await page.screenshot({ path: info.outputPath("no-older.png") });
  await hub.call("SetBehavior", { network: "sms" });
  await openNetwork(page, "SMS");
  // Tutti connects again by itself, after a wait of some seconds.
  await expect(button(page, /^SMS\. Connected/)).toBeVisible({ timeout: 15_000 });
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Zoe Lind/ }).click();
  await expect(messages(page)).toContainText("From the last year");
  await expect(messages(page)).toContainText("From the last month");
  await expect(button(page, "Show older messages")).toHaveCount(0);
});

test("a short chat shows no button while it gets its older messages", async ({ page, hub }) => {
  await old(hub, 0, "New");
  await old(hub, 50, "From the last month");
  let answer = () => {};
  const held = new Promise<void>((done) => {
    answer = done;
  });
  let asked = 0;
  await page.route("**/LoadOlderMessages", async (r) => {
    asked++;
    await held;
    await r.continue();
  });
  await page.getByRole("button", { name: /^Zoe Lind/ }).click();
  await expect.poll(() => asked).toBe(1);
  await expect(messages(page)).toContainText("New");
  await expect(button(page, "Show older messages")).toHaveCount(0);
  answer();
  await expect(messages(page)).toContainText("From the last month");
});

test("a short chat asks for no older messages while the import is paused", async ({ page, hub }) => {
  await old(hub, 0, "New");
  await old(hub, 50, "From the last month");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, pauseImport: true } });
  let asked = 0;
  page.on("request", (r) => {
    if (r.url().endsWith("/LoadOlderMessages")) asked++;
  });
  await page.reload();
  await page.getByRole("button", { name: /^Zoe Lind/ }).click();
  await expect(messages(page)).toContainText("New");
  await expect(button(page, "Show older messages")).toBeVisible();
  // A request by itself leaves with the first layout.
  await page.waitForTimeout(500);
  expect(asked).toBe(0);
  await button(page, "Show older messages").click();
  await expect(messages(page)).toContainText("From the last month");
});

test("the import period and the signals are options of one network", async ({ page, hub }) => {
  await openNetwork(page, "SMS");
  await select(page, "Import older messages", "1 month");
  await expect(page.getByRole("group", { name: "If sending fails" })).toContainText(
    "Keep it here and ask me",
  );
  await button(page, /^WhatsApp\. /).click();
  for (const name of ["Tell people you read their message", "Show when you are typing"]) {
    const one = page.getByRole("switch", { name });
    await expect(one).toHaveAttribute("aria-checked", "false");
    await one.click();
    await expect(one).toHaveAttribute("aria-checked", "true");
  }
  await button(page, "Save files by itself: Never").click();
  await page.getByRole("menu").getByRole("button", { name: "All", exact: true }).click();
  await expect(button(page, "Save files by itself: All")).toBeVisible();
  for (const [name, on] of [
    ["Save photos to the camera roll", "true"],
    ["Send photos in full quality", "false"],
  ] as const) {
    await page.getByRole("switch", { name }).click();
    await expect(page.getByRole("switch", { name })).toHaveAttribute("aria-checked", on);
  }
  await expect
    .poll(async () => (await hub.call("GetSettings")).settings.networkRules)
    .toEqual({
      sms: { importDays: 30 },
      whatsapp: {
        readReceipts: true,
        typingSignal: true,
        saveFiles: "SAVE_FILES_ALL",
        cameraRoll: true,
        smallPhotos: true,
      },
    });
  // The two pages reset only what they show.
  await button(page, "Rules by network").click();
  await button(page, "Reset this page").click();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await expect
    .poll(async () => (await hub.call("GetSettings")).settings.networkRules)
    .toEqual({ sms: { importDays: 30 }, whatsapp: { smallPhotos: true } });
  await button(page, "Networks").click();
  await button(page, "Reset this page").click();
  await expect.poll(async () => (await hub.call("GetSettings")).settings.networkRules ?? {}).toEqual({});
});

test("on a phone, each network has its own page", async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Networks");
  await expect(page.getByRole("region", { name: "WhatsApp", exact: true })).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("list.png") });
  await button(page, /^Slack\. /).click();
  await expect(page.getByRole("heading", { name: "Slack" })).toBeVisible();
  await expect(page.getByRole("switch", { name: "Show in the composer" })).toBeVisible();
  await page.screenshot({ path: info.outputPath("network.png") });
  await button(page, "Back").click();
  await expect(button(page, /^SMS\. /)).toBeVisible();
});

test.describe("with real accounts", () => {
  test.use({ simulated: false });

  test("the first screen explains each network", async ({ page }, info) => {
    await expect(page.getByRole("region", { name: "Email", exact: true })).toContainText(
      "Gmail, Outlook or IMAP",
    );
    await expect(page.getByRole("region", { name: "Telegram" })).toContainText("Sign in with your number");
    await page.screenshot({ path: info.outputPath("first.png") });
  });

  test("the sheet of a second account waits for its first answer", async ({ page, context }, info) => {
    await leaveFirstScreen(page);
    const telegram = (id: string, state: string) => ({
      id,
      network: "telegram",
      label: "Telegram",
      address: id,
      state: `ACCOUNT_STATE_${state}`,
    });
    let accounts = [telegram("+33600000001", "CONNECTED")];
    await page.route("**/ListAccounts", (r) => r.fulfill({ json: { accounts } }));
    await page.route("**/ConnectAccount", async (r) => {
      accounts = [telegram("+33600000001", "CONNECTED"), telegram("+33600000002", "CONNECTING")];
      await r.fulfill({ json: {} });
    });
    await openNetwork(page, "Telegram");
    await button(page, "Add another account").click();
    const sheet = page.getByRole("dialog", { name: "Add a Telegram account" });
    await expect(sheet.locator('[data-network="telegram"]')).toBeVisible();
    await button(page, "Sign in to Telegram").click();
    await page.getByLabel("API ID").fill("12345");
    await page.getByLabel("API hash").fill("0123456789abcdef");
    await page.getByLabel("Phone number").fill("+33600000002");
    await button(page, "Send the code").click();
    await expect(sheet.getByRole("status")).toContainText("Connecting to Telegram");
    await page.waitForTimeout(500); // Longer than the load of the new list.
    await expect(sheet).toBeVisible();
    await page.screenshot({ path: info.outputPath("connecting.png") });
    accounts = [telegram("+33600000001", "CONNECTED"), telegram("+33600000002", "CONNECTED")];
    // The page gets the list again after a lost connection. The hub knows nothing of these accounts.
    await context.setOffline(true);
    await context.setOffline(false);
    await expect(sheet).toHaveCount(0, { timeout: 15_000 });
  });

  test("the user adds a network from the list, then a named account", async ({ page }, info) => {
    const mail = await startMailServer();
    try {
      await leaveFirstScreen(page);
      await openSettings(page, "Networks");
      await button(page, "Add an account").first().click();
      await expect(dialog(page)).toContainText("Sign in to a workspace");
      await page.waitForTimeout(400); // The sheet opens slowly.
      await page.screenshot({ path: info.outputPath("add.png") });
      await dialog(page).getByRole("button", { name: "Email" }).click();
      await expect(page.getByRole("dialog", { name: "Add an email address" })).toBeVisible();
      await page.getByLabel("Name in Tutti").fill("Personal");
      await button(page, "Next").click();
      await page.getByLabel("Email address", { exact: true }).fill(mail.address);
      await page.getByLabel("App password").fill(mail.password);
      await button(page, "Your name and the servers").click();
      await page.getByLabel("IMAP server").fill(mail.imap);
      await page.getByLabel("SMTP server").fill(mail.smtp);
      await page.screenshot({ path: info.outputPath("email.png") });
      await button(page, "Sign in").click();
      await expect(dialog(page)).toHaveCount(0);
      await button(page, /^Email\. Connected/).click();
      await expect(page.getByRole("group", { name: "Personal" })).toContainText(mail.address);
      // The mail server stops, so the account needs the user.
      mail.stop();
      await expect(button(page, "Email. No answer from Email")).toBeVisible({ timeout: 30_000 });
      await button(page, "Try again").click();
      await expect(page.getByRole("region", { name: "Tutti cannot reach Email" })).toBeVisible();
    } finally {
      mail.stop();
    }
  });
});

test.describe("with the program of LinkedIn", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user logs in to LinkedIn with a password and a code", async ({ page }, info) => {
    await button(page, "Connect LinkedIn").click();
    const form = dialog(page);
    await expect(form).toContainText("Sign in with your email and password");
    await expect(form.getByLabel("The copied request")).toHaveCount(0);
    const password = form.getByLabel("Password", { exact: true });
    const connect = form.getByRole("button", { name: "Connect LinkedIn" });
    await expect(connect).toBeDisabled();
    await form.getByLabel("Email address").fill("ada@example.com");
    await password.fill("wrong");
    await page.screenshot({ path: info.outputPath("form.png") });
    await connect.click();
    await expect(form.getByRole("alert")).toContainText("refused the email address or the password");
    await password.fill("right");
    await connect.click();
    const code = form.getByLabel("Code", { exact: true });
    await expect(form).toContainText("LinkedIn sent a code of 6 digits to your email address.");
    await expect(form.getByRole("button", { name: "Continue" })).toBeDisabled();
    await code.fill("111111");
    await code.press("Enter");
    await expect(form).toContainText("LinkedIn did not accept this code.");
    await expect(code).toHaveValue("");
    await code.fill("123456");
    await page.screenshot({ path: info.outputPath("code.png") });
    await form.getByRole("button", { name: "Continue" }).click();
    await expect(form).toHaveCount(0);
    await expect(page.getByRole("region", { name: "LinkedIn", exact: true })).toContainText("Connected");
  });

  test("the session of a browser also logs in to LinkedIn", async ({ page }) => {
    await button(page, "Connect LinkedIn").click();
    const form = dialog(page);
    await form.getByRole("button", { name: "Paste a request" }).click();
    await expect(form.getByLabel("Email address")).toHaveCount(0);
    await form.getByLabel("The copied request").fill("curl 'https://www.linkedin.com/'");
    await form.getByRole("button", { name: "Connect LinkedIn" }).click();
    await expect(form).toHaveCount(0);
    await expect(page.getByRole("region", { name: "LinkedIn", exact: true })).toContainText("Connected");
  });
});
