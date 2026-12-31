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

/** The color of the icon of a network and of its tile, as the browser paints them. */
const iconOf = (page: Page, network: string, at = 0) =>
  page
    .locator(`[data-network="${network}"]`)
    .nth(at)
    .evaluate((tile) => {
      const shape = tile.querySelector("svg path, svg rect, svg circle");
      const style = shape ? getComputedStyle(shape) : undefined;
      const paint = style?.fill === "none" ? style.stroke : (style?.fill ?? "");
      const hex = (rgb: string) =>
        `#${(rgb.match(/\d+/g) ?? [])
          .slice(0, 3)
          .map((x) => Number(x).toString(16).padStart(2, "0"))
          .join("")}`;
      return { icon: hex(paint), tile: hex(getComputedStyle(tile).backgroundColor) };
    });

/** The contrast of two colors, 1 to 21, as WCAG defines it. */
function contrast(a: string, b: string) {
  const light = (hex: string) => {
    const [r = 0, g = 0, b = 0] = [1, 3, 5].map((i) => {
      const v = Number.parseInt(hex.slice(i, i + 2), 16) / 255;
      return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const [x, y] = [light(a), light(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

const colored = [
  "whatsapp",
  "imessage",
  "telegram",
  "slack",
  "teams",
  "linkedin",
  "instagram",
  "messenger",
  "signal",
  "zulip",
  "bluesky",
  "gvoice",
  "x",
  "googlechat",
];

test("each network icon has the color of its network, and yellow still marks the destination", async ({
  page,
  hub,
}, info) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await openSettings(page, "Rules by network");
  await expect(page.locator('[data-network="signal"]').first()).toBeVisible();
  const ink = (await iconOf(page, "email")).icon;
  expect(ink).toBe("#18191b");
  expect((await iconOf(page, "sms")).icon).toBe(ink);
  expect((await iconOf(page, "irc")).icon).toBe(ink);
  // Each network has its own color, and the eye can see it on the tile.
  const seen = async (need: number) => {
    const colors: string[] = [];
    for (const network of colored) {
      const { icon, tile } = await iconOf(page, network);
      expect(contrast(icon, tile), network).toBeGreaterThanOrEqual(need);
      colors.push(icon);
    }
    return colors;
  };
  const light = await seen(3);
  expect(light).not.toContain(ink);
  expect((await iconOf(page, "slack")).icon).toBe("#4a154b");
  await button(page, "Networks").click();
  await expect(page.locator('[data-network="signal"]').first()).toBeVisible();
  await page.screenshot({ path: info.outputPath("networks-light.png"), fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({ path: info.outputPath("networks-phone.png"), fullPage: true });
  await page.setViewportSize({ width: 1360, height: 960 });
  await change(hub, { theme: "THEME_DARK" });
  await expect.poll(async () => (await iconOf(page, "email")).icon).toBe("#f2f2f0");
  const dark = await seen(3);
  expect(dark).not.toEqual(light);
  await page.screenshot({ path: info.outputPath("networks-dark.png") });
  await change(hub, { contrast: "CONTRAST_HIGH" });
  await expect.poll(async () => (await iconOf(page, "email")).icon).toBe("#ffffff");
  expect(await seen(4.5)).not.toEqual(dark);
  await change(hub, { theme: "THEME_LIGHT" });
  await expect.poll(async () => (await iconOf(page, "email")).icon).toBe("#000000");
  await seen(4.5);
  await change(hub, { contrast: "CONTRAST_NORMAL" });

  // The destination of the next message is the yellow tile, and not a color of a network.
  await button(page, "Chats").click();
  await list(page)
    .getByRole("button", { name: row("Sam Rivera, WhatsApp") })
    .click();
  const next = button(page, "Next message: WhatsApp");
  await expect(next).toBeVisible();
  const target = await next.locator('[data-network="whatsapp"]').evaluate((tile) => ({
    tile: getComputedStyle(tile).backgroundColor,
    icon: getComputedStyle(tile.querySelector("svg path") as Element).fill,
  }));
  expect(target).toEqual({ tile: "rgb(255, 221, 51)", icon: "rgb(24, 25, 27)" });
  await page.screenshot({ path: info.outputPath("chat-desktop.png") });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({ path: info.outputPath("chat-phone.png") });
  await button(page, "Back").click();
  await page.screenshot({ path: info.outputPath("list-phone.png") });

  // A calm look: all the icons in the color of the text.
  // The settings open again on the page of the networks.
  await button(page, "Settings").click();
  await button(page, "Back").click();
  await button(page, "Appearance").click();
  await page.getByRole("button", { name: /^Network icons: In their own colors/ }).click();
  await page
    .getByRole("menu", { name: "Network icons" })
    .getByRole("button", { name: "In one color" })
    .click();
  await expect(button(page, "Network icons: In one color")).toBeVisible();
  await expect.poll(async () => (await hub.call("GetSettings")).settings.networkIconsOneColor).toBe(true);
  // The preview of a phone has one message of WhatsApp.
  await expect.poll(async () => (await iconOf(page, "whatsapp")).icon).toBe("#18191b");
  await page.screenshot({ path: info.outputPath("one-color-phone.png"), fullPage: true });
});

test("the search field shows the keys when they have a place", async ({ page, hub }) => {
  const keys = button(page, "Quick access");
  await expect(keys.getByText("K")).toHaveCount(0);
  await change(hub, { listWidth: 440 });
  await expect(keys.getByText("K")).toBeVisible();
  await change(hub, { listWidth: 440, textPx: 22 });
  await expect(keys.getByText("K")).toHaveCount(0);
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
  await expect(video).toHaveJSProperty("controls", true);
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
  await drag(box.y + box.height - 30); // The controls keep their own moves.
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
  await button(page, "More").click();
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
  await dialog(page).getByRole("checkbox", { name: "Alice Martin, WhatsApp" }).click();
  const send = button(page, "Forward the message");
  await expect(send).toBeDisabled();
  await expect(dialog(page)).toContainText("Answer the question about the author");
  await dialog(page).getByRole("button", { name: "No", exact: true }).click();
  await send.click();
  await expect.poll(hub.sent).toHaveLength(1);
  expect((await hub.sent())[0]).not.toContain("Bob");
});
