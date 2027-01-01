import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openActions, openSettings, test } from "./hub.ts";

const group = async (hub: Hub, network = "whatsapp") =>
  (
    await hub.call("CreateGroup", {
      network,
      title: "Bouldering",
      members: [
        { address: "+33611111111", name: "Zoé Martin" },
        { address: "+33622222222", name: "Zoé Martinez" },
        { address: "+33633333333", name: "Yann" },
      ],
    })
  ).groupId as string;
const say = (hub: Hub, groupId: string, body: string, mentions: object[] = [], network = "whatsapp") =>
  hub.call("Receive", { network, groupId, fromAddress: "+33633333333", fromName: "Yann", body, mentions });
const list = (page: Page) => page.getByRole("listbox", { name: "Members to name" });
const option = (page: Page, name: string) => list(page).getByRole("option", { name, exact: true });
const field = (page: Page) => page.getByLabel("Message", { exact: true });
const open = (page: Page, name: string) =>
  page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: new RegExp(`^${name}`) })
    .click();
const last = async (hub: Hub, network: string): Promise<Json> =>
  (await hub.call("ListSent")).messages?.findLast((m: Json) => m.network === network) ?? {};

test("the keyboard names a member and everyone", async ({ page, hub }, info) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, textEmoji: true } });
  await say(hub, await group(hub), "who comes?");
  await open(page, "Bouldering");
  await field(page).pressSequentially("🎉 :) me@home @");
  await expect(list(page).getByRole("option")).toHaveText([
    "Yann",
    "Zoé Martin",
    "Zoé Martinez",
    "everyoneAll the members",
  ]);
  await page.screenshot({ path: info.outputPath("list.png") });
  await page.keyboard.press("ArrowUp");
  await expect(option(page, "everyone")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("ArrowDown");
  await expect(option(page, "Yann")).toHaveAttribute("aria-selected", "true");
  // The list finds a name without its accent.
  await page.keyboard.type("zoe");
  await expect(list(page).getByRole("option")).toHaveCount(2);
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Tab");
  await expect(field(page)).toHaveValue("🎉 :) me@home @Zoé Martinez ");
  await expect(list(page)).toHaveCount(0);
  await page.keyboard.type("and @every");
  await page.keyboard.press("Enter");
  await expect(field(page)).toHaveValue("🎉 :) me@home @Zoé Martinez and @everyone ");
  // Escape closes the list, and Enter then sends the text.
  await page.keyboard.type("or @yan");
  await expect(option(page, "Yann")).toBeVisible();
  await page.keyboard.press("Shift");
  await page.keyboard.press("Escape");
  await expect(list(page)).toHaveCount(0);
  await page.keyboard.press("Enter");
  const body = "🎉 🙂 me@home @Zoé Martinez and @everyone or @yan";
  await expect.poll(async () => (await last(hub, "whatsapp")).body).toBe(body);
  expect((await last(hub, "whatsapp")).mentions).toEqual([
    { address: "+33622222222", start: body.indexOf("@Zoé"), length: 13 },
    { everyone: true, start: body.indexOf("@every"), length: 9 },
  ]);
  const name = messages(page).getByText("@Zoé Martinez", { exact: true });
  await expect(name).toHaveCSS("text-decoration-line", "underline");
  await expect(name).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  await page.screenshot({ path: info.outputPath("sent.png") });
});

test("a tap names a member, and each network gets its own form", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await say(hub, await group(hub), "hello");
  await hub.call("Receive", { network: "sms", fromAddress: "+33644444444", fromName: "Xavier", body: "hi" });
  let chats: Json[] = [];
  await expect
    .poll(async () => {
      ({ chats } = await hub.call("ListChats"));
      return chats.filter((c) => ["Xavier", "Bouldering"].includes(c.title)).length;
    })
    .toBe(2);
  const person = (name: string) => ({ personId: chats.find((c) => c.title === name)?.personId });
  const { teams } = await hub.call("GetTeamChat", {
    teamId: chats.find((c) => c.title === "Bouldering").teamId,
  });
  const members = teams[0].members.map((m: Json) => ({ personId: m.personId }));
  await hub.call("CreateTeam", { name: "Trip", members: [...members, person("Xavier")], acceptRelay: true });
  await open(page, "Trip");
  await field(page).click();
  await field(page).pressSequentially("Ask @");
  await expect(option(page, "Xavier")).toBeVisible();
  await page.screenshot({ path: info.outputPath("phone.png") });
  await option(page, "Xavier").click();
  await expect(field(page)).toBeFocused();
  await page.keyboard.type("or @Y");
  await option(page, "Yann").click();
  await expect(field(page)).toHaveValue("Ask @Xavier or @Yann ");
  await page.getByRole("button", { name: /^Send to 4 people$/ }).click();
  await expect.poll(async () => (await last(hub, "whatsapp")).body).toBe("Ask @Xavier or @Yann");
  expect((await last(hub, "whatsapp")).mentions).toEqual([{ address: "+33633333333", start: 15, length: 5 }]);
  await expect.poll(async () => (await last(hub, "sms")).body).toContain("Ask @Xavier or @Yann");
  expect((await last(hub, "sms")).mentions).toBeUndefined();
});

test("a name after a login code stays complete", async ({ page, hub }) => {
  const mentions = [{ address: "+33611111111", start: 34, length: 5 }];
  await say(hub, await group(hub), "The login code is 482913. Thanks, @1111 can use it", mentions);
  await open(page, "Bouldering");
  const text = messages(page).getByRole("article").filter({ hasText: "The login code" });
  await expect(text).toContainText("The login code is 482913. Thanks, @Zoé Martin can use it");
  await expect(text.getByText("@Zoé Martin", { exact: true })).toBeVisible();
  await expect(text.getByText("482913", { exact: true })).toBeVisible();
});

test("two members with one name, and a reply in a thread", async ({ page, hub }) => {
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "Desk",
    members: [
      { address: "U1", name: "Sam Fox" },
      { address: "U2", name: "Sam Fox" },
    ],
  });
  await hub.call("Receive", { network: "slack", groupId, fromAddress: "U1", body: "Where do we meet?" });
  await open(page, "Desk");
  await messages(page).getByText("Where do we meet?").hover();
  await button(page, "Reply in a thread").click();
  const reply = page.getByLabel("Reply in this thread", { exact: true });
  await reply.fill("@sam");
  await list(page).getByRole("option").nth(1).click();
  await page.keyboard.type("knows");
  await page.keyboard.press("Enter");
  await expect.poll(async () => (await last(hub, "slack")).body).toBe("@Sam Fox knows");
  expect((await last(hub, "slack")).mentions).toEqual([{ address: "U2", length: 8 }]);
});

test("a mention has a name, and it tells the user in a muted chat", async ({ page, hub }, info) => {
  await page.addInitScript(() => {
    const shown: unknown[] = [];
    Object.assign(window, { shown });
    document.hasFocus = () => false;
    Object.defineProperty(Notification, "permission", { get: () => "granted" });
    ServiceWorkerRegistration.prototype.showNotification = async (title, options) => {
      shown.push({ title, ...options });
    };
  });
  const id = await group(hub);
  await say(hub, id, "first");
  await expect
    .poll(async () => (await hub.call("ListChats")).chats.some((c: Json) => c.title === "Bouldering"))
    .toBe(true);
  const { teamId } = (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bouldering");
  await hub.call("SetChatFlags", { teamId, flags: { muted: true } });
  const { settings } = await hub.call("GetSettings");
  const notifications = { ...settings.notifications, buttons: ["BANNER_BUTTON_READ"] };
  await hub.call("UpdateSettings", { settings: { ...settings, notifications } });
  await page.reload();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await say(hub, id, "quiet");
  await say(hub, id, "*Hey* @111 and @999, `@111` can help", [
    { address: "+33611111111", start: 6, length: 4 },
    { owner: true, start: 15, length: 4 },
    { address: "+33611111111", start: 22, length: 4 },
  ]);
  const shown = () => page.evaluate(() => (window as Json).shown);
  await expect.poll(async () => (await shown()).length).toBe(1);
  expect((await shown())[0]).toMatchObject({
    title: "Bouldering",
    body: "Yann: *Hey* @Zoé Martin and @Tom, `@Zoé Martin` can help",
  });
  await page.getByRole("navigation", { name: "Main" }).getByRole("button", { name: "Activity" }).click();
  await expect(page.getByRole("list", { name: "Activity" })).toContainText("@Tom");
  await button(page, "Chats").click();
  await open(page, "Bouldering");
  const me = messages(page).getByText("@Tom", { exact: true });
  await expect(me).toBeVisible();
  await expect(messages(page)).not.toContainText("@111");
  // The name of the user is stronger, and no name has the color of the next message.
  const back = (text: string) =>
    messages(page)
      .getByText(text, { exact: true })
      .first()
      .evaluate((e) => getComputedStyle(e).backgroundColor);
  expect(await back("@Tom")).not.toBe(await back("@Zoé Martin"));
  for (const text of ["@Tom", "@Zoé Martin"]) expect(await back(text)).not.toContain("255, 221, 51");
  await page.screenshot({ path: info.outputPath("received.png") });
  await button(page, "Chats").click();
  await openSettings(page, "Notifications");
  await expect(page.getByText("Someone mentions you", { exact: true })).toBeVisible();
});

test("each name keeps the member that the user selected, also in a draft", async ({ page, hub }) => {
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "Desk",
    members: [
      { address: "U1", name: "Sam Fox" },
      { address: "U2", name: "Sam Fox" },
    ],
  });
  await hub.call("Receive", { network: "slack", groupId, fromAddress: "U1", body: "Where do we meet?" });
  await open(page, "Desk");
  await field(page).pressSequentially("@sam");
  await list(page).getByRole("option").nth(1).click();
  await page.keyboard.type("asks @sam");
  await list(page).getByRole("option").nth(0).click();
  await expect(field(page)).toHaveValue("@Sam Fox asks @Sam Fox ");
  // A text before the names moves them.
  await field(page).press("Home");
  await page.keyboard.type("So ");
  // A different chat, and back.
  await open(page, "Bob Chen");
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await open(page, "Desk");
  await expect(field(page)).toHaveValue("So @Sam Fox asks @Sam Fox ");
  // Nothing leaves while the chat loads.
  await expect(button(page, "Send by Slack: Desk")).toBeEnabled();
  await field(page).press("Enter");
  await expect.poll(async () => (await last(hub, "slack")).body).toBe("So @Sam Fox asks @Sam Fox");
  expect((await last(hub, "slack")).mentions).toEqual([
    { address: "U2", start: 3, length: 8 },
    { address: "U1", start: 17, length: 8 },
  ]);
});

/** A channel of Slack whose last message names a person, a stranger, a group, everyone, and the user. */
async function channel(hub: Hub, network = "slack") {
  const create = async (title: string, members: object[]) =>
    (await hub.call("CreateGroup", { network, title, members })).groupId as string;
  const noor = { address: "U0NOOR", name: "Noor Haddad" };
  const theo = { address: "U0THEO", name: "Theo Okafor" };
  const jonas = { address: "U0JONAS", name: "Jonas Weber" };
  const movers = await create("movers", [noor, theo, { address: "U0SAM", name: "Sam Reed" }]);
  const groupId = await create("#studio", [noor, theo, jonas]);
  await hub.call("Receive", { network: "slack", fromAddress: "U0THEO", fromName: "Theo Okafor", body: "Hi" });
  const body = "@Theo @Jonas @movers @channel @Tom the van comes";
  const at = (word: string, who: object) => ({ start: body.indexOf(word), length: word.length, ...who });
  await hub.call("Receive", {
    network,
    groupId,
    fromAddress: "U0NOOR",
    fromName: "Noor Haddad",
    body,
    mentions: [
      at("@Theo", { address: "U0THEO" }),
      at("@Jonas", { address: "U0JONAS" }),
      at("@movers", { groupId: movers }),
      at("@channel", { everyone: true }),
      at("@Tom", { owner: true }),
    ],
  });
  return movers;
}
const press = (page: Page, name: string) => messages(page).getByText(name, { exact: true }).first().click();
const card = (page: Page, title: string) => page.getByRole("dialog", { name: title, exact: true });

test("a press on a name opens the card of the person, and its first message makes the chat", async ({
  page,
  hub,
}) => {
  await channel(hub);
  await open(page, "#studio");
  await press(page, "@Theo Okafor");
  const person = card(page, "Person");
  await expect(person).toContainText("You have a chat");
  expect((await person.boundingBox())?.width).toBe(300);
  await person.getByRole("button", { name: "Send a message from here" }).click();
  await expect(card(page, "New message")).toContainText("Goes into the chat you already have.");
  await card(page, "New message").getByRole("button", { name: "Back" }).click();
  await person.getByRole("button", { name: "Close" }).click();

  await press(page, "@Jonas Weber");
  await expect(person).toContainText("Not in your contacts");
  await person.getByRole("button", { name: "Add to contacts" }).click();
  await expect(person.getByRole("button", { name: "Added to contacts" })).toBeDisabled();
  await person.getByRole("button", { name: "Send a message" }).click();
  const write = card(page, "New message");
  await expect(write).toContainText("Creates a new chat in Slack when you send. Not before.");
  await expect(write.getByRole("button", { name: "Send by Slack" })).toBeDisabled();
  expect(await hub.sent()).toEqual([]);
  await write.getByLabel("Message").fill("Can you help?");
  await write.getByRole("button", { name: "Send by Slack" }).click();
  await expect(write).toContainText("Sent to Jonas Weber");
  expect(await hub.sent()).toEqual(["slack:Can you help?"]);
  await write.getByRole("button", { name: "Close" }).click();

  // Your own name has no button.
  await press(page, "@Tom");
  await expect(person).toContainText("You");
  await expect(person.getByRole("button")).toHaveCount(1);
  await page.keyboard.press("Escape");

  await press(page, "@Theo Okafor");
  await person.getByRole("button", { name: "Open your chat" }).click();
  await expect(messages(page)).toContainText("Hi");
});

test("the card of a group shows its people, and writes to them or names them", async ({ page, hub }) => {
  const movers = await channel(hub);
  await open(page, "#studio");
  await press(page, "@movers");
  const named = card(page, "Group");
  await expect(named).toContainText("Northlight, 3 people");
  await expect(named.getByRole("button", { name: /^Sam Reed/ })).toContainText("Not a contact");
  await named.getByRole("button", { name: /^Sam Reed/ }).click();
  await expect(card(page, "Person")).toContainText("Sam Reed");
  await card(page, "Person").getByRole("button", { name: "Back" }).click();
  await named.getByRole("button", { name: "New chat with these 3" }).click();
  const write = card(page, "New message");
  await write.getByLabel("Message").fill("At 08:00");
  const teams = async () => (await hub.call("ListChats")).chats.filter((c: Json) => c.teamId).length;
  const before = await teams();
  await write.getByRole("button", { name: "Send by Slack" }).click();
  await expect(write).toContainText("Sent to 3 people");
  expect(await teams()).toBe(before + 1);
  await write.getByRole("button", { name: "Close" }).click();

  await press(page, "@movers");
  await field(page).fill("Thanks");
  await named.getByRole("button", { name: "Write @movers here" }).click();
  await expect(field(page)).toHaveValue("Thanks @movers ");
  await field(page).press("Enter");
  await expect
    .poll(async () => (await last(hub, "slack")).mentions)
    .toEqual([{ groupId: movers, start: 7, length: 7 }]);

  await press(page, "@channel");
  const all = card(page, "Everyone here");
  await expect(all).toContainText("#studio, 4 people");
  await expect(all).toContainText("2 more people");
  await expect(all.getByRole("button", { name: /chat|here/ })).toHaveCount(0);
});

test("on a phone, the card of a name comes from the bottom", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await channel(hub);
  await open(page, "#studio");
  await press(page, "@movers");
  // It moves up from below the screen.
  const named = card(page, "Group");
  await expect
    .poll(async () => {
      const box = await named.boundingBox();
      return box && [box.x, box.width, box.y + box.height];
    })
    .toEqual([0, 390, 844]);
  expect((await named.getByRole("heading", { name: "Group" }).boundingBox())?.x).toBe(18);
  const rows = await named.getByRole("button", { name: /^(Noor|Sam)/ }).all();
  expect(rows).toHaveLength(2);
  for (const row of rows) expect((await row.boundingBox())?.height).toBe(44);
  expect((await named.getByRole("button", { name: "Close" }).locator("svg").boundingBox())?.width).toBe(16);
  await page.screenshot({ path: info.outputPath("group.png") });
});

test("a name in the sheet of a message opens its card above the sheet", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await channel(hub);
  await open(page, "#studio");
  const message = messages(page).getByRole("article").filter({ hasText: "the van comes" });
  const sheet = await openActions(message);
  const name = sheet.getByRole("link", { name: "@movers" });
  await expect(name).toHaveCSS("text-decoration-line", "underline");
  await name.click();
  await expect(card(page, "Group")).toContainText("Northlight, 3 people");
  await page.screenshot({ path: info.outputPath("above.png") });
  // Escape closes the card only.
  await page.keyboard.press("Escape");
  await expect(card(page, "Group")).toHaveCount(0);
  await expect(sheet).toBeVisible();
  await name.click();
  await card(page, "Group").getByRole("button", { name: "Write @movers here" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(field(page)).toHaveValue("@movers ");
});

test("a name in the chat of one person opens the same card", async ({ page, hub }) => {
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "movers",
    members: [
      { address: "U0THEO", name: "Theo Okafor" },
      { address: "U0SAM", name: "Sam Reed" },
    ],
  });
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0NOOR",
    fromName: "Noor Haddad",
    body: "@movers The van is booked",
    mentions: [{ groupId, start: 0, length: 7 }],
  });
  await open(page, "Noor Haddad");
  const sheet = await openActions(messages(page).getByRole("article").filter({ hasText: "The van" }));
  await sheet.getByRole("link", { name: "@movers" }).click();
  await expect(card(page, "Group")).toContainText("Northlight, 2 people");
  await card(page, "Group").getByRole("button", { name: "Write @movers here" }).click();
  await expect(field(page)).toHaveValue("@movers ");
  expect(await hub.sent()).toEqual([]);
});

test("a name in a thread opens its card, and a reply names the group", async ({ page, hub }) => {
  const movers = await channel(hub);
  await open(page, "#studio");
  const message = messages(page).getByRole("article").filter({ hasText: "the van comes" });
  await message.hover();
  await message.getByRole("button", { name: "Reply in a thread" }).click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByText("@movers", { exact: true }).click();
  await card(page, "Group").getByRole("button", { name: "Write @movers here" }).click();
  await expect(thread.getByLabel("Reply in this thread")).toHaveValue("@movers ");
  await thread.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  await expect
    .poll(async () => (await last(hub, "slack")).mentions)
    .toEqual([{ groupId: movers, start: 0, length: 7 }]);
  await thread.getByText("@Theo Okafor", { exact: true }).click();
  await card(page, "Person").getByRole("button", { name: "Open your chat" }).click();
  await expect(messages(page)).toContainText("Hi");
});

test("a name in the chat of one person opens a chat, from the sheet and from a thread", async ({
  page,
  hub,
}) => {
  const theo = { fromAddress: "U0THEO", fromName: "Theo Okafor" };
  const noor = { fromAddress: "U0NOOR", fromName: "Noor Haddad" };
  await hub.call("Receive", { network: "slack", ...theo, body: "Hi" });
  await hub.call("Receive", {
    network: "slack",
    ...noor,
    body: "@Noor and @Theo carry it",
    mentions: [
      { address: "U0NOOR", start: 0, length: 5 },
      { address: "U0THEO", start: 10, length: 5 },
    ],
  });
  await open(page, "Noor Haddad");
  const message = messages(page).getByRole("article").filter({ hasText: "carry it" });
  const openChat = () => card(page, "Person").getByRole("button", { name: "Open your chat" }).click();
  // The chat of Noor is open, so only the card and the sheet close.
  const sheet = await openActions(message);
  await sheet.getByRole("link", { name: "@Noor Haddad" }).click();
  await openChat();
  await expect(card(page, "Person")).toHaveCount(0);
  await expect(sheet).toHaveCount(0);
  await expect(message).toBeVisible();

  await message.hover();
  await message.getByRole("button", { name: "Reply in a thread" }).click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByText("@Theo Okafor", { exact: true }).click();
  await openChat();
  await expect(messages(page)).toContainText("Hi");
});

/** Loses the first answer of a method after the hub did its work. */
async function loseAnswer(page: Page, method: string) {
  let calls = 0;
  await page.route(`**/${method}`, async (r) => {
    if (calls++ > 0) return r.continue();
    await r.fetch();
    await r.abort();
  });
}

test("a card writes from the account of its chat, and says so", async ({ page, hub }) => {
  const globex = "slack:me@globex.example";
  await hub.call("AddAccount", { network: "slack", address: "me@globex.example" });
  // The latest message with Theo uses the first account.
  await channel(hub, globex);
  await open(page, "#studio");
  const write = card(page, "New message");
  const sendFrom = async (text: string, result: string) => {
    await expect(write).toContainText("From me@globex.example");
    await write.getByLabel("Message").fill(text);
    await write.getByRole("button", { name: "Send by Slack" }).click();
    await expect(write).toContainText(result);
    await expect.poll(async () => (await last(hub, globex)).body).toBe(text);
    await write.getByRole("button", { name: "Close" }).click();
  };
  await press(page, "@movers");
  await card(page, "Group").getByRole("button", { name: "New chat with these 3" }).click();
  await sendFrom("At 08:00", "Sent to 3 people");

  // A message that you wrote to a team has no account of its own.
  await field(page).fill("@Theo Okafor bring tape");
  await field(page).press("Enter");
  const mine = messages(page).getByRole("article").filter({ hasText: "bring tape" });
  await mine.getByText("@Theo Okafor", { exact: true }).click();
  await card(page, "Person").getByRole("button", { name: "Send a message from here" }).click();
  await sendFrom("Only for you", "Sent to Theo Okafor");
});

test("a changed text after a lost answer is a new message, and the same text is not", async ({
  page,
  hub,
}) => {
  await channel(hub);
  await open(page, "#studio");
  await loseAnswer(page, "SendMessage");
  await press(page, "@Jonas Weber");
  await card(page, "Person").getByRole("button", { name: "Send a message" }).click();
  const write = card(page, "New message");
  const send = async (text: string) => {
    await write.getByLabel("Message").fill(text);
    await write.getByRole("button", { name: "Send by Slack" }).click();
  };
  await send("Meet at 5");
  await expect(write.getByRole("alert")).toBeVisible();
  await send("Meet at 6");
  await expect(write).toContainText("Sent to Jonas Weber");
  await expect.poll(hub.sent).toEqual(["slack:Meet at 5", "slack:Meet at 6"]);
});

test("a lost answer makes no second chat and no second message", async ({ page, hub }) => {
  await channel(hub);
  await open(page, "#studio");
  await loseAnswer(page, "CreateTeam");
  await loseAnswer(page, "SendTeamMessage");
  const teams = async () => (await hub.call("ListChats")).chats.filter((c: Json) => c.teamId).length;
  const before = await teams();
  await press(page, "@movers");
  await card(page, "Group").getByRole("button", { name: "New chat with these 3" }).click();
  const write = card(page, "New message");
  await write.getByLabel("Message").fill("At 08:00");
  const send = write.getByRole("button", { name: "Send by Slack" });
  for (const _ of ["the chat", "the message"]) {
    await send.click();
    await expect(write.getByRole("alert")).toBeVisible();
    await expect(send).toBeEnabled();
  }
  await send.click();
  await expect(write).toContainText("Sent to 3 people");
  expect(await teams()).toBe(before + 1);
  expect(await hub.sent()).toEqual(["slack:At 08:00"]);
});
