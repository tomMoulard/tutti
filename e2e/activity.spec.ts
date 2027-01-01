import type { Locator, Page } from "@playwright/test";
import { button, expect, type Json, test } from "./hub.ts";

const list = (page: Page) => page.getByRole("list", { name: "Activity" });
const lines = (page: Page) => list(page).getByRole("listitem");

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await page.getByRole("navigation").getByRole("button", { name: "Activity" }).click();
  await expect(list(page)).toContainText("in the train");
});

test("the user finds and selects lines of the activity", async ({ page }, info) => {
  const all = await lines(page).count();
  await page.screenshot({ path: info.outputPath("activity.png") });
  await expect(button(page, "Unread")).toHaveCSS("padding-left", "16px");
  await button(page, "Search activity").click();
  await page.getByLabel("Search the activity").fill("TRAIN");
  await expect(lines(page)).toHaveCount(1);
  await page.getByLabel("Search the activity").fill("zzz");
  await expect(page.getByText("Nothing here.")).toBeVisible();
  await button(page, "Close the search").click();
  await expect(lines(page)).toHaveCount(all);

  await button(page, "Networks").click();
  await button(page, "SMS").click();
  await button(page, "WhatsApp").click();
  await page.keyboard.press("Escape");
  await expect(
    button(page, "Networks: WhatsApp, SMS").or(button(page, "Networks: SMS, WhatsApp")),
  ).toBeVisible();
  await expect(list(page)).toContainText("in the train");
  await expect(list(page)).not.toContainText("The demo is at 15:00");
  await button(page, /^Networks: /).click();
  await button(page, "All networks").click();
  await expect(lines(page)).toHaveCount(all);

  const train = list(page).getByRole("button", { name: /in the train/ });
  const box = page.getByRole("checkbox", { name: /^Select Bob Chen/ });
  await expect(train).toHaveAccessibleName(/, new$/);
  await box.click();
  await expect(page.getByText("1 selected")).toBeVisible();
  await button(page, "Mark as read").click();
  await expect(train).not.toHaveAccessibleName(/, new$/);
  await box.click();
  await button(page, "Mark as unread").click();
  await expect(train).toHaveAccessibleName(/, new$/);
  await page.getByRole("checkbox", { name: "Select all" }).click();
  await expect(page.getByText(`${all} selected`)).toBeVisible();
  // A click on a line now changes the selection, and does not open the chat.
  await train.click();
  await expect(page.getByText(`${all - 1} selected`)).toBeVisible();
  await button(page, "Select nothing").click();
  await expect(button(page, "Unread")).toBeVisible();
});

test("a message with only a picture has the name of its file", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0NOOR",
    fromName: "Noor Haddad",
    files: [{ name: "van.png", mediaType: "image/png", data: "iVBORw0KGgo=" }],
  });
  await expect(list(page).getByRole("button", { name: "Noor Haddad, van.png, new" })).toContainText(
    "van.png",
  );
});

test("the user adds a tab to the activity, changes it, and removes it", async ({ page, hub }) => {
  await button(page, "Add a tab").click();
  await expect(button(page, "Add the tab")).toBeDisabled();
  await page.getByLabel("Name of the tab").fill("Bob");
  await button(page, "Show Messages").click();
  await button(page, "Show SMS").click();
  await button(page, "Add the tab").click();
  await expect(button(page, "Bob")).toHaveAttribute("aria-pressed", "true");
  await expect(list(page)).toContainText("in the train");
  await expect(list(page)).not.toContainText("The demo is at 15:00");
  await button(page, "Change the tab Bob").click();
  await page.getByLabel("Name of the tab").fill("Old");
  await page.getByRole("switch", { name: "Only what is new" }).click();
  await button(page, "Save the tab").click();
  await expect(button(page, "Old")).toBeVisible();
  expect((await hub.call("GetSettings")).settings.activityTabs).toEqual([
    { name: "Old", kinds: ["ACTIVITY_KIND_MESSAGE"], networks: ["sms"], onlyUnread: true },
  ]);
  await button(page, "Mark all as read").click();
  await expect(page.getByText("Nothing here.")).toBeVisible();
  await button(page, "Change the tab Old").click();
  await button(page, "Remove the tab").click();
  await expect(button(page, "Old")).toHaveCount(0);
  await button(page, "Activity settings").click();
  await expect(page.getByRole("heading", { name: "Notifications", exact: true })).toBeVisible();
});

const boxOf = async (l: Locator) => {
  const box = await l.boundingBox();
  if (!box) throw new Error("it is not on the page");
  return box;
};
const middle = async (l: Locator) => {
  const box = await boxOf(l);
  return box.y + box.height / 2;
};

test("the head of the activity has two buttons on a phone", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(button(page, "Starred messages")).toHaveCount(0);
  expect((await boxOf(button(page, "Mark all as read"))).x).toBe(294);
  expect((await boxOf(button(page, "Activity settings"))).x).toBe(338);
  const unread = await boxOf(button(page, "Unread"));
  expect(unread.x).toBe(64);
  expect(unread.width).toBeCloseTo(84, 0);
});

test("the number of the activity stays until the lines are read", async ({ page, hub }) => {
  const row = page.getByRole("button", { name: "Activity", exact: true }).first();
  const { unread } = await hub.call("ListActivity");
  expect(unread).toBeGreaterThan(1);
  await expect(row).toContainText(String(unread));
  await button(page, "Fold the chat list").click();
  await expect(button(page, `Activity, ${unread} new`)).toBeVisible();
  await button(page, "Open the chat list").click();
  await button(page, "Mark all as read").click();
  await expect(row).toHaveText("Activity");
});

test("a reminder tells its team, or the person of its chat", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const team = chats.find((c: Json) => c.teamId);
  const bob = chats.find((c: Json) => c.title === "Bob Chen");
  const { messages: ofTeam } = await hub.call("GetTeamChat", { teamId: team.teamId });
  const { messages: ofBob } = await hub.call("GetPersonChat", { personId: bob.personId });
  const at = new Date(Date.now() + 1000).toISOString();
  for (const m of [ofTeam.at(-1), ofBob.at(-1)]) await hub.call("SetReminder", { messageId: m.id, at });
  // The job queue looks for planned jobs each 5 seconds.
  const reminders = lines(page).filter({ hasText: "Reminder: " });
  await expect(reminders).toHaveCount(2, { timeout: 15_000 });
  // The team is the title of the line, and its place.
  await expect(reminders.getByText(team.title, { exact: true })).toHaveCount(2);
  await expect(reminders.getByText("Chat with Bob", { exact: true })).toBeVisible();
});

test("an email tells its people and its subject below its text", async ({ page, hub }) => {
  const subject = "Lease for rue Oberkampf";
  const from = { network: "email", fromAddress: "ines@example.com", fromName: "Inès Carrel" };
  await hub.call("Receive", { ...from, subject, body: "Here is the lease." });
  const email = lines(page).filter({ hasText: "Here is the lease." });
  await expect(email.getByText("Here is the lease.", { exact: true })).toBeVisible();
  await expect(email.getByText(`In Inès Carrel: ${subject}`, { exact: true })).toBeVisible();
  await expect(email.getByText(subject)).toHaveCount(1);
});

test("a failed message is red, and not strong", async ({ page, hub }, info) => {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: Json) => c.title === "Carol Diaz");
  await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
  await hub.call("SendMessage", { personId, network: "slack", body: "Hello" });
  const failed = lines(page).filter({ hasText: "Not sent: Hello" });
  await expect(failed.getByRole("button")).toHaveAccessibleName("Carol Diaz, Not sent: Hello");
  await expect(failed.getByText("Carol Diaz", { exact: true })).toHaveCSS("font-family", /_medium/);
  await expect(failed.getByText("Not sent: Hello")).toHaveCSS("font-family", /_regular/);
  await expect(failed.getByText("1", { exact: true })).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("failed.png") });
});

test("the mark and the boxes of the activity are small", async ({ page }) => {
  const size = async (l: Locator) => {
    const { width, height } = await boxOf(l);
    return [Math.round(width), height];
  };
  const mark = lines(page).filter({ hasText: "in the train" }).getByText("1", { exact: true }).locator("..");
  expect(await size(mark)).toEqual([17, 16]);
  const all = page.getByRole("checkbox", { name: "Select all" });
  expect(await size(all.locator("> *").first())).toEqual([18, 18]);
  const box = page.getByRole("checkbox", { name: /^Select Bob Chen/ }).locator("> :last-child > *");
  expect(await size(box)).toEqual([20, 20]);
  await expect(box).toHaveCSS("border-radius", "2.5px");
});

test("only the line that the user opened is marked", async ({ page, hub }) => {
  const thread = lines(page).filter({ hasText: "Is the title" }).first();
  await hub.call("Receive", { network: "slack", fromAddress: "U0CAROL", body: "One more line" });
  await expect(list(page)).toContainText("One more line");
  await thread.getByRole("button").click();
  await expect(page.getByRole("region", { name: "Thread" })).toBeVisible();
  await expect(list(page).locator('[aria-current="true"]')).toHaveCount(1);
});

test("a phone goes back from the activity to the chats", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Back").click();
  await expect(list(page)).toHaveCount(0);
  await expect(button(page, "Activity")).toBeVisible();
});

test("a phone shows a line of the activity in two rows", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const line = lines(page).filter({ hasText: "in the train" });
  const avatar = line.getByRole("checkbox");
  const name = line.getByText("Bob", { exact: true });
  const text = line.getByText("I am in the train", { exact: false });
  await expect(line.getByRole("button")).toHaveAccessibleName(/^Bob Chen, /);
  await expect(name).toBeVisible();
  const { height } = await boxOf(line);
  expect(height).toBeGreaterThanOrEqual(70);
  expect(height).toBeLessThanOrEqual(76);
  expect((await boxOf(avatar)).x).toBe(12);
  expect(await boxOf(name)).toMatchObject({ x: 54, width: 78 });
  expect((await boxOf(text)).x).toBe(176);
  expect((await boxOf(text)).y).toBe((await boxOf(name)).y);
  expect(Math.abs((await middle(line.locator("svg").first())) - (await middle(avatar)))).toBeLessThan(1.5);
  // The last tab leaves a place for the button after it.
  await expect(button(page, "Add a tab")).toBeInViewport({ ratio: 1 });

  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, textPx: 22 } });
  await expect.poll(async () => (await boxOf(line)).height).toBeGreaterThan(76);
  const time = await boxOf(line.getByText(/^\d+:\d\d/));
  expect((await boxOf(text)).y + (await boxOf(text)).height).toBeLessThanOrEqual(time.y);
  expect(time.x + time.width).toBeLessThanOrEqual(390);
});

for (const [width, textPx] of [
  [320, 15],
  [320, 22],
  [390, 22],
] as const)
  test(`a line shows its place and its time at ${width} px with a text of ${textPx} px`, async ({
    page,
    hub,
  }) => {
    await page.setViewportSize({ width, height: 844 });
    const { settings } = await hub.call("GetSettings");
    await hub.call("UpdateSettings", { settings: { ...settings, textPx, clock: "CLOCK_12" } });
    const { chats } = await hub.call("ListChats");
    const personId = chats.find((c: Json) => c.title === "Carol Diaz").personId;
    await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
    await hub.call("SendMessage", { personId, network: "slack", body: "Hello" });
    const bob = lines(page).filter({ hasText: "in the train" });
    const failed = lines(page).filter({ hasText: "Not sent: Hello" });
    for (const [line, person, where] of [
      [bob, "Bob Chen", "Chat with Bob"],
      [failed, "Carol Diaz", "Open to retry"],
    ] as const) {
      const name = line.getByText(person, { exact: true });
      const place = line.getByText(where, { exact: true });
      const time = line.getByText(/^\d+:\d\d [ap]m$/);
      await expect(async () => {
        for (const part of [name, place, time])
          expect(await part.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
        const text = await boxOf(line.getByText(person === "Bob Chen" ? /in the train/ : /^Not sent/));
        const [n, p, h] = [await boxOf(name), await boxOf(place), await boxOf(time)];
        expect(n.y + n.height).toBeLessThanOrEqual(text.y);
        expect(text.y + text.height).toBeLessThanOrEqual(p.y);
        expect(h.x + h.width).toBeLessThanOrEqual(text.x + text.width + 0.5);
        expect(text.width).toBeGreaterThan(180);
      }).toPass();
    }
  });

test("a long place does not hide the time of a line", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const title = "The people who help with the move to the new house in the spring";
  const who = { fromAddress: "+33633333333", fromName: "Yann" };
  const { groupId } = await hub.call("CreateGroup", {
    network: "whatsapp",
    title,
    members: [{ address: who.fromAddress, name: who.fromName }],
  });
  const mentions = [{ everyone: true, start: 0, length: 9 }];
  await hub.call("Receive", {
    network: "whatsapp",
    groupId,
    ...who,
    body: "@everyone who has a van?",
    mentions,
  });
  const line = lines(page).filter({ hasText: "who has a van?" });
  const place = line.getByText(title);
  await expect(place).toBeVisible();
  expect(await place.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
  const time = line.getByText(/^\d+:\d\d/);
  expect(await time.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
  expect((await boxOf(time)).x - (await boxOf(place)).x - (await boxOf(place)).width).toBe(6);
  await expect(time).toBeInViewport({ ratio: 1 });
});

test("the mouse and the news change the complete line", async ({ page, hub }) => {
  const line = lines(page).filter({ hasText: "in the train" });
  const name = line.getByText("Bob Chen", { exact: true });
  const color = (l: Locator) => l.evaluate((e) => getComputedStyle(e).backgroundColor);
  await expect(name).toHaveCSS("font-family", /_semibold/);
  await expect(button(page, "All").getByText("All")).toHaveCSS("font-family", /_semibold/);
  await expect(button(page, "People").getByText("People")).toHaveCSS("font-family", /_medium/);
  for (const part of [line.getByRole("checkbox"), line.getByRole("button")]) {
    await page.mouse.move(2, 2);
    await expect.poll(() => color(line)).toBe("rgba(0, 0, 0, 0)");
    await part.hover();
    await expect.poll(() => color(line)).toBe("rgb(237, 237, 234)");
  }
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, font: "Lora" } });
  await expect(name).toHaveCSS("font-family", /Lora_semibold/);
  await button(page, "Mark all as read").click();
  await expect(name).toHaveCSS("font-family", /Lora_medium/);
  const thread = lines(page).filter({ hasText: "Is the title" });
  await thread.getByRole("button").click();
  await expect(page.getByRole("region", { name: "Thread" })).toBeVisible();
  await expect.poll(() => color(thread.getByRole("button"))).toBe("rgb(230, 230, 226)");
  // The circle of the initials does not disappear on this color.
  await expect(thread.getByRole("checkbox").getByText("CD").locator("..")).toHaveCSS(
    "background-color",
    "rgb(205, 205, 202)",
  );
});

for (const [size, width, height, side, space] of [
  ["a phone", 390, 844, 13, 26],
  ["a computer", 1440, 900, 19, 30],
] as const)
  test(`the message field fills the card of a thread on ${size}`, async ({ page }) => {
    await button(page, "Chats").click();
    await button(page, "Threads").click();
    await page.setViewportSize({ width, height });
    const thread = page.getByRole("region", { name: "Thread in Carol Diaz" });
    // A picture of the thread loads, and then the card is higher.
    await expect(async () => {
      const card = await boxOf(thread.locator("> div").last());
      // The border of the field is around the text and the buttons.
      const field = await boxOf(thread.getByLabel("Reply in this thread").locator(".."));
      expect(field.x - card.x).toBe(side);
      expect(field.width).toBe(card.width - 2 * side);
      expect(card.y + card.height - field.y - field.height).toBeCloseTo(side, 0);
      const first = await boxOf(thread.getByText("Carol", { exact: true }).first());
      expect(first.y - card.y).toBeCloseTo(side, 0);
    }).toPass();
    await expect(thread.locator("..")).toHaveCSS("row-gap", `${space}px`);
  });
