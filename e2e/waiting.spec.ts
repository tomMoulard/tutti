import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  messages,
  openMerged,
  openMore,
  openNetwork,
  openSettings,
  select,
  sendWith,
  test,
} from "./hub.ts";

const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const field = (page: Page) => page.getByLabel("Message", { exact: true });
const waiting = (page: Page) => messages(page).getByRole("article", { name: /^You, waiting/ });
const bar = (page: Page, title: string) => page.getByRole("status").filter({ hasText: title });
const stop = (page: Page, text: string) =>
  waiting(page).filter({ hasText: text }).getByRole("button", { name: "Do not send" }).click();
const waitAgain = (page: Page) => button(page, "Undo, the message waits again").click();
const outbox = (page: Page) => page.evaluate(() => localStorage.getItem("tutti-outbox"));

/** Waits until the device can open Tutti without the hub. */
const ready = (page: Page) =>
  expect.poll(() => page.evaluate(() => caches.match("/").then(Boolean)), { timeout: 15_000 }).toBe(true);

/** Moves the start of each wait into the past. */
const waitedHours = (page: Page, hours: number) =>
  page.evaluate((h) => {
    const list = JSON.parse(localStorage.getItem("tutti-outbox") ?? "[]");
    for (const x of list) x.since -= h * 3600_000;
    localStorage.setItem("tutti-outbox", JSON.stringify(list));
  }, hours);

test("messages wait on the device, and leave by themselves in their order", async ({
  page,
  hub,
  context,
}, info) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await ready(page);
  await row(page, "Bob Chen").click();
  await expect(button(page, "Draft a reply")).toBeEnabled();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toContainText("It tries again by itself.");
  await expect(bar(page, "This computer is offline").getByRole("button")).toHaveCount(0);
  await expect(button(page, "Draft a reply. Needs your Tutti server")).toBeDisabled();
  for (const text of ["First", "Second", "Third"]) {
    await field(page).fill(text);
    await button(page, "Send by SMS").click();
    await expect(field(page)).toHaveValue("");
  }
  await expect(waiting(page)).toHaveCount(3);
  await expect(waiting(page).first()).toContainText("Waits on this computer. Goes by SMS.");
  await page.screenshot({ path: info.outputPath("waiting.png") });

  // The field stays empty, and the other messages still wait after a new start.
  await stop(page, "Second");
  await expect(field(page)).toHaveValue("");
  await expect(field(page)).not.toBeFocused();
  await expect(waiting(page)).toHaveCount(2);
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(waiting(page)).toHaveCount(2);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  expect(await hub.sent()).toEqual([]);

  await context.setOffline(false);
  await expect(bar(page, "Your server is back")).toContainText("Your messages went out.");
  await expect.poll(hub.sent).toEqual(["sms:First", "sms:Third"]);
  await expect(waiting(page)).toHaveCount(0);
  await expect(messages(page)).toContainText("Third");
  expect(await outbox(page)).toBeNull();
  await expect(bar(page, "Your server is back")).toHaveCount(0, { timeout: 10_000 });
});

/** The hub gets the next message, and its answer is lost. Then the hub is silent for some calls. */
async function loseAnswer(page: Page, silentCalls = 0) {
  let calls = 0;
  await page.unroute("**/SendMessage");
  await page.route("**/SendMessage", async (r) => {
    calls++;
    if (calls > 1 + silentCalls) return r.continue();
    if (calls === 1) await r.fetch();
    await r.abort();
  });
  return () => calls;
}

/** Selects a file in the open chat, and leaves the sheet. */
async function attachFile(page: Page, name: string) {
  await button(page, "Attach").click();
  const chooser = page.waitForEvent("filechooser");
  await dialog(page).getByRole("button", { name: "File", exact: true }).click();
  await (await chooser).setFiles({ name, mimeType: "text/plain", buffer: Buffer.from("a file") });
  await expect(dialog(page).getByRole("list", { name: "Files" })).toContainText(name);
}

test("a message whose answer did not arrive leaves one time only", async ({ page, hub }) => {
  await row(page, "Bob Chen").click();
  const calls = await loseAnswer(page);
  await field(page).fill("One time");
  await button(page, "Send by SMS").click();
  await expect.poll(calls).toBeGreaterThan(1);
  await expect(waiting(page)).toHaveCount(0);
  await expect(messages(page).getByText("One time")).toHaveCount(1);
  await expect.poll(hub.sent).toEqual(["sms:One time"]);
});

test("a file whose answer did not arrive leaves one time only", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await attachFile(page, "plan.txt");
  const calls = await loseAnswer(page);
  await button(page, "Send 1 file by WhatsApp").click();
  await expect.poll(calls).toBeGreaterThan(1);
  await expect(waiting(page)).toHaveCount(0);
  await expect(messages(page)).toContainText("plan.txt");
  await expect(messages(page).getByRole("alert")).toHaveCount(0);
  await expect.poll(hub.sent).toHaveLength(1);
});

test("a stopped message waits again at its old place, also from a different chat", async ({
  page,
  hub,
  context,
}) => {
  await ready(page);
  await row(page, "Bob Chen").click();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  for (const text of ["First", "Second"]) {
    await field(page).fill(text);
    await button(page, "Send by SMS").click();
  }
  await stop(page, "First");
  await expect(waiting(page)).toHaveCount(1);
  await row(page, "Carol Diaz").click();
  await waitAgain(page);
  await row(page, "Bob Chen").click();
  await expect(waiting(page).first()).toContainText("First");
  await expect(waiting(page)).toHaveCount(2);
  await context.setOffline(false);
  await expect.poll(hub.sent).toEqual(["sms:First", "sms:Second"]);
});

test("a stopped message that possibly left leaves one time only when it waits again", async ({
  page,
  hub,
}) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await loseAnswer(page, 100);
  await field(page).fill("Meet at 5");
  await button(page, "Send by WhatsApp").click();
  await expect(waiting(page)).toContainText("Your server possibly has it");
  await stop(page, "Meet at 5");
  await expect(waiting(page)).toHaveCount(0);
  await waitAgain(page);
  await expect(waiting(page)).toHaveCount(1);
  await page.unroute("**/SendMessage");
  await expect(waiting(page)).toHaveCount(0);
  await expect.poll(hub.sent).toEqual(["whatsapp:Meet at 5"]);
});

test("a message that waited more than one hour asks before it leaves", async ({
  page,
  hub,
  context,
}, info) => {
  await ready(page);
  const card = messages(page).getByRole("group", { name: "A message that waited" });
  await row(page, "Bob Chen").click();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  for (const text of ["Lunch?", "See you soon"]) {
    await field(page).fill(text);
    await button(page, "Send by SMS").click();
  }
  await expect(waiting(page)).toHaveCount(2);
  await waitedHours(page, 3);
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(waiting(page)).toHaveCount(2);
  await context.setOffline(false);
  await expect(card).toHaveCount(2);
  await expect(card.first()).toContainText("Send “Lunch?”?");
  await expect(card.first()).toContainText("It waited 3 hours. It goes to Bob by SMS.");
  await page.screenshot({ path: info.outputPath("late.png") });
  for (const [name, width] of [
    ["Do not send", 114.2],
    ["Send it now", 66.3],
  ] as const)
    expect((await card.first().getByRole("button", { name, exact: true }).boundingBox())?.width).toBeCloseTo(
      width,
      0,
    );
  await card.first().getByRole("button", { name: "Do not send" }).click();
  await expect(card).toHaveCount(1);
  await expect(field(page)).toHaveValue("");
  expect(await hub.sent()).toEqual([]);
  await card.getByRole("button", { name: "Send it now" }).click();
  await expect.poll(hub.sent).toEqual(["sms:See you soon"]);
  await expect(card).toHaveCount(0);
});

test("the hub refuses a message that waited, and the user decides", async ({ page, hub, context }) => {
  await ready(page);
  await row(page, "Bob Chen").click();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  await field(page).fill("Hello");
  await button(page, "Send by SMS").click();
  await expect(waiting(page)).toHaveCount(1);
  await page.route("**/SendMessage", (r) =>
    r.fulfill({ status: 400, json: { code: "failed_precondition", message: "SMS is not connected" } }),
  );
  await context.setOffline(false);
  await expect(waiting(page).getByRole("alert")).toHaveText("Not sent. SMS is not connected.");
  await page.unroute("**/SendMessage");
  // The way back does not try again.
  await stop(page, "Hello");
  await expect(waiting(page)).toHaveCount(0);
  await button(page, "Undo, the message comes back").click();
  await expect(waiting(page).getByRole("alert")).toHaveText("Not sent. SMS is not connected.");
  expect(await hub.sent()).toEqual([]);
  await waiting(page).getByRole("button", { name: "Retry" }).click();
  await expect.poll(hub.sent).toEqual(["sms:Hello"]);
});

test("a team and a thread also keep their messages", async ({ page, hub, context }) => {
  await ready(page);
  await page
    .getByRole("button", { name: /^Climbing gear/ })
    .first()
    .click();
  await expect(messages(page)).toBeVisible();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  await field(page).fill("For the team");
  await button(page, /^Send (by|to) [^.]*$/).click();
  await expect(waiting(page)).toHaveCount(1);
  await context.setOffline(false);
  await expect.poll(async () => (await hub.sent()).join()).toContain("For the team");

  await button(page, "Threads").click();
  const thread = page.getByRole("region", { name: "Thread in Carol Diaz" });
  await expect(thread).toBeVisible();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  await thread.getByLabel("Reply in this thread").fill("In the thread");
  await thread.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  const mine = thread.getByRole("article", { name: /^You, waiting/ });
  await expect(mine).toContainText("In the thread");
  await mine.getByRole("button", { name: "Do not send" }).click();
  await expect(mine).toHaveCount(0);
  await expect(thread.getByLabel("Reply in this thread")).toHaveValue("");
  await waitAgain(page);
  await expect(mine).toHaveCount(1);
  await context.setOffline(false);
  await expect.poll(async () => (await hub.sent()).join()).toContain("In the thread");
});

test("a message of a hidden chat waits in memory only", async ({ page, hub, context }) => {
  await ready(page);
  const { chats } = await hub.call("ListChats");
  const personId = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await button(page, "Show hidden chats").click();
  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await page.getByRole("dialog").getByRole("button", { name: "Unlock", exact: true }).click();
  await row(page, "Bob Chen").click();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  await field(page).fill("A secret");
  await button(page, "Send by SMS").click();
  await expect(waiting(page)).toHaveCount(1);
  expect(await outbox(page)).toBeNull();
  await context.setOffline(false);
  await expect.poll(hub.sent).toEqual(["sms:A secret"]);
});

test("a waiting message leaves the disk when its chat was hidden on another device", async ({
  page,
  hub,
  context,
}) => {
  await ready(page);
  const { chats } = await hub.call("ListChats");
  const personId = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  await row(page, "Bob Chen").click();
  await context.setOffline(true);
  await expect(bar(page, "This computer is offline")).toBeVisible();
  await field(page).fill("A secret");
  await button(page, "Send by SMS").click();
  await expect.poll(() => outbox(page)).toContain("A secret");
  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await context.setOffline(false);
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await expect.poll(() => outbox(page)).toBeNull();
  expect(await hub.sent()).toEqual([]);
});

test("the bar tells that the server does not answer, and tries on demand", async ({ page }, info) => {
  await ready(page);
  await page.route("**/tutti.v1.*/**", (r) => r.abort());
  await page.reload();
  const silent = bar(page, "Your Tutti server does not answer");
  await expect(silent).toContainText(
    /Last contact \d?\d:\d\d.*\. You can read what this computer has kept\./,
  );
  await page.screenshot({ path: info.outputPath("server.png") });
  // On a phone, its text has two lines.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(async () => (await bar(page, "Your server does not answer").boundingBox())?.height)
    .toBeCloseTo(74, 0);
  await page.setViewportSize({ width: 1280, height: 720 });
  const tryNow = silent.getByRole("button", { name: "Try now" });
  expect((await tryNow.boundingBox())?.width).toBeAbout(84.8);
  await tryNow.click();
  await expect(bar(page, "Calling your server")).toContainText("127.0.0.1");
  await page.screenshot({ path: info.outputPath("calling.png") });
  await expect(silent).toBeVisible();
  await page.unroute("**/tutti.v1.*/**");
  await expect(bar(page, "Your server is back")).toBeVisible();
});

test("a network that does not answer has a bar, and its messages wait", async ({ page, hub }, info) => {
  const { networks } = await hub.call("ListNetworks");
  const sms = networks.find((n: { id: string }) => n.id === "sms").accounts[0].id;
  await row(page, "Bob Chen").click();
  await hub.call("SetBehavior", { network: "sms", linkError: "no answer" });
  await expect(bar(page, "SMS does not answer")).toContainText("Your SMS messages wait.");
  for (const text of ["Do not go", "Go"]) {
    await field(page).fill(text);
    await button(page, "Send by SMS").click();
    const mine = messages(page).getByRole("article").filter({ hasText: text });
    await expect(mine).toContainText("Waits for a connection");
  }
  await page.screenshot({ path: info.outputPath("network.png") });
  const first = messages(page).getByRole("article").filter({ hasText: "Do not go" });
  await (await openMore(first)).getByRole("button", { name: "Do not send" }).click();
  await expect(first).toHaveCount(0);
  await expect(field(page)).toHaveValue("Do not go");

  await hub.call("SetBehavior", { network: "sms" });
  await bar(page, "SMS does not answer").getByRole("button", { name: "Try now" }).click();
  await expect.poll(hub.sent).toEqual(["sms:Go"]);
  await expect(bar(page, "SMS does not answer")).toHaveCount(0);
  expect(sms).toBeTruthy();
});

test("a reply that waits for its network goes back to the field of its thread", async ({ page, hub }) => {
  await hub.call("SetBehavior", { network: "slack", linkError: "no answer" });
  await button(page, "Threads").click();
  const thread = page.getByRole("region", { name: "Thread in Carol Diaz" });
  const reply = thread.getByLabel("Reply in this thread");
  await reply.fill("A long reply");
  await thread.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  const mine = thread.getByRole("article").filter({ hasText: "A long reply" });
  await expect(mine).toContainText("Waits for a connection");
  await expect(reply).toHaveValue("");
  await (await openMore(mine)).getByRole("button", { name: "Do not send" }).click();
  await expect(mine).toHaveCount(0);
  await expect(reply).toHaveValue("A long reply");
  expect(await hub.sent()).toEqual([]);
});

test("Tutti tries again by itself when the user wants it", async ({ page, hub }) => {
  await openSettings(page, "Chats and messages");
  await select(page, "If sending fails", "Try again by itself, 3 times");
  await expect.poll(async () => (await hub.call("GetSettings")).settings.sendTries).toBe(3);
  await openNetwork(page, "SMS");
  await select(page, "If sending fails", "Keep it here and ask me");
  await expect.poll(async () => (await hub.call("GetSettings")).settings.networkRules.sms.sendTries).toBe(0);
  await button(page, "Chats").click();
  for (const network of ["sms", "whatsapp"])
    await hub.call("SetBehavior", { network, sendError: "busy", notSent: true });
  await openMerged(page, "Sam Rivera");
  const say = async (text: string, by: string) => {
    await sendWith(page, by);
    await field(page).fill(text);
    await button(page, `Send by ${by}`).click();
  };
  await say("Again", "WhatsApp");
  const mine = messages(page).getByRole("article").filter({ hasText: "Again" });
  await expect(mine).toContainText(/Not sent yet\. Tries again at \d?\d:\d\d/);
  await expect((await openMore(mine)).getByRole("button", { name: "Do not send" })).toBeVisible();
  await page.keyboard.press("Escape");
  await say("Asks", "SMS");
  await expect(messages(page).getByRole("alert")).toContainText("Not sent. Busy.");
});
