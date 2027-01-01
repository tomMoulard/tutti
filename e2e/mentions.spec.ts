import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openSettings, test } from "./hub.ts";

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
  await expect(name).not.toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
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
  await expect(page.getByText("Also in a muted chat", { exact: true })).toBeVisible();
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

test("a name in the sheet of a message opens the person", async ({ page, hub }, info) => {
  await say(hub, await group(hub), "Ask @1111 or @999", [
    { address: "+33611111111", start: 4, length: 5 },
    { owner: true, start: 13, length: 4 },
  ]);
  await open(page, "Bouldering");
  const message = messages(page).getByRole("article").filter({ hasText: "Ask @" });
  await message.hover();
  await message.getByRole("button", { name: "More actions" }).click();
  const sheet = page.getByRole("dialog", { name: "Message", exact: true });
  await expect(sheet.getByText("@Tom", { exact: true })).toHaveCSS("text-decoration-line", "underline");
  await page.screenshot({ path: info.outputPath("sheet.png") });
  await sheet.getByRole("link", { name: "@Zoé Martin" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByRole("link", { name: /^Zoé Martin/ })).toBeVisible();
});

test("a name in a thread opens the person, and the own name opens the members", async ({
  page,
  hub,
}, info) => {
  const groupId = await group(hub, "slack");
  const names = [
    { address: "+33611111111", start: 4, length: 5 },
    { owner: true, start: 13, length: 4 },
  ];
  await say(hub, groupId, "Ask @1111 or @999", names, "slack");
  await open(page, "Bouldering");
  const openSheet = async () => {
    await page.getByRole("region", { name: "Thread", exact: true }).getByRole("article").first().hover();
    await button(page, "More actions").last().click();
    return page.getByRole("dialog", { name: "Message", exact: true });
  };
  const message = messages(page).getByRole("article").filter({ hasText: "Ask @" });
  await message.hover();
  await message.getByRole("button", { name: "Reply in a thread" }).click();
  await (await openSheet()).getByRole("link", { name: "@Tom" }).click();
  await expect(page.getByRole("button", { name: "Back" })).toBeVisible();
  await expect(page.getByText("Yann").first()).toBeVisible();
  await page.screenshot({ path: info.outputPath("members.png") });
  await button(page, "Back").click();
  const sheet = await openSheet();
  await sheet.getByRole("link", { name: "@Zoé Martin" }).click();
  await expect(sheet).toHaveCount(0);
  await expect(page.getByRole("link", { name: /^Zoé Martin/ })).toBeVisible();
});
