import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openActions, openSettings, test } from "./hub.ts";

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

const openInesMail = (page: Page) => page.getByRole("button", { name: /^Inès Carrel, / }).click();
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
  await (await openActions(question)).getByRole("button", { name: "Reply in a thread" }).click();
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

test("a reply to one person in a thread says the same before and after it leaves", async ({ page, hub }) => {
  await lease(hub);
  const camille = { fromAddress: "camille@agence.example", fromName: "Camille Roy" };
  const to = [{ address: "ines@northlight.example", name: "Inès Carrel" }];
  await expect.poll(hub.sent).toHaveLength(1);
  const replyTo = (await hub.call("ListSent")).messages[0].externalId;
  await receive(hub, mails, {
    ...camille,
    to,
    subject: "Lease for rue Oberkampf",
    body: "I agree.",
    replyTo,
  });
  await receive(hub, mails, { ...camille, to, subject: "Keys of the flat", body: "Who has the keys?" });
  await button(page, "Threads").click();
  const card = page.getByRole("region", { name: "Thread in Camille Roy, Inès Carrel" });
  const field = card.getByLabel("Reply in this thread");
  const line = card.getByRole("button", { name: /Change people$/ });
  const bubble = (body: string) => card.getByRole("article").filter({ hasText: body });

  await line.click();
  const people = page.getByRole("dialog", { name: "Who gets this reply" });
  await people.getByRole("group", { name: "Inès Carrel" }).getByRole("button", { name: "Out" }).click();
  await people.getByRole("button", { name: "Done" }).click();
  await expect(line).toHaveAccessibleName(/^This reply goes to Camille\./);
  await field.fill("To Camille alone");
  await field.press("Enter");
  await expect(bubble("To Camille alone").getByText("Camille got this", { exact: true })).toBeVisible();

  await button(page, "Reply to only Inès").click();
  await expect(line).toHaveAccessibleName(/^This reply goes to Only Inès\./);
  await field.fill("To Inès alone");
  await field.press("Enter");
  await expect(bubble("To Inès alone").getByText("Only Inès got this", { exact: true })).toBeVisible();

  await button(page, "Open the chat Camille Roy, Inès Carrel").click();
  const inChat = (body: string) => messages(page).getByRole("article").filter({ hasText: body });
  await expect(inChat("To Inès alone")).toContainText("Camille does not see it. Also in your chat with Inès");
  await expect(inChat("To Camille alone")).not.toContainText("does not see it");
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

test("a card with a draft keeps its field open when a different thread is newer", async ({ page, hub }) => {
  await askAndQuote(hub);
  await button(page, "Threads").click();
  const draft = page
    .getByRole("region", { name: "Thread in Inès Carrel" })
    .getByLabel("Reply in this thread");
  await draft.fill("Thank you");
  const lamp = await receive(hub, "telegram", { ...noor, body: "Is the lamp yours?" });
  await receive(hub, "telegram", { ...noor, body: "Yes, keep it.", replyTo: lamp });
  await button(page, "Chats").click();
  await button(page, "Threads").click();
  await expect(page.getByRole("region", { name: /^Thread in / }).first()).toHaveAccessibleName(
    "Thread in Noor Haddad",
  );
  await expect(draft).toHaveValue("Thank you");
});

test("the row of the replies has the focus again after its thread closes", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  const row = messages(page).getByRole("button", { name: /^2 replies/ });
  await row.click();
  await button(page, "Close the thread").click();
  await expect(thread(page)).toHaveCount(0);
  await expect(row).toBeFocused();
});

test("the field of a thread looks as in the mockups", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  await messages(page)
    .getByRole("button", { name: /^2 replies/ })
    .click();
  const also = thread(page).getByRole("checkbox", { name: "Also show in Carol Diaz" });
  const box = also.locator("> *").first();
  await expect(box).toHaveCSS("width", "20px");
  await expect(box).toHaveCSS("height", "20px");
  await expect(box).toHaveCSS("border-radius", "2.5px");
  const left = async (of: Locator) => (await of.boundingBox())?.x ?? 0;
  expect((await left(also.getByText("Also show in"))) - (await left(box))).toBe(30);

  // The frame stays the same while the user writes.
  await field(page).fill("Hello");
  await expect(field(page)).toBeFocused();
  const frame = thread(page).locator("[data-composer] > *", { has: page.getByLabel("Reply in this thread") });
  await expect(frame).toHaveCSS("border-color", "rgb(196, 197, 194)");
  await expect(frame).toHaveCSS("box-shadow", "none");

  const line = thread(page).getByRole("button", { name: /^Reply by Slack\..* Change$/ });
  await expect(line.getByText("Slack", { exact: true })).toHaveCSS("line-height", "20.25px");
  await expect(line.getByText("To Carol", { exact: true })).toHaveCSS("line-height", "17.55px");
  await line.click();
  await expect(page.getByRole("menu", { name: "Send with" })).toBeVisible();
  await page.mouse.move(5, 5);
  await expect(line).toHaveCSS("background-color", "rgb(239, 239, 237)");
  await page.keyboard.press("Escape");
  await expect(line).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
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
  await expect(send.locator("svg")).toHaveAttribute("stroke", "#18191B");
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
  // The same button writes another one, and the user changes the text in the field.
  await expect(thread(page).getByRole("button", { name: "Draft a reply" })).toBeVisible();
  await expect(thread(page).getByRole("button", { name: "Clear the draft" })).toHaveCount(0);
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

const theo = { network: "slack", fromAddress: "U0THEO", fromName: "Theo Martin" };
const noorOnSlack = { network: "slack", fromAddress: "U0NOOR", fromName: "Noor Haddad" };
const jonas = { network: "whatsapp", fromAddress: "+33600000081", fromName: "Jonas Keller" };
const priya = { network: "sms", fromAddress: "+33600000082", fromName: "Priya Shah" };

/** A team on three networks. Priya did not get its question, and the other people answer it. */
async function askTeam(hub: Hub) {
  const members = [theo, noorOnSlack, jonas, priya];
  for (const m of members) await hub.call("Receive", { ...m, body: "Hello" });
  const idOf = async (name: string) =>
    (await hub.call("ListChats")).chats.find((c: Json) => c.title === name)?.personId;
  for (const m of members) await expect.poll(() => idOf(m.fromName)).toBeTruthy();
  const { team } = await hub.call("CreateTeam", {
    name: "Studio move",
    acceptRelay: true,
    members: await Promise.all(
      members.map(async (m) => ({ personId: await idOf(m.fromName), network: m.network })),
    ),
  });
  await expect.poll(hub.sent).toHaveLength(3); // Each network gets the note about the team.
  await hub.call("SetBehavior", { network: "sms", sendError: "offline" });
  await hub.call("SendTeamMessage", { teamId: team.id, body: "Who can help on Friday?" });
  const copy = async (network: string) =>
    (await hub.call("ListSent")).messages.find(
      (m: Json) => m.network === network && m.body.includes("Who can help"),
    );
  await expect.poll(async () => (await copy("slack")) && (await copy("whatsapp"))).toBeTruthy();
  const answer = async (from: typeof theo, body: string) => {
    const { conversationId, externalId } = await copy(from.network);
    await hub.call("Receive", { ...from, groupId: conversationId, body, replyTo: externalId });
  };
  await answer(theo, "I can");
  await answer(noorOnSlack, "Me too");
  await answer(jonas, "I bring the boxes");
  const { conversationId, externalId } = await copy("slack");
  await hub.call("ReactReceived", { ...noorOnSlack, conversationId, externalId, emoji: "🎉" });
}

const question = (place: Locator) =>
  place.getByRole("article").filter({ hasText: "Who can help on Friday?" });

test("a thread of a team says who gets a quote, and leaves the reactions and the failure in the chat", async ({
  page,
  hub,
}) => {
  // The card of a new thread, on a phone.
  await page.setViewportSize({ width: 390, height: 844 });
  await askTeam(hub);
  await page.reload();
  await button(page, "Threads").first().click();
  await expect(page.getByRole("region", { name: "Thread in Studio move" })).toContainText("Two with a quote");

  await page.setViewportSize({ width: 1360, height: 960 });
  await page.reload();
  await page.getByRole("button", { name: /^Studio move/ }).click();
  // The name and the people are near each other, in the middle of the head.
  const heading = page.getByRole("heading", { name: "Studio move" });
  const people = page.getByText(/^((Noor|Jonas|Priya|Theo)(, |$)){4}$/);
  await expect(people).toBeVisible();
  expect((await heading.boundingBox())?.y).toBeCloseTo(11.75, 1);
  expect((await people.boundingBox())?.y).toBeCloseTo(36.4, 1);
  await expect(page.getByText("Priya did not get this. Offline.")).toHaveCount(1);
  await expect(question(messages(page))).toContainText("🎉");
  await messages(page)
    .getByRole("button", { name: /^3 replies/ })
    .click();
  await expect(thread(page)).toContainText("Jonas and Priya get it with a quote");
  await expect(question(thread(page))).toBeVisible();
  await expect(question(thread(page))).not.toContainText("🎉");
  await expect(question(thread(page))).not.toContainText("did not get this");

  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await page.getByRole("button", { name: /^Studio move/ }).click();
  await messages(page)
    .getByRole("button", { name: /^3 replies/ })
    .click();
  await expect(thread(page)).toContainText("Jonas, Priya: as a quote");
});

test("a card of a thread shows the first message without its file, and the subject of an email", async ({
  page,
  hub,
}) => {
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  const from = { fromAddress: "ines@northlight.example", fromName: "Inès Carrel" };
  const files = [{ name: "Plan A.pdf", mediaType: "application/pdf", data: "JVBERi0=" }];
  const replyTo = await receive(hub, mails, { ...from, subject: "Floor plans", body: "Which one?", files });
  await receive(hub, mails, { ...from, subject: "Floor plans", body: "I prefer A.", replyTo });
  await openInesMail(page);
  await expect(messages(page)).toContainText("Plan A.pdf");
  await button(page, "Threads").first().click();
  const card = page.getByRole("region", { name: "Thread in Inès Carrel" });
  await expect(card.getByRole("button", { name: "Open the chat Inès Carrel" })).toContainText("Floor plans");
  await expect(card.getByRole("log")).toContainText("Floor plansWhich one?");
  await expect(card).not.toContainText("Plan A.pdf");
});

test("a file is as wide as the text below it on a phone, and the mark of a sent message is small", async ({
  page,
  hub,
}) => {
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  const from = { fromAddress: "ines@northlight.example", fromName: "Inès Carrel" };
  const files = [{ name: "Plan A.pdf", mediaType: "application/pdf", data: "JVBERi0=" }];
  const body = "Here are the floor plans of the two flats that we saw on Monday, with their prices.";
  await receive(hub, mails, { ...from, subject: "Floor plans", body, files });
  await page.setViewportSize({ width: 390, height: 844 });
  await openInesMail(page);
  const boxOf = async (l: Locator) => {
    const box = await l.boundingBox();
    if (!box) throw new Error("it is not on the page");
    return box;
  };
  const article = messages(page).getByRole("article").first();
  const download = await boxOf(article.getByRole("button", { name: "Download Plan A.pdf" }));
  const bubble = await boxOf(article.getByText(body, { exact: true }));
  // The card ends where the bubble ends: 15 after the text, and 9 after the button.
  expect(bubble.x + bubble.width + 15).toBeCloseTo(download.x + download.width + 9, 0);
  await expect(article.getByRole("button", { name: /^Open Plan A/ }).locator("svg")).toHaveAttribute(
    "width",
    "24",
  );

  await page.getByLabel("Message", { exact: true }).fill("Thank you");
  await button(page, "Send by Email").click();
  const mark = button(page, "Sent. Show when").locator("svg");
  await expect(mark).toHaveAttribute("width", "16");
  await expect(mark).toHaveAttribute("stroke-width", "1.8");
});
