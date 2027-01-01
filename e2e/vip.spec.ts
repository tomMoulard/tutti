import type { Locator, Page } from "@playwright/test";
import { button, dialog, expect, type Hub, type Json, openSettings, test } from "./hub.ts";

const list = (page: Page) => page.getByRole("list", { name: "Chats", exact: true });
const row = (page: Page, name: string) =>
  list(page).getByRole("button", { name: new RegExp(`^${name}[,:]`) });
const names = (page: Page) =>
  list(page)
    .getByRole("button")
    .evaluateAll((all) =>
      all.flatMap((x) => /^(Bob|Carol|Dan|Emma)\b/.exec(x.getAttribute("aria-label") ?? "")?.[1] ?? []),
    );
const chat = async (hub: Hub, title: string): Promise<Json> =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === title);
const settings = async (hub: Hub) => (await hub.call("GetSettings")).settings;
const change = async (hub: Hub, values: object) =>
  hub.call("UpdateSettings", { settings: { ...(await settings(hub)), ...values } });
const makeVip = async (hub: Hub, title: string) =>
  hub.call("SetChatOptions", { personId: (await chat(hub, title)).personId, options: { vip: true } });
const bobWrites = (hub: Hub, body: string) =>
  hub.call("Receive", { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen", body });

/** Puts four persons in the section "Work", and reads all the chats. */
async function work(page: Page, hub: Hub) {
  const { chats } = await hub.call("ListChats");
  const until = new Date().toISOString();
  await hub.call("MarkChatsRead", {
    personIds: chats.flatMap((c: Json) => c.personId ?? []),
    teamIds: chats.flatMap((c: Json) => c.teamId ?? []),
    until,
  });
  const { section } = await hub.call("SaveSection", { section: { name: "Work" } });
  for (const name of ["Bob Chen", "Carol Diaz", "Dan Okafor", "Emma Rossi"])
    await hub.call("SetChatSection", { personId: (await chat(hub, name)).personId, sectionId: section.id });
  await expect(button(page, "Work chats")).toBeVisible();
  await expect.poll(() => names(page)).toHaveLength(4);
  return section.id as string;
}
const openMenu = async (page: Page) => {
  await button(page, "Work chats").hover();
  await button(page, "Menu of Work").click();
};

test("a new message of a VIP shows below a closed section while the user reads it", async ({ page, hub }) => {
  await work(page, hub);
  await makeVip(hub, "Bob Chen");
  await expect(button(page, "Work chats")).toHaveAttribute("aria-expanded", "true");
  await button(page, "Work chats").click();
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await bobWrites(hub, "Look below");
  await expect(row(page, "Bob Chen")).toContainText("Look below");
  await expect(row(page, "Bob Chen")).toHaveAccessibleName(/, VIP$/);
  await expect(row(page, "Carol Diaz")).toHaveCount(0);

  await row(page, "Bob Chen").click();
  await expect.poll(async () => (await chat(hub, "Bob Chen")).vipUnread ?? false).toBe(false);
  await expect(row(page, "Bob Chen")).not.toHaveAccessibleName(/unread/);
  // A second message of the open chat keeps it there too.
  await bobWrites(hub, "And again");
  await expect(row(page, "Bob Chen")).toContainText("And again");
  await row(page, "Sam Rivera").first().click();
  await expect(row(page, "Bob Chen")).toHaveCount(0);

  // A hidden chat stays behind the lock.
  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", {
    personId: (await chat(hub, "Bob Chen")).personId,
    flags: { hidden: true },
  });
  await bobWrites(hub, "A secret");
  await hub.call("Receive", { network: "slack", fromAddress: "U0CAROL", body: "The end" });
  await expect(button(page, "Work chats, 1 unread")).toBeVisible();
  await expect(row(page, "Bob Chen")).toHaveCount(0);
});

test("a VIP goes to the top of its section, also when the section has its own order", async ({
  page,
  hub,
}) => {
  const id = await work(page, hub);
  await openMenu(page);
  const menu = page.getByRole("menu", { name: "Work" });
  await expect(menu.getByRole("button", { name: "Mark all as read" })).toHaveCount(0);
  await expect(menu.getByRole("button", { name: "Newest first" })).toHaveAttribute("aria-pressed", "true");
  await menu.getByRole("button", { name: "By name" }).click();
  await expect.poll(() => names(page)).toEqual(["Bob", "Carol", "Dan", "Emma"]);
  expect((await settings(hub)).sectionOrders).toEqual({ [id]: "CHAT_ORDER_NAME" });

  await hub.call("Receive", { network: "telegram", fromAddress: "@dan", body: "Not a VIP" });
  await expect(row(page, "Dan Okafor")).toContainText("Not a VIP");
  expect(await names(page)).toEqual(["Bob", "Carol", "Dan", "Emma"]);
  await makeVip(hub, "Dan Okafor");
  await expect.poll(() => names(page)).toEqual(["Dan", "Bob", "Carol", "Emma"]);
  await openSettings(page, "Chats and messages");
  await page.getByRole("switch", { name: "New messages from VIPs at the top" }).click();
  await expect.poll(async () => (await settings(hub)).noVipFirst).toBe(true);
  await button(page, "Chats").click();
  await expect.poll(() => names(page)).toEqual(["Bob", "Carol", "Dan", "Emma"]);

  // The section takes the order of the settings again.
  await openSettings(page, "Chats and messages");
  await button(page, "Organise the sections").click();
  await button(page, "Change Work").click();
  await button(page, "Order of the chats: By name").click();
  await page.getByRole("menu").getByRole("button", { name: "As in settings" }).click();
  await expect(button(page, "Order of the chats: As in settings")).toBeVisible();
  await expect.poll(async () => (await settings(hub)).sectionOrders ?? {}).toEqual({});
  await dialog(page).getByRole("button", { name: "Close" }).click();
  await button(page, "Reset this page").click();
  await expect(page.getByRole("switch", { name: "New messages from VIPs at the top" })).toBeChecked();
});

test("a new order shows at once, also while the chats keep their places", async ({ page, hub }) => {
  await work(page, hub);
  await hub.call("Receive", { network: "telegram", fromAddress: "@dan", body: "Newest" });
  await expect.poll(async () => (await names(page))[0]).toBe("Dan");
  await change(hub, { keepOrder: true });
  // The new order comes when the mouse is on the list again.
  const choose = async (order: string) => {
    const back = Promise.withResolvers<void>();
    await page.route("**/UpdateSettings", (route) => back.promise.then(() => route.continue()), { times: 1 });
    await openMenu(page);
    await button(page, order).click();
    await button(page, "Work chats").hover();
    back.resolve();
  };
  await choose("By name");
  await expect.poll(() => names(page)).toEqual(["Bob", "Carol", "Dan", "Emma"]);
  await choose("Newest first");
  await expect.poll(async () => (await names(page))[0]).toBe("Dan");
  await bobWrites(hub, "Do not move");
  await expect(row(page, "Bob Chen")).toContainText("Do not move");
  expect((await names(page))[0]).toBe("Dan");
});

test("“Unread first” does not move the open chat, and all the chats can be read at once", async ({
  page,
  hub,
}) => {
  await work(page, hub);
  await openMenu(page);
  await button(page, "Unread first").click();
  const news = [
    { network: "slack", fromAddress: "U0CAROL", body: "one" },
    { network: "sms", fromAddress: "+33600000003", body: "two" },
  ];
  for (const m of news) await hub.call("Receive", m);
  await expect.poll(async () => (await names(page)).slice(0, 2)).toEqual(["Bob", "Carol"]);
  await row(page, "Bob Chen").click();
  await expect(row(page, "Bob Chen")).not.toHaveAccessibleName(/unread/);
  expect((await names(page)).slice(0, 2)).toEqual(["Bob", "Carol"]);
  await row(page, "Sam Rivera").first().click();
  await expect.poll(async () => (await names(page))[0]).toBe("Carol");

  await bobWrites(hub, "three");
  await bobWrites(hub, "four");
  await expect(row(page, "Bob Chen")).toHaveAccessibleName(/, 2 unread/);
  await openMenu(page);
  await button(page, "Mark all as read").click();
  await expect(page.getByRole("status")).toHaveText("Work: 3 messages marked as read");
  await expect(row(page, "Bob Chen")).not.toHaveAccessibleName(/unread/);
  await expect(row(page, "Carol Diaz")).not.toHaveAccessibleName(/unread/);
  expect((await hub.call("ListSignals")).signals ?? []).toEqual([]);
});

test("a person becomes a VIP in the chat options, on its page, and in the notifications", async ({
  page,
  hub,
}) => {
  const isVip = async (name: string) => (await chat(hub, name)).options?.vip ?? false;
  await row(page, "Bob Chen").click();
  await button(page, "Chat options").click();
  await dialog(page).getByRole("switch", { name: "VIP" }).click();
  await expect.poll(() => isVip("Bob Chen")).toBe(true);
  await button(page, "Person and topics").click();
  const own = page.getByRole("switch", { name: "VIP" });
  await expect(own).toBeChecked();
  await own.click();
  await expect.poll(() => isVip("Bob Chen")).toBe(false);

  await openSettings(page, "Notifications");
  await button(page, "Add a VIP").click();
  const people = page.getByRole("menu", { name: "Add a VIP" });
  await expect(people.getByRole("button", { name: "Climbing" })).toHaveCount(0);
  await people.getByRole("button", { name: "Bob Chen", exact: true }).click();
  await expect.poll(() => isVip("Bob Chen")).toBe(true);
  await page.getByRole("switch", { name: "Also in quiet hours" }).click();
  await expect.poll(async () => (await settings(hub)).notifications?.noVipInQuiet).toBe(true);
  await openSettings(page, "Rules by network");
  await expect(page.getByText("VIP", { exact: true })).toBeVisible();
  await openSettings(page, "Notifications");
  await button(page, "Remove Bob Chen").click();
  await expect.poll(() => isVip("Bob Chen")).toBe(false);
});

test("the badge counts a VIP, also in a muted chat", async ({ page, hub }) => {
  await work(page, hub);
  const off = { badge: false };
  const kinds = ["person", "team", "mention", "reaction", "failed", "assistant", "call", "reminder"];
  const ways = Object.fromEntries(kinds.map((k) => [k, off]));
  await change(hub, { notifications: { ways } });
  const { personId } = await chat(hub, "Bob Chen");
  await hub.call("SetChatFlags", { personId, flags: { muted: true } });
  await bobWrites(hub, "Are you there?");
  await expect(row(page, "Bob Chen")).toContainText("Are you there?");
  await expect(page).toHaveTitle("Tutti");
  await makeVip(hub, "Bob Chen");
  await expect(page).toHaveTitle("(1) Tutti");
  await change(hub, { notifications: { ways: { ...ways, vip: off } } });
  await expect(page).toHaveTitle("Tutti");
});

test("on a phone, the menu of a section is a sheet", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await work(page, hub);
  await openMenu(page);
  await dialog(page).getByRole("button", { name: "Unread first" }).click();
  await expect(dialog(page)).toHaveCount(0);
  await openMenu(page);
  await expect(dialog(page).getByRole("button", { name: "Unread first" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await dialog(page).getByRole("button", { name: "Organise sections" }).click();
  const sheet = page.getByRole("dialog", { name: "Sections" });
  const top = async (of: Locator) => (await of.boundingBox())?.y ?? 0;
  const help = sheet.getByText(/^Drag a section to move it/);
  await expect(help).toBeVisible();
  // It is 40.5 in the mockup, when the sheet does not move any more.
  const title = sheet.getByRole("heading", { name: "Sections" });
  await expect.poll(async () => Math.abs((await top(help)) - (await top(title)) - 40.5)).toBeLessThan(1);
});

test("the rows of the chat list have a space between them on each screen", async ({ page, hub }) => {
  await work(page, hub);
  const steps = async () => {
    const boxes = ["Bob Chen", "Carol Diaz", "Dan Okafor", "Emma Rossi"].map((name) =>
      row(page, name).boundingBox(),
    );
    const tops = (await Promise.all(boxes)).map((b) => b?.y ?? 0).sort((a, b) => a - b);
    return tops.slice(1).map((y, i) => y - (tops[i] ?? 0));
  };
  for (const width of [390, 1360]) {
    await page.setViewportSize({ width, height: 844 });
    await expect.poll(steps).toEqual([68, 68, 68]); // The last chat can still be on its way to the section.
  }
});

test("a pressed chat is one color, also behind its buttons", async ({ page }) => {
  const bob = row(page, "Bob Chen");
  await bob.hover();
  const actions = button(page, "Archive: Bob Chen").locator("..");
  await expect(actions).toHaveCSS("background-color", "rgb(237, 237, 234)");
  await page.mouse.down();
  await expect(bob).toHaveCSS("background-color", "rgb(226, 226, 222)");
  await expect(actions).toHaveCSS("background-color", "rgb(226, 226, 222)");
  await page.mouse.up();
  await expect(actions).not.toHaveCSS("background-color", "rgb(226, 226, 222)");
});
