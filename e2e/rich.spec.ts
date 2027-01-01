import { readFile } from "node:fs/promises";
import type { Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  messages,
  nextMessage,
  openActions,
  openMerged,
  sendWith,
  test,
  user,
} from "./hub.ts";

const ines = { network: "whatsapp", fromAddress: "+33611111111", fromName: "Inès Carrel" };
const noor = { network: "whatsapp", fromAddress: "+33622222222", fromName: "Noor" };
const theo = { network: "whatsapp", fromAddress: "+33633333333", fromName: "Theo" };
const train = { poll: { question: "Which train on Saturday?", answers: ["08:46", "10:12", "12:46"] } };
const start = new Date(new Date().getFullYear() + 1, 0, 9, 10);
const weekend = {
  event: { name: "Weekend in Lille", start: start.toISOString(), place: "Gare du Nord, by the big clock" },
};
const chat = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}, `) });
const card = (page: Page, name: string) => messages(page).getByRole("group", { name, exact: true });
const sentCards = async (hub: Hub) =>
  ((await hub.call("ListSent")).messages ?? []).filter((m: Json) => m.card).map((m: Json) => m.card);

/** A WhatsApp group with three people. */
async function group(hub: Hub) {
  const members = [ines, noor, theo].map((p) => ({ address: p.fromAddress, name: p.fromName }));
  const { groupId } = await hub.call("CreateGroup", {
    network: "whatsapp",
    title: "Weekend in Lille",
    members,
  });
  return groupId as string;
}

/** The votes of the people, each one for one answer. */
async function answer(hub: Hub, at: Json, votes: [typeof ines, number][]) {
  for (const [who, choice] of votes) {
    const { fromAddress, fromName } = who;
    const { conversationId, externalId } = at;
    const place = { network: "whatsapp", conversationId, externalId };
    await hub.call("AnswerReceived", { ...place, fromAddress, fromName, choices: [choice] });
  }
}
/** Opens the pane with a poll, an event, or a GIF. */
async function add(page: Page, what: "Poll" | "Event" | "GIF") {
  await button(page, "Attach").click();
  await dialog(page).getByRole("button", { name: what }).click();
  await expect(dialog(page)).toHaveAccessibleName("Add to the chat");
}
async function writePoll(page: Page, question: string, answers: string[]) {
  const pane = dialog(page);
  await pane.getByLabel("Question").fill(question);
  for (const [i, text] of answers.entries()) {
    const field = pane.getByLabel(`Answer ${i + 1}`, { exact: true });
    if ((await field.count()) === 0) await button(page, "Add an answer").click();
    await field.fill(text);
  }
}
async function plan(page: Page, name: string, date: string, time = "") {
  await dialog(page).getByLabel("Name").fill(name);
  await dialog(page).getByLabel("Date").fill(date);
  await dialog(page).getByLabel("Time").fill(time);
}

test("answers a poll and an event of a group", async ({ page, hub }, info) => {
  const groupId = await group(hub);
  const poll = await hub.call("Receive", { ...ines, groupId, card: train });
  await answer(hub, poll, [
    [ines, 0],
    [noor, 0],
    [theo, 1],
  ]);
  const event = await hub.call("Receive", { ...noor, groupId, card: weekend });
  await answer(hub, event, [
    [ines, 0],
    [theo, 1],
  ]);
  await chat(page, "Weekend in Lille").click();
  await expect(page.getByText("WhatsApp group. Inès, Noor, Theo and you")).toBeVisible();
  await expect(page.getByLabel("Message", { exact: true })).toHaveAttribute(
    "placeholder",
    "Message to the group",
  );

  const votes = card(page, "Poll: Which train on Saturday?");
  await expect(votes).toContainText("Pick one");
  await expect(votes).toContainText("3 people voted");
  const early = votes.getByRole("checkbox", { name: /^08:46/ });
  const late = votes.getByRole("checkbox", { name: /^12:46/ });
  await expect(early).toContainText("Inès, Noor");
  await early.click();
  await expect(early).toContainText("Inès, Noor, you");
  await expect(votes).toContainText("4 people voted");
  // One answer takes the place of the other one, and a second press takes it back.
  await late.click();
  await expect(late).toBeChecked();
  await expect(late).toContainText("You");
  await expect(early).not.toBeChecked();
  await late.click();
  await expect(late).not.toBeChecked();
  await expect(votes).toContainText("3 people voted");

  const party = card(page, "Event: Weekend in Lille");
  await expect(party).toContainText("Gare du Nord, by the big clock");
  await expect(party).toContainText("Inès going. Theo maybe");
  const mine = party.getByRole("group", { name: "Your answer" });
  await mine.getByRole("button", { name: "Going" }).click();
  await expect(party).toContainText("Inès, you going. Theo maybe");
  await mine.getByRole("button", { name: "Going" }).click();
  await expect(party).toContainText("Inès going. Theo maybe");
  await page.screenshot({ path: info.outputPath("cards.png") });
  await add(page, "Poll");
  await writePoll(page, "Who books the restaurant?", ["Inès", "Me"]);
  // The text is beside the icon, and not beside its larger touch area.
  const left = async (what: Locator) => (await what.boundingBox())?.x ?? 0;
  const place = dialog(page).getByText("To Weekend in Lille");
  expect((await left(place)) - (await left(dialog(page).getByText("Question")))).toBeCloseTo(31, 0);
  await page.keyboard.press("Escape");

  await page.getByLabel("Message", { exact: true }).fill("See you there");
  await nextMessage(page).click();
  await button(page, "Send later").click();
  await expect(dialog(page)).toContainText("If you write to the group before then, Tutti asks again.");
  await page.keyboard.press("Escape");

  const file = page.waitForEvent("download");
  await expect(messages(page).getByRole("button", { name: /^Add to calendar/ })).toHaveCount(0);
  const message = messages(page)
    .getByRole("article")
    .filter({ has: page.getByRole("group", { name: "Event: Weekend in Lille", exact: true }) });
  const sheet = await openActions(message);
  await sheet.getByRole("button", { name: "Add to calendar" }).click();
  expect((await file).suggestedFilename()).toBe("event.ics");
});

test("sends a poll, and answers it", async ({ page, hub }) => {
  await chat(page, "Dan Okafor").click();
  await page.getByLabel("Message", { exact: true }).fill("The text stays");
  await add(page, "Poll");
  const pane = dialog(page);
  const send = button(page, "Send the poll by Telegram");
  await expect(pane).toContainText("Needs a question and 2 answers");
  await expect(send).toBeDisabled();
  await expect(send).toHaveCSS("background-color", "rgb(138, 140, 144)");
  await writePoll(page, "Who brings the board?", ["Me", "Me", "Nobody"]);
  await expect(pane).toContainText("Needs different answers");
  await button(page, "Remove Answer 2").click();
  await expect(pane.getByLabel("Answer 2", { exact: true })).toHaveValue("Nobody");
  await expect(button(page, "Remove Answer 2")).toHaveCount(0);
  await page.getByRole("switch", { name: "Several answers" }).click();
  await expect(pane).toContainText("To Dan");
  await expect(pane).not.toContainText("as a numbered list");
  await send.click();
  await expect(pane).toHaveCount(0);
  const poll = card(page, "Poll: Who brings the board?");
  await expect(poll).toContainText("Pick one or more");
  await expect(poll).toContainText("No votes yet");
  await expect(poll).toHaveCSS("width", "311px");
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("The text stays");
  await expect
    .poll(() => sentCards(hub))
    .toEqual([{ poll: { question: "Who brings the board?", answers: ["Me", "Nobody"], several: true } }]);
  await poll.getByRole("checkbox", { name: /^Me/ }).click();
  await poll.getByRole("checkbox", { name: /^Nobody/ }).click();
  await expect(poll.getByRole("checkbox", { checked: true })).toHaveCount(2);
  await expect(poll).toContainText("1 person voted");
});

test("a network without polls and events gets a text, and the pane says it before", async ({ page, hub }) => {
  await chat(page, "Bob Chen").click();
  await add(page, "Poll");
  await writePoll(page, "Which day?", ["Friday", "Sunday"]);
  await expect(dialog(page)).toContainText("To Bob, as a numbered list");
  await button(page, "Send the poll by SMS").click();
  await expect.poll(async () => (await hub.sent())[0]).toMatch(/^sms:Which day\?\n1\. Friday\n2\. Sunday/);

  await add(page, "Event");
  await expect(dialog(page)).toContainText("Needs a name and a date");
  await plan(page, "Dinner", "2027-01-09", "20:00");
  await dialog(page).getByLabel("Place").fill("Old town");
  await expect(dialog(page)).toContainText("To Bob, as a line of text");
  const file = page.waitForEvent("download");
  await button(page, "Send the event by SMS").click();
  expect((await file).suggestedFilename()).toBe("event.ics");
  await expect(card(page, "Event: Dinner")).toContainText("Old town");
  await expect.poll(async () => (await hub.sent())[1]).toMatch(/^sms:Dinner.*Old town/s);
});

test("an event leaves for WhatsApp without the calendar of the user", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await page.keyboard.press("Alt+Shift+d");
  await plan(page, "Climbing day", "2027-01-09");
  // WhatsApp has no event for a complete day.
  await expect(dialog(page)).toContainText("as a calendar invite");
  await plan(page, "Climbing day", "2027-01-09", "08:30");
  await expect(dialog(page)).not.toContainText("as a calendar invite");
  await page.getByRole("switch", { name: "Add to your calendar" }).click();
  let files = 0;
  page.on("download", () => files++);
  await button(page, "Send the event by WhatsApp").click();
  await expect(card(page, "Event: Climbing day")).toContainText("No place yet");
  await expect(card(page, "Event: Climbing day")).toContainText("You going");
  await expect.poll(async () => (await sentCards(hub))[0]?.event?.name).toBe("Climbing day");
  expect(files).toBe(0);
});

test("finds a GIF, plays it, and sends it", async ({ page, hub }, info) => {
  await chat(page, "Dan Okafor").click();
  await button(page, "Emoji").click();
  await page.getByRole("group", { name: "Emoji or GIF" }).getByRole("button", { name: "GIF" }).click();
  const pane = dialog(page);
  const found = pane.getByRole("group", { name: "GIFs" }).getByRole("button");
  await expect(found).toHaveCount(6);
  await expect(pane).toContainText("Pick a GIF first");
  await pane.getByLabel("Search GIFs").fill("nothing like this");
  await expect(pane).toContainText("No GIF for these words.");
  // The empty grid keeps its space between the field and the words.
  const field = await pane.getByLabel("Search GIFs").locator("..").boundingBox();
  const words = await pane.getByText("No GIF for these words.", { exact: true }).boundingBox();
  expect(field?.height).toBe(46);
  expect((words?.y ?? 0) - (field?.y ?? 0) - 46).toBe(32);
  await pane.getByLabel("Search GIFs").fill("train");
  await expect(found).toHaveCount(1);
  await expect(found.locator("canvas")).toBeVisible();
  expect((await found.boundingBox())?.width).toBeLessThan(180);
  await expect(pane.getByText("Tap one to play it. Nothing is sent yet.", { exact: true })).toBeVisible();
  await found.click();
  await expect(found).toHaveAttribute("aria-pressed", "true");
  await expect(found.locator("img")).toBeVisible();
  // A second press takes the choice back.
  await found.click();
  await expect(found).toHaveAttribute("aria-pressed", "false");
  await expect(pane).toContainText("Pick a GIF first");
  await found.click();
  await page.screenshot({ path: info.outputPath("gif.png") });
  await button(page, "Send the GIF by Telegram").click();
  await expect(pane).toHaveCount(0);

  // It stands still in the chat until the user plays it.
  await button(page, "Play the GIF").click();
  await expect(button(page, "Stop the GIF").locator("img")).toBeVisible();
  await expect(button(page, /^Open .*\.gif$/)).toHaveCount(0);
  await button(page, "Stop the GIF").click();
  await expect(button(page, "Play the GIF").locator("canvas")).toBeVisible();
  await expect(button(page, /^Open .*\.gif$/)).toHaveCount(0);
  await expect(chat(page, "Dan Okafor")).toContainText("You sent a GIF");
  await page.screenshot({ path: info.outputPath("gif-in-chat.png") });
  await expect.poll(hub.sent).toHaveLength(1);

  // A network without files gets no GIF.
  await chat(page, "Bob Chen").click();
  await expectTarget(page, "SMS");
  await page.keyboard.press("Alt+v");
  await found.first().click();
  await expect(pane).toContainText("SMS cannot carry files");
  await expect(button(page, "Send the GIF by SMS")).toBeDisabled();
});

/** A GIF of 3 by 3 pixels, clear around a pink one. */
const clearGif = "R0lGODlhAwADAIAAAAAAANlwiiH5BAEAAAAALAAAAAADAAMAAAIEhBEHBQA7";

test("a GIF without a background shows directly on the chat", async ({ page, hub }) => {
  const sun = { name: "sun.gif", mediaType: "image/gif", data: clearGif, gif: true };
  await hub.call("Receive", { ...ines, files: [sun] });
  await chat(page, "Inès Carrel").click();
  const gif = button(page, "Play the GIF");
  await expect(gif).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  await expect(gif.locator("canvas")).toHaveCSS("object-fit", "contain");
});

test("a group without a list of its members shows only the people that Tutti knows", async ({
  page,
  hub,
}) => {
  const { groupId } = await hub.call("CreateGroup", { network: "telegram", title: "Chess club" });
  const zoe = { network: "telegram", fromAddress: "@zoe", fromName: "Zoe Martin" };
  await hub.call("Receive", { ...zoe, groupId, body: "Hello all" });
  await chat(page, "Chess club").click();
  await expect(messages(page).getByText("Hello all")).toBeVisible();
  await expect(page.getByText("Zoe", { exact: true }).first()).toBeVisible();
  await expect(page.getByText(/and you$/)).toHaveCount(0);
});

test("in the dark theme, the knob of a switch that is off is dark", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await chat(page, "Dan Okafor").click();
  await add(page, "Poll");
  const knob = dialog(page).getByRole("switch", { name: "Several answers" }).locator("div").last();
  await expect(knob).toHaveCSS("background-color", "rgb(28, 29, 32)");
});

test("your own card in a group has the icon of its network in the chat list", async ({ page, hub }) => {
  const groupId = await group(hub);
  await hub.call("Receive", { ...ines, groupId, body: "Who comes?" });
  await chat(page, "Weekend in Lille").click();
  await add(page, "Poll");
  await writePoll(page, "Who drives?", ["Me", "Inès"]);
  await button(page, "Send the poll by WhatsApp: Weekend in Lille").click();
  const row = chat(page, "Weekend in Lille");
  await expect(row).toContainText("Who drives?");
  await page.reload();
  await expect(row).toContainText("Who drives?");
  await expect(row.locator("[data-network=whatsapp]")).toBeVisible();
});

test("a phone shows only the people of a group, and the pane as a sheet", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await hub.call("Receive", { ...ines, groupId: await group(hub), card: train });
  await chat(page, "Weekend in Lille").click();
  await expect(page.getByText("Inès, Noor, Theo and you", { exact: true })).toBeVisible();
  await button(page, "Add").click();
  await dialog(page).getByRole("button", { name: "Event" }).click();
  await plan(page, "Dinner in the old town", "2027-01-09", "20:00");
  await expect(dialog(page)).toContainText("To Weekend in Lille");
  const width = async (label: string) => (await dialog(page).getByLabel(label).boundingBox())?.width;
  expect(await width("Date")).toBe(await width("Time"));
});

/** A team with a person on SMS and a person on Telegram. */
async function boardGames(hub: Hub) {
  const { chats } = await hub.call("ListChats");
  const member = (name: string, network: string) => ({
    personId: chats.find((c: Json) => c.title === name).personId,
    network,
  });
  const members = [member("Bob Chen", "sms"), member("Dan Okafor", "telegram")];
  await hub.call("CreateTeam", { name: "Board games", members, acceptRelay: true });
}

test("a team tells what each of its networks gets", async ({ page, hub }) => {
  await boardGames(hub);
  await chat(page, "Board games").click();
  await add(page, "Poll");
  await writePoll(page, "Chess or go?", ["Chess", "Go"]);
  await expect(dialog(page)).toContainText("SMS gets a numbered list");
  await expect(dialog(page)).not.toContainText("Telegram gets");
  await dialog(page).getByRole("button", { name: "GIF" }).click();
  await dialog(page).getByRole("group", { name: "GIFs" }).getByRole("button").first().click();
  await expect(dialog(page)).toContainText("To 2 people. SMS gets only the name of a file.");
});

test("a poll that answers a message leaves Signal as text, and the pane says it before", async ({
  page,
  hub,
}) => {
  await hub.call("Receive", { ...ines, network: "signal", body: "What do we eat?" });
  await chat(page, "Inès Carrel").click();
  await add(page, "Poll");
  await writePoll(page, "Lunch?", ["Pizza", "Soup"]);
  await expect(dialog(page)).toContainText("To Inès");
  await expect(dialog(page)).not.toContainText("as a numbered list");
  await dialog(page).getByRole("button", { name: "Close" }).click();
  const question = messages(page).getByRole("article").filter({ hasText: "What do we eat?" });
  await (await openActions(question)).getByRole("button", { name: "Reply in a thread" }).click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByRole("button", { name: "Attach" }).click();
  await dialog(page).getByRole("button", { name: "Poll" }).click();
  await writePoll(page, "Lunch?", ["Pizza", "Soup"]);
  await expect(dialog(page)).toContainText("To Inès, as a numbered list");
});

test("a forward of a poll tells what the network gets", async ({ page, hub }) => {
  await hub.call("Receive", { ...ines, card: train });
  await chat(page, "Inès Carrel").click();
  await card(page, "Poll: Which train on Saturday?").hover();
  await button(page, "Forward").last().click();
  const sheet = page.getByRole("dialog", { name: "Forward" });
  await sheet.getByLabel("Find a person or a team").fill("bob");
  await sheet.getByRole("checkbox", { name: /^Bob Chen/ }).click();
  await expect(sheet).toContainText("SMS gets a numbered list.");
});

test("two events without a connection are two events in the calendar", async ({ page, context }) => {
  await chat(page, "Dan Okafor").click();
  await expectTarget(page, "Telegram");
  await context.setOffline(true);
  const ids = [];
  for (const name of ["Dinner", "Climbing"]) {
    await page.keyboard.press("Alt+Shift+d");
    await plan(page, name, "2027-01-09", "20:00");
    const file = page.waitForEvent("download");
    await button(page, "Send the event by Telegram").click();
    const text = (await readFile(await (await file).path(), "utf8")).replaceAll("\r\n ", "");
    ids.push(/UID:(.*)@tutti/.exec(text)?.[1]);
  }
  expect(ids[0]).toBeTruthy();
  expect(ids[1]).toBeTruthy();
  expect(ids[0]).not.toBe(ids[1]);
  await context.setOffline(false);
});

test("shows the contacts that a person shared", async ({ page, hub }) => {
  const taxi = { name: "Lille Taxi", phones: ["+33320000000"] };
  const hotel = { name: "Hotel", emails: ["desk@hotel.example"] };
  await hub.call("Receive", { ...ines, card: { contacts: [taxi] } });
  await hub.call("Receive", { ...ines, card: { contacts: [taxi, hotel] } });
  await expect(chat(page, "Inès Carrel")).toContainText("2 contacts");
  await chat(page, "Inès Carrel").click();
  await expect(card(page, "Contact: Lille Taxi")).toContainText("+33 3 20 00 00 00");
  await expect(card(page, "2 contacts")).toContainText("desk@hotel.example");
});

test("a poll that waits for the connection stops, and waits again", async ({ page, hub, context }) => {
  await chat(page, "Dan Okafor").click();
  await expectTarget(page, "Telegram");
  await context.setOffline(true);
  await page.keyboard.press("Alt+Shift+p");
  await writePoll(page, "Chess or go?", ["Chess", "Go"]);
  await button(page, "Send the poll by Telegram").click();
  await expect(messages(page)).toContainText("Poll: Chess or go?");
  await button(page, "Do not send").click();
  await expect(messages(page)).not.toContainText("Poll: Chess or go?");
  await expect(dialog(page)).toHaveCount(0);
  await button(page, "Undo, the message waits again").click();
  await context.setOffline(false);
  await expect.poll(hub.sent).toHaveLength(1);
});

test.describe("a server on the internet", () => {
  test.use({ split: true, signedIn: false });

  const plan = { name: "plan.txt", mimeType: "text/plain", buffer: Buffer.from("The plan") };

  test.beforeEach(async ({ page, hub }) => {
    await page.getByLabel("Name", { exact: true }).fill(user.name);
    await page.getByLabel("Password", { exact: true }).fill(user.password);
    await page.getByLabel("Password again").fill(user.password);
    await button(page, "Create account").click();
    await expect(chat(page, "Bob Chen")).toBeVisible();
    await hub.call("LogIn", user);
  });
  async function attach(page: Page) {
    await button(page, "Attach").click();
    const chooser = page.waitForEvent("filechooser");
    await dialog(page).getByRole("button", { name: "File" }).click();
    await (await chooser).setFiles(plan);
  }

  test("a file leaves as a link where the network has no files", async ({ page, hub, browser }, info) => {
    await chat(page, "Bob Chen").click();
    await attach(page);
    await expect(dialog(page).getByText("Sends a link", { exact: true })).toBeVisible();
    await expect(
      dialog(page).getByRole("button", { name: /It sends a link for 7 days\. Change$/ }),
    ).toBeVisible();
    await page.screenshot({ path: info.outputPath("link.png") });
    await button(page, "Send 1 file by SMS").click();
    await expect(messages(page)).toContainText(/link works until /);
    await expect.poll(hub.sent).toHaveLength(1);
    const [link = ""] = /https?:\/\/\S+/.exec((await hub.sent())[0] ?? "") ?? [];
    expect(link).toMatch(/\/shared\/[\w-]{22,}/);

    const visitor = await browser.newContext();
    const file = await visitor.request.get(link);
    expect(await file.text()).toBe("The plan");
    expect((await visitor.request.get(`${link}x`)).status()).toBe(404);
    expect((await visitor.request.get(link.replace(/[^/]+$/, ""))).status()).toBe(404);
    await visitor.close();
  });

  test("a forward says that a link leaves", async ({ page, hub }) => {
    const text = { name: plan.name, mediaType: plan.mimeType, data: plan.buffer.toString("base64") };
    await hub.call("Receive", { ...ines, files: [text] });
    await chat(page, "Inès Carrel").click();
    await button(page, "Open plan.txt").hover();
    await button(page, "Forward").last().click();
    const sheet = page.getByRole("dialog", { name: "Forward" });
    await sheet.getByLabel("Find a person or a team").fill("bob");
    await sheet.getByRole("checkbox", { name: /^Bob Chen/ }).click();
    await expect(sheet).toContainText("SMS cannot carry files. It sends a link.");
    await button(page, "Forward the message").click();
    await expect.poll(async () => (await hub.sent())[0]).toMatch(/^sms:.*\/shared\//s);
  });

  test("a team tells that a link leaves, for a forward and for a GIF", async ({ page, hub }) => {
    await boardGames(hub);
    const text = { name: plan.name, mediaType: plan.mimeType, data: plan.buffer.toString("base64") };
    await hub.call("Receive", { ...ines, files: [text] });
    await chat(page, "Inès Carrel").click();
    await button(page, "Open plan.txt").hover();
    await button(page, "Forward").last().click();
    const sheet = page.getByRole("dialog", { name: "Forward" });
    await sheet.getByRole("checkbox", { name: /^Board games/ }).click();
    await expect(sheet).toContainText("SMS cannot carry files. It sends a link.");
    await sheet.getByRole("button", { name: "Close" }).click();

    await chat(page, "Board games").click();
    await add(page, "GIF");
    await dialog(page).getByRole("group", { name: "GIFs" }).getByRole("button").first().click();
    await expect(dialog(page)).toContainText("SMS cannot carry files. It sends a link for 7 days.");
  });

  test("a failed file tells which button sends a link", async ({ page, hub }, info) => {
    await openMerged(page, "Sam Rivera");
    await sendWith(page, "WhatsApp");
    await hub.call("SetBehavior", { network: "whatsapp", sendError: "no connection" });
    await attach(page);
    await button(page, "Send 1 file by WhatsApp").click();
    await expect(messages(page)).toContainText("SMS cannot carry files. It sends a link for 7 days.");
    await expect(button(page, "Send by SMS instead")).toHaveCount(0);
    await page.screenshot({ path: info.outputPath("failed.png") });
    // The third way is in the menu of the message.
    const failed = messages(page).getByRole("article").last();
    await openActions(failed);
    await expect(button(page, "Send as a link by WhatsApp")).toContainText("The link works for 7 days.");
    await button(page, "Close").click();
    expect(await hub.sent()).toEqual([]);
    await button(page, "Send as a link by SMS instead").click();
    await expect.poll(async () => (await hub.sent())[0]).toMatch(/^sms:.*\/shared\//s);
  });

  test("a failed file leaves as a link after a question to the user", async ({ page, hub }) => {
    await hub.call("SetBehavior", { network: "telegram", sendError: "The file is too large" });
    await chat(page, "Dan Okafor").click();
    await attach(page);
    await button(page, "Send 1 file by Telegram").click();
    await expect(button(page, "Send as a link by Telegram")).toBeVisible();
    expect(await hub.sent()).toEqual([]);
    await hub.call("SetBehavior", { network: "telegram" });
    await button(page, "Send as a link by Telegram").click();
    await expect(messages(page)).toContainText(/link works until /);
    await expect.poll(async () => (await hub.sent())[0]).toMatch(/^telegram:.*\/shared\//s);
  });
});
