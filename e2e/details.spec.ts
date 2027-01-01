import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  leaveFirstScreen,
  lockAgain,
  messages,
  nextMessage,
  openHidden,
  openMerged,
  openSettings,
  quotesInChat,
  sendWith,
  setPassphrase,
  test,
} from "./hub.ts";

const field = "Message";
const chats = "Chats";
const row = (name: string) => new RegExp(`^${name}`);

/** Selects a value in a menu, and waits until the hub has it. */
async function select(page: Page, label: string, option: string) {
  await page.getByRole("button", { name: new RegExp(`^${label}: `) }).click();
  await page.getByRole("menu", { name: label }).getByRole("button", { name: option, exact: true }).click();
  await expect(button(page, `${label}: ${option}`)).toBeVisible();
}

/** Selects a level of the assistant. All the levels are on the screen, and one is active. */
async function level(page: Page, label: string, option: string) {
  await button(page, `${label}: ${option}`).click();
  await expect(button(page, `${label}: ${option}`)).toHaveAttribute("aria-pressed", "true");
}

/** Moves a slider, and waits for the hub. */
async function slide(page: Page, label: string, value: number) {
  const saved = page.waitForResponse((r) => r.url().endsWith("/UpdateSettings") && r.ok());
  await page.getByRole("slider", { name: label }).fill(String(value));
  await saved;
}

const flip = async (page: Page, name: string) => {
  const one = page.getByRole("switch", { name, exact: true });
  const before = await one.getAttribute("aria-checked");
  await one.click();
  await expect(one).toHaveAttribute("aria-checked", before === "true" ? "false" : "true");
};

const press = async (page: Page, name: string) => {
  await button(page, name).click();
  await expect(button(page, name)).toHaveAttribute("aria-pressed", "true");
};

const addModel = (hub: Hub) =>
  hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });

const open = (page: Page, name: string) =>
  page
    .getByRole("list", { name: chats })
    .getByRole("button", { name: row(name) })
    .click();

/**
 * The same time of the day, some days after a message. The name of a day
 * counts from the message, and midnight can come between it and the test.
 */
function daysAfter(sentAt: string, days: number) {
  const at = new Date(sentAt);
  at.setDate(at.getDate() + days);
  return at;
}

/** The keyboard of this computer must not change the result. */
const plainKeyboard = async (page: Page) => {
  await page.addInitScript(() => Object.defineProperty(navigator, "keyboard", { value: undefined }));
  await page.reload();
};

const permitDrafts = async (hub: Hub) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
};

/** Keeps the addresses that the app opens, so that no test loads a real page. */
const stopLinks = async (page: Page) => {
  await page.addInitScript(() => {
    const opened: string[] = [];
    Object.assign(window, { opened, open: (url: string) => void opened.push(url) });
  });
  await page.reload();
  return () => page.evaluate(() => (window as Json).opened as string[]);
};

test("each option of the look, the chats, and the gestures stays", async ({ page, hub }) => {
  test.slow(); // It changes each option, and the computer of GitHub is slow.
  await openSettings(page, "Appearance");
  /** Selects a value that more than one option has. */
  const choose = (option: string, value: string) =>
    page.getByRole("group", { name: option }).getByRole("button", { name: value, exact: true }).click();
  await choose("Density", "Compact");
  await press(page, "24 h");
  await select(page, "Network icons", "In one color");
  await select(page, "High contrast", "On");
  await slide(page, "Text size", 18);
  await slide(page, "Corners", 0);
  await slide(page, "Chat list width", 400);
  await slide(page, "Longest line", 800);
  await select(page, "When the chat list is folded", "Hide it");
  await flip(page, "Fold it by itself");
  await press(page, "Lines");
  await choose("Photos in chats", "Teams");
  await choose("Name of the sender", "Full");
  await choose("Names in a mention", "Short");
  await select(page, "Contact photo", "Initials only");
  await select(page, "Network icon", "When I point");
  await press(page, "Show");
  await select(page, "Group messages sent within", "1 hour");
  await flip(page, "Movement and animation");
  await select(page, "Dates", "2026-12-31");
  await button(page, "Destination color Blue").click();
  await expect(button(page, "Destination color Blue")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Chats and messages").click();
  await button(page, "Languages you read: English").click();
  await button(page, "Français").click();
  await button(page, "Deutsch").click();
  await expect(button(page, "Languages you read: 3 languages")).toBeAttached();
  await button(page, "Deutsch").click();
  await button(page, "English").click();
  // One language always stays.
  await button(page, "Français").click();
  await expect(button(page, "Français")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Done").click();
  await expect(button(page, "Languages you read: Français")).toBeVisible();
  for (const name of [
    "Keep the order while you look",
    "Show drafts that are ready",
    "Ask before a first message",
    "Turn :) into an emoji",
    "Use Markdown",
    "Remove the place from photos",
    "Voice messages as text",
  ]) {
    await flip(page, name);
  }
  await select(page, "Order", "By name");
  await select(page, "Show threads", "In the chat");
  await select(page, "Follow a thread", "Only when I ask");
  await select(page, "Archive quiet chats", "After 90 days");
  await select(page, "Open Tutti on", "Last chat");
  await select(page, "Reply by", "The one I use most");
  await select(page, "Email from the main chat", "As a new email");
  await select(page, "Correct spelling", "Off");
  await select(page, "When you forward, say who wrote it", "No");
  await select(page, "Play videos and GIFs", "By themselves");
  await select(page, "Save files by itself", "Photos only");
  await select(page, "Save photos to the camera roll", "After 1 week");
  await button(page, "Quick reaction 1, 👌").click();
  await page.getByRole("menu", { name: "Emoji" }).getByRole("button", { name: "🔥" }).click();
  await expect(button(page, "Quick reaction 1, 🔥")).toBeVisible();
  await press(page, "Lines of text: 0");
  await press(page, "Command and Enter");
  await press(page, "Voice speed 2");
  await button(page, "Gestures").click();
  await select(page, "Swipe right", "Hide");
  await select(page, "Message swipe right", "Topic");
  await select(page, "Message double tap", "Answer");
  await select(page, "Long swipe right", "Mute");
  await select(page, "Long swipe left", "Mark as read");
  await select(page, "Double tap", "Nothing");
  await select(page, "Press and hold", "Call");
  await select(page, "Two fingers up", "Nothing");
  await select(page, "Message long swipe right", "Copy");
  await select(page, "Message swipe left", "All actions");
  await select(page, "Message long swipe left", "Remind me");
  await select(page, "Message press and hold", "Forward");
  await select(page, "Tap once", "Close");
  await select(page, "Double tap a picture", "Nothing");
  await slide(page, "Swipe distance", 40);
  await slide(page, "Long swipe", 80);
  await select(page, "Vibrate", "Off");
  await select(page, "Double tap and hold speed", "Slow");
  await slide(page, "Undo after a gesture", 10);
  await flip(page, "Swap left and right");
  await select(page, "Two-finger swipe on a chat", "Off");
  await select(page, "Drag a chat onto another", "Make a team");
  await select(page, "Drop a file on a chat", "Ask what to do");
  await select(page, "Middle click", "Open here");
  await select(page, "Point at a chat", "Nothing");
  await select(page, "Hold the send button", "Nothing");
  await select(page, "Swipe the network icon", "Next network");
  await select(page, "Pull down on the list", "Refresh");
  await select(page, "Swipe right on a page", "Nothing");
  const { settings } = await hub.call("GetSettings");
  expect(settings).toMatchObject({
    textPx: 18,
    corners: 0,
    listWidth: 400,
    lineWidth: 800,
    hideFoldedChats: true,
    autoFold: true,
    messageLines: true,
    photosInChats: "PHOTOS_IN_CHATS_TEAMS",
    fullSenderNames: true,
    shortMentions: true,
    networkIcons: "NETWORK_ICONS_ON_POINT",
    networkIconsOneColor: true,
    initialsOnly: true,
    networkNames: true,
    groupMinutes: 60,
    noMotion: true,
    dates: "DATE_STYLE_ISO",
    contrast: "CONTRAST_HIGH",
    colors: { highlight: "#8FC7FF" },
    keepOrder: true,
    hideDrafts: true,
    askFirst: true,
    plainText: true,
    keepPhotoPlace: true,
    chatOrder: "CHAT_ORDER_NAME",
    followThreads: "FOLLOW_THREADS_NONE",
    archiveAfterDays: 90,
    replyBy: "REPLY_BY_MOST_USED",
    newEmail: true,
    noSpelling: true,
    forwardSilent: true,
    autoplay: true,
    saveFiles: "SAVE_FILES_PHOTOS",
    cameraRoll: true,
    cameraRollAfterDays: 7,
    quickReactions: ["🔥", "❤️", "👀", "😂", "👍"],
    density: "DENSITY_COMPACT",
    clock: "CLOCK_24",
    repliesInChat: true,
    textEmoji: true,
    openLastChat: true,
    noVoiceText: true,
    hidePreviews: true,
    languages: ["French"],
    chatSwipeRight: "CHAT_ACTION_HIDE",
    messageSwipe: "MESSAGE_ACTION_TOPIC",
    messageDoubleTap: "MESSAGE_ACTION_QUOTE",
    composerSwipe: true,
    chatLongRight: "CHAT_ACTION_MUTE",
    chatLongLeft: "CHAT_ACTION_READ",
    chatDoubleTap: "CHAT_ACTION_NONE",
    chatHold: "CHAT_ACTION_CALL",
    twoFingersUp: "CHAT_ACTION_NONE",
    middleClick: "CHAT_ACTION_OPEN",
    messageLongRight: "MESSAGE_ACTION_COPY",
    messageSwipeLeft: "MESSAGE_ACTION_MENU",
    messageLongLeft: "MESSAGE_ACTION_REMIND",
    messageHold: "MESSAGE_ACTION_FORWARD",
    viewerTap: "VIEWER_ACTION_CLOSE",
    viewerDoubleTap: "VIEWER_ACTION_NONE",
    swipeDistance: 40,
    longSwipe: 80,
    noVibration: true,
    tapSpeed: "TAP_SPEED_SLOW",
    gestureUndoSeconds: 10,
    swapSides: true,
    noTrackpadSwipe: true,
    dragMakesTeam: true,
    askOnDrop: true,
    noHoverActions: true,
    noHoldSend: true,
    pullDown: "PULL_ACTION_REFRESH",
    noPageSwipe: true,
  });
  expect(settings.enterIsSend ?? false).toBe(false);
  await expect(page.getByRole("button", { name: /^Changed by you, \d\d$/ })).toBeVisible();
  // One switch gives the look of the device back, and one button each default.
  await button(page, "Appearance").click();
  await flip(page, "Follow this device");
  const now = (await hub.call("GetSettings")).settings;
  expect([now.textPx, now.clock, now.contrast, now.dates]).toEqual(Array(4).fill(undefined));
  await flip(page, "Follow this device");
  await button(page, "Reset this page").click();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await button(page, "Chats and messages").click();
  await button(page, "Reset this page").click();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await button(page, "Gestures").click();
  await button(page, "Reset this page").click();
  await expect(button(page, "Swipe right: Draft a reply")).toBeVisible();
});

test("the notifications and the table of the networks keep each choice", async ({ page, hub }) => {
  await openSettings(page, "Notifications");
  await flip(page, "Weekend, work networks");
  await flip(page, "While your calendar says busy");
  await select(page, "Show the text", "Never");
  await button(page, "Pause for 1 hour").click();
  await page.getByRole("button", { name: /^Paused until/ }).click();
  await expect(button(page, "Pause for 1 hour")).toBeVisible();

  await button(page, "Rules by network").click();
  await select(page, "Read receipts everywhere", "On");
  await select(page, "Undo send everywhere", "10 s");
  await select(page, "Quiet hours everywhere", "20:00 to 08:00");
  await select(page, "Quiet hours for Slack", "Never");
  await select(page, "Save files everywhere", "Photos only");
  await select(page, "Save files for Slack", "All");
  await select(page, "Camera roll everywhere", "Yes");
  await select(page, "Camera roll for WhatsApp", "No");
  // The pictures of an email stay in Tutti, and an SMS has no files.
  for (const name of ["Camera roll for Email", "Camera roll for SMS", "Save files for SMS"])
    await expect(page.getByRole("button", { name })).toHaveCount(0);
  await select(page, "Assistant for Email", "Write a draft");
  await select(page, "Assistant for Email", "Same");
  await button(page, "Add a person or a team: Add a person or a team").click();
  await button(page, "Bob Chen").last().click();
  const sheet = page.getByRole("dialog", { name: "Chat options" });
  // The page behind is a list of chats, so the sheet tells which one.
  await expect(sheet.getByText("Bob Chen", { exact: true })).toBeVisible();
  await sheet.getByRole("button", { name: "Mute", exact: true }).click();
  await expect(sheet.getByRole("button", { name: "Unmute", exact: true })).toBeVisible();
  const arrives = sheet.getByRole("group", { name: "When a message arrives" });
  await expect(arrives).toContainText("As in the settings. The assistant buttons always work.");
  await arrives.getByRole("button", { name: "Write a draft" }).click();
  await expect(arrives).toContainText("A draft waits here until you send it.");
  await sheet.getByRole("button", { name: "More", exact: true }).click();
  const more = page.getByRole("dialog", { name: "More", exact: true });
  await more.getByRole("switch", { name: "Always tell me" }).click();
  await more.getByRole("button", { name: "Use the assistant as in the settings" }).click();
  await expect(more.getByRole("button", { name: "Use the assistant as in the settings" })).toHaveCount(0);
  await more.getByRole("button", { name: "Close" }).click();
  await expect(arrives.getByRole("button", { name: "Do nothing" })).toHaveAttribute("aria-pressed", "true");
  await arrives.getByRole("button", { name: "Write a draft" }).click();
  await sheet.getByRole("button", { name: "Close" }).click();
  await expect(page.getByText("Assistant: write a draft. Always rings. Muted.")).toBeVisible();
  await button(page, "Edit Bob Chen").click();
  await expect(sheet).toBeVisible();
  await sheet.getByRole("button", { name: "Close" }).click();
  const { settings } = await hub.call("GetSettings");
  expect(settings).toMatchObject({
    readReceipts: true,
    undoSendSeconds: 10,
    saveFiles: "SAVE_FILES_PHOTOS",
    cameraRoll: true,
  });
  expect(settings.notifications).toMatchObject({
    quietWorkWeekend: true,
    quietWhenBusy: true,
    hideText: true,
    quiet: { startMinute: 1200, endMinute: 480 },
  });
  expect(settings.networkRules).toEqual({
    slack: { quiet: {}, saveFiles: "SAVE_FILES_ALL" },
    whatsapp: { cameraRoll: false },
  });
  // The text configuration permits a time that is not in the menu.
  await hub.call("UpdateSettings", {
    settings: { ...settings, notifications: { quiet: { startMinute: 1, endMinute: 2 } } },
  });
  await expect(button(page, "Quiet hours everywhere: 00:01 to 00:02")).toBeVisible();
});

/** The width that the page needs more than the window has. */
const tooWide = (page: Page) =>
  page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test("the list of the settings shows its groups, and the search keeps only the pages that match", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 1010 });
  await openSettings(page, "Version");
  // The list needs no scroll, so also its last page is in the window.
  await expect(button(page, "Networks")).toBeInViewport({ ratio: 1 });
  await expect(button(page, "Version")).toBeInViewport({ ratio: 1 });
  expect((await button(page, "Gestures").boundingBox())?.height).toBe(48);
  await expect(page.getByText("More settings")).toBeVisible();
  await page.getByLabel("Search the settings").fill("trackpad");
  await expect(button(page, "Gestures")).toBeVisible();
  await expect(page.getByText("For experts")).toBeVisible();
  await expect(page.getByText("More settings")).toHaveCount(0);
  await expect(button(page, "Networks")).toHaveCount(0);
});

test("the rules show all the networks at once, and one at a time on a phone", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1920, height: 900 });
  await openSettings(page, "Rules by network");
  const table = page.getByRole("table", { name: "Values by network" });
  const last = table.getByRole("columnheader").last();
  await expect(last).toBeInViewport({ ratio: 1 });
  // A smaller window scrolls to the last network, and the names of the rules stay.
  await page.setViewportSize({ width: 1440, height: 900 });
  await last.scrollIntoViewIfNeeded();
  await expect(last).toBeInViewport({ ratio: 1 });
  await expect(table.getByRole("rowheader").first()).toBeInViewport({ ratio: 1 });
  const border = (name: string) => button(page, name).evaluate((e) => getComputedStyle(e).borderTopColor);
  await select(page, "Undo send for SMS", "10 s");
  await expect(button(page, "Undo send for SMS: 10 s")).toBeVisible();
  expect(await border("Undo send for SMS: 10 s")).not.toBe(await border("Undo send for Slack: Same"));
  // A long value stays in its cell.
  await select(page, "Quiet hours for SMS", "22:00 to 07:00");
  await select(page, "Reply language for SMS", "Portuguese");
  for (const name of ["Quiet hours for SMS: 22:00 to 07:00", "Reply language for SMS: Portuguese"]) {
    const [inner, outer] = await button(page, name).evaluate((e) => [e.scrollWidth, e.clientWidth]);
    expect(inner).toBeLessThanOrEqual(outer ?? 0);
    expect((await button(page, name).boundingBox())?.height).toBe(40);
  }
  // A word does not break.
  const language = button(page, "Reply language for SMS: Portuguese").getByText("Portuguese");
  expect((await language.boundingBox())?.height).toBeLessThan(20);

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(table).toHaveCount(0);
  await button(page, "Slack").click();
  await expect(button(page, "Slack")).toHaveAttribute("aria-pressed", "true");
  for (const rule of ["Read receipts", "Timed messages"])
    await expect(page.getByRole("group", { name: rule }).getByText("Slack has none")).toBeVisible();
  await expect(button(page, "Undo send for Slack: Same, Off")).toHaveText("Same, Off");
  await select(page, "Undo send for Slack", "30 s");
  await expect(button(page, "Undo send for Slack: 30 s")).toHaveText("30 s");
  expect(await tooWide(page)).toBe(0);
  const { settings } = await hub.call("GetSettings");
  expect(settings.networkRules.slack).toEqual({ undoSendSeconds: 30 });
  await button(page, "Everywhere").click();
  await expect(button(page, "Undo send everywhere: Off")).toBeVisible();
});

test("two quick changes of the rules both stay", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  // The page has the old values during this time, so the next change starts from them.
  await page.route("**/UpdateSettings", async (r) => {
    await new Promise((done) => setTimeout(done, 1500));
    await r.continue();
  });
  const choose = async (label: string, option: string) => {
    await page.getByRole("button", { name: new RegExp(`^${label}: `) }).click();
    await page.getByRole("menu", { name: label }).getByRole("button", { name: option, exact: true }).click();
  };
  await openSettings(page, "Notifications");
  await page.getByRole("switch", { name: "Weekend, work networks" }).click();
  await button(page, "Rules by network").click();
  await choose("Quiet hours everywhere", "20:00 to 08:00");
  await choose("Quiet hours for SMS", "22:00 to 07:00");
  await choose("Reply language for SMS", "Portuguese");
  // Nothing is on the page yet, so each change above started from the old values.
  await expect(button(page, "Reply language for SMS: Same")).toBeVisible();
  await expect(button(page, "Reply language for SMS: Portuguese")).toBeVisible({ timeout: 15_000 });
  await expect(button(page, "Quiet hours for SMS: 22:00 to 07:00")).toBeVisible();
  const { settings } = await hub.call("GetSettings");
  expect(settings.networkRules).toEqual({
    sms: { quiet: { startMinute: 1320, endMinute: 420 }, replyLanguage: "Portuguese" },
  });
  expect(settings.notifications).toMatchObject({
    quietWorkWeekend: true,
    quiet: { startMinute: 1200, endMinute: 480 },
  });
});

test("on a phone, a large title keeps its complete width beside the reset of its page", async ({
  page,
  hub,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Appearance");
  const title = page.getByRole("heading", { name: "Appearance", exact: true });
  const reset = button(page, "Reset this page");
  /** The top of the button, from the bottom of the title. */
  const below = async () => {
    const [a, b] = [await title.boundingBox(), await reset.boundingBox()];
    return (b?.y ?? 0) - ((a?.y ?? 0) + (a?.height ?? 0));
  };
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, networkNames: true } });
  await expect(reset).toBeVisible();
  expect(await below()).toBeLessThan(0);
  await hub.call("UpdateSettings", { settings: { ...settings, textPx: 22 } });
  await expect.poll(below).toBeGreaterThanOrEqual(0);
  expect(await title.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0);
  expect(await tooWide(page)).toBe(0);
  await reset.click();
  await expect(reset).toHaveCount(0);
});

test("the preview of the look stays in the window while the options scroll", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await openSettings(page, "Appearance");
  const sample = page.getByText("Can you send me the door code?");
  await button(page, "Dates: Same as device").scrollIntoViewIfNeeded();
  await expect(sample).toBeInViewport({ ratio: 1 });
  await expect(page.getByText("Preview", { exact: true })).toBeInViewport({ ratio: 1 });

  await page.setViewportSize({ width: 390, height: 844 });
  // The page of a phone takes the place of the wide one first.
  await expect(page.getByText("Preview", { exact: true })).toHaveCount(0);
  await expect(button(page, "Back")).toBeVisible();
  await button(page, "Dates: Same as device").scrollIntoViewIfNeeded();
  await expect(sample).toBeInViewport({ ratio: 1 });
  await flip(page, "Network names");
  await expect(page.getByText(/^WhatsApp, /).first()).toBeInViewport();
  expect(await tooWide(page)).toBe(0);
  expect((await hub.call("GetSettings")).settings.networkNames).toBe(true);
});

test("a phone pauses the notifications with an icon, and shows the end below the title", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Notifications");
  const box = await button(page, "Pause for 1 hour").boundingBox();
  expect([box?.width, (box?.x ?? 0) + (box?.width ?? 0)]).toEqual([44, 382]);
  await button(page, "Pause for 1 hour").click();
  await expect(page.getByText(/^Paused until \S+/)).toBeVisible();
  await page.getByRole("button", { name: /^Paused until/ }).click();
  await expect(page.getByText(/^Paused until/)).toHaveCount(0);
});

test("the assistant has a limit for each network, person, and day", async ({ page, hub }) => {
  await addModel(hub);
  await openSettings(page, "Assistant");
  const slack = page.getByRole("group", { name: "Assistant for Slack" });
  await expect(slack.getByRole("button")).toHaveText(["Do nothing", "Write a draft", "Send a reply"]);
  // A network shows the level of everywhere until it has its own.
  await level(page, "Assistant everywhere", "Write a draft");
  await expect(button(page, "Assistant for Slack: Write a draft")).toHaveAttribute("aria-pressed", "true");
  await level(page, "Assistant for Slack", "Do nothing");
  await button(page, "Assistant for Slack: as everywhere").click();
  await expect(button(page, "Assistant for Slack: Write a draft")).toHaveAttribute("aria-pressed", "true");
  await level(page, "Assistant for Slack", "Send a reply");
  await select(page, "Messages in a day", "5");
  await flip(page, "Writes to someone new");
  await flip(page, "Sort messages by topic");
  await button(page, "Add a person or a team: Add a person or a team").click();
  await button(page, "Bob Chen").last().click();
  await expect(button(page, "Assistant for Bob Chen: Do nothing")).toHaveAttribute("aria-pressed", "true");
  await level(page, "Assistant for Bob Chen", "Write a draft");
  await button(page, "Exception for Bob Chen").click();
  await page.getByLabel("What it may say").fill("May say I will call");
  await button(page, "Save the limit").click();
  await expect(button(page, "Exception for Bob Chen")).toHaveText("May say I will call");
  await button(page, "Exception for Bob Chen").click();
  await button(page, "Remove the exception").click();
  await expect(page.getByRole("button", { name: /^Assistant for Bob Chen/ })).toHaveCount(0);
  const { settings } = await hub.call("GetSettings");
  expect(settings.networkRules).toEqual({ slack: { assistant: "ASSISTANT_LEVEL_ALONE" } });
  expect(settings.assistant).toEqual({
    level: "ASSISTANT_LEVEL_ASK",
    maxMessagesADay: 5,
    allowNewPeople: true,
    noTopicSort: true,
  });
  await flip(page, "Sends more messages a day");
  await expect(page.getByRole("button", { name: /^Messages in a day/ })).toHaveCount(0);
  await button(page, "Stop the assistant").click();
  await button(page, "Start it again").click();
  await expect(button(page, "Stop the assistant")).toBeVisible();
  await button(page, "Reset this page").click();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  const reset = (await hub.call("GetSettings")).settings;
  expect(reset.assistant ?? {}).toEqual({});
  expect(reset.networkRules ?? {}).toEqual({});

  await page.getByLabel("Name of the calendar").fill("Work");
  await page.getByLabel("Private address in the iCal format").fill(`${hub.url}/fake/calendar.ics`);
  await page.getByLabel("Private address in the iCal format").press("Enter");
  await flip(page, "The assistant can use my free and busy times");
  await button(page, "Remove the calendar Work").click();
  await expect(button(page, "Remove the calendar Work")).toHaveCount(0);

  // A model can change, and go away.
  await button(page, "Change Fake").click();
  await page.getByLabel("Endpoint").fill("http://127.0.0.1:1/v1");
  await page.getByLabel("API key").fill("x");
  await page.getByLabel("API key").press("Enter");
  await expect(page.getByText(/^Tutti cannot get the list of models/)).toBeVisible();
  await page.getByLabel("Model", { exact: true }).fill("other");
  await button(page, "Save the model").click();
  await expect(page.getByText(/^other\. It has a key/)).toBeVisible();
  await button(page, "Change Fake").click();
  await button(page, "Delete the model").click();
  await expect(button(page, "Change Fake")).toHaveCount(0);
  await button(page, "Add a key for Claude").click();
  await expect(page.getByLabel("Endpoint")).toHaveValue(/^https:/);
});

test("the keyboard opens each page and each option of a chat", async ({ page, hub }) => {
  await addModel(hub);
  await plainKeyboard(page);
  await openMerged(page, "Sam Rivera");
  await expectTarget(page, "WhatsApp");
  const keys = (k: string) => page.keyboard.press(k);
  const close = async (dialog: string | RegExp) => {
    const d = page.getByRole("dialog", { name: dialog });
    await expect(d).toBeVisible();
    await d.getByRole("button", { name: "Close", exact: true }).click();
    await expect(d).toHaveCount(0);
  };
  await keys("Alt+c");
  await close("Call Sam");
  await keys("Alt+o");
  await close("Chat options");
  await keys("Alt+y");
  await close("Analyze with AI");
  await keys("Alt+l");
  await close("Send later");
  await keys("Alt+n");
  await expectTarget(page, "SMS");
  await keys("Alt+m");
  await expect(page.getByLabel(field, { exact: true })).toBeFocused();
  await keys("Alt+f");
  await close("Send files to Sam");
  await keys("Alt+Shift+2");
  await expect(button(page, "Show only SMS")).toHaveAttribute("aria-pressed", "true");
  await expect(messages(page)).not.toContainText("The client accepted");
  await keys("Alt+0");
  await expect(messages(page)).toContainText("The client accepted");
  await keys("Alt+i");
  await expect(page.getByRole("heading", { name: "About this chat" }).first()).toBeVisible();
  await button(page, "Back").click();
  await keys("Alt+w");
  await expect(page.getByText(/^Sam Rivera, /)).toBeVisible();
  await button(page, "Back").click();
  const flags = async () => {
    const { chats: all } = await hub.call("ListChats");
    return all.find((c: Json) => c.title === "Sam Rivera")?.flags ?? {};
  };
  await keys("Alt+p");
  await expect.poll(flags).toMatchObject({ pinned: true });
  await keys("Alt+s");
  await expect.poll(flags).toMatchObject({ muted: true });
  await keys("Alt+e");
  await expect.poll(flags).toMatchObject({ archived: true });
  await expect(button(page, "Archived chats")).toBeVisible();
  await keys("Alt+e");
  await expect.poll(async () => Boolean((await flags()).archived)).toBe(false);
  // The arrows below use the list of the page, so the chat must be back in it.
  await expect(button(page, "Archived chats")).toHaveCount(0);
  // A chat cannot hide without a passphrase.
  await keys("Alt+h");
  await expect(page.getByRole("alert")).toContainText("passphrase");

  await keys("Alt+ArrowDown");
  await expect(page.getByRole("heading", { name: "Sam Rivera" })).toHaveCount(0);
  await keys("Alt+ArrowUp");
  await expect(page.getByRole("heading", { name: "Sam Rivera" })).toBeVisible();
  for (const [k, title] of [
    ["Alt+a", "Activity"],
    ["Alt+d", "Threads"],
    ["Alt+x", "Assistant"],
    ["Alt+t", "New team"],
    ["Alt+j", "New chat"],
    ["Alt+w", "Workflows"],
    ["Alt+y", "Analysis"],
  ] as const) {
    await keys(k);
    await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
  }
  await keys("Alt+g");
  await expect(page.getByRole("heading", { name: "Sam Rivera" })).toBeVisible();
  await keys("Alt+b");
  await expect(page.getByLabel("Find a chat")).toHaveCount(0);
  await keys("Alt+b");
  await keys("/");
  await expect(page.getByLabel("Find a chat")).toBeFocused();
  // The menu of the list has the same way.
  await keys("ControlOrMeta+k");
  await page.getByLabel("Find a person or an action").fill("sam rivera");
  // The networks of the person take the place of the chat.
  await dialog(page).getByRole("button", { name: "Send by WhatsApp" }).click();
  await expect(page.getByRole("heading", { name: "Sam Rivera" })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("a team has a filter, an analysis, workflows, and a call to order", async ({ page, hub }) => {
  await quotesInChat(hub);
  await addModel(hub);
  await permitDrafts(hub);
  await plainKeyboard(page);
  // Alice exists on three networks. After the merges, the two groups are one team.
  for (;;) {
    const [s] = (await hub.call("ListMergeSuggestions")).suggestions ?? [];
    if (!s) break;
    await hub.call("MergePersons", { keepPersonId: s.keep.id, mergePersonId: s.merge.id });
  }
  await expect(page.getByRole("button", { name: row("Climbing") })).toHaveCount(1);
  await open(page, "Climbing");
  // The title shows who is in each of the two groups.
  await page.getByRole("link", { name: "Climbing" }).click();
  await expect(page.getByText("2 groups, 2 people and you")).toBeVisible();
  for (const network of ["Telegram", "WhatsApp"]) {
    await page.getByRole("button", { name: new RegExp(`^Show the members of ${network}`) }).click();
    await expect(page.getByText(new RegExp(`^${network}, `)).first()).toBeVisible();
  }
  await page.getByRole("button", { name: /^Show the members of Telegram/ }).click();
  await page.getByRole("button", { name: /^Show only Telegram/ }).click();
  await expect(page.getByText(/^Only Telegram/)).toBeVisible();
  await expect(messages(page)).not.toContainText("Who comes on Sunday?");
  await button(page, "Chat options").click();
  await button(page, "More").click();
  await button(page, "Analyze with AI").click();
  await expect(page.getByText(/^Tutti sends the messages of Telegram/)).toBeVisible();
  await button(page, "Open questions").click();
  await button(page, "Analyze").click();
  await expect(page.getByText(/^Fake analysis of/)).toBeVisible();
  await button(page, "Close").click();
  await page.keyboard.press("Alt+0");
  await expect(messages(page)).toContainText("Who comes on Sunday?");
  await page.keyboard.press("Alt+y");
  await button(page, "Close").click();
  await page.keyboard.press("Alt+o");
  await button(page, "Close").click();
  await page.keyboard.press("Alt+w");
  await expect(page.getByRole("heading", { name: "Workflows", exact: true })).toBeVisible();
  await button(page, "Back").click();

  // An answer in a group stays in its group, and the user can stop it.
  const question = messages(page).getByRole("article").filter({ hasText: "Who comes on Sunday?" });
  await question.hover();
  await question.getByRole("button", { name: "Reply" }).click();
  await expect(page.getByRole("group", { name: "Answers" })).toContainText("Who comes on Sunday?");
  await button(page, "Do not answer this message").click();
  await expect(page.getByRole("group", { name: "Answers" })).toHaveCount(0);
  await question.hover();
  await question.getByRole("button", { name: "Forward" }).click();
  await page.getByRole("dialog", { name: "Forward" }).getByRole("button", { name: "Close" }).click();
  await button(page, "Draft a reply").click();
  await expect(page.getByLabel(field, { exact: true })).toHaveValue(/^Fake draft/);
  expect(await hub.sent()).toEqual([]);

  // A held message of a team comes back too.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, undoSendSeconds: 60 } });
  await page.getByLabel(field, { exact: true }).fill("I come");
  await page.getByLabel(field, { exact: true }).press("Enter");
  await button(page, "Undo the message").click();
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("I come");
  expect(await hub.sent()).toEqual([]);
});

test("a workflow changes in the editor and in its list", async ({ page, hub }) => {
  await addModel(hub);
  await openMerged(page, "Sam Rivera");
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await button(page, "Build it myself").click();
  await page.getByLabel("Name", { exact: true }).fill("Hello");
  await button(page, "Chat: Select a chat").click();
  await page.getByRole("menu").getByRole("button", { name: "Sam Rivera", exact: true }).click();
  for (const [name, value] of [
    ["Shortest time (hours)", "3"],
    ["Longest time (hours)", "2"],
    ["Not before", "09:00"],
    ["Not after", "21:00"],
  ] as const) {
    await page.getByLabel(name).fill(value);
  }
  await button(page, "AI: Write a message").click();
  await page.getByLabel("What it should do").fill("Say hello");
  await button(page, "Save").click();
  await expect(page.getByText("Enter the times.")).toBeVisible();
  await page.getByLabel("Longest time (hours)").fill("4");
  await select(page, "Start", "No answer after…");
  await page.getByLabel("Hours without an answer from you").fill("0");
  await expect(page.getByText("Enter the time without an answer.")).toBeVisible();
  await page.getByLabel("Hours without an answer from you").fill("5");
  await page.getByLabel("Only when the message is about").fill("lunch");

  // Two steps change places, and one goes away.
  await button(page, "If, else").click();
  await expect(page.getByText("Complete this step.")).toBeVisible();
  await page.getByLabel("Question", { exact: true }).fill("Is it far?");
  await button(page, "Calendar").click();
  await button(page, "Move the step up").click();
  await expect(button(page, "Move the step up")).toBeDisabled();
  await button(page, "Move the step down").click();
  await expect(button(page, "Move the step down")).toBeDisabled();
  await button(page, "Remove the step").click();
  await page.getByRole("button", { name: /Is it far\?/ }).click();
  await expect(page.getByLabel("Question", { exact: true })).toHaveValue("Is it far?");
  await button(page, "AI: Write an answer").click();
  await flip(page, "Earlier messages");
  await expect(page.getByRole("switch", { name: "Earlier messages" })).not.toBeChecked();
  await page.getByRole("button", { name: "You: Ask me before it goes" }).click();
  await press(page, "Send alone");
  await expect(page.getByText(/you do not see the message before it leaves/)).toBeVisible();
  await press(page, "Ask me first");
  await page.getByRole("button", { name: /^Send: By / }).click();
  await press(page, "Write by SMS");
  await button(page, "Save").click();
  const card = page.getByRole("region", { name: "Hello", exact: true });
  await expect(card).toContainText("I do not answer Sam Rivera about lunch in 5 hours");

  await button(page, "Details of Hello").click();
  await card.getByRole("button", { name: "Edit" }).click();
  await page.getByLabel("Name", { exact: true }).fill("Hello again");
  await button(page, "Save").click();
  await button(page, "Back").click();
  const again = page.getByRole("region", { name: "Hello again", exact: true });
  await button(page, "Details of Hello again").click();
  await button(page, "Run now").click();
  await page
    .getByRole("region", { name: "Hello again waits" })
    .getByRole("button", { name: "Do not send" })
    .click();
  await expect(again).toContainText("You did not send it");
  await flip(page, "Hello again is on");
  await expect(again).toContainText("Off");
  await again.getByRole("button", { name: "Delete" }).click();
  await expect(again).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

const pixel =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

test("photos, files, and sounds that arrive", async ({ page, hub }) => {
  await quotesInChat(hub);
  const image = (name: string) => ({ name, mediaType: "image/png", data: pixel });
  const receive = (files: Json[], body = "") =>
    hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33600000001",
      fromName: "Sam Rivera",
      body,
      files,
    });
  await receive([image("one.png"), image("two.png")]);
  await openMerged(page, "Sam Rivera");
  // The window around it is a dialog too, but it has no name.
  const photo = page.getByRole("dialog", { name: /\.png$/ });
  await button(page, "Open one.png").click();
  await expect(photo).toHaveAccessibleName("one.png");
  await page.keyboard.press("ArrowRight");
  await expect(photo).toHaveAccessibleName("two.png");
  await page.keyboard.press("ArrowLeft");
  await expect(photo).toHaveAccessibleName("one.png");
  await photo.getByRole("button", { name: "Open two.png" }).click();
  await expect(photo).toHaveAccessibleName("two.png");
  const download = page.waitForEvent("download");
  await photo.getByRole("button", { name: "Download" }).click();
  expect((await download).suggestedFilename()).toBe("two.png");
  await photo.getByRole("button", { name: "Reply with this" }).click();
  await expect(photo).toHaveCount(0);
  await expect(page.getByRole("group", { name: "Answers" })).toBeVisible();

  // Four seconds of silence, so a slow computer can press Pause before the
  // end. And a file with its size.
  const wav = Buffer.alloc(32044);
  wav.write("RIFF", 0);
  wav.writeUInt32LE(32036, 4);
  wav.write("WAVEfmt ", 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(8000, 24);
  wav.writeUInt32LE(8000, 28);
  wav.writeUInt16LE(1, 32);
  wav.writeUInt16LE(8, 34);
  wav.write("data", 36);
  wav.writeUInt32LE(32000, 40);
  wav.fill(128, 44);
  await receive([
    { name: "song.wav", mediaType: "audio/wav", data: wav.toString("base64") },
    { name: "small.txt", mediaType: "text/plain", data: Buffer.from("a").toString("base64") },
    { name: "large.bin", mediaType: "application/x", data: Buffer.alloc(1_500_000).toString("base64") },
  ]);
  await expect(button(page, "Open small.txt")).toContainText("1 B");
  await expect(button(page, "Open large.bin")).toContainText("1.5 MB");
  const song = page.getByRole("group", { name: "song.wav" });
  await expect(song.getByRole("button", { name: /^Speed/ })).toHaveCount(0); // It did not play yet.
  await song.getByRole("button", { name: "Play" }).click();
  await expect(song.getByRole("button", { name: "Pause" })).toBeVisible();
  await song.getByRole("button", { name: "Pause" }).click();
  await expect(song.getByRole("button", { name: "Play" })).toBeVisible();
  for (const speed of ["1.5x", "2x", "1x"]) {
    await song.getByRole("button", { name: /^Speed/ }).click();
    await expect(button(page, `Speed: ${speed}`)).toBeVisible();
  }
  await song.getByRole("button", { name: "Play" }).click();
  await expect(song.getByRole("button", { name: "Pause" })).toBeVisible();
  await expect(song.getByRole("button", { name: "Play" })).toBeVisible({ timeout: 10_000 });

  // Each file tells its own problem.
  await page.route("**/files/*", (r) => r.fulfill({ status: 502, body: "the phone is offline" }));
  await receive([
    image("three.png"),
    { name: "bad.wav", mediaType: "audio/wav", data: wav.toString("base64") },
    { name: "bad.pdf", mediaType: "application/pdf", data: "YQ==" },
  ]);
  await expect(button(page, "Open three.png")).toContainText("the phone is offline");
  await button(page, "Open three.png").click();
  await expect(photo.getByRole("alert").first()).toContainText("the phone is offline");
  await photo.getByRole("button", { name: "Back" }).click();
  await button(page, "Download bad.pdf").click();
  await page.getByRole("group", { name: "bad.wav" }).getByRole("button", { name: "Play" }).click();
  await expect(messages(page).getByRole("alert")).toHaveCount(3);
});

test("files come from the clipboard and from a drag, and one can fail", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  const files = page.getByRole("list", { name: "Files" });
  const give = (kind: "paste" | "drop", name?: string) =>
    page.getByLabel(field, { exact: true }).evaluate(
      (el, [type, file]) => {
        const data = new DataTransfer();
        if (file) data.items.add(new File(["x"], file, { type: "text/plain" }));
        el.dispatchEvent(new DragEvent("dragover", { bubbles: true, cancelable: true }));
        el.dispatchEvent(
          type === "paste"
            ? new ClipboardEvent("paste", { clipboardData: data, bubbles: true })
            : new DragEvent("drop", { dataTransfer: data, bubbles: true }),
        );
      },
      [kind, name],
    );
  await give("paste"); // Text only, so the browser does its work.
  await expect(files).toHaveCount(0);
  await give("paste", "pasted.txt");
  await expect(files).toContainText("pasted.txt");
  await give("drop", "dropped.txt");
  await expect(files.getByRole("listitem")).toHaveCount(2);
  await button(page, "Remove pasted.txt").click();
  await expect(files.getByRole("listitem")).toHaveCount(1);
  await page.route("**/files?*", (r) => r.fulfill({ status: 413, body: "the file is too large" }));
  await give("drop", "huge.txt");
  await expect(files).toContainText("the file is too large");
  await expect(button(page, "Send by WhatsApp")).toBeDisabled();
  await button(page, "Remove huge.txt").click();

  // A file alone can also leave later.
  await page.keyboard.press("Alt+l");
  const later = page.getByRole("dialog", { name: "Send later" });
  await expect(later).toContainText("dropped.txt");
  await later.getByRole("button", { name: "Pick a date and time" }).click();
  await later.getByLabel("Date and time", { exact: true }).fill("2099-01-31T09:30");
  await later.getByRole("button", { name: /^Send by WhatsApp, / }).click();
  const scheduled = page.getByRole("region", { name: "Scheduled" });
  await expect(scheduled).toContainText("dropped.txt");
  await scheduled.getByRole("button", { name: "Edit" }).click();
  await scheduled.getByRole("button", { name: "Cancel the change" }).click();
  await scheduled.getByRole("button", { name: "Cancel the message" }).click();
  await expect(scheduled).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

test("a voice message can stop, and needs the microphone", async ({ page }) => {
  await open(page, "Dan Okafor");
  await button(page, "Record a voice message").click();
  const recording = page.getByRole("group", { name: "Recording" });
  await expect(recording).toContainText("0:01");
  await button(page, "Cancel the recording").click();
  await expect(recording).toHaveCount(0);
  await expect(page.getByRole("group", { name: "Your recording" })).toHaveCount(0);
  await page.evaluate(() => {
    navigator.mediaDevices.getUserMedia = () => Promise.reject(new Error("no"));
  });
  await button(page, "Record a voice message").click();
  await expect(recording).toContainText("Tutti cannot use the microphone");
});

test("a draft of the assistant does not replace what the user wrote in that time", async ({ page, hub }) => {
  await addModel(hub);
  await permitDrafts(hub);
  await open(page, "Bob Chen");
  const text = page.getByLabel(field, { exact: true });
  const answer = Promise.withResolvers<void>();
  await page.route("**/DraftReply", (r) => answer.promise.then(() => r.continue()));
  const asked = page.waitForRequest("**/DraftReply");
  await button(page, "Draft a reply").click();
  await asked;
  await text.fill("I write this myself");
  const done = page.waitForResponse("**/DraftReply");
  answer.resolve();
  await done;
  await expect(button(page, "Draft a reply")).toBeEnabled();
  await expect(text).toHaveValue("I write this myself");
  // It is not a text of the assistant, so nothing offers to remove it.
  await expect(button(page, "Clear the draft")).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

test("a text that the user writes while a message leaves stays in the field", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  const text = page.getByLabel(field, { exact: true });
  await text.fill("ok");
  await expect(button(page, /^Send by [^.]*$/)).toBeEnabled();
  const answer = Promise.withResolvers<void>();
  await page.route("**/SendMessage", (r) => answer.promise.then(() => r.continue()));
  const asked = page.waitForRequest("**/SendMessage");
  await text.press("Enter");
  await asked;
  await text.pressSequentially(" see you");
  await expect(text).toHaveValue("ok see you");
  answer.resolve();
  await expect.poll(hub.sent).toEqual(["sms:ok"]);
  await expect(text).toHaveValue("see you");
  await page.unroute("**/SendMessage");
  await text.press("Enter");
  await expect.poll(hub.sent).toEqual(["sms:ok", "sms:see you"]);
  await expect(text).toHaveValue("");
});

test("a text that stays in the field after a send keeps the network of that send", async ({ page, hub }) => {
  const sam = { fromAddress: "+33600000001", fromName: "Sam Rivera" };
  await openMerged(page, "Sam Rivera");
  await hub.call("Receive", { network: "sms", ...sam, body: "by text" });
  await expect(messages(page)).toContainText("by text");
  await expectTarget(page, "SMS");
  const text = page.getByLabel(field, { exact: true });
  await text.fill("ok");
  const answer = Promise.withResolvers<void>();
  await page.route("**/SendMessage", (r) => answer.promise.then(() => r.continue()));
  const asked = page.waitForRequest("**/SendMessage");
  await text.press("Enter");
  await asked;
  await text.pressSequentially(" see you");
  answer.resolve();
  await expect.poll(hub.sent).toEqual(["sms:ok"]);
  await expect(text).toHaveValue("see you");
  await page.unroute("**/SendMessage");
  // The person answers on a different network while the text waits.
  await hub.call("Receive", { network: "whatsapp", ...sam, body: "by the other one" });
  await expect(messages(page)).toContainText("by the other one");
  await expectTarget(page, "SMS");
  await text.press("Enter");
  await expect.poll(hub.sent).toEqual(["sms:ok", "sms:see you"]);
  // The field is empty, so the next message follows the next one that arrives.
  await expectTarget(page, "SMS");
  await hub.call("Receive", { network: "whatsapp", ...sam, body: "and again" });
  await expectTarget(page, "WhatsApp");
});

test("a slider keeps a move that the user makes while the hub saves the one before", async ({
  page,
  hub,
}) => {
  await openSettings(page, "Chats and messages");
  const slider = page.getByRole("slider", { name: "Undo send" });
  const answer = Promise.withResolvers<void>();
  await page.route("**/UpdateSettings", (r) => answer.promise.then(() => r.continue()));
  const asked = page.waitForRequest("**/UpdateSettings");
  await slider.fill("20");
  await asked;
  // The answer for 20 arrives just after the move to 30, before the hub gets 30.
  await slider.fill("30");
  answer.resolve();
  await expect.poll(async () => (await hub.call("GetSettings")).settings.undoSendSeconds).toBe(30);
  await expect(slider).toHaveValue("30");
});

test("a longer time of an older version stays until the user moves the slider", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, undoSendSeconds: 60 } });
  await openSettings(page, "Chats and messages");
  const slider = page.getByRole("slider", { name: "Undo send" });
  await expect(slider).toHaveValue("60");
  await slider.fill("30");
  await expect(slider).toHaveAttribute("max", "30");
});

test("a color keeps a change that the user makes while the hub saves the one before", async ({
  page,
  hub,
}) => {
  await openSettings(page, "Appearance");
  const mine = page.getByLabel("Color code: My messages");
  const answer = Promise.withResolvers<void>();
  await page.route("**/UpdateSettings", (r) => answer.promise.then(() => r.continue()));
  const asked = page.waitForRequest("**/UpdateSettings");
  await mine.fill("#112233");
  await asked;
  await mine.fill("#445566");
  answer.resolve();
  await expect
    .poll(async () => (await hub.call("GetSettings")).settings.colors)
    .toMatchObject({ myMessages: "#445566" });
  await expect(mine).toHaveValue(/^#445566$/i);
});

test("the user changes a draft with their own words", async ({ page, hub }) => {
  await addModel(hub);
  await permitDrafts(hub);
  await open(page, "Bob Chen");
  const text = page.getByLabel(field, { exact: true });
  await expect(button(page, "Draft a reply")).toBeVisible();
  await page.keyboard.press("Alt+r");
  await expect(text).toHaveValue(/^Fake draft/);
  await button(page, "Change the draft").click();
  await button(page, "Close the changes").click();
  await expect(page.getByRole("region", { name: "Change the draft" })).toHaveCount(0);
  for (const send of ["Enter", "click"]) {
    await button(page, "Change the draft").click();
    await page.getByLabel("What should change?").fill("say that I can call");
    if (send === "Enter") await page.getByLabel("What should change?").press("Enter");
    else await button(page, "Rewrite").click();
    await expect(page.getByRole("region", { name: "Change the draft" })).toHaveCount(0);
  }
  await expect(text).toHaveValue(/^Fake draft/);
  expect(await hub.sent()).toEqual([]);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("a hold on a message opens its actions", async ({ page, context, hub }) => {
    await quotesInChat(hub);
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await openSettings(page, "People");
    await page
      .getByRole("region", { name: "Same person: Sam Rivera" })
      .getByRole("button", { name: "Merge", exact: true })
      .click();
    await expect(page.getByRole("region", { name: "Same person: Sam Rivera" })).toHaveCount(0);
    await button(page, "Back").click();
    await button(page, chats).click();
    await open(page, "Sam Rivera");
    const client = messages(page).getByText("The client accepted");
    const sheet = page.getByRole("dialog", { name: "Message", exact: true });
    const hold = async () => {
      await client.click({ delay: 900 });
      await expect(sheet).toBeVisible();
    };
    const holdForTopic = async () => {
      await hold();
      await sheet.getByRole("button", { name: "Topic", exact: true }).click();
    };
    await hold();
    await sheet.getByRole("button", { name: "React with 👍" }).click();
    await expect(button(page, "👍, You. See who reacted")).toBeVisible();
    await hold();
    await sheet.getByRole("button", { name: /^Copy the text/ }).click();
    await expect
      .poll(() => page.evaluate(() => navigator.clipboard.readText()))
      .toContain("The client accepted");
    await holdForTopic();
    await button(page, "Move to Work").click();
    await expect(messages(page)).toContainText("Work");
    await holdForTopic();
    await button(page, "No topic").click();
    await expect(messages(page).getByText(/, Work/)).toHaveCount(0);
    await holdForTopic();
    await button(page, "Use the rule").click();
    await hold();
    await sheet.getByRole("button", { name: /^Reply/ }).click();
    await expect(page.getByRole("group", { name: "Answers" })).toContainText("The client accepted");
    await hold();
    await sheet.getByRole("button", { name: "Close" }).click();
    await expect(sheet).toHaveCount(0);
    expect(await hub.sent()).toEqual([]);

    // The filter by topic, and the way back to the list.
    await page.getByRole("heading", { name: "Sam Rivera" }).click();
    await expect(page.getByRole("heading", { name: "About this chat" }).first()).toBeVisible();
    await button(page, "Back").click();
    await button(page, "Back").click();
    await expect(page.getByRole("list", { name: chats })).toBeVisible();
    await button(page, "New").click();
    await button(page, "New team").click();
    await button(page, "Back").click();
    await expect(page.getByRole("list", { name: chats })).toBeVisible();
  });
});

test("the page of a person merges, splits, and adds a topic", async ({ page }) => {
  await open(page, "Bob Chen");
  await page.keyboard.press("Alt+i");
  await button(page, "Change the topics").click();
  await page.getByLabel("New topic").fill("Trains");
  await button(page, "Add topic").click();
  await select(page, "Topic for SMS", "Trains");
  await button(page, "Close").click();
  const mergeCarol = async () => {
    await button(page, "Merge a chat").click();
    await page.getByLabel("Search a name, number or address").fill("carol");
    await button(page, "Merge Carol Diaz, Slack").click();
    await button(page, "Merge 2 chats").click();
    await expect(page.getByText("One person, two addresses.")).toBeVisible();
  };
  await mergeCarol();
  await button(page, "Merged chats").click();
  await button(page, "Undo the merge of Carol Diaz").click();
  await expect(dialog(page)).toContainText("This chat has no merge.");
  await button(page, "Close").click();
  await expect(page.getByText("One address.")).toBeVisible();
  // The next merge does not open the sheet of the merges again.
  await mergeCarol();
  await expect(button(page, "Merged chats")).toBeVisible();
  await expect(dialog(page)).toHaveCount(0);
  await button(page, "Open the topic Trains, 1 message").click();
  await expect(messages(page)).toContainText("in the train");
  await page.keyboard.press("Alt+0");
  await expect(button(page, "Show all")).toHaveCount(0);
});

test("the threads: answer, forward, and read all", async ({ page, hub }) => {
  await hub.call("CreateGroup", {
    network: "slack",
    title: "Design",
    members: [{ address: "U0CAROL", name: "Carol Diaz" }],
  });
  await button(page, "Threads").click();
  const card = page.getByRole("region", { name: "Thread in Carol Diaz" });
  const page1 = card.getByRole("article").filter({ hasText: "Here is the first page" });
  await page1.hover();
  await page1.getByRole("button", { name: "Forward" }).click();
  await page.getByRole("dialog", { name: "Forward" }).getByRole("button", { name: "Close" }).click();
  // The newest thread has its field ready.
  await card.getByLabel("Reply in this thread").fill("Smaller, please");
  await card.getByRole("button", { name: "Reply by Slack", exact: true }).click();
  await expect(card.getByRole("log")).toContainText("Smaller, please");
  await expect.poll(hub.sent).toEqual(["slack:Smaller, please"]);
  await expect(page.getByText("1 thread, 1 with new replies")).toBeVisible();
  await button(page, "Mark all as read").click();
  await expect(page.getByText("1 thread, none with new replies")).toBeVisible();
  await expect(card).toHaveCount(0);
  // A long thread shows its last messages, and opens beside the list.
  const [first] = (await hub.call("ListThreads")).threads;
  const root = first.messages[0].id;
  for (let i = 0; i < 6; i++) {
    await hub.call("SendMessage", {
      personId: first.chat?.personId ?? first.personId,
      network: "slack",
      body: `Answer ${i}`,
      replyTo: root,
    });
  }
  await hub.call("MarkUnread", { messageId: first.messages.find((m: Json) => m.threadId && !m.fromMe).id });
  await button(page, "Show all the replies").click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toContainText("Answer 0");
});

test("a thread of a team says who gets a quote, and an older thread says its day", async ({ page, hub }) => {
  const { chats: all } = await hub.call("ListChats");
  const id = (name: string) => all.find((c: { title: string }) => c.title === name).personId;
  const { team: made } = await hub.call("CreateTeam", {
    name: "Climbers",
    acceptRelay: true,
    members: [
      { personId: id("Bob Chen"), network: "sms" },
      { personId: id("Carol Diaz"), network: "slack" },
    ],
  });
  const teamId = made.id;
  await hub.call("SendTeamMessage", { teamId, body: "Who brings the ropes?" });
  const { messages: list } = await hub.call("GetTeamChat", { teamId, limit: 1 });
  await hub.call("SendTeamMessage", { teamId, body: "I can do it", replyTo: list[0].id });
  await button(page, "Threads").click();
  // The user wrote last, so the thread has no new reply and is a row.
  await page.getByRole("button", { name: /^Who brings the ropes/ }).click();
  const team = page.getByRole("region", { name: "Thread", exact: true });
  await expect(team).toContainText("Bob gets it with a quote");
  const carol = page.getByRole("region", { name: "Thread in Carol Diaz" });
  await carol.getByLabel("Reply in this thread").fill("Later");
  await button(page, "Mark all as read").click();
  // A thread with a draft keeps its card.
  await expect(carol.getByLabel("Reply in this thread")).toBeVisible();

  // The days count from the message and not from the clock of the test,
  // because midnight can come between the two.
  const inThreads: Json[] = (await hub.call("ListThreads")).threads.flatMap((x: Json) => x.messages);
  const sentAt = inThreads.find((m) => m.body.includes("the new mockups")).sentAt;
  for (const [days, text] of [
    [1, /^Yesterday, \d/],
    [3, /^[A-Z][a-z]+day, \d/],
    [30, /\d.*, \d+:\d\d/],
  ] as const) {
    await page.clock.setFixedTime(daysAfter(sentAt, days));
    await page.reload();
    await button(page, "Threads").click();
    await expect(carol.getByText(text).first()).toBeVisible();
  }
});

test("sections move, close, and go away", async ({ page }) => {
  await openSettings(page, "Chats and messages");
  await button(page, "Organise the sections").click();
  const sheet = page.getByRole("dialog", { name: "Sections" });
  for (const name of ["Job", "Family"]) {
    await sheet.getByLabel("Name of a new section").fill(name);
    await sheet.getByLabel("Name of a new section").press("Enter");
    await expect(button(page, `Change ${name}`)).toBeVisible();
  }
  await button(page, "Move Job down").click();
  await expect(button(page, "Move Job down")).toBeDisabled();
  await button(page, "Change Job").click();
  await button(page, "Add a network").click();
  await button(page, "Chats from Slack").click();
  await expect(button(page, "Chats from Slack")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Chats from Slack").click();
  await expect(button(page, "Chats from Slack")).toHaveAttribute("aria-pressed", "false");
  await page.keyboard.press("Escape");
  await button(page, "Rename, mute or delete Job").click();
  await button(page, "Rename").click();
  await sheet.getByLabel("Emoji").fill("💼");
  await sheet.getByLabel("Section name").fill("Office");
  await button(page, "Save section").click();
  await expect(button(page, "Change Office")).toContainText("💼");
  await button(page, "Rename, mute or delete Office").click();
  await button(page, "Rename").click();
  await button(page, "Cancel").click();
  await expect(button(page, "Save section")).toHaveCount(0);
  await button(page, "Rename, mute or delete Office").click();
  await button(page, "Delete section").click();
  await expect(button(page, "Change Office")).toHaveCount(0);
});

test("on a phone, a group that is alone has only the mute in its menu", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Chats and messages");
  await button(page, "Organise the sections").click();
  await expect(button(page, "Change Pinned")).toBeVisible();
  await button(page, "Mute Pinned").click();
  await expect(button(page, "Mute at night and on weekends")).toBeVisible();
  await expect(page.getByRole("button", { name: /^Move/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await hub.call("SaveSection", { section: { name: "Job" } });
  await expect(button(page, "Move or mute Pinned")).toBeVisible();
});

test("a phone moves a section from its menu", async ({ page, hub }) => {
  await hub.call("SaveSection", { section: { name: "Job" } });
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Chats and messages");
  await button(page, "Organise the sections").click();
  const names = page.getByRole("list", { name: "Order of the sections" }).getByRole("button", {
    name: /^Change /,
  });
  const order = () => names.evaluateAll((all) => all.map((e) => e.getAttribute("aria-label")));
  await expect.poll(order).toEqual(["Change Pinned", "Change Job"]);
  await expect(button(page, "Move Job up")).toHaveCount(0);
  await button(page, "Rename, mute or delete Job").click();
  await expect(button(page, "Move down")).toHaveCount(0);
  await expect(button(page, "Rename")).toBeVisible();
  await button(page, "Move up").click();
  await expect.poll(order).toEqual(["Change Job", "Change Pinned"]);
  // Nobody can rename the pinned chats, so their menu only moves and mutes them.
  await button(page, "Move or mute Pinned").click();
  await expect(button(page, "Rename")).toHaveCount(0);
  await button(page, "Move up").click();
  await expect.poll(order).toEqual(["Change Pinned", "Change Job"]);
  await button(page, "Move or mute Pinned").click();
  await button(page, "Move down").click();
  await expect.poll(order).toEqual(["Change Job", "Change Pinned"]);
});

test("a filter knows each of its words", async ({ page, hub }) => {
  const send = (network: string, fromAddress: string, body: string) =>
    hub.call("Receive", { network, fromAddress, body });
  await send("sms", "+33600000003", "Again");
  await hub.call("SaveSection", { section: { name: "Close friends", networks: ["telegram"] } });
  const { chats: all } = await hub.call("ListChats");
  const id = (title: string) => all.find((c: Json) => c.title === title).personId;
  await hub.call("SetChatFlags", { personId: id("Dan Okafor"), flags: { pinned: true, muted: true } });
  await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
  await hub.call("SendMessage", { personId: id("Carol Diaz"), network: "slack", body: "Hello" });
  await send("sms", "+33600000003", "Are you there?");
  await openSettings(page, "Chats and messages");
  await button(page, "New filter").click();
  const rule = page.getByLabel("Rule", { exact: true });
  const count = async (text: string, chats: RegExp) => {
    await rule.fill(text);
    await expect(page.getByText(chats)).toBeVisible();
  };
  await count("unread person", /^It shows [1-9]\d* chats? now/);
  await count("pinned muted", /^It shows 1 chat now/);
  await count("failed", /^It shows 1 chat now/);
  await count("waiting carol", /^It shows 0 chats now/);
  await count("team", /^It shows 2 chats now/);
  await count("section:close-friends dan", /^It shows 1 chat now/);
  await count("since:7d bob", /^It shows 1 chat now/);
  await count("since:soon", /^Tutti does not know "since:soon"/);
  await count("unread dan or team", /^It shows 3 chats now/);
  await count("team or", /^Write a rule on each side of "or"/);
  await count("asks:me bob", /^It shows 1 chat now/);
  await count("asks:you", /^Tutti does not know "asks:you"/);
  await count("asks:me emma", /^It shows 0 chats now/);
  await count("has:file emma", /^It shows 1 chat now/);
  await count("has:file since:1st emma", /^It shows 1 chat now/);
  await count("has:file bob", /^It shows 0 chats now/);
  await count("not:", /^Tutti does not know "not:"/);
  await button(page, "Start with Files from this month").click();
  await button(page, "Add the filter").click();
  await expect(button(page, "Add the filter")).toHaveCount(0);
  await button(page, "New filter").click();
  await button(page, "Start with Work").click();
  await button(page, "Add the filter").click();
  await button(page, "Edit Work").click();
  await page.getByLabel("Name of the filter").fill("Job");
  await button(page, "Save the filter").click();
  await button(page, "Edit Job").click();
  await button(page, "Move Job up").click();
  await button(page, "Edit Job").click();
  await expect(button(page, "Move Job up")).toHaveCount(0);
  await button(page, "Remove Job").click();
  await expect(button(page, "Edit Job")).toHaveCount(0);
  await expect(button(page, "Edit Files from this month")).toBeVisible();
});

test("the assistant answers an example, and forgets", async ({ page, hub }) => {
  await addModel(hub);
  await permitDrafts(hub);
  await button(page, "Assistant").click();
  const talk = page.getByRole("log", { name: "Conversation with the assistant" });
  await page.getByText("Ask about your messages").locator("..").getByRole("button").first().click();
  await expect(talk.getByRole("article")).toHaveCount(2);
  const ask = page.getByLabel("Ask the assistant");
  await ask.fill("make a workflow for Bob Chen");
  await ask.press("Shift+Enter");
  await ask.press("Enter");
  const proposal = page.getByRole("region", { name: "Workflow Fake workflow" });
  await proposal.getByRole("button", { name: "Turn it on" }).click();
  await proposal.getByRole("button", { name: "Turn it off" }).click();
  await expect(proposal).toContainText("Off until you turn it on");
  const { workflows } = await hub.call("ListWorkflows");
  await hub.call("DeleteWorkflow", { workflowId: workflows[0].id });
  await expect(talk).toContainText("This workflow does not exist now.");
  // A question that failed comes back in the field.
  await page.route("**/AskAssistant", (r) => r.abort());
  await ask.fill("And now?");
  await button(page, "Send to the assistant").click();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(ask).toHaveValue("And now?");
  await button(page, "Options of the assistant").click();
  await button(page, "Clear the conversation").click();
  await expect(button(page, "Clear the conversation")).toBeDisabled();
  await button(page, "Chats").click();
  await button(page, "Assistant").click();
  await expect(page.getByText("Ask about your messages")).toBeVisible();
});

test("the analysis reads only the selected networks", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "Chat options").click();
  await button(page, "More").click();
  await button(page, "Analyze with AI").click();
  await expect(page.getByText("To use this, add a model in Settings, Assistant.")).toBeVisible();
  await button(page, "Close").click();
  await addModel(hub);
  await button(page, "Analysis").click();
  await button(page, "Chat: Select a chat").click();
  await page.getByRole("menu").getByRole("button", { name: "Sam Rivera", exact: true }).click();
  await press(page, "Read only SMS");
  await expect(page.getByText(/^Tutti sends the messages of SMS/)).toBeVisible();
  await button(page, "Read only SMS").click();
  await button(page, "Open questions").click();
  await expect(page.getByLabel("Question", { exact: true })).toHaveValue(/nobody/);
  await button(page, "Open questions").click();
  await expect(page.getByLabel("Question", { exact: true })).toHaveValue("");
});

test("a click on a banner opens its chat", async ({ page, hub }) => {
  await page.addInitScript(() => {
    const shown: { onclick?: () => void; title: string }[] = [];
    class Fake {
      static permission = "default";
      static requestPermission = async () => {
        Fake.permission = "granted";
        return "granted";
      };
      onclick?: () => void;
      title: string;
      constructor(title: string) {
        this.title = title;
        shown.push(this);
      }
      close() {}
    }
    Object.assign(window, { Notification: Fake, shown });
    document.hasFocus = () => false;
  });
  await page.reload();
  await openSettings(page, "Notifications");
  await button(page, "Permit notifications").click();
  await expect(button(page, "Permit notifications")).toHaveCount(0);
  const clickLast = async (title: string) => {
    await expect.poll(() => page.evaluate(() => (window as Json).shown.at(-1)?.title)).toContain(title);
    await page.evaluate(() => (window as Json).shown.at(-1).onclick());
    await expect(page.getByRole("heading", { name: title, exact: true })).toBeVisible();
  };
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "two" });
  await clickLast("Bob Chen");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, notifications: { ways: { team: { banner: true, sound: true } } } },
  });
  const team = await hub.call("CreateGroup", {
    network: "slack",
    title: "Design",
    members: [{ address: "U0CAROL", name: "Carol Diaz" }],
  });
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0CAROL",
    fromName: "Carol Diaz",
    groupId: team.groupId ?? team.id,
    body: "Hello",
  });
  await clickLast("Design");
});

test("the days of old messages have a name", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  await expect(messages(page)).toContainText("in the train");
  const bob = (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bob Chen").personId;
  const chat = await hub.call("GetPersonChat", { personId: bob });
  const sentAt = chat.messages.find((m: Json) => m.body.includes("in the train")).sentAt;
  for (const [days, text] of [
    [1, /Yesterday/],
    [3, /(Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day/],
    [400, /20\d\d/],
  ] as const) {
    await page.clock.setFixedTime(daysAfter(sentAt, days));
    await page.reload();
    await open(page, "Bob Chen");
    await expect(messages(page)).toContainText(text);
  }
  // The list has less space: the day of this week, then the date.
  for (const [days, text] of [
    [3, /(Mon|Tue|Wed|Thu|Fri|Sat|Sun)$/],
    [30, /\d [A-Z][a-z]{2}|[A-Z][a-z]{2} \d/],
  ] as const) {
    await page.clock.setFixedTime(daysAfter(sentAt, days));
    await page.reload();
    const at = page.getByRole("button", { name: /^Bob Chen/ }).getByText(text);
    await expect(at.first()).toBeVisible();
  }
});

test("the hidden chats lock after a time, and tell the problems of a passkey", async ({ page, hub }) => {
  await page.goto(hub.url.replace("127.0.0.1", "localhost"));
  await page.clock.install();
  await openSettings(page, "Privacy and data");
  await setPassphrase(page, "open sesame");
  await openHidden(page, "open sesame");
  await select(page, "Lock again by itself", "After 1 minute");
  await button(page, "Add a passkey").click();
  await page.getByLabel("Name of this device").fill("my Mac");
  for (const [name, text] of [
    ["NotAllowedError", "You canceled the passkey."],
    ["InvalidStateError", "This device already has a passkey for Tutti."],
    ["Other", "broken"],
  ] as const) {
    await page.evaluate((n) => {
      navigator.credentials.create = () => Promise.reject(new DOMException("broken", n));
    }, name);
    await button(page, "Add").click();
    await expect(page.getByRole("alert")).toContainText(text);
  }
  await page.evaluate(() => {
    navigator.credentials.create = () => Promise.resolve(null);
  });
  await button(page, "Add").click();
  await expect(page.getByRole("alert")).toContainText("The device gave no passkey.");
  await button(page, "Cancel").click();
  await button(page, "Change the passphrase").click();
  await page.getByLabel("Passphrase now").fill("wrong");
  await page.getByLabel("New passphrase", { exact: true }).fill("open sesame 2");
  await page.getByLabel("New passphrase again").fill("open sesame 3");
  await expect(page.getByText("The two are not the same.")).toBeVisible();
  await expect(button(page, "Save the passphrase")).toBeDisabled();
  await page.getByLabel("New passphrase again").fill("open sesame 2");
  await button(page, "Save the passphrase").click();
  await expect(page.getByText("This passphrase is not right. You can try 4 more times.")).toBeVisible();
  await button(page, "Cancel").click();
  await expect(page.getByText("Set today", { exact: true })).toBeVisible();
  await page.clock.runFor(61_000);
  await expect(button(page, lockAgain)).toHaveCount(0);
  await page.keyboard.press("Alt+u");
  await page.getByLabel("Passphrase", { exact: true }).last().fill("open sesame");
  await dialog(page).getByRole("button", { name: "Unlock", exact: true }).click();
  await expect(button(page, lockAgain)).toBeVisible();
  await page.keyboard.press("Alt+u");
  await expect(button(page, lockAgain)).toHaveCount(0);
});

test("the shortcuts can go back", async ({ page }) => {
  await openSettings(page, "Shortcuts");
  await button(page, /^All \d+$/).click();
  const call = button(page, "Change the keys of Call");
  const change = async (key: string) => {
    await call.click();
    await expect(call).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press(key);
    await expect(call).toHaveAttribute("aria-pressed", "false");
  };
  // Each command is on the page one time.
  await expect(page.getByRole("button", { name: /^Change the keys of / })).toHaveCount(87);
  await call.click();
  await expect(call).toContainText("Press the new keys");
  await expect(call).toContainText("Cancel");
  // A second press keeps the keys too.
  await call.click();
  await expect(call).toHaveAttribute("aria-pressed", "false");
  await change("Escape");
  await expect(call).toContainText("AltC");
  await change("Backspace");
  await expect(call).toContainText("None");
  await change("Alt+c");
  await expect(call).not.toContainText("None");
  await expect(button(page, "Reset this page")).toHaveCount(0);
});

test("the app says that the hub is not there, and comes back", async ({ page, hub }) => {
  await open(page, "Bob Chen");
  await page.route("**/tutti.v1.*/**", (r) => r.abort());
  await page.getByLabel(field, { exact: true }).fill("Hello");
  await button(page, "Send by SMS").click();
  await expect(page.getByRole("article", { name: "You, waiting, by SMS" })).toContainText("Hello");
  await page.unroute("**/tutti.v1.*/**");
  await expect.poll(hub.sent).toEqual(["sms:Hello"]);
});

test("a link opens the page of its preview", async ({ page, hub }) => {
  const opened = await stopLinks(page);
  await open(page, "Bob Chen");
  await page.getByLabel(field, { exact: true }).fill(`Look: ${hub.url}/fake/page`);
  await button(page, "Send by SMS").click();
  await page.getByRole("link", { name: /^Two rooms/ }).click();
  expect(await opened()).toEqual([`${hub.url}/fake/page`]);
});

test.describe("with real accounts", () => {
  test.use({ simulated: false });

  // The browser answers in place of the hub, so nothing goes to a real network.
  const answer = (page: Page, steps: Json[]) =>
    page.route("**/ConnectAccount", (r) => {
      const step = steps.shift();
      if (step?.error) {
        return r.fulfill({ status: 503, json: { code: "unavailable", message: step.error } });
      }
      return r.fulfill({ json: step ?? {} });
    });

  test("Telegram asks for a code and for the second password", async ({ page }) => {
    const opened = await stopLinks(page);
    const account = page.getByRole("dialog", { name: "Add a Telegram account" });
    await leaveFirstScreen(page);
    await openSettings(page, "Networks");
    await button(page, "Add an account").first().click();
    await page.getByRole("dialog").getByRole("button", { name: "Telegram" }).click();
    await button(page, "Open my.telegram.org").click();
    await answer(page, [
      { error: "offline" },
      { next: "LOGIN_STEP_CODE" },
      { next: "LOGIN_STEP_PASSWORD" },
      {},
    ]);
    await page.getByLabel("API ID").fill("12345");
    await page.getByLabel("API hash").fill("0123456789abcdef");
    await page.getByLabel("Phone number").fill("+33600000000");
    await button(page, "Send the code").click();
    await expect(account.getByRole("alert")).toContainText("offline");
    await button(page, "Send the code").click();
    await page.getByLabel("Code", { exact: true }).fill("12345");
    await button(page, "Continue").click();
    await page.getByLabel("Telegram password").fill("secret");
    await button(page, "Continue").click();
    // The browser answered, so the hub has no account and this waits.
    await expect(account).toContainText("Connecting to Telegram");
    await expect(account).toContainText("Old messages come next. You can close this window.");
    await account.getByRole("button", { name: "Close" }).click();
    expect(await opened()).toEqual(["https://my.telegram.org/apps"]);
  });

  test("a network shows its own form, and a page with a code", async ({ page }) => {
    const opened = await stopLinks(page);
    const slack = page.getByRole("dialog", { name: "Add a Slack workspace" });
    await button(page, "Connect Slack").click();
    const fields = slack.getByRole("textbox");
    await expect(fields.first()).toBeVisible();
    for (const one of await slack.locator("input").all()) await one.fill("x");
    await slack.getByRole("button", { name: /^Open/ }).first().click();
    await slack.getByRole("button", { name: "Cancel" }).click();
    const teams = page.getByRole("dialog", { name: "Add a Teams account" });
    await button(page, "Connect Teams").click();
    for (const one of await teams.locator("input").all()) await one.fill("x");
    await answer(page, [
      { next: "LOGIN_STEP_OPEN", text: "ABCD-1234", url: "https://login.example.com/device" },
      { error: "the code is too old" },
    ]);
    await teams
      .getByRole("button", { name: /^(Get|Log|Connect|Start|Show)/ })
      .last()
      .click();
    await expect(teams).toContainText("the code is too old");
    expect((await opened()).length).toBeGreaterThan(0);
  });

  test("an email account has help for its app password", async ({ page }) => {
    const opened = await stopLinks(page);
    await button(page, "Connect Email").click();
    await page.getByLabel("Email address", { exact: true }).fill("someone@gmail.com");
    await button(page, "Create a Google app password").click();
    expect(await opened()).toEqual(["https://myaccount.google.com/apppasswords"]);
    await button(page, "Cancel").click();
    await expect(page.getByLabel("Email address", { exact: true })).toHaveCount(0);
  });
});

test.describe("on a Mac", () => {
  test.use({
    userAgent:
      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36",
  });

  test("Alt and a key that write a character stay in the text", async ({ page }) => {
    await page.getByRole("button", { name: /^Bob Chen/ }).click();
    const text = page.getByLabel(field, { exact: true });
    // Before the chat is here, there is no message to send later, and no shortcut for it.
    await expect(nextMessage(page, "SMS")).toBeVisible();
    await text.focus();
    /** Returns false when Tutti took the key for a shortcut. */
    const press = (key: string, code: string, to = text) =>
      to.evaluate(
        (el, [key, code]) =>
          el.dispatchEvent(
            new KeyboardEvent("keydown", { key, code, altKey: true, bubbles: true, cancelable: true }),
          ),
        [key, code] as const,
      );
    // "@" on a German keyboard, an accent, and "@" on a Spanish keyboard.
    expect(await press("@", "KeyL")).toBe(true);
    expect(await press("Dead", "KeyE")).toBe(true);
    expect(await press("@", "Digit2")).toBe(true);
    await expect(page.getByRole("dialog", { name: "Send later" })).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
    // Out of a text, the same keys are the shortcut.
    expect(await press("@", "KeyL", page.locator("body"))).toBe(false);
    await expect(page.getByRole("dialog", { name: "Send later" })).toBeVisible();
  });
});

test("the options of a chat are side by side, and a large text has a menu", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "Chat options").click();
  const sheet = page.getByRole("dialog", { name: "Chat options" });
  await expect(sheet.getByRole("button", { name: "Person and topics" })).toContainText("2 networks");
  const reply = sheet.getByRole("group", { name: "Reply by" });
  await expect(reply.getByRole("button", { name: "Last used" })).toHaveAttribute("aria-pressed", "true");
  // The note follows the option of the settings.
  await expect(sheet).toContainText("Last used means the network of the newest message.");
  const before = (await hub.call("GetSettings")).settings;
  await hub.call("UpdateSettings", { settings: { ...before, replyByLastUsed: true } });
  await expect(sheet).toContainText("Last used means the network that you used last.");
  await hub.call("UpdateSettings", { settings: before });
  for (const label of ["SMS", "WhatsApp"]) {
    await reply.getByRole("button", { name: label, exact: true }).click();
    await expect(sheet).toContainText(`A new message goes by ${label}.`);
    const sam = async () => {
      const list = (await hub.call("ListChats")).chats as Json[];
      return list.find((c) => c.title === "Sam Rivera")?.options?.replyBy;
    };
    await expect.poll(sam).toBe(label.toLowerCase());
  }

  // On a phone, three choices fit on one line, but not with a large text.
  await button(page, "Close").click();
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Chat options").click();
  const assistant = sheet.getByRole("group", { name: "When a message arrives" });
  await expect(assistant.getByRole("button")).toHaveCount(3);
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, textPx: 22 } });
  await expect(assistant.getByRole("button")).toHaveCount(1);
  await assistant.getByRole("button", { name: "When a message arrives: Do nothing" }).click();
  await page
    .getByRole("menu", { name: "When a message arrives" })
    .getByRole("button", { name: "Write a draft", exact: true })
    .click();
  await expect(sheet).toContainText("A draft waits here until you send it.");
  await hub.call("UpdateSettings", { settings });
  await expect(assistant.getByRole("button", { name: "Write a draft", exact: true })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
});

test("the ways to call keep a complete number on a narrow phone with a large text", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Call").click();
  const sheet = page.getByRole("dialog", { name: "Call Sam" });
  const number = sheet.getByText("+33 6 00 00 00 01", { exact: true }).first();
  const call = button(page, "Call with WhatsApp");
  /** The number is on one line, and the title is complete. */
  const complete = async () => {
    const lines = await number.evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      return range.getClientRects().length;
    });
    const title = sheet.getByText("WhatsApp", { exact: true });
    return lines === 1 && (await title.evaluate((el) => el.scrollWidth <= el.clientWidth));
  };
  const top = async (x: typeof call) => (await x.boundingBox())?.y ?? 0;
  const { settings } = await hub.call("GetSettings");
  for (const [width, textPx, below] of [
    [390, 15, false],
    [320, 15, true],
    [320, 22, true],
  ] as const) {
    await page.setViewportSize({ width, height: 844 });
    await hub.call("UpdateSettings", { settings: { ...settings, textPx } });
    await expect.poll(complete).toBe(true);
    // The buttons go below the number only when there is no space beside it.
    await expect.poll(async () => (await top(call)) > (await top(number)) + 10).toBe(below);
  }
});

test("a message leaves tomorrow morning when the user selects no other time", async ({ page }) => {
  await page.clock.setFixedTime(new Date().setHours(10, 0));
  await open(page, "Bob Chen");
  await expectTarget(page, "SMS");
  await page.getByLabel(field, { exact: true }).fill("Happy birthday");
  await page.keyboard.press("Alt+l");
  const later = page.getByRole("dialog", { name: "Send later" });
  await expect(later.getByRole("button", { name: /^Tomorrow morning/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(later.getByRole("button", { name: /^Tonight/ })).toHaveAttribute("aria-pressed", "false");
  await expect(later.getByRole("button", { name: "Pick a date and time" })).toBeVisible();
  await expect(later.getByRole("button", { name: /^(In 1 hour|Monday morning)/ })).toHaveCount(0);
});
