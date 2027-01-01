import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  messages,
  openMerged,
  openSettings,
  sendWith,
  test,
  unfold,
} from "./hub.ts";

const field = "Message";
const row = (name: string) => new RegExp(`^${name}`);
const list = (page: Page) => page.getByRole("list", { name: "Chats" });
const change = async (hub: Hub, values: Json) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...values } });
};
const bob = { network: "sms", fromAddress: "+33600000003" };

test("the look of the list and of the messages changes", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await openSettings(page, "Appearance");
  await page.screenshot({ path: info.outputPath("appearance.png"), fullPage: true });
  await button(page, "Chats and messages").click();
  await page.setViewportSize({ width: 1360, height: 1500 });
  await page.screenshot({ path: info.outputPath("chats.png") });
  await page.setViewportSize({ width: 1360, height: 960 });
  await button(page, "Chats").click();
  const chat = list(page).getByRole("button", { name: row("Bob Chen") });
  await chat.click();
  await expect(messages(page)).toContainText("in the train");
  const height = async () => Math.round((await chat.boundingBox())?.height ?? 0);
  const text = messages(page).getByRole("article").first();
  const left = async () => (await text.boundingBox())?.x ?? 0;
  expect(await height()).toBe(66);
  await change(hub, { density: "DENSITY_ROOMY" });
  await expect.poll(height).toBe(82);
  await change(hub, { density: "DENSITY_COMPACT" });
  await expect.poll(height).toBe(36);
  await change(hub, { listWidth: 440, messageLines: true, networkNames: true, dates: "DATE_STYLE_ISO" });
  await expect.poll(left).toBeGreaterThan(440);
  await page.getByLabel(field, { exact: true }).fill("On my way");
  await button(page, "Send by SMS").click();
  const mine = messages(page).getByRole("article").filter({ hasText: "On my way" });
  await expect(mine).toContainText("You");
  await expect(mine).toContainText("SMS");
  // In the style with lines, my messages are on the left too.
  expect((await mine.boundingBox())?.x).toBe(await left());
  await page.screenshot({ path: info.outputPath("lines.png") });
});

test("the buttons of the mouse do not change the height of a chat", async ({ page, hub }) => {
  // This text has one line beside the time, and two lines when it is as short as the buttons need.
  await hub.call("Receive", { ...bob, body: "I am in the train, ok?" });
  const chat = list(page).getByRole("button", { name: row("Bob Chen") });
  await expect(chat).toContainText("ok?");
  const height = async () => (await chat.boundingBox())?.height;
  for (const longPreviews of [false, true]) {
    await change(hub, { longPreviews });
    await page.mouse.move(1000, 5);
    await expect(button(page, "Pin: Bob Chen")).toHaveCount(0);
    const before = await height();
    await chat.hover();
    await expect(button(page, "Pin: Bob Chen")).toBeVisible();
    expect(await height()).toBe(before);
  }
});

test("the name of a chat is stronger while it has new messages", async ({ page, hub }) => {
  const chat = list(page).getByRole("button", { name: row("Bob Chen") });
  // Each weight of a font is its own family.
  const name = chat.getByText("Bob Chen", { exact: true });
  await expect(chat).toHaveAccessibleName(/unread$/);
  await expect(name).toHaveCSS("font-family", /_semibold/);
  await change(hub, { density: "DENSITY_COMPACT" });
  await expect.poll(async () => (await chat.boundingBox())?.height).toBe(36);
  await expect(name).toHaveCSS("font-family", /_semibold/);
  await chat.click();
  await expect(chat).not.toHaveAccessibleName(/unread/);
  await expect(name).toHaveCSS("font-family", /_medium/);
  await change(hub, { density: "DENSITY_UNSPECIFIED" });
  await expect.poll(async () => (await chat.boundingBox())?.height).toBe(66);
  await expect(name).toHaveCSS("font-family", /_medium/);
});

test("a pressed button shows it, also with black text", async ({ page, hub }) => {
  await openSettings(page, "People");
  const merge = button(page, "Merge").first();
  const color = () => merge.evaluate((e) => getComputedStyle(e).backgroundColor);
  const black = "rgb(0, 0, 0)";
  const looks: Json[] = [
    { theme: "THEME_LIGHT", contrast: "CONTRAST_HIGH" },
    { theme: "THEME_LIGHT", contrast: "CONTRAST_NORMAL", colors: { background: "#FFFFFF", text: "#000000" } },
  ];
  for (const look of looks) {
    await page.mouse.move(2, 2);
    await change(hub, look);
    await expect.poll(color).toBe(black);
    await merge.hover();
    await expect.poll(color).not.toBe(black);
    await page.mouse.down();
    // The transition from the hover must end first.
    await page.waitForTimeout(250);
    expect(await color()).not.toBe(black);
    // The button does nothing when the mouse leaves it first.
    await page.mouse.move(2, 2);
    await page.mouse.up();
  }
});

test("the search field shows the keys when they have a place", async ({ page, hub }) => {
  const keys = button(page, "Command palette");
  await expect(keys).toHaveCount(0);
  await change(hub, { listWidth: 440 });
  await expect(keys.getByText("K")).toBeVisible();
  await change(hub, { listWidth: 440, textPx: 22 });
  await expect(keys).toHaveCount(0);
  await change(hub, { listWidth: 440, textPx: 15 });
  await keys.click();
  await expect(dialog(page)).toBeVisible();
});

test("the list folds in a narrow window, and opens again", async ({ page, hub }) => {
  await change(hub, { autoFold: true, hideFoldedChats: true });
  await page.setViewportSize({ width: 1000, height: 800 });
  await expect(button(page, "Open the chat list")).toBeVisible();
  await expect(list(page).getByRole("listitem")).toHaveCount(0);
  await button(page, "Open the chat list").click();
  await expect(button(page, "Fold the chat list")).toBeVisible();
  await button(page, "Fold the chat list").click();
  await expect(button(page, "Open the chat list")).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(button(page, "Fold the chat list")).toBeVisible();
});

test("the order of the chats follows the user, and waits while the user looks", async ({ page, hub }) => {
  const names = () =>
    list(page)
      .getByRole("button")
      .evaluateAll((all) =>
        all.flatMap((x) => /^(Bob|Carol|Dan|Emma)\b/.exec(x.getAttribute("aria-label") ?? "")?.[1] ?? []),
      );
  await change(hub, { chatOrder: "CHAT_ORDER_NAME" });
  // One read for the two sides, because the list can still load.
  await expect
    .poll(async () => {
      const now = await names();
      return now.length > 2 && now.join() === now.toSorted().join();
    })
    .toBe(true);
  await change(hub, { chatOrder: "CHAT_ORDER_UNSPECIFIED", keepOrder: true });
  await page.mouse.move(700, 400);
  // The page gets the new order some time after the hub. A read before that
  // gives the order by name, and the list then changes under the mouse.
  let before: string[] = [];
  await expect
    .poll(async () => {
      before = await names();
      return before.length > 2 && before.join() !== before.toSorted().join();
    })
    .toBe(true);
  const last = list(page).getByRole("button", { name: row(before.at(-1) ?? "") });
  await last.hover();
  const { chats } = await hub.call("ListChats");
  const id = chats.find((c: Json) => c.title.startsWith(before.at(-1))).personId;
  const { person, defaultNetwork } = await hub.call("GetPersonChat", { personId: id });
  const from = person.identities.find((i: Json) => i.network === defaultNetwork);
  await hub.call("Receive", { network: from.network, fromAddress: from.address, body: "Something new" });
  await expect(last).toContainText("Something new");
  expect(await names()).toEqual(before);
  await page.mouse.move(700, 400);
  await expect.poll(async () => (await names())[0]).toBe(before.at(-1));
});

test("a quiet chat goes to the archive, and a draft has a mark", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  expect(chats.length).toBeGreaterThan(2);
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await page.getByLabel(field, { exact: true }).fill("Not ready");
  const chat = list(page).getByRole("button", { name: row("Bob Chen") });
  const marks = () => chat.locator("svg").count();
  await expect.poll(marks).toBeGreaterThan(0);
  const before = await marks();
  await change(hub, { hideDrafts: true });
  await expect.poll(marks).toBe(before - 1);
  await page.clock.setFixedTime(new Date(Date.now() + 40 * 24 * 3600_000));
  await change(hub, { archiveAfterDays: 30 });
  await expect(button(page, "Archived chats")).toBeVisible();
});

test("the first message on a network waits for an answer", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33699999999",
    fromName: "Zoe",
    body: "Hello",
  });
  await change(hub, { askFirst: true, noSpelling: true });
  await page.getByRole("button", { name: row("Zoe") }).click();
  await sendWith(page, "WhatsApp");
  const text = page.getByLabel(field, { exact: true });
  await text.fill("Hello Zoe");
  await expect(text).toHaveAttribute("spellcheck", "false");
  await button(page, "Send by WhatsApp").click();
  await expect(dialog(page)).toContainText("Your first message by WhatsApp");
  await button(page, "Cancel").click();
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send by WhatsApp").click();
  await button(page, "Send the first message").click();
  await expect.poll(hub.sent).toEqual(["whatsapp:Hello Zoe"]);
  await text.fill("How are you?");
  await expect(messages(page)).toContainText("Hello Zoe");
  await button(page, "Send by WhatsApp").click();
  await expect.poll(hub.sent).toHaveLength(2);
});

test("a message shows its bold words, its lists, and its code", async ({ page, hub }, info) => {
  const body = [
    "The *van* is __booked__, _really_, and ~Thursday~ is `not ok`. 2*3*4 and my_file_name stay.",
    "- the table",
    "- the *lamp*",
    "Then:",
    "1. load",
    "2. drive",
    "```js\nconst a = 1;\n```",
    "- Bob",
  ].join("\n");
  await hub.call("Receive", { ...bob, body });
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  const article = messages(page).getByRole("article").filter({ hasText: "table" });
  const weight = (text: string) =>
    article.getByText(text, { exact: true }).evaluate((e) => getComputedStyle(e).fontFamily);
  expect(await weight("van")).not.toBe(await weight("not ok"));
  await expect(article.getByRole("listitem")).toHaveCount(4);
  await expect(article.getByText("const a = 1;")).toBeVisible();
  await expect(article).toContainText("2*3*4 and my_file_name stay.");
  await expect(article).toContainText("- Bob");
  await page.screenshot({ path: info.outputPath("markdown.png") });
  await change(hub, { plainText: true });
  await expect(article).toContainText("The *van* is __booked__");
});

test("a video plays in the chat, and opens on the complete screen", async ({ page, hub }, info) => {
  await change(hub, { autoplay: true });
  const data = readFileSync(new URL("files/clip.webm", import.meta.url)).toString("base64");
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33688888888",
    fromName: "Vic",
    files: [
      { name: "clip.webm", mediaType: "video/webm", data },
      { name: "bad.webm", mediaType: "video/webm", data: "GkXfow==" },
    ],
  });
  await page.getByRole("button", { name: row("Vic") }).click();
  const small = page.getByRole("button", { name: "Open clip.webm" });
  await expect(small.locator("video")).toHaveJSProperty("autoplay", true);
  await change(hub, { autoplay: false });
  await expect(small.locator("video")).toHaveJSProperty("autoplay", false);
  await page.screenshot({ path: info.outputPath("video.png") });
  await small.click();
  const viewer = page.getByRole("dialog", { name: "clip.webm" });
  const video = viewer.getByLabel("clip.webm", { exact: true }).and(page.locator("video"));
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime)).toBeGreaterThan(0);
  await page.screenshot({ path: info.outputPath("viewer.png") });
  const box = await video.boundingBox();
  if (!box) throw new Error("no video");
  const drag = async (y: number) => {
    await page.mouse.move(700, y);
    await page.mouse.down();
    await page.mouse.move(400, y, { steps: 8 });
    await page.mouse.up();
  };
  const bar = await viewer.getByRole("slider", { name: "Position in the video" }).boundingBox();
  await drag(bar ? bar.y + bar.height / 2 : 0); // The bar keeps its own moves.
  await expect(viewer).toBeVisible();
  await drag(box.y + 100);
  await expect(page.getByRole("dialog", { name: "bad.webm" })).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "Back" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("the network icon of a message shows below the mouse, or never", async ({ page, hub }) => {
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  const message = messages(page).getByRole("article").first();
  const icon = message.locator(":scope > div").first().locator("svg");
  await expect(icon).toBeVisible();
  const opacity = () => icon.evaluate((el) => getComputedStyle(el.closest("[data-reveal]") ?? el).opacity);
  await change(hub, { networkIcons: "NETWORK_ICONS_ON_POINT" });
  await page.mouse.move(5, 5);
  await expect.poll(opacity).toBe("0");
  await message.hover();
  await expect.poll(opacity).toBe("1");
  await change(hub, { networkIcons: "NETWORK_ICONS_NEVER" });
  await expect(icon).toHaveCount(0);
});

test("Tutti opens on the activity, with the dates of the user", async ({ page, hub }) => {
  await change(hub, { openActivity: true, dates: "DATE_STYLE_NUMBERS" });
  await page.clock.setFixedTime(Date.now() + 10 * 24 * 3600 * 1000);
  await page.reload();
  await expect(page.getByRole("list", { name: "Activity" })).toBeVisible();
  await expect(page.getByText(/^\d\d\/\d\d\/\d{4}$/).first()).toBeVisible();
});

test("the composer asks for the network of each message", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await change(hub, { replyBy: "REPLY_BY_ASK" });
  await expectTarget(page, "Select a network");
  const text = page.getByLabel(field, { exact: true });
  const menu = page.getByRole("menu", { name: "Send with" });
  for (const words of ["Hello Sam", "How are you?"]) {
    await text.fill(words);
    await button(page, "Select a network").click();
    // No network is the next one before the user selects it.
    await expect(menu.locator('[aria-pressed="true"]')).toHaveCount(0);
    expect((await hub.sent()).some((m) => m.includes(words))).toBe(false);
    await menu.getByRole("button", { name: "Send with WhatsApp" }).click();
    await button(page, "Send by WhatsApp").click();
    await expect.poll(hub.sent).toContain(`whatsapp:${words}`);
    await expectTarget(page, "Select a network");
  }
  // A filter with one network selects it, but a filter with two does not.
  await button(page, "Show only SMS").click();
  await expectTarget(page, "SMS");
  await button(page, "Show only WhatsApp").click();
  await expectTarget(page, "Select a network");
  await button(page, "Show only SMS").click();
  await button(page, "Show only WhatsApp").click();
  // A chat with its own network does not ask.
  await button(page, "Chat options").click();
  await expect(dialog(page)).toContainText("Tutti asks for the network of each message, as in the settings.");
  await dialog(page).getByRole("button", { name: "SMS", exact: true }).click();
  await dialog(page).getByRole("button", { name: "Close" }).click();
  await expectTarget(page, "SMS");
});

test("no network gets the typing signal before the user selects one", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await change(hub, { replyBy: "REPLY_BY_ASK", typingSignal: true });
  await expectTarget(page, "Select a network");
  const told: string[] = [];
  page.on("request", (r) => r.url().endsWith("/SetTyping") && told.push(r.postDataJSON().network));
  const text = page.getByLabel(field, { exact: true });
  await text.fill("H");
  await sendWith(page, "SMS");
  await text.fill("Hello");
  await expect.poll(() => told).toEqual(["sms"]);
});

test("a thread without the network icons has none", async ({ page, hub }) => {
  await button(page, "Threads").click();
  const message = page.getByRole("log", { name: "Thread" }).first().getByRole("article").first();
  const icon = message.locator(":scope > div").first().locator("svg");
  await expect(icon).toBeVisible();
  await change(hub, { networkIcons: "NETWORK_ICONS_NEVER" });
  await expect(icon).toHaveCount(0);
});

test("a forward asks if it says who wrote the message", async ({ page, hub }) => {
  await change(hub, { askForward: true, alwaysSpelling: true });
  await page.getByRole("button", { name: row("Bob Chen") }).click();
  await expect(page.getByLabel(field, { exact: true })).toHaveAttribute("spellcheck", "true");
  const message = messages(page).getByRole("article").first();
  await message.hover();
  await message.getByRole("button", { name: "Forward" }).click();
  await dialog(page).getByLabel("Find a person or a team").fill("alice");
  await dialog(page).getByRole("checkbox", { name: "Alice Martin, WhatsApp" }).click();
  const send = button(page, "Forward the message");
  await expect(send).toBeDisabled();
  await expect(dialog(page)).toContainText("Answer the question about the author");
  await dialog(page).getByRole("button", { name: "No", exact: true }).click();
  await send.click();
  await expect.poll(hub.sent).toHaveLength(1);
  expect((await hub.sent())[0]).not.toContain("Bob");
});

test.describe("in Paris", () => {
  test.use({ timezoneId: "Europe/Paris", locale: "en-US" });

  test("the times and the days follow the time zone that the user selected", async ({ page, hub }) => {
    const zone = async () => (await hub.call("GetSettings")).settings;
    await expect.poll(async () => (await zone()).timeZone).toBe("Europe/Paris");
    await hub.call("Receive", { ...bob, body: "What time is it?" });
    const chat = list(page).getByRole("button", { name: row("Bob Chen") });
    await expect(chat).toContainText("What time is it?");
    const shown = async () => /\d?\d:\d\d( [ap]m)?/.exec((await chat.textContent()) ?? "")?.[0];
    const before = await shown();

    await openSettings(page, "Appearance");
    await unfold(page);
    await button(page, "Time zone: Same as device").click();
    await page.getByLabel("Search a city").fill("zzz");
    await expect(dialog(page)).toContainText("No city has this name.");
    await page.getByLabel("Search a city").fill("auckland");
    await button(page, "Pacific/Auckland").click();
    await button(page, "Done").click();
    await expect(button(page, "Time zone: Pacific/Auckland")).toBeVisible();
    await expect.poll(zone).toMatchObject({ timeZone: "Pacific/Auckland", ownTimeZone: true });
    await button(page, "Chats").click();
    await expect.poll(shown).not.toBe(before);
    // The next start of the page keeps it.
    await page.reload();
    await expect.poll(shown).not.toBe(before);
    expect((await zone()).timeZone).toBe("Pacific/Auckland");

    await openSettings(page, "Appearance");
    await button(page, "Time zone: Pacific/Auckland").click();
    await button(page, "Same as device").click();
    await button(page, "Done").click();
    await button(page, "Chats").click();
    await expect.poll(shown).toBe(before);
    await expect.poll(async () => (await zone()).timeZone).toBe("Europe/Paris");
  });

  test("the week starts on the day that the user selected", async ({ page, hub }) => {
    await hub.call("SaveSpace", { space: { name: "Work" } });
    const days = page.getByRole("group", { name: "Days of Work" }).getByRole("button");
    const first = async () => {
      await openSettings(page, "Spaces");
      return days.first().getAttribute("aria-label");
    };
    // The language of this browser starts a week on a Sunday.
    expect(await first()).toBe("Sunday");
    for (const day of ["Monday", "Saturday", "Sunday"]) {
      await button(page, "Appearance").click();
      await button(page, /^First day of the week: /).click();
      await button(page, day).click();
      expect(await first()).toBe(day);
    }
  });
});

test("each place has its own font, also one of Google Fonts and one of the user", async ({
  page,
  hub,
}, info) => {
  const settings = async () => (await hub.call("GetSettings")).settings;
  const at = (name: string) => page.getByRole("radio", { name });
  await hub.call("Receive", { ...bob, body: "The door code is `4071-B`." });
  await openSettings(page, "Appearance");
  await button(page, "Fonts, 2 in use").click();
  await expect(at("Messages: Geist")).toHaveAttribute("aria-checked", "true");

  const search = page.getByLabel("Find a font in Google Fonts");
  await search.fill("nothing at all");
  await expect(page.getByText("No font has this name.")).toBeVisible();
  await search.fill("");
  await button(page, "Hand").click();
  await expect(page.getByRole("group", { name: "Fonts" }).getByText("Serif")).toHaveCount(0);
  await button(page, "Caveat").click();
  await expect(at("Messages: Caveat")).toBeVisible();
  // The list grows near its end.
  await button(page, "All").click();
  const rows = page.getByRole("group", { name: "Fonts" }).getByRole("button");
  await expect(rows).toHaveCount(60);
  await rows.last().scrollIntoViewIfNeeded();
  await expect.poll(() => rows.count()).toBeGreaterThan(60);

  await at("Emails: Geist").click();
  await search.fill("lora");
  await button(page, "Lora").click();
  await expect.poll(settings).toMatchObject({ messageFont: "Caveat", emailFont: "Lora" });
  await page.screenshot({ path: info.outputPath("fonts.png") });

  const choose = page.waitForEvent("filechooser");
  await button(page, "Add a file").click();
  const buffer = readFileSync(new URL("../internal/fonts/simulated.ttf", import.meta.url));
  await (await choose).setFiles({ name: "My (own) hand.ttf", mimeType: "font/ttf", buffer });
  await search.fill("my own");
  await button(page, "My own hand").click();
  await expect(at("Emails: My own hand")).toBeVisible();
  await button(page, "Delete the font My own hand").click();
  await expect(at("Emails: Geist")).toBeVisible();

  const chat = (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SetChatOptions", { personId: chat.personId, options: { font: "Nunito" } });
  await button(page, "Bob Chen: Nunito").click();
  await search.fill("lora");
  await button(page, "Lora").click();
  await expect
    .poll(async () => (await hub.call("ListChats")).chats.map((c: Json) => c.options?.font).filter(Boolean))
    .toEqual(["Lora"]);
  await button(page, "Remove the font of Bob Chen").click();
  await expect(button(page, "Remove the font of Bob Chen")).toHaveCount(0);

  await at("Messages: Caveat").click();
  await button(page, "Back to Appearance").click();
  await button(page, "Chats").click();
  await list(page)
    .getByRole("button", { name: row("Bob Chen") })
    .click();
  const words = page.getByRole("article").getByText("The door code is").last();
  await expect(words).toHaveCSS("font-family", /^"?Caveat/);
  await expect(page.getByText("4071-B", { exact: true }).last()).toHaveCSS("font-family", /JetBrainsMono/);
  await expect.poll(() => page.evaluate(() => document.fonts.check('16px "Caveat"'))).toBe(true);

  await openSettings(page, "Appearance");
  await button(page, "Fonts, 3 in use").click();
  await button(page, "Use one font everywhere").click();
  await expect.poll(settings).toMatchObject({ font: "Caveat", emailFont: "Caveat", codeFont: "Caveat" });
  await button(page, "Back to Geist").click();
  await expect(at("Code and numbers: JetBrains Mono")).toBeVisible();
});

test("a refused font tells why, and a new file replaces a deleted one everywhere", async ({ page, hub }) => {
  const add = async (name: string, buffer: Buffer) => {
    const choose = page.waitForEvent("filechooser");
    await button(page, "Add a file").click();
    await (await choose).setFiles({ name, mimeType: "font/ttf", buffer });
  };
  const file = (path: string) => readFileSync(new URL(path, import.meta.url));
  const width = () =>
    page.evaluate(() => {
      const c = document.createElement("canvas").getContext("2d");
      if (!c) throw new Error("no canvas");
      c.font = '40px "My hand", monospace';
      return c.measureText("The letters of this font").width;
    });
  await hub.call("Receive", { ...bob, body: "Hello" });
  const bobChat = async () =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === "Bob Chen");
  await openSettings(page, "Appearance");
  await button(page, /^Fonts, /).click();
  await add("My hand.ttf", Buffer.from("This is a text."));
  await expect(page.getByText("this file is not a .woff2, .ttf, or .otf font")).toBeVisible();

  const none = await width();
  await add("My hand.ttf", file("../internal/fonts/simulated.ttf"));
  await expect(button(page, "Delete the font My hand")).toBeVisible();
  await expect.poll(width).not.toBe(none);
  const wrong = await width();
  await hub.call("SetChatOptions", { personId: (await bobChat()).personId, options: { font: "My hand" } });
  await expect(button(page, "Bob Chen: My hand")).toBeVisible();
  await button(page, "Delete the font My hand").click();
  await expect(button(page, "Delete the font My hand")).toHaveCount(0);
  await expect(button(page, "Bob Chen: My hand")).toHaveCount(0);
  expect((await bobChat()).options?.font ?? "").toBe("");

  await add("My hand.ttf", file("../node_modules/@expo-google-fonts/lora/400Regular/Lora_400Regular.ttf"));
  await expect(button(page, "Delete the font My hand")).toBeVisible();
  await expect.poll(width).not.toBe(wrong);
  expect(await width()).not.toBe(none);
});

test("the font of a chat is also for its emails", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "email",
    fromAddress: "agency@example.com",
    fromName: "Agency",
    subject: "The lease",
    body: "Here is the lease.",
  });
  const chat = page.getByRole("button", { name: row("Agency") });
  await expect(chat).toBeVisible();
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Agency");
  await hub.call("SetChatOptions", { personId, options: { font: "Lora" } });
  await chat.click();
  await expect(page.getByRole("article").getByText("Here is the lease.")).toHaveCSS("font-family", /Lora/);
});

test("a mark tells that a chat is pinned or archived where its section does not", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  const icons = () =>
    list(page)
      .getByRole("button", { name: row("Bob Chen") })
      .locator("svg")
      .count();
  const search = page.getByPlaceholder("Search people and messages");
  await search.fill("Bob");
  await expect.poll(icons).toBeGreaterThan(0);
  const before = await icons();
  await hub.call("SetChatFlags", { personId, flags: { pinned: true } });
  await expect.poll(icons).toBe(before + 1);
  await search.fill("");
  await expect(button(page, /^Pinned/).first()).toBeVisible();
  await expect.poll(icons).toBe(before);
});

test("on a phone, the gestures of a chat and of a message have their own cards", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Gestures");
  await expect(page.getByRole("heading", { name: "On a message" })).toBeVisible();
  await page
    .getByRole("button", { name: /^Message swipe right: / })
    .first()
    .click();
  await button(page, "Copy").click();
  await expect
    .poll(async () => (await hub.call("GetSettings")).settings.messageSwipe)
    .toBe("MESSAGE_ACTION_COPY");
});
