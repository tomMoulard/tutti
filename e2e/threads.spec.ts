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
  await expect(thread(page)).toContainText("Replies to Inès Carrel");
  await expect(thread(page)).toContainText("Built from the quotes in this chat");
  await expect(button(page, "WhatsApp. Goes with a quote of the last reply. Change")).toBeVisible();
  await expect(thread(page).getByRole("checkbox")).toHaveCount(0);
  await field(page).fill("Good, I come at six");
  await thread(page).getByRole("button", { name: "Reply by WhatsApp" }).click();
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
  await expect(thread(page)).toContainText("Replies to Noor Haddad");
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
