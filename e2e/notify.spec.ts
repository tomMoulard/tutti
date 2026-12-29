import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, openSettings, test } from "./hub.ts";

// biome-ignore lint/suspicious/noExplicitAny: The answers of the hub have no types here.
type Json = any;

async function select(page: Page, label: string, option: string) {
  await page.getByRole("button", { name: new RegExp(`^${label}: `) }).click();
  await page.getByRole("menu", { name: label }).getByRole("button", { name: option, exact: true }).click();
  await expect(button(page, `${label}: ${option}`)).toBeVisible();
}

const news = async (hub: Hub): Promise<Json> => (await hub.call("GetSettings")).settings.notifications ?? {};
const change = async (hub: Hub, notifications: Json) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, notifications } });
};
const chat = async (hub: Hub, title: string): Promise<Json> =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === title);

test("each option of the notifications stays", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 1460 });
  await openSettings(page, "Notifications");
  await expect(page.getByRole("checkbox", { name: "A team writes: badge" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
  await page.screenshot({ path: info.outputPath("notifications.png") });
  const watch = page.getByRole("checkbox", { name: "A person writes: watch" });
  await watch.click();
  await expect(watch).toHaveAttribute("aria-checked", "false");
  await page.getByRole("switch", { name: "Follow Do Not Disturb and Focus" }).click();
  await select(page, "Put quiet chats in one summary", "08:00 and 18:00");
  await select(page, "Written by", "The assistant");
  await select(page, "Clear the dot", "When I read each line");
  await select(page, "Sound", "Bell");
  await select(page, "Sound", "Knock");
  await page.getByRole("switch", { name: "Different sound for each network" }).click();
  await select(page, "Show the text", "Always");
  await select(page, "Buttons on the banner", "Draft, Archive");
  await select(page, "Badge counts", "Each message");

  await button(page, "Change what the activity shows").click();
  await dialog(page).getByRole("button", { name: "Reactions" }).click();
  await expect(dialog(page).getByRole("button", { name: "Reactions" })).toHaveAttribute(
    "aria-pressed",
    "false",
  );
  await dialog(page).getByRole("button", { name: "Close" }).click();

  await button(page, "Change who can still reach you").click();
  await dialog(page).getByLabel("Search").fill("bob");
  await dialog(page).getByRole("button", { name: "Bob Chen", exact: true }).click();
  await expect(dialog(page).getByRole("button", { name: "Bob Chen", exact: true })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await dialog(page).getByRole("button", { name: "Close" }).click();
  await expect(page.getByRole("group", { name: "Who can still reach you" })).toContainText("Bob Chen");

  expect(await news(hub)).toEqual({
    ways: { person: { banner: true, sound: true, badge: true, phone: true, watch: false } },
    ignoreDeviceQuiet: true,
    summaryMinutes: [480, 1080],
    summaryByAssistant: true,
    sound: "NOTIFY_SOUND_KNOCK",
    soundByNetwork: true,
    showWhenLocked: true,
    buttons: ["BANNER_BUTTON_DRAFT", "BANNER_BUTTON_ARCHIVE"],
    badgeCountsMessages: true,
  });
  const { settings } = await hub.call("GetSettings");
  expect(settings).toMatchObject({ activityDotByLine: true, activityHidden: ["ACTIVITY_KIND_REACTION"] });

  await change(hub, { summaryMinutes: [61] });
  await expect(button(page, "Put quiet chats in one summary: 01:01")).toBeVisible();
  await button(page, "Reset this page").click();
  await expect(button(page, "Clear the dot: When I open it")).toBeVisible();
  await expect(button(page, "Reset this page")).toHaveCount(0);
});

test("a word can be for one network and for some days", async ({ page, hub }) => {
  await openSettings(page, "Notifications");
  const words = () => dialog(page).getByLabel("Words", { exact: true });
  await button(page, "Add a word").click();
  await words().press("Enter"); // An empty word does nothing.
  await words().fill("urgent, asap, urgent");
  await words().press("Enter");
  await expect(page.getByRole("group", { name: "urgent, asap" })).toContainText("In every network");
  await button(page, "Add a word").click();
  await words().fill("Oberkampf");
  await dialog(page).getByRole("button", { name: "SMS", exact: true }).click();
  await button(page, "How long: Always").click();
  await button(page, "3 days").click();
  await button(page, "Save").click();
  const row = page.getByRole("group", { name: "Oberkampf" });
  await expect(row).toContainText(/In SMS, until .+/);

  await button(page, "Edit Oberkampf").click();
  await expect(page.getByRole("button", { name: /^How long: Until / })).toBeVisible();
  await dialog(page).getByRole("button", { name: "Every network", exact: true }).click();
  await button(page, "Save").click();
  await expect(row).toContainText(/In every network, until .+/);
  await button(page, "Edit urgent, asap").click();
  await button(page, "Remove urgent, asap").click();
  await expect(page.getByRole("group", { name: "urgent, asap" })).toHaveCount(0);
  const { wordRules } = await news(hub);
  expect(wordRules).toEqual([{ words: ["Oberkampf"], until: expect.any(String) }]);
});

test("the dot of the activity goes away after a look", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  expect((await hub.call("ListActivity")).dot).toBeGreaterThan(0);
  await page.getByRole("navigation").getByRole("button", { name: "Activity" }).click();
  await expect.poll(async () => (await hub.call("ListActivity")).dot ?? 0).toBe(0);
  expect((await hub.call("ListActivity")).unread).toBeGreaterThan(0);
});

test("the badge counts the chats, or the messages, of the events of the table", async ({ page, hub }) => {
  for (const c of (await hub.call("ListChats")).chats)
    if (c.unread && c.title !== "Bob Chen")
      await hub.call("SetChatFlags", { personId: c.personId, teamId: c.teamId, flags: { muted: true } });
  const off = { badge: false };
  const others = Object.fromEntries(
    ["mention", "reaction", "failed", "assistant", "call", "reminder"].map((k) => [k, off]),
  );
  await change(hub, { ways: others });
  await expect(page).toHaveTitle("(1) Tutti");
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "one more" });
  await expect.poll(async () => (await chat(hub, "Bob Chen")).unread).toBeGreaterThan(1);
  const { unread } = await chat(hub, "Bob Chen");
  await change(hub, { ways: others, badgeCountsMessages: true });
  await expect(page).toHaveTitle(`(${unread}) Tutti`);
  await change(hub, { ways: { ...others, person: off } });
  await expect(page).toHaveTitle("Tutti");
});

test("the buttons of a banner act on the chat", async ({ page, hub }) => {
  await page.addInitScript(() => {
    document.hasFocus = () => false;
    const shown: unknown[] = [];
    Object.assign(window, { shown });
    // This browser never permits a notification.
    Object.defineProperty(Notification, "permission", { get: () => "granted" });
    ServiceWorkerRegistration.prototype.showNotification = async (title, options) => {
      shown.push({ title, ...options });
    };
  });
  await change(hub, { buttons: ["BANNER_BUTTON_DRAFT", "BANNER_BUTTON_ARCHIVE", "BANNER_BUTTON_READ"] });
  await page.reload();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "are you there?" });
  await expect.poll(() => page.evaluate(() => (window as Json).shown.length)).toBe(1);
  const [banner] = await page.evaluate(() => (window as Json).shown);
  const { personId } = await chat(hub, "Bob Chen");
  expect(banner).toMatchObject({
    title: "Bob Chen",
    body: "are you there?",
    data: `personId/${personId}`,
    actions: [{ action: "draft" }, { action: "archive" }, { action: "read" }],
  });
  const click = (action: string) =>
    page.evaluate(
      ([target, action]) =>
        navigator.serviceWorker.dispatchEvent(
          new MessageEvent("message", { data: { target, button: action } }),
        ),
      [`personId/${personId}`, action],
    );
  await click("read");
  await expect.poll(async () => (await chat(hub, "Bob Chen")).unread ?? 0).toBe(0);
  await click("archive");
  await expect.poll(async () => (await chat(hub, "Bob Chen")).flags?.archived).toBe(true);
  await click("draft");
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await page.evaluate(() =>
    navigator.serviceWorker.dispatchEvent(new MessageEvent("message", { data: { target: "activity" } })),
  );
  await expect(page.getByRole("list", { name: "Activity" })).toBeVisible();
  // The service worker that the hub gives is complete.
  expect(await (await page.request.get(new URL("/notify.js", page.url()).href)).text()).toContain(
    "notificationclick",
  );
});
