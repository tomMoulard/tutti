import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openSettings, test } from "./hub.ts";

const ines = { fromAddress: "+33600000071", fromName: "Inès Carrel" };
const noor = { fromAddress: "@noor", fromName: "Noor Haddad" };
const mails = "email:me@northlight.example";

/** A message comes in. The result is its ID on the network. */
const receive = async (hub: Hub, network: string, message: object): Promise<string> =>
  (await hub.call("Receive", { network, ...message })).externalId;

const thread = (page: Page) => page.getByRole("region", { name: "Thread", exact: true });
const field = (page: Page) => thread(page).getByLabel("Reply in this thread");
const chip = (page: Page, name: string) =>
  page.getByRole("group", { name: "Which threads" }).getByRole("button", { name, exact: true });

/** Inès asks something on WhatsApp, and answers it with a quote. */
async function askAndQuote(hub: Hub) {
  const replyTo = await receive(hub, "whatsapp", { ...ines, body: "Can you send me the door code?" });
  await receive(hub, "whatsapp", { ...ines, body: "I found it, it is 4412", replyTo });
  return replyTo;
}

const openInes = async (page: Page) => {
  await page.getByRole("button", { name: /^Inès Carrel, / }).click();
  await expect(messages(page)).toContainText("door code");
};

test("the quotes of WhatsApp are a thread, and a reply there quotes the last one", async ({ page, hub }) => {
  await askAndQuote(hub);
  await openInes(page);
  await expect(messages(page)).not.toContainText("4412");
  await messages(page)
    .getByRole("button", { name: /^1 reply/ })
    .click();
  await expect(thread(page)).toContainText("Replies to Inès");
  await expect(thread(page)).toContainText("Built from the quotes in this chat");
  await expect(button(page, "Reply by WhatsApp. Goes with a quote of the last reply. Change")).toBeVisible();
  await expect(thread(page).getByRole("checkbox")).toHaveCount(0);
  await field(page).fill("Good, I come at six");
  await thread(page).getByRole("button", { name: "Reply by WhatsApp", exact: true }).click();
  await expect(thread(page).getByRole("log")).toContainText("Good, I come at six");
  await expect(messages(page).getByRole("button", { name: /^2 replies/ })).toBeVisible();
  await expect(messages(page)).not.toContainText("Good, I come at six");
  await expect.poll(async () => (await hub.call("ListSent")).messages?.length).toBe(1);
  const [sent] = (await hub.call("ListSent")).messages;
  const { messages: all } = (await hub.call("ListThreads", { onlyFromQuotes: true })).threads[0];
  expect(all.at(-1).replyTo.body).toBe("I found it, it is 4412");
  expect(sent.replyTo).toBeTruthy();
});

test("a reply to a message of WhatsApp starts a thread", async ({ page, hub }) => {
  await receive(hub, "whatsapp", { ...ines, body: "Do you have the door code?" });
  await openInes(page);
  const question = messages(page).getByRole("article").filter({ hasText: "door code" });
  await question.hover();
  await question.getByRole("button", { name: "Reply in a thread" }).click();
  await field(page).fill("It is 4412");
  await field(page).press("Enter");
  await expect(messages(page).getByRole("button", { name: /^1 reply/ })).toBeVisible();
  await expect.poll(hub.sent).toEqual(["whatsapp:It is 4412"]);
});

test("a quote whose message is not in Tutti stays in the chat, in one line", async ({ page, hub }) => {
  await receive(hub, "whatsapp", { ...ines, body: "What is the door code?" });
  await receive(hub, "whatsapp", {
    ...ines,
    body: "Yes, until Friday.",
    replyTo: "unknown",
    quoteBody: "Are you still in the old flat?",
    quoteAuthor: "Inès",
  });
  await openInes(page);
  const answer = messages(page).getByRole("article").filter({ hasText: "Yes, until Friday." });
  await expect(answer.getByText("Inès: Are you still in the old flat?", { exact: true })).toBeVisible();
  await expect(answer.getByRole("button", { name: /^Open the thread/ })).toHaveCount(0);
});

test("the switch puts the quotes back in the chat", async ({ page, hub }) => {
  await askAndQuote(hub);
  await openSettings(page, "Chats and messages");
  const build = page.getByRole("switch", { name: "Build threads from quotes" });
  await expect(build).toBeChecked();
  await build.click();
  await expect.poll(async () => (await hub.call("GetSettings")).settings.quotesInChat).toBe(true);
  await button(page, "Chats").click();
  await openInes(page);
  await expect(messages(page)).toContainText("4412");
  await expect(messages(page).getByRole("button", { name: /^1 reply/ })).toHaveCount(0);
  const answer = messages(page).getByRole("article").filter({ hasText: "4412" });
  await answer.hover();
  await answer.getByRole("button", { name: "Reply", exact: true }).click();
  await expect(page.getByRole("group", { name: "Answers" })).toContainText("4412");
});

/** An email of Inès with a copy for Camille, the reply of the user, and one more email. */
async function lease(hub: Hub) {
  const mail = {
    fromAddress: "ines@northlight.example",
    fromName: "Inès Carrel",
    subject: "Lease for rue Oberkampf",
    copy: [{ address: "camille@agence.example", name: "Camille Roy" }],
  };
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  const replyTo = await receive(hub, mails, { ...mail, body: "Here is the lease. Please read clause 7." });
  let teamId = "";
  await expect(async () => {
    const { chats } = await hub.call("ListChats");
    ({ teamId } = chats.find((c: Json) => c.subject === mail.subject));
  }).toPass();
  await hub.call("SendTeamMessage", { teamId, body: "One month is what the law says." });
  await receive(hub, mails, { ...mail, body: "Clause 7 looks fine to me now.", replyTo });
}

test("the chips count the threads and show a part of them", async ({ page, hub }) => {
  await askAndQuote(hub);
  await lease(hub);
  const lamp = await receive(hub, "telegram", { ...noor, body: "Is the lamp yours?" });
  await receive(hub, "telegram", { ...noor, body: "Yes, keep it.", replyTo: lamp });
  await button(page, "Threads").click();
  await expect(page.getByText("4 threads, 4 with new replies")).toBeVisible();
  await expect(chip(page, "All 4")).toHaveAttribute("aria-pressed", "true");
  const cards = page.getByRole("region", { name: /^Thread in / });
  await expect(cards).toHaveCount(4);
  await chip(page, "From quotes 2").click();
  await expect(cards).toHaveCount(2);
  await expect(page.getByText("4 threads, 4 with new replies")).toBeVisible();
  await chip(page, "Slack 1").click();
  await expect(cards).toHaveCount(1);
  await expect(cards).toHaveAccessibleName("Thread in Carol Diaz");
  await button(page, "Mark all as read").click();
  await expect(cards).toHaveCount(0);
  await expect(page.getByText("4 threads, 3 with new replies")).toBeVisible();
  await chip(page, "New 3").click();
  await expect(cards).toHaveCount(3);
  await button(page, "Mark all as read").click();
  await expect(page.getByText("No thread is here now.")).toBeVisible();
  await expect(page.getByText("4 threads, none with new replies")).toBeVisible();

  // The read threads are rows, and a row opens its thread beside the list.
  await chip(page, "All 4").click();
  await expect(page.getByRole("heading", { name: "Read", exact: true })).toBeVisible();
  await button(page, "Is the lamp yours?. Noor Haddad, 2 messages. Noor: Yes, keep it.").click();
  await expect(thread(page)).toContainText("Replies to Noor");
});

test("a private reply in an older email goes to the person who started that email", async ({ page, hub }) => {
  await lease(hub);
  await receive(hub, mails, {
    fromAddress: "camille@agence.example",
    fromName: "Camille Roy",
    subject: "Keys of the flat",
    to: [{ address: "ines@northlight.example", name: "Inès Carrel" }],
    body: "Who has the keys?",
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, mailReply: "MAIL_REPLY_SENDER" } });
  await button(page, "Threads").click();
  const card = page.getByRole("region", { name: "Thread in Camille Roy, Inès Carrel" });
  await expect(card).toContainText("Clause 7 looks fine to me now.");
  await expect(card).toContainText("Only Inès");
  await card.getByLabel("Reply in this thread").fill("Between us");
  await card.getByLabel("Reply in this thread").press("Enter");
  await expect
    .poll(async () => (await hub.call("ListSent")).messages?.at(-1))
    .toMatchObject({ body: "Between us", to: ["ines@northlight.example"] });
});

test("an email with many people shows who gets the reply, and its title opens the chat", async ({
  page,
  hub,
}) => {
  await lease(hub);
  const mine = await receive(hub, "whatsapp", { ...ines, body: "Did you read it?" });
  await receive(hub, "whatsapp", { ...ines, body: "It is short", replyTo: mine });
  // The newest thread has its field open, so this one must not be alone.
  await expect.poll(async () => (await hub.call("ListThreads")).unread).toBe(3);
  await button(page, "Threads").click();
  const card = page.getByRole("region", { name: "Thread in Inès Carrel, Camille Roy" });
  await expect(card).toContainText("Lease for rue Oberkampf");
  await button(page, "Reply to Inès and Camille. Everyone in this email").click();
  await card.getByLabel("Reply in this thread").fill("Thank you both");
  await button(page, "Chats").click();
  await button(page, "Threads").click();
  // The draft keeps its field open.
  await expect(card.getByLabel("Reply in this thread")).toHaveValue("Thank you both");
  await button(page, "Open the chat Inès Carrel, Camille Roy").click();
  await expect(page.getByRole("heading", { name: "Inès Carrel, Camille Roy" })).toBeVisible();
});

test("a thread where other people talk is a row with its number", async ({ page, hub }) => {
  const { groupId } = await hub.call("CreateGroup", {
    network: "telegram",
    title: "Climbing club",
    members: [
      { address: "@noor", name: "Noor Haddad" },
      { address: "@theo", name: "Theo Okafor" },
    ],
  });
  const replyTo = await receive(hub, "telegram", { ...noor, groupId, body: "Who comes?" });
  await receive(hub, "telegram", {
    fromAddress: "@theo",
    fromName: "Theo Okafor",
    groupId,
    body: "I do",
    replyTo,
  });
  await button(page, "Threads").click();
  await expect(page.getByRole("heading", { name: "Other threads" })).toBeVisible();
  await expect(button(page, "Who comes?. Climbing club, 2 messages. Theo: I do")).toContainText("1");
});

/** The number at the chat of Inès, for the hub. */
const unreadOfInes = async (hub: Hub) =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Inès Carrel").unread ?? 0;

test("“Mark as read” outside the chat also reads its threads", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, middleClick: "CHAT_ACTION_READ" } });
  const replyTo = await askAndQuote(hub);
  await page.reload();
  const row = page.getByRole("button", { name: /^Inès Carrel, / });
  await expect(row).toHaveAccessibleName(/2 unread/);
  await row.click({ button: "middle" });
  await expect.poll(() => unreadOfInes(hub)).toBe(0);

  // The button of a notification.
  await receive(hub, "whatsapp", { ...ines, body: "Did you get it?", replyTo });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: Json) => c.title === "Inès Carrel");
  await expect.poll(() => unreadOfInes(hub)).toBe(1);
  const press = `personId/${personId}#read@${Date.now()}`;
  await page.goto(new URL(`/?chat=${encodeURIComponent(press)}`, page.url()).href);
  await expect.poll(() => unreadOfInes(hub)).toBe(0);
});

test("a reply that did not leave says so in the list, and a different network can send it", async ({
  page,
  hub,
}) => {
  await askAndQuote(hub);
  await receive(hub, "sms", { ...ines, fromName: "Inès", body: "Or by SMS" });
  await expect(page.getByRole("button", { name: /^Inès, / })).toBeVisible();
  const { chats } = await hub.call("ListChats");
  const [keepPersonId, mergePersonId] = ["Inès Carrel", "Inès"].map(
    (title) => chats.find((c: Json) => c.title === title).personId,
  );
  await hub.call("MergePersons", { keepPersonId, mergePersonId });
  await hub.call("SetBehavior", { network: "whatsapp", sendError: "offline" });
  await openInes(page);
  await messages(page)
    .getByRole("button", { name: /^1 reply/ })
    .click();
  await field(page).fill("At 17:30.");
  await field(page).press("Enter");
  await expect(thread(page)).toContainText("Not sent. Offline.");
  await button(page, "Threads").click();
  await page
    .getByRole("button", { name: /^Can you send me the door code\?.*Not sent\. Open to retry\.$/ })
    .click();
  await button(page, "Send by SMS instead").click();
  await expect.poll(hub.sent).toEqual(["sms:At 17:30."]);
});

test("only the thread beside a chat has the black send button, until the chat has a message", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  const [black, soft] = ["rgb(24, 25, 27)", "rgb(239, 239, 237)"];
  const send = button(page, "Send by Slack");
  await expect(send).toHaveCSS("background-color", black);
  await messages(page)
    .getByRole("button", { name: /^2 replies/ })
    .click();
  await expect(thread(page).getByRole("button", { name: "Reply by Slack", exact: true })).toHaveCSS(
    "background-color",
    black,
  );
  await expect(send).toHaveCSS("background-color", soft);
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await expect(send).toHaveCSS("background-color", black);
});

test("the assistant drafts a reply in a thread from this thread only", async ({ page, hub }) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await askAndQuote(hub);
  await receive(hub, "whatsapp", { ...ines, body: "Did you see the window?" });
  await openInes(page);
  await messages(page)
    .getByRole("button", { name: /^1 reply/ })
    .click();
  const asked = page.waitForRequest("**/DraftReply");
  await thread(page).getByRole("button", { name: "Draft a reply" }).click();
  expect((await asked).postDataJSON().threadId).toBeTruthy();
  await expect(field(page)).toHaveValue("Fake draft from 2 messages.");
  await thread(page).getByRole("button", { name: "Clear the draft" }).click();
  await expect(field(page)).toHaveValue("");
  expect(await hub.sent()).toEqual([]);
});

test("a thread on a phone has a way back, and opens at its last message", async ({ page, hub }, info) => {
  const replyTo = await askAndQuote(hub);
  for (let i = 1; i <= 15; i++)
    await receive(hub, "whatsapp", { ...ines, body: `Answer ${i}, with some more words.`, replyTo });
  await page.setViewportSize({ width: 390, height: 844 });
  await openInes(page);
  await messages(page)
    .getByRole("button", { name: /^16 replies/ })
    .click();
  await expect(thread(page).getByText("Answer 15, with some more words.")).toBeInViewport();
  await page.screenshot({ path: info.outputPath("thread.png") });
  await expect(button(page, "Close the thread")).toHaveCount(0);
  await button(page, "Back").click();
  await expect(thread(page)).toHaveCount(0);
  await expect(messages(page)).toBeVisible();
});
