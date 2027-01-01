import type { CDPSession, Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  messages,
  openMerged,
  openSettings,
  test,
} from "./hub.ts";

/** A circle of one color. Nothing is around it, or a different color. */
const disc = (page: Page, color: string, behind = "") =>
  page.evaluate(
    ([on = "", back = ""]) => {
      const canvas = Object.assign(document.createElement("canvas"), { width: 300, height: 300 });
      const pen = canvas.getContext("2d");
      if (pen && back) {
        pen.fillStyle = back;
        pen.fillRect(0, 0, 300, 300);
      }
      if (pen) pen.fillStyle = on;
      pen?.arc(150, 150, 120, 0, 7);
      pen?.fill();
      return canvas.toDataURL("image/png").split(",")[1] ?? "";
    },
    [color, behind],
  );
const png = (name: string, data: string) => ({ name, mediaType: "image/png", data });

const open = (page: Page, name: string) =>
  page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: new RegExp(`^${name}`) })
    .click();
const change = async (hub: Hub, options: Json) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...options } });
};
const bubble = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
/** The images of the network and of the photo beside a message. */
const net = (page: Page, text: string, network: string) =>
  bubble(page, text).locator(`[data-network="${network}"]`);

async function studio(hub: Hub) {
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "Studio move",
    members: [
      { address: "U1", name: "Theo Okafor" },
      { address: "U2", name: "Noor Haddad" },
    ],
  });
  return (address: string, fromName: string, body: string, more: object = {}) =>
    hub.call("Receive", { network: "slack", groupId, fromAddress: address, fromName, body, ...more });
}

test("a photo is beside each group of messages, with the network on it", async ({ page, hub }, info) => {
  const say = await studio(hub);
  await say("U1", "Theo Okafor", "@Noor Haddad, is the van booked?", {
    mentions: [{ address: "U2", start: 0, length: 12 }],
  });
  await say("U2", "Noor Haddad", "Yes, for Friday.");
  await say("U2", "Noor Haddad", "At eight.");
  await hub.call("SetProfilePhoto", {
    network: "slack",
    address: "U1",
    data: await disc(page, "red", "blue"),
  });
  await open(page, "Studio move");
  const theo = bubble(page, "is the van booked?");
  await expect(theo.locator("img")).toBeVisible();
  await expect(net(page, "is the van booked?", "slack")).toBeVisible();
  await expect(theo).toContainText("Theo");
  await expect(theo).not.toContainText("Theo Okafor");
  await expect(theo).toContainText("@Noor Haddad");
  // One photo for a group, and the initials without a photo.
  await expect(bubble(page, "Yes, for Friday.")).toContainText("NH");
  await expect(bubble(page, "At eight.")).not.toContainText("NH");
  await expect(net(page, "At eight.", "slack")).toHaveCount(0);

  // An own message shows only the network.
  await page.getByLabel("Message", { exact: true }).fill("I bring the straps.");
  await page.keyboard.press("Enter");
  await expect(net(page, "I bring the straps.", "slack")).toBeVisible();
  await expect(bubble(page, "I bring the straps.").locator("img")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("bubbles.png") });

  await change(hub, { fullSenderNames: true, shortMentions: true });
  await expect(theo).toContainText("Theo Okafor");
  await expect(theo).not.toContainText("@Noor Haddad");
  await expect(theo).toContainText("@Noor, is the van booked?");

  // The network gets the full name, also when the screen shows the short one.
  const field = page.getByLabel("Message", { exact: true });
  await field.fill("");
  await field.pressSequentially("Thanks @noo");
  await page.keyboard.press("Enter");
  await expect(field).toHaveValue("Thanks @Noor Haddad ");
  await page.keyboard.press("Enter");
  await expect.poll(async () => (await hub.sent()).at(-1)).toBe("slack:Thanks @Noor Haddad");
  await expect(bubble(page, "Thanks @Noor").last()).not.toContainText("Haddad");

  await change(hub, { photosInChats: "PHOTOS_IN_CHATS_OFF" });
  await expect(theo.locator("img")).toHaveCount(0);
  await expect(net(page, "is the van booked?", "slack")).toBeVisible();
});

test("many photos of one person in a long chat are one load", async ({ page, hub }) => {
  const say = await studio(hub);
  for (let i = 0; i < 40; i++) {
    await say("U1", "Theo Okafor", `Question ${i}`);
    await say("U2", "Noor Haddad", `Answer ${i}`);
  }
  await hub.call("SetProfilePhoto", {
    network: "slack",
    address: "U1",
    data: await disc(page, "red", "blue"),
  });
  let loads = 0;
  page.on("request", (r) => {
    if (r.url().endsWith("/GetPhotos")) loads++;
  });
  await page.reload();
  await open(page, "Studio move");
  await expect(bubble(page, "Question 39").locator("img")).toBeVisible();
  const before = loads;
  await messages(page).hover();
  for (let i = 0; i < 8; i++) await page.mouse.wheel(0, -1500);
  await expect(bubble(page, "Question 20").locator("img")).toBeAttached();
  expect(loads).toBe(before);
});

test("the photo comes again after a change of the network", async ({ page, hub }) => {
  const from = { fromAddress: "+33600000009", fromName: "Ines Carrel" };
  await hub.call("Receive", { ...from, network: "whatsapp", body: "I am at the door." });
  await hub.call("Receive", { ...from, network: "sms", body: "No internet here." });
  await openMerged(page, "Ines Carrel");
  await expect(net(page, "I am at the door.", "whatsapp")).toBeVisible();
  await expect(net(page, "No internet here.", "sms")).toBeVisible();
  await expect(messages(page).getByText("IC", { exact: true })).toHaveCount(2);

  // "Teams" keeps the network only in a chat with one person.
  await change(hub, { photosInChats: "PHOTOS_IN_CHATS_TEAMS" });
  await expect(messages(page).getByText("IC", { exact: true })).toHaveCount(0);
  await expect(net(page, "No internet here.", "sms")).toBeVisible();

  await change(hub, { photosInChats: "PHOTOS_IN_CHATS_UNSPECIFIED", networkIcons: "NETWORK_ICONS_NEVER" });
  await expect(messages(page).getByText("IC", { exact: true })).toHaveCount(2);
  await expect(net(page, "No internet here.", "sms")).toHaveCount(0);

  await messages(page).getByRole("button", { name: "Add a photo of Ines Carrel" }).first().click();
  await expect(dialog(page)).toHaveAccessibleName("Contact photo");
});

test("two people with one first name keep their full names", async ({ page, hub }) => {
  const say = await studio(hub);
  await say("U1", "Theo Okafor", "The keys are here.");
  await open(page, "Studio move");
  await expect(bubble(page, "The keys are here.")).not.toContainText("Okafor");
  await say("U3", "Theo Martin", "I take them.");
  await expect(bubble(page, "The keys are here.")).toContainText("Theo Okafor");
  await expect(bubble(page, "I take them.")).toContainText("Theo Martin");
});

test("Lines and Compact change the chat and its preview", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 900 });
  const say = await studio(hub);
  await say("U1", "Theo Okafor", "Is the van booked?");
  await openSettings(page, "Appearance");
  const style = page.getByRole("group", { name: "Message style" });
  await style.getByRole("button", { name: "Compact" }).click();
  await page.screenshot({ path: info.outputPath("compact.png") });
  await expect.poll(async () => (await hub.call("GetSettings")).settings.compactMessages).toBe(true);
  // The parts of a message, from the left to the right on one line.
  const places = (text: string) =>
    bubble(page, text).evaluate((el) =>
      [/^\s*\d?\d:\d\d/, /^Theo/, /^Is the van/].map((part) => {
        const own = [...el.querySelectorAll("div, span")].findLast(
          (x) => part.test(x.textContent ?? "") && x.getBoundingClientRect().width > 0,
        );
        const box = own?.getBoundingClientRect();
        return { x: box?.x ?? 0, y: Math.round((box?.y ?? 0) + (box?.height ?? 0) / 2) };
      }),
    );
  await button(page, "Chats").click();
  await open(page, "Studio move");
  const [when, name, words] = await places("Is the van booked?");
  expect(when?.x).toBeLessThan(name?.x ?? 0);
  expect(name?.x).toBeLessThan(words?.x ?? 0);
  expect(Math.abs((name?.y ?? 0) - (words?.y ?? 99))).toBeLessThan(3);
  const names = bubble(page, "Is the van booked?").getByText("Theo", { exact: true });
  const nameBox = await names.boundingBox();
  const gap = (words?.x ?? 0) - (nameBox?.x ?? 0) - (nameBox?.width ?? 0);
  expect(gap).toBeGreaterThanOrEqual(0);
  expect(gap).toBeLessThanOrEqual(4);
  await say("U1", "Theo Okafor", "For Friday.");
  await say("U1", "Theo Okafor", "I bring the straps.");
  const top = async (text: string) => (await bubble(page, text).boundingBox())?.y ?? 0;
  await expect.poll(async () => (await top("I bring the straps.")) - (await top("For Friday."))).toBe(29.75);

  await change(hub, { compactMessages: false, messageLines: true });
  await expect(async () => {
    const [when, name, words] = await places("Is the van booked?");
    expect(when?.x).toBeGreaterThan(name?.x ?? 0);
    expect(words?.y).toBeGreaterThan((name?.y ?? 0) + 10);
  }).toPass();
  // The time is beside the name, and not a second time below.
  await expect(bubble(page, "Is the van booked?").getByText(/\d?\d:\d\d/)).toHaveCount(1);

  // The text is near its name. The mark of a sent message is beside the time, and takes no line.
  await page.getByLabel("Message", { exact: true }).fill("I bring the ropes.");
  await page.keyboard.press("Enter");
  const own = bubble(page, "I bring the ropes.");
  const mark = own.getByRole("button", { name: /Show when$/ });
  await expect(mark).toBeVisible();
  await say("U2", "Noor Haddad", "Thank you.");
  await expect(bubble(page, "Thank you.")).toBeVisible();
  expect((await top("Thank you.")) - (await top("I bring the ropes."))).toBeCloseTo(56.8, 0);
  const y = async (text: string | RegExp) =>
    (await own.getByText(text, { exact: true }).boundingBox())?.y ?? 0;
  expect((await y("I bring the ropes.")) - (await y(/^You/))).toBeCloseTo(21.8, 0);
  await mark.click();
  await expect(mark).toHaveAttribute("aria-expanded", "true");
});

test("a picture with a clear background shows directly on the chat", async ({ page, hub }, info) => {
  const receive = (body: string, ...files: Json[]) =>
    hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33600000009",
      fromName: "Ines Carrel",
      body,
      files,
    });
  await receive("For your kitchen!", png("flowers.png", await disc(page, "#D9708A")));
  await receive(
    "",
    png("dark.png", await disc(page, "#101010")),
    png("light.png", await disc(page, "#FAFAFA")),
  );
  await receive("", png("photo.png", await disc(page, "#D9708A", "#FFFFFF")));
  await open(page, "Ines Carrel");
  const frame = (name: string) => button(page, `Open ${name}`);
  const back = "background-color";
  const clear = "rgba(0, 0, 0, 0)";
  await expect(frame("flowers.png")).toHaveCSS(back, clear);
  await expect(frame("dark.png")).toHaveCSS(back, clear);
  await expect(frame("photo.png").locator("img")).toBeAttached();
  await expect(frame("photo.png")).not.toHaveCSS(back, clear); // A white background is a part of the picture.
  await expect(bubble(page, "For your kitchen!")).toBeVisible();
  // A clear picture is a square at the start of its bubble, smaller above words. Another one has its own shape.
  const size = async (name: string) => {
    await frame(name).scrollIntoViewIfNeeded();
    const box = await frame(name).boundingBox();
    return [box?.width, box?.height];
  };
  await expect.poll(() => size("flowers.png")).toEqual([120, 120]);
  await expect.poll(() => size("dark.png")).toEqual([170, 170]);
  await expect.poll(() => size("photo.png")).toEqual([142, 142]);
  const words = page.getByText("For your kitchen!", { exact: true }).locator("..");
  // The words begin 15 px after the edge of their bubble.
  expect((await frame("flowers.png").boundingBox())?.x).toBe(((await words.boundingBox())?.x ?? 0) - 15);

  await frame("light.png").scrollIntoViewIfNeeded();
  const line = (name: string) => frame(name).locator('[style*="drop-shadow"]');
  await expect(frame("photo.png").locator("img")).toBeAttached();
  await expect(line("light.png")).toHaveCount(1);
  await expect(line("dark.png")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("light.png") });
  await change(hub, { theme: "THEME_DARK" });
  await expect(line("dark.png")).toHaveCount(1);
  await expect(line("light.png")).toHaveCount(0);
  await expect(line("flowers.png")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("dark.png") });

  // On the complete screen, a dark picture is on white, and each other one on black.
  await frame("dark.png").click();
  const stage = page.getByRole("group", { name: /Select to/ });
  await page.keyboard.press("h");
  await expect(stage).toHaveCSS(back, "rgb(255, 255, 255)");
  await page.keyboard.press("ArrowRight");
  await expect(stage).toHaveCSS(back, "rgb(0, 0, 0)");
});

test("a smaller copy of a picture keeps its clear background", async ({ page, hub }) => {
  await change(hub, { networkRules: { sms: { smallPhotos: true } } });
  await open(page, "Bob Chen");
  const size = await page.getByLabel("Message", { exact: true }).evaluate(async (field) => {
    const canvas = new OffscreenCanvas(2400, 2400);
    // A square of many colors, so that the file is large.
    const square = new ImageData(1000, 1000);
    for (let i = 0; i < square.data.length; i++) square.data[i] = i % 4 === 3 ? 255 : Math.random() * 255;
    canvas.getContext("2d")?.putImageData(square, 700, 700);
    const file = new File([await canvas.convertToBlob()], "logo.png", { type: "image/png" });
    const list = new DataTransfer();
    list.items.add(file);
    field.dispatchEvent(
      new ClipboardEvent("paste", { clipboardData: list, bubbles: true, cancelable: true }),
    );
    return file.size;
  });
  const facts = `media_type || ' ' || clear || ' ' || (size < ${size * 0.8})`;
  await expect
    .poll(async () => hub.sql(`SELECT ${facts} FROM attachment WHERE name = 'logo.png'`))
    .toEqual(["image/png colored true"]);
});

type At = { x: number; y: number };
async function touch(cdp: CDPSession, points: At[][], hold = 0) {
  const send = (type: "touchStart" | "touchMove" | "touchEnd", at: At[]) =>
    cdp.send("Input.dispatchTouchEvent", { type, touchPoints: at.map((p, id) => ({ ...p, id })) });
  await send("touchStart", points[0] ?? []);
  if (hold) await new Promise((done) => setTimeout(done, hold));
  for (const at of points.slice(1)) await send("touchMove", at);
  await send("touchEnd", []);
}

const vic = (hub: Hub, body: string, ...files: Json[]) =>
  hub.call("Receive", { network: "whatsapp", fromAddress: "+33677777777", fromName: "Vic", body, files });
const film = async () => {
  const { readFileSync } = await import("node:fs");
  const data = readFileSync(new URL("files/clip.webm", import.meta.url)).toString("base64");
  return { name: "clip.webm", mediaType: "video/webm", data };
};

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test("the fingers operate the viewer", async ({ page, context, hub }, info) => {
    await vic(hub, "the first", png("one.png", await disc(page, "#2277AA", "#EEEEEE")));
    for (let i = 0; i < 12; i++) await vic(hub, `Line ${i}`);
    await vic(hub, "the last", await film());
    await open(page, "Vic");
    await expect(button(page, "Open one.png").locator("img")).toBeVisible();
    await button(page, "Open one.png").click();
    const cdp = await context.newCDPSession(page);
    const viewer = page.getByRole("dialog", { name: "one.png" });
    const picture = viewer.getByRole("img", { name: "one.png", exact: true });
    const buttons = viewer.getByRole("button", { name: "Reply with this" });
    const width = async () => Math.round((await picture.boundingBox())?.width ?? 0);
    await expect.poll(width).toBe(390);
    const middle = { x: 195, y: 350 };
    const tap = () => touch(cdp, [[middle]]);

    // One press hides the buttons, and one more shows them.
    await tap();
    await expect(buttons).toBeHidden();
    await page.screenshot({ path: info.outputPath("bare.png") });
    await expect.poll(width).toBe(390);
    await tap();
    await expect(buttons).toBeVisible();

    // Two presses zoom at this place, and one finger then moves the picture.
    await tap();
    await tap();
    await expect.poll(width).toBe(975);
    await expect(buttons).toBeVisible();
    const left = async () => (await picture.boundingBox())?.x ?? 0;
    const before = await left();
    await touch(cdp, [[middle], [{ x: 170, y: 350 }], [{ x: 95, y: 350 }]]);
    expect(await left()).toBeLessThan(before - 60);
    await tap();
    await tap();
    await expect.poll(width).toBe(390);

    // Two fingers zoom too.
    const pair = (d: number) => [
      { x: 195 - d, y: 350 },
      { x: 195 + d, y: 350 },
    ];
    await touch(cdp, [pair(40), pair(50), pair(80), pair(100)]);
    await expect.poll(width).toBeGreaterThan(600);
    await touch(cdp, [pair(120), pair(110), pair(40), pair(20)]);
    await expect.poll(width).toBe(390);

    // A long press opens all the actions.
    await touch(cdp, [[middle]], 700);
    const actions = page.getByRole("dialog", { name: "All actions" });
    await expect(actions.getByRole("button")).toHaveText([
      "Forward",
      "Reply with this",
      "Download",
      "Show in the chat",
    ]);
    await page.screenshot({ path: info.outputPath("actions.png") });
    await actions.getByRole("button", { name: "Show in the chat" }).click();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(bubble(page, "the first")).toBeInViewport();

    // A short move down does nothing, and a longer one closes the viewer.
    await button(page, "Open one.png").click();
    await expect.poll(width).toBe(390);
    await touch(cdp, [[middle], [{ x: 195, y: 370 }], [{ x: 195, y: 410 }]]);
    await expect(viewer).toBeVisible();
    await touch(cdp, [[middle], [{ x: 195, y: 380 }], [{ x: 195, y: 500 }]]);
    await expect(viewer).toHaveCount(0);
  });

  test("a video has its own bar, and goes ten seconds back or on", async ({ page, context, hub }, info) => {
    await vic(hub, "A picture", png("one.png", await disc(page, "#2277AA", "#EEEEEE")));
    await vic(hub, "Look", await film());
    await open(page, "Vic");
    await button(page, "Open clip.webm").click();
    const viewer = page.getByRole("dialog", { name: "clip.webm" });
    const video = viewer.locator("video[aria-label]");
    const time = () => video.evaluate((v: HTMLVideoElement) => v.currentTime);
    await expect.poll(time).toBeGreaterThan(0);
    await expect(page.locator("[data-sheet]")).toHaveCSS("opacity", "1");
    await page.screenshot({ path: info.outputPath("video.png") });
    const pause = viewer.getByRole("button", { name: "Pause", exact: true });
    await expect(pause.or(viewer.getByRole("button", { name: "Play", exact: true }))).toBeVisible();
    await viewer.getByRole("button", { name: "Turn the sound off" }).click();
    await expect(video).toHaveJSProperty("muted", true);
    await viewer.getByRole("button", { name: "Turn the sound on" }).click();
    await expect(video).toHaveJSProperty("muted", false);
    const sign = viewer.getByRole("button", { name: "Open clip.webm" }).locator("svg");
    await expect(sign).toHaveAttribute("width", "22");
    const slider = viewer.getByRole("slider", { name: "Position in the video" });
    const box = async (part: Locator) => {
      const { x = 0, width = 0 } = (await part.boundingBox()) ?? {};
      return { start: x, end: x + width };
    };
    const sound = viewer.getByRole("button", { name: "Turn the sound off" });
    const length = viewer.getByText(/^0:0\d$/).last();
    expect((await box(length)).start - (await box(slider)).end).toBeCloseTo(10, 0);
    expect((await box(sound)).start - (await box(length)).end).toBeCloseTo(10, 0);
    await slider.fill("0.2");
    const cdp = await context.newCDPSession(page);
    const twice = async (x: number) => {
      await touch(cdp, [[{ x, y: 350 }]]);
      await touch(cdp, [[{ x, y: 350 }]]);
    };
    await twice(320);
    await expect(viewer.getByRole("status")).toHaveText("10 seconds on");
    // It stands on the video, and not at the edge of the screen.
    expect((await box(viewer.getByRole("status"))).end).toBeCloseTo(390 * 0.86, 0);
    await expect(viewer.getByRole("status")).toHaveCount(0);
    await twice(60);
    await expect(viewer.getByRole("status")).toHaveText("10 seconds back");
  });
});

test("the keyboard and the mouse operate the viewer", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 900 });
  await vic(hub, "Look", png("one.png", await disc(page, "#2277AA", "#EEEEEE")), await film());
  await open(page, "Vic");
  await button(page, "Open one.png").click();
  const viewer = page.getByRole("dialog", { name: "one.png" });
  const picture = viewer.getByRole("img", { name: "one.png", exact: true });
  const buttons = viewer.getByRole("button", { name: "Reply with this" });
  const height = async () => Math.round((await picture.boundingBox())?.height ?? 0);
  await expect(buttons).toBeVisible();
  await expect(page.locator("[data-sheet]")).toHaveCSS("opacity", "1");
  await page.screenshot({ path: info.outputPath("viewer.png") });
  const normal = await height();
  await page.keyboard.press("+");
  await expect.poll(height).toBe(Math.round(normal * 1.5));
  await page.keyboard.press("-");
  await expect.poll(height).toBe(normal);
  await page.mouse.move(500, 400);
  await page.keyboard.down("Control");
  await page.mouse.wheel(0, -100);
  await page.keyboard.up("Control");
  await expect.poll(height).toBeGreaterThan(normal * 2);
  await page.mouse.wheel(40, 0); // It moves the large picture, and not to the next one.
  await expect(viewer).toBeVisible();
  await page.mouse.dblclick(500, 400);
  await expect.poll(height).toBe(normal);

  // Escape first shows the buttons again, and then closes.
  await page.keyboard.press("h");
  await expect(buttons).toBeHidden();
  await page.keyboard.press("Escape");
  await expect(buttons).toBeVisible();
  await page.keyboard.press("h");
  await viewer.getByRole("button", { name: "Show the buttons" }).press("Enter");
  await expect(buttons).toBeVisible();

  // Beside a panel, a large picture leaves no empty strip in its part of the screen.
  await viewer.getByRole("button", { name: "Ask about this file" }).click();
  const stage = viewer.getByRole("group", { name: /Select to/ });
  const right = async (part: Locator) => {
    const box = await part.boundingBox();
    return Math.round((box?.x ?? 0) + (box?.width ?? 0));
  };
  await page.evaluate(() => (document.activeElement as HTMLElement).blur());
  for (let i = 0; i < 4; i++) await page.keyboard.press("+");
  await page.mouse.move(400, 400);
  await page.mouse.wheel(3000, 0);
  await page.keyboard.press("-");
  await page.keyboard.press("-");
  const space = 40 * 2.3; // The space beside the picture is large too.
  await expect.poll(() => right(picture)).toBeGreaterThan((await right(stage)) - space);
  await viewer.getByRole("button", { name: "Ask about this file" }).click();

  await page.keyboard.press("ArrowRight");
  const film2 = page.getByRole("dialog", { name: "clip.webm" });
  const video = film2.locator("video[aria-label]");
  await expect(film2.getByRole("slider", { name: "Position in the video" })).toBeVisible();
  await page.keyboard.press("j");
  await video.evaluate((v: HTMLVideoElement) => {
    v.loop = true;
    return v.play();
  });
  await page.evaluate(() => (document.activeElement as HTMLElement).blur());
  await page.keyboard.press(" ");
  await expect(video).toHaveJSProperty("paused", true);
  await page.keyboard.press("l");
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime)).toBeGreaterThan(0);
  await page.keyboard.press("m");
  await page.getByRole("dialog", { name: "All actions" }).getByRole("button", { name: "Forward" }).click();
  await expect(dialog(page)).toHaveAccessibleName("Forward");
  expect(await hub.sent()).toEqual([]);
});

test("a file leads to its message from the page about the chat, and from the search", async ({
  page,
  hub,
}) => {
  await vic(hub, "the first", png("one.png", await disc(page, "#101010")));
  for (let i = 0; i < 30; i++) await vic(hub, `Line ${i}`);
  await open(page, "Vic");
  const showInChat = async () => {
    await page.getByRole("dialog", { name: "one.png" }).getByRole("group", { name: /^one/ }).press("m");
    await dialog(page).getByRole("button", { name: "Show in the chat" }).click();
    await expect(bubble(page, "the first")).toBeInViewport();
  };
  await page.getByRole("link", { name: "Vic. About this chat" }).click();
  await button(page, "Open one.png").click();
  await showInChat();

  await page.keyboard.press("Alt+Shift+f");
  await page.getByLabel("Search everything").fill("one.png");
  await page.getByRole("button", { name: /^one\.png, / }).click();
  await showInChat();
});

/** Pastes a picture in the field of the composer. */
const paste = (page: Page, name: string, data: string) =>
  page.getByLabel("Message", { exact: true }).evaluate(
    (field, [name = "", data = ""]) => {
      const list = new DataTransfer();
      const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
      list.items.add(new File([bytes], name, { type: "image/png" }));
      field.dispatchEvent(
        new ClipboardEvent("paste", { clipboardData: list, bubbles: true, cancelable: true }),
      );
    },
    [name, data],
  );

test("the composer tells when the network fills the background with white", async ({ page, hub }, info) => {
  const from = { fromAddress: "+33600000009", fromName: "Ines Carrel", body: "Hello" };
  await hub.call("Receive", { ...from, network: "whatsapp" });
  await hub.call("Receive", { ...from, network: "telegram", body: "And here" });
  await openMerged(page, "Ines Carrel");
  const line = page.getByText("Telegram fills the background with white.");
  const files = page.getByRole("list", { name: "Files" });
  await paste(page, "photo.png", await disc(page, "red", "white"));
  await expect(files).not.toContainText("Uploading");
  await expect(line).toHaveCount(0);
  await paste(page, "flowers.png", await disc(page, "red"));
  await expect(line).toBeVisible();
  await page.screenshot({ path: info.outputPath("fills.png") });
  await button(page, "Remove flowers.png").click();
  await expect(line).toHaveCount(0);

  // WhatsApp keeps the background.
  await paste(page, "flowers.png", await disc(page, "red"));
  await expect(line).toBeVisible();
  await page.keyboard.press("Alt+n");
  await expect(line).toHaveCount(0);
});

test("a file leads to its message that the user can still stop", async ({ page, hub }) => {
  await change(hub, { undoSendSeconds: 60 });
  await vic(hub, "the first");
  await open(page, "Vic");
  await expect(bubble(page, "the first")).toBeVisible(); // Before that, Enter has no target.
  await paste(page, "mine.png", await disc(page, "red", "white"));
  await page.getByLabel("Message", { exact: true }).fill("Not sent yet");
  await page.getByLabel("Message", { exact: true }).press("Enter");
  const held = messages(page).locator('[id^="message-"]').filter({ hasText: "Not sent yet" });
  await button(page, "Open mine.png").click();
  await page.getByRole("dialog", { name: "mine.png" }).getByRole("group", { name: /^mine/ }).press("m");
  await dialog(page).getByRole("button", { name: "Show in the chat" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(held).toBeInViewport();
  expect(await hub.sent()).toEqual([]);
});

test("the page Gestures lists what the viewer does", async ({ page }, info) => {
  await openSettings(page, "Gestures");
  const row = page.getByRole("group", { name: "Double tap a video" });
  await row.scrollIntoViewIfNeeded();
  await expect(row).toContainText("10 seconds back or on");
  await expect(page.getByText("A PDF has the gestures of a picture.")).toBeVisible();
  await page.screenshot({ path: info.outputPath("gestures.png") });
});

test("the person who writes has a photo, with the network on it", async ({ page, hub }, info) => {
  const bob = { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen" };
  await hub.call("SetProfilePhoto", {
    network: "sms",
    address: bob.fromAddress,
    data: await disc(page, "red", "blue"),
  });
  await open(page, "Bob Chen");
  await expect(messages(page).locator("img").first()).toBeVisible();
  await hub.call("TypeReceived", bob);
  const writes = page.getByText("Bob is typing", { exact: true });
  await expect(writes).toBeVisible();
  const mark = writes.locator("xpath=ancestor::*[.//img][1]");
  await expect(mark.locator('[data-network="sms"]')).toBeVisible();
  const photo = await mark.locator("img").first().boundingBox();
  expect([photo?.width, photo?.height]).toEqual([36, 36]);
  await page.screenshot({ path: info.outputPath("writes.png") });
});
