import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, openSettings, select, test } from "./hub.ts";

const settingsOf = async (hub: Hub): Promise<Json> => (await hub.call("GetSettings")).settings;
const change = async (hub: Hub, values: Json) =>
  hub.call("UpdateSettings", { settings: { ...(await settingsOf(hub)), ...values } });
const row = (page: Page, name: string) => page.getByRole("group", { name, exact: true });
const lefts = async (page: Page, names: string[]) =>
  Promise.all(names.map(async (name) => (await button(page, name).boundingBox())?.x));

/** Saves a picture on the computer of the test, and gives its name in the chat. */
const receivePicture = (hub: Hub) =>
  hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000003",
    body: "Look",
    files: [
      {
        name: "dot.png",
        mediaType: "image/png",
        data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
      },
    ],
  });
const openPicture = async (page: Page) => {
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Bob Chen/ })
    .click();
  await button(page, "Open dot.png").click();
  return page.getByRole("dialog", { name: "dot.png" });
};

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test("the look is one card, without the options of a computer", async ({ page, hub }) => {
    await openSettings(page, "Appearance");
    for (const name of ["Chat list width", "When the chat list is folded", "Longest line of a message"])
      await expect(row(page, name)).toHaveCount(0);
    await select(page, "Text size", "Large");
    await expect.poll(async () => (await settingsOf(hub)).textPx).toBe(18);
    await select(page, "Text size", "Same as device");
    await expect.poll(async () => (await settingsOf(hub)).textPx).toBeUndefined();
  });

  test("the notifications have three columns", async ({ page, hub }) => {
    await openSettings(page, "Notifications");
    await expect(page.getByRole("checkbox", { name: /^A VIP writes: / })).toHaveCount(3);
    const banner = page.getByRole("checkbox", { name: "A VIP writes: banner" });
    await banner.click();
    await expect(banner).toHaveAttribute("aria-checked", "false");
    // A phone shows its banners with the part "phone".
    expect((await settingsOf(hub)).notifications.ways.vip).toMatchObject({ banner: true, phone: false });
  });

  test("the pages have no words about a mouse, and the filters are last", async ({ page, hub }) => {
    await openSettings(page, "Chats and messages");
    await page.getByRole("switch", { name: "Return key sends" }).click();
    await expect.poll(async () => (await settingsOf(hub)).enterIsSend ?? false).toBe(false);
    await select(page, "Play videos and GIFs", "On Wi-Fi only");
    expect(await settingsOf(hub)).toMatchObject({ autoplay: true, autoplayOnWifi: true });
    await expect(page.getByText(/click|mouse/i)).toHaveCount(0);
    const top = async (text: string) => (await page.getByText(text, { exact: true }).boundingBox())?.y ?? 0;
    expect(await top("Your filters")).toBeGreaterThan(await top("Files and previews"));
    await button(page, "Back").click();
    await button(page, "Gestures").click();
    await expect(row(page, "Swipe distance")).toBeAttached();
    await expect(page.getByText("Mouse and trackpad")).toHaveCount(0);
    await button(page, "Back").click();
    await button(page, "Advanced").click();
    await expect(page.getByText("Webhooks", { exact: true })).toBeVisible();
    await expect(page.getByText("For your scripts")).toHaveCount(0);
    await button(page, "Back").click();
    await page.getByLabel("Search the settings").fill("middle click");
    await expect(page.getByRole("list", { name: "Options" })).toHaveCount(0);
  });

  test("the space of an account is below its name", async ({ page, hub }) => {
    await hub.call("SaveSpace", { space: { name: "Work" } });
    await openSettings(page, "Spaces");
    const account = page.getByRole("group", { name: /^Space of WhatsApp, / });
    const name = await account.getByText("WhatsApp").boundingBox();
    const choice = await account.getByRole("button", { name: "Work" }).boundingBox();
    expect(choice?.y ?? 0).toBeGreaterThan((name?.y ?? 0) + (name?.height ?? 0));
  });
});

test("the languages that you read are chips, and one always stays", async ({ page, hub }) => {
  await openSettings(page, "Appearance");
  const languages = row(page, "Languages you read");
  await expect(languages.getByRole("button", { name: /^Remove / })).toHaveCount(0);
  await button(page, "Add a language").click();
  // The name in Arabic starts on the side of the others.
  await expect(button(page, "العربية").getByText("العربية")).toHaveCSS("text-align", "left");
  await button(page, "Français").click();
  await button(page, "Done").click();
  await expect(languages).toContainText("Français");
  expect((await settingsOf(hub)).languages).toEqual(["English", "French"]);
  await button(page, "Remove Français").click();
  await expect.poll(async () => (await settingsOf(hub)).languages ?? []).not.toContain("French");
  await page.getByRole("switch", { name: "Translate messages" }).click();
  await expect.poll(async () => (await settingsOf(hub)).autoTranslate).toBe(true);
});

test("the folded chat list can show the names", async ({ page, hub }) => {
  await openSettings(page, "Appearance");
  await select(page, "When the chat list is folded", "Show names");
  expect(await settingsOf(hub)).toMatchObject({ foldedNames: true });
  await button(page, "Chats").click();
  await button(page, "Fold the chat list").click();
  await expect(page.getByRole("list", { name: "Chats" }).getByText("Bob", { exact: true })).toBeVisible();
});

test("a gesture on a picture does what the user selected", async ({ page, hub }) => {
  await receivePicture(hub);
  await openSettings(page, "Gestures");
  await select(page, "Tap once", "Close");
  await select(page, "Press and hold a file", "Nothing");
  expect(await settingsOf(hub)).toMatchObject({
    viewerTap: "VIEWER_ACTION_CLOSE",
    viewerHold: "VIEWER_ACTION_NONE",
  });
  await button(page, "Chats").click();
  const viewer = await openPicture(page);
  await viewer.getByRole("img", { name: "dot.png", exact: true }).click();
  await expect(viewer).toHaveCount(0);
  await change(hub, { viewerTap: "VIEWER_ACTION_FORWARD" });
  await button(page, "Open dot.png").click();
  await viewer.getByRole("img", { name: "dot.png", exact: true }).click();
  await expect(page.getByRole("dialog", { name: /^Forward/ })).toBeVisible();
});

test("a download can ask for its place each time", async ({ page, hub }) => {
  await receivePicture(hub);
  await page.addInitScript(() => {
    const parts: number[] = [];
    Object.assign(window, {
      parts,
      showSaveFilePicker: async (o: { suggestedName: string }) => {
        Object.assign(window, { asked: o.suggestedName });
        return {
          createWritable: async () =>
            new WritableStream({
              write: (part: Blob | Uint8Array) =>
                void parts.push(part instanceof Blob ? part.size : part.length),
            }),
        };
      },
    });
  });
  await page.reload();
  await openSettings(page, "Chats and messages");
  await select(page, "Save files in", "Ask me each time");
  expect((await settingsOf(hub)).askSavePlace).toBe(true);
  await button(page, "Chats").click();
  const viewer = await openPicture(page);
  await viewer.getByRole("button", { name: "Download" }).first().click();
  await expect.poll(() => page.evaluate(() => (window as Json).asked)).toBe("dot.png");
});

test("the badge counts a workflow that failed, until the user looks", async ({ page, hub }) => {
  const off = { badge: false };
  const ways = Object.fromEntries(
    ["vip", "person", "team", "mention", "reaction", "failed", "assistant", "call", "reminder"].map((k) => [
      k,
      off,
    ]),
  );
  await change(hub, { notifications: { ways } });
  await page.route("**/ListWorkflows", async (r) => {
    const answer = await r.fetch();
    const run = { id: "r1", status: "RUN_STATUS_FAILED", createdAt: new Date().toISOString() };
    await r.fulfill({
      response: answer,
      json: { workflows: [{ id: "w1", name: "Bins", recentRuns: [run] }] },
    });
  });
  await page.reload();
  await expect(page).toHaveTitle("Tutti");
  await openSettings(page, "Notifications");
  await page.getByRole("checkbox", { name: "A workflow failed: badge" }).click();
  await expect(page).toHaveTitle("(1) Tutti");
  await button(page, "Workflows").click();
  await expect(page).toHaveTitle("Tutti");
});

test("the rules have their order, and short values", async ({ page, hub }) => {
  await change(hub, {
    networkRules: {
      slack: { quiet: { startMinute: 1080, endMinute: 540 }, assistant: "ASSISTANT_LEVEL_ASK" },
    },
  });
  await openSettings(page, "Rules by network");
  const table = page.getByRole("table", { name: "Values by network" });
  await expect(table.getByRole("rowheader")).toHaveText([
    "Read receipts",
    "Typing signal",
    "Undo send",
    "Quiet hours",
    "Save files",
    "Camera roll",
    "Keep messages",
    "Timed messages",
    "On a new message",
    "Reply language",
  ]);
  await expect(button(page, "Quiet hours for Slack: 18:00 to 09:00")).toHaveText("18-09");
  await expect(button(page, "Quiet hours everywhere: Device")).toBeVisible();
  await expect(button(page, "Assistant for Slack: Write a draft")).toHaveText("Draft");
});

test("the menu gives each page 50 pixels, and the stop of the assistant is below its models", async ({
  page,
  hub,
}) => {
  await change(hub, { networkNames: true });
  await openSettings(page, "Assistant");
  const y = async (name: string) => (await button(page, name).first().boundingBox())?.y ?? 0;
  expect((await y("Chats and messages")) - (await y("Appearance"))).toBe(50);
  const [changed] = await lefts(page, ["Changed by you, 1"]);
  expect(changed).toBeGreaterThan(150);
  const top = async (text: string) =>
    (await page.getByText(text, { exact: true }).last().boundingBox())?.y ?? 0;
  expect(await y("Stop the assistant")).toBeLessThan(await top("Calendar"));
});
