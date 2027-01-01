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
  select,
  test,
} from "./hub.ts";

// What people who use Tutti all day need: the shortcuts, the command palette,
// the filters of the chat list, and the way back of each option.

const settings = async (hub: Hub): Promise<Json> => (await hub.call("GetSettings")).settings;
const change = async (hub: Hub, options: Json) =>
  hub.call("UpdateSettings", { settings: { ...(await settings(hub)), ...options } });
const changeKeys = (page: Page, name: string) => button(page, `Change the keys of ${name}`).click();
/** The line of a command on the page of the shortcuts. */
const keysOf = (page: Page, name: string) => page.getByRole("group", { name, exact: true });
const palette = (page: Page) => page.getByRole("dialog", { name: "Command palette" });
const find = async (page: Page, text: string) => {
  await page.keyboard.press("ControlOrMeta+k");
  await page.getByLabel("Find a person or an action").fill(text);
};
const chat = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
/** A key outside a text goes to the shortcuts. */
const outside = (page: Page) => page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());

/** Closes the open window. Before it has its role, it does not listen to Escape. */
async function leave(page: Page) {
  await expect(page.locator('[role="dialog"][aria-modal]')).toBeVisible();
  await page.keyboard.press("Escape");
}

/** A model, and a workflow for a person. The default one asks before it sends. */
async function addWorkflow(
  hub: Hub,
  trigger: string,
  person = "Bob Chen",
  network = "sms",
  name = "Meetings",
) {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await change(hub, { assistant: { level: "ASSISTANT_LEVEL_DRAFT" } });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: Json) => c.title === person);
  await hub.call("SaveWorkflow", {
    workflow: {
      name,
      personId,
      network,
      instructions: "Say yes",
      minInterval: "3600s",
      maxInterval: "3600s",
      windowStartMinute: 0,
      windowEndMinute: 1440,
      timeZone: "UTC",
      enabled: true,
      plan: { trigger },
    },
  });
}

// The keys do nothing before the page is there.
test.beforeEach(({ page }) => expect(chat(page, "Bob Chen")).toBeVisible());

test("the page of the shortcuts has groups, sets of keys, and the conflicts", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 1290 });
  await openSettings(page, "Shortcuts");
  await expect(page.getByText(/^\d+ commands\. Any of them can have a shortcut\.$/)).toBeVisible();
  for (const name of ["Move around", "Chats", "Write and send", "Assistant"])
    await expect(page.getByRole("heading", { name, exact: true }).last()).toBeVisible();
  // Only the Mac app has keys for all the computer.
  await expect(page.getByText("Everywhere on this computer")).toHaveCount(0);
  await expect(keysOf(page, "Calls")).toHaveCount(0);
  await button(page, /^All \d+$/).click();
  await expect(keysOf(page, "Calls")).toBeVisible();
  await button(page, /^All \d+$/).click();

  // Two commands can share a key, and the first one tells it.
  await expect(keysOf(page, "Archive")).toContainText("E is also React. Pick another key.");
  await changeKeys(page, "Archive");
  await expect(keysOf(page, "Archive")).toHaveText("ArchivePress the new keysCancel");
  await page.keyboard.press("Enter"); // It presses buttons, so no command takes it.
  await page.keyboard.press("Alt+z");
  await expect(keysOf(page, "React")).not.toContainText("Pick another key.");
  await changeKeys(page, "Archive");
  await page.keyboard.press("e");
  await expect(keysOf(page, "Archive")).toContainText("E is also React. Pick another key.");
  await expect(keysOf(page, "React")).not.toContainText("Pick another key.");
  await page.screenshot({ path: info.outputPath("shortcuts.png") });

  // The filters take all the digits, and nothing else.
  await changeKeys(page, "Go to filter 1 to 9");
  await page.keyboard.press("Alt+k");
  await page.keyboard.press("Alt+3");
  await expect(keysOf(page, "Go to filter 1 to 9")).toContainText("1-9");
  await expect.poll(async () => (await settings(hub)).shortcuts).toEqual({ filter: "alt+1-9" });

  // The key of the message field is also the option "Send with".
  await changeKeys(page, "Send");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect.poll(async () => (await settings(hub)).enterIsSend).toBeFalsy();
  await changeKeys(page, "Send");
  await page.keyboard.press("Alt+k");
  await expect.poll(async () => (await settings(hub)).shortcuts.send).toBe("alt+k");
  await changeKeys(page, "Send");
  await page.keyboard.press("Enter");
  await expect.poll(async () => (await settings(hub)).enterIsSend).toBe(true);

  await button(page, "Reset this page").click();
  await select(page, "Key set", "Gmail keys");
  await expect(keysOf(page, "Next chat")).toContainText("J");
  await select(page, "Key set", "No keys");
  await expect(keysOf(page, "Next chat")).toContainText("None");
  await select(page, "Key set", "Slack keys");
  await expect(keysOf(page, "React")).toContainText("R");
  await button(page, "Reset this page").click();
  await expect(keysOf(page, "React")).toContainText("E");
});

test("the keyboard acts on the messages of the open chat", async ({ page, hub }) => {
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "And now?" });
  await chat(page, "Bob Chen").click();
  await expect(messages(page).getByRole("article")).toHaveCount(2);
  await outside(page);
  // With the pointer on a message, the key of two commands is for the message.
  await messages(page).getByRole("article").last().hover();
  await page.keyboard.press("e");
  await expect(dialog(page)).toContainText("And now?");
  await leave(page);
  // The toolbar of a message covers the message above it, so the mouse leaves first.
  await page.mouse.move(2, 2);
  await messages(page).getByRole("article").first().hover();
  await page.keyboard.press("ControlOrMeta+Shift+f");
  await expect(dialog(page)).toContainText("I am in the train");
  await leave(page);
  // Without a pointer on a message, it is the newest one.
  await page.mouse.move(2, 2);
  await page.keyboard.press("h");
  await expect(dialog(page)).toContainText("Remind me");
  await leave(page);
  await expect(dialog(page)).toHaveCount(0);

  await page.keyboard.press("Alt+Shift+e");
  await expect(
    page
      .getByLabel("Search emoji")
      .or(page.getByRole("dialog", { name: "Emoji" }))
      .first(),
  ).toBeVisible();
  await leave(page);
  await page.keyboard.press("ControlOrMeta+f");
  await expect(page.getByLabel(/^Search/).first()).toBeFocused();
  await page.keyboard.press("Escape");

  // Alice and the others still have unread messages.
  await page.keyboard.press("Alt+ArrowDown");
  await expect(page.getByRole("heading", { name: "Bob Chen", exact: true })).toHaveCount(0);

  // Away from the messages, the same key is for the chat.
  await chat(page, "Bob Chen").click();
  await expect(messages(page).getByRole("article")).toHaveCount(2);
  await outside(page);
  await page.mouse.move(2, 2);
  await page.keyboard.press("e");
  await expect
    .poll(async () => (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bob Chen").flags)
    .toMatchObject({ archived: true });
  expect(await hub.sent()).toEqual([]);
});

test("a shortcut stops the assistant, with a way back", async ({ page, hub }) => {
  await change(hub, { assistant: { level: "ASSISTANT_LEVEL_DRAFT" } });
  // The way back is the level that the page knows.
  await page.reload();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await outside(page);
  await page.keyboard.press("ControlOrMeta+.");
  await expect(page.getByText("The assistant is stopped")).toBeVisible();
  expect((await settings(hub)).assistant.level).toBe("ASSISTANT_LEVEL_OFF");
  await button(page, "Start the assistant again").click();
  await expect.poll(async () => (await settings(hub)).assistant.level).toBe("ASSISTANT_LEVEL_DRAFT");
});

test("a message that waits leaves with the keyboard, only when it is alone", async ({ page, hub }) => {
  await addWorkflow(hub, "TRIGGER_KIND_MESSAGE");
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Can we meet?" });
  await button(page, "Workflows").click();
  const card = page.getByRole("region", { name: "Meetings waits" });
  await expect(card).toHaveCount(1);
  // In a text, the same keys never approve.
  await card.getByRole("button", { name: "Edit" }).click();
  await card.getByLabel("Proposed message").press("ControlOrMeta+Enter");
  await page.waitForTimeout(200);
  expect(await hub.sent()).toEqual([]);
  // A second message waits, and the first one is empty: the keys send neither.
  await addWorkflow(hub, "TRIGGER_KIND_MESSAGE", "Alice Martin", "whatsapp");
  await hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000002", body: "Or tomorrow?" });
  await expect(card).toHaveCount(2);
  await card.getByLabel("Proposed message").fill("");
  await outside(page);
  await page.keyboard.press("ControlOrMeta+Enter");
  await page.waitForTimeout(200);
  await expect(card).toHaveCount(2);
  expect(await hub.sent()).toEqual([]);
  await card
    .filter({ has: page.getByLabel("Proposed message") })
    .getByRole("button", { name: "Do not send" })
    .click();
  await expect(card).toHaveCount(1);
  await outside(page);
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(card).toHaveCount(0);
  await expect.poll(async () => (await hub.sent()).length).toBe(1);
});

test("in the palette, the keys that send a waiting message open the selected chat", async ({ page, hub }) => {
  await addWorkflow(hub, "TRIGGER_KIND_MESSAGE");
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Can we meet?" });
  await button(page, "Workflows").click();
  await expect(page.getByRole("region", { name: "Meetings waits" })).toHaveCount(1);
  await outside(page);
  await page.keyboard.press("ControlOrMeta+k");
  await expect(palette(page).getByRole("button", { name: "Approve and send" })).toBeVisible();
  await page.getByLabel("Find a person or an action").press("ControlOrMeta+Enter");
  await expect(palette(page)).toHaveCount(0);
  await expect(page.getByLabel("Message", { exact: true })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("the palette has the networks of a person, and what the user can do", async ({ page, hub }, info) => {
  await openMerged(page, "Sam Rivera");
  await expectTarget(page, "WhatsApp");
  await chat(page, "Bob Chen").click();
  await page.setViewportSize({ width: 1360, height: 960 });
  await find(page, "sám riv");
  const sam = palette(page).getByRole("group", { name: "Sam Rivera" });
  await expect(sam.getByRole("button")).toHaveText([
    /^Send by WhatsApp\+33 6 00 00 00 01/,
    /^Send by SMS\+33 6 00 00 00 01/,
    /^Call by WhatsApp/,
    /^Archive this chat/,
  ]);
  await expect(sam.getByRole("button", { name: "Send by WhatsApp" })).toContainText("↵");
  await expect(sam.getByRole("button", { name: "Send by SMS" })).toContainText("Ctrl2");
  await expect(sam.getByRole("button", { name: /^Call by/ })).toContainText("CtrlShiftC");
  await expect(sam.getByRole("button", { name: "Archive this chat" })).toContainText("E");
  await expect(palette(page)).toHaveCSS("box-shadow", "none");
  await page.screenshot({ path: info.outputPath("palette.png") });
  // The keys of a row work while the palette is open.
  await page.keyboard.press("ControlOrMeta+2");
  await expect(palette(page)).toHaveCount(0);
  await expectTarget(page, "SMS");
  await expect(page.getByLabel("Message", { exact: true })).toBeFocused();
  await find(page, "Sam Rivera");
  await sam.getByRole("button", { name: "Archive this chat" }).click();
  await expect(page.getByRole("status").getByText("Archived", { exact: true })).toBeVisible();
  await find(page, "Sam Rivera");
  await expect(sam.getByRole("button", { name: "Unarchive this chat" })).toBeVisible();
  await sam.getByRole("button", { name: "Call by WhatsApp" }).click();
  await expect(page.getByRole("dialog", { name: "Call Sam" })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("the palette shows a loose match only when it finds no better one", async ({ page, hub }) => {
  const names = palette(page).getByRole("group");
  await find(page, "bob");
  await expect(names).toHaveCount(1);
  await expect(names).toHaveAccessibleName("Bob Chen");
  await find(page, "bbchn");
  await expect(palette(page).getByRole("group", { name: "Bob Chen" })).toBeVisible();

  // This name has the letters of "bob" in their order.
  await addWorkflow(hub, "TRIGGER_KIND_UNSPECIFIED", "Carol Diaz", "slack", "Big door bell");
  await page.reload();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await find(page, "bell");
  await expect(names).toHaveCount(1);
  await expect(names).toHaveAccessibleName("Workflows");
  await find(page, "bob");
  await expect(names).toHaveCount(1);
  await expect(names).toHaveAccessibleName("Bob Chen");
});

test("the palette never sends the text of the composer", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await expectTarget(page, "WhatsApp");
  await page.getByLabel("Message", { exact: true }).fill("not ready");
  await find(page, "send");
  await expect(palette(page).getByRole("button", { name: "Send with SMS" })).toBeVisible();
  await expect(palette(page).getByRole("button", { name: "Send", exact: true })).toHaveCount(0);
  await page.keyboard.press("Enter");
  await expect(palette(page)).toHaveCount(0);
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("not ready");
  expect(await hub.sent()).toEqual([]);
});

test("the selected row of the palette stays when the actions of the person arrive", async ({ page, hub }) => {
  // The page can load a chat before the user opens it, so the answer waits from the start.
  let answer = () => {};
  const held = new Promise<void>((done) => {
    answer = done;
  });
  await page.route("**/GetPersonChat", async (r) => {
    await held;
    await r.continue();
  });
  await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000077",
    fromName: "Samira Haddad",
    body: "Hello",
  });
  await expect(chat(page, "Samira Haddad")).toBeVisible();
  await find(page, "sam");
  await page.keyboard.press("ArrowDown");
  const sam = palette(page).getByRole("button", { name: "Sam Rivera" }).first();
  await expect(sam).toHaveAttribute("aria-current", "true");
  answer();
  await expect(palette(page).getByRole("group", { name: "Samira Haddad" })).toBeVisible();
  await expect(sam).toHaveAttribute("aria-current", "true");
});

test("the palette drafts a reply, and starts a workflow of the person", async ({ page, hub }) => {
  await addWorkflow(hub, "TRIGGER_KIND_UNSPECIFIED");
  await find(page, "bob");
  await palette(page).getByRole("button", { name: "Draft a reply" }).click();
  const field = page.getByLabel("Message", { exact: true });
  await expect(field).not.toHaveValue("");
  await outside(page);
  const drafts = page.waitForResponse(/DraftReply/);
  await page.keyboard.press("ControlOrMeta+Shift+j");
  await drafts;
  await find(page, "bob");
  await palette(page)
    .getByRole("group", { name: "Workflows" })
    .getByRole("button", { name: "Run Meetings now" })
    .click();
  await expect(page.getByText("Meetings runs now")).toBeVisible();
  // It asks first.
  await expect
    .poll(async () => ((await hub.call("ListWorkflows")).workflows[0].recentRuns ?? []).length)
    .toBe(1);
  await page.route("**/RunWorkflow", (r) => r.abort());
  await find(page, "meetings");
  await palette(page).getByRole("button", { name: "Run Meetings now" }).click();
  await expect(page.getByRole("alert").first()).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

const views = [
  { name: "Files", query: "has:file since:1st" },
  { name: "Questions", query: "asks:me" },
];

test("the filters show while the search is open, and a digit selects one", async ({ page, hub }, info) => {
  await change(hub, { views });
  const filters = page.getByRole("group", { name: "Filters" });
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await expect(filters).toHaveCount(0);
  await page.getByLabel("Find a chat").focus();
  await expect(filters).toBeVisible();
  await filters.getByRole("button", { name: "Files" }).click();
  await expect(chat(page, "Emma Rossi")).toBeVisible();
  await expect(chat(page, "Bob Chen")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("filters.png") });
  // A filter that is on stays on the screen.
  await page
    .getByRole("heading", { name: "Select a chat" })
    .or(page.getByText("Select a chat"))
    .first()
    .click();
  await outside(page);
  await expect(filters).toBeVisible();
  await page.keyboard.press("ControlOrMeta+2");
  await expect(chat(page, "Dan Okafor")).toBeVisible();
  await expect(chat(page, "Emma Rossi")).toHaveCount(0);
  await page.keyboard.press("ControlOrMeta+9"); // There is no such filter.
  await page.keyboard.press("ControlOrMeta+2");
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await expect(filters).toHaveCount(0);
});

test("the first filter for files does not close the open chat", async ({ page, hub }) => {
  await chat(page, "Bob Chen").click();
  await button(page, "Settings").click();
  // A slow answer of the hub shows what the page does until then.
  await page.route("**/ListChats", async (r) => {
    await new Promise((done) => setTimeout(done, 500));
    await r.continue();
  });
  const files = page.waitForResponse((r) => r.url().endsWith("/ListChats"));
  await change(hub, { views });
  await files;
  await button(page, "Chats").click();
  await expect(page.getByRole("heading", { name: "Bob Chen", exact: true })).toBeVisible();
});

test.describe("with the values of a new user", () => {
  test.use({ startValues: true });

  test("each changed option has its way back", async ({ page, hub }, info) => {
    await change(hub, {
      density: "DENSITY_COMPACT",
      undoSendSeconds: 10,
      shortcuts: { call: "alt+z" },
      networkRules: { sms: { sendTries: 2 } },
      notifications: { soundByNetwork: true },
    });
    await openSettings(page, "Appearance");
    await button(page, "Changed by you, 5").click();
    const sheet = page.getByRole("dialog", { name: "Changed by you" });
    await expect(button(page, "Open Rules of SMS")).toBeVisible();
    // The page of the rules asks before a network loses old messages.
    await expect(button(page, "Reset Rules of SMS")).toHaveCount(0);
    await page.screenshot({ path: info.outputPath("changes.png") });
    for (const name of ["Undo send", "Keys of Call", "Notifications", "Density"]) {
      await button(page, `Reset ${name}`).click();
      await expect(button(page, `Reset ${name}`)).toHaveCount(0);
    }
    await expect.poll(async () => (await settings(hub)).undoSendSeconds).toBe(5);
    await button(page, "Open Rules of SMS").click();
    await expect(sheet).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Rules by network" })).toBeVisible();
    await change(hub, { networkRules: {} });
    await expect(page.getByRole("button", { name: /^Changed by you/ })).toHaveCount(0);
  });
});

test("each changed option has a name", async ({ page, hub }) => {
  await hub.call("SaveSection", { section: { name: "Family" } });
  const { sections } = await hub.call("ListSections");
  const family = sections.find((x: Json) => x.name === "Family");
  await change(hub, {
    sectionOrders: { [family.id]: "CHAT_ORDER_NAME", pinned: "CHAT_ORDER_NAME" },
    shortcuts: { "open-tutti": "alt+o" },
    keepTimed: true,
    noHoverActions: true,
    codeFont: "Fira Code",
    weekStart: "WEEK_START_SUNDAY",
  });
  await openSettings(page, "Appearance");
  await button(page, /^Changed by you/).click();
  for (const name of [
    "Order of Family",
    "Order of Pinned",
    "Keys of Open Tutti",
    "Keep messages that delete themselves",
    "Point at a chat",
    "Font of code and numbers",
    "First day of the week",
  ])
    await expect(button(page, `Reset ${name}`)).toBeVisible();
});

test("the Mac app takes the keys that work everywhere", async ({ page, hub }, info) => {
  const script = readFileSync(new URL("../apps/apple/page.js", import.meta.url), "utf8");
  await page.addInitScript(`
    var tuttiPermission = "granted";
    window.sent = [];
    window.webkit = { messageHandlers: { tutti: { postMessage: (m) => window.sent.push(m) } } };
    ${script}`);
  const keys = (): Promise<Json> =>
    page.evaluate(() => (window as Json).sent.findLast((m: Json) => m.kind === "globalKeys")?.keys);
  await page.reload();
  await expect.poll(keys).toEqual({ "open-tutti": "alt+space", "quick-message": "alt+shift+space" });
  await openSettings(page, "Shortcuts");
  await expect(page.getByText("Everywhere on this computer")).toBeVisible();
  await page.screenshot({ path: info.outputPath("mac.png"), fullPage: true });
  await changeKeys(page, "Open Tutti");
  await page.keyboard.press("o"); // Each app needs its letters.
  await page.keyboard.press("Alt+Shift+o");
  await expect.poll(async () => (await keys())["open-tutti"]).toBe("alt+shift+o");

  await page.evaluate(() => (window as Json).tuttiKeysRefused("open-tutti"));
  await expect(keysOf(page, "Open Tutti")).toContainText("This Mac does not give these keys to Tutti.");
  // While the page waits, the app holds no keys back. It cannot take each of them.
  await changeKeys(page, "Open Tutti");
  await expect.poll(keys).toEqual({});
  for (const wrong of ["Control+Space", "Alt+F5", "Alt+Enter", "Alt+Shift+Slash"])
    await page.keyboard.press(wrong);
  await expect(keysOf(page, "Open Tutti")).toContainText("Press the new keys");
  await page.keyboard.press("Alt+Shift+Space");
  await expect.poll(keys).toEqual({ "open-tutti": "alt+shift+space", "quick-message": "alt+shift+space" });

  await page.evaluate(() => (window as Json).tuttiGlobalKey("open-tutti"));
  await page.evaluate(() => (window as Json).tuttiGlobalKey("quick-message"));
  await expect(palette(page)).toBeVisible();
  await page.keyboard.press("Escape");
  expect(await hub.sent()).toEqual([]);
  await openSettings(page, "Account");
  await button(page, "Log out").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  await expect.poll(keys).toEqual({});
});

test("the keys of Tutti are the start keys, and a choice of the user wins", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1360, height: 1290 });
  await openSettings(page, "Shortcuts");
  for (const [name, keys] of [
    ["Threads", "CtrlShiftT"],
    ["Activity", "CtrlShiftA"],
    ["Fold the chat list", "Ctrl\\"],
    ["Next chat", "J"],
    ["Previous chat", "K"],
    ["Next unread", "Alt↓"],
    ["Person page", "CtrlI"],
    ["Archive", "E"],
    ["Pin", "P"],
    ["Merge with another chat", "CtrlM"],
    ["Show or lock hidden chats", "CtrlShiftH"],
    ["Send later", "CtrlShift↵"],
    ["Attach a file", "CtrlU"],
    ["Draft a reply", "CtrlJ"],
  ] as const) {
    const note = name === "Archive" ? "E is also React. Pick another key." : "";
    await expect(keysOf(page, name)).toHaveText(`${name}${note}${keys}Change`);
  }
  // The mouse tells the second keys.
  await expect(keysOf(page, "Threads").locator("[title]")).toHaveAttribute("title", "Alt D does the same.");
  // The signs come from the font of the device, and the words do not.
  const key = (of: string) => keysOf(page, "Send later").getByText(of, { exact: true });
  await expect(key("↵")).toHaveCSS("font-family", "system-ui");
  await expect(key("Shift")).toHaveCSS("font-family", /_medium/);
  expect((await keysOf(page, "Send later").boundingBox())?.height).toBe(61);
  await expect(button(page, /^All \d+$/)).toHaveCSS("padding-left", "16px");
  const size = await button(page, "Change the keys of Pin").boundingBox();
  expect(size?.width).toBeAbout(76);
  expect(size?.height).toBe(44);

  // Another command can take the second keys, and then it wins.
  await changeKeys(page, "Pin");
  await page.keyboard.press("Alt+d");
  await expect(keysOf(page, "Pin")).toContainText("AltD");
  await button(page, "Chats").click();
  await chat(page, "Bob Chen").click();
  await expect(messages(page).getByRole("article")).toHaveCount(1);
  await outside(page);
  await page.keyboard.press("Alt+d");
  await expect
    .poll(async () => (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bob Chen").flags)
    .toMatchObject({ pinned: true });
  await expect(page.getByRole("heading", { name: "Bob Chen", exact: true })).toBeVisible();

  // The second keys stop with a choice of the user.
  await change(hub, { shortcuts: { threads: "alt+r" } });
  await page.reload();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await page.keyboard.press("Alt+d");
  await page.keyboard.press("Alt+r");
  await expect(page.getByRole("heading", { name: "Threads", exact: true })).toBeVisible();
});

test("the keys that the user chose win over the start keys of a different command", async ({ page, hub }) => {
  await change(hub, { shortcuts: { mute: "p", more: "e" } });
  await page.reload();
  await chat(page, "Bob Chen").click();
  const last = messages(page).getByRole("article").last();
  await expect(last).toBeVisible();
  await outside(page);
  await page.keyboard.press("p");
  const flags = async () =>
    (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bob Chen").flags ?? {};
  await expect.poll(flags).toMatchObject({ muted: true });
  expect((await flags()).pinned).toBeFalsy();
  // Also over the command of the message below the pointer.
  await last.hover();
  await page.keyboard.press("e");
  await expect(page.getByRole("dialog", { name: "Chat options" })).toBeVisible();
});

test("the keys of Send later never send the text", async ({ page, hub }) => {
  await chat(page, "Bob Chen").click();
  const field = page.getByLabel("Message", { exact: true });
  await expectTarget(page, "SMS");
  await field.fill("not now");
  await field.press("ControlOrMeta+Shift+Enter");
  await expect(page.getByRole("dialog", { name: "Send later" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(field).toHaveValue("not now");
  // Without the command, the keys do nothing.
  await change(hub, { shortcuts: { "send-later": "" } });
  await page.reload();
  await chat(page, "Bob Chen").click();
  await expectTarget(page, "SMS");
  await field.fill("not now");
  await field.press("ControlOrMeta+Shift+Enter");
  await page.waitForTimeout(300);
  expect(await hub.sent()).toEqual([]);
});

test.describe("on a Mac", () => {
  test.use({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36" });

  test("the emoji have the keys of the system, and a second one", async ({ page }) => {
    await openSettings(page, "Shortcuts");
    await expect(keysOf(page, "Emoji")).toHaveText("Emoji⌃⌘SpaceChange");
    await button(page, "Chats").click();
    for (const keys of ["Control+Meta+Space", "Alt+Shift+e"]) {
      await chat(page, "Bob Chen").click();
      await expect(messages(page).getByRole("article")).toHaveCount(1);
      await outside(page);
      await page.keyboard.press(keys);
      await expect(page.getByLabel("Search emoji")).toBeVisible();
      await leave(page);
      await expect(page.getByLabel("Search emoji")).toHaveCount(0);
    }
  });
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("the shortcuts and the filters have a place", async ({ page, hub }, info) => {
    await change(hub, { views });
    const filters = page.getByRole("group", { name: "Filters" });
    await expect(chat(page, "Bob Chen")).toBeVisible();
    await expect(filters).toHaveCount(0);
    await button(page, "Search").click();
    await filters.getByRole("button", { name: "Files" }).click();
    await expect(chat(page, "Emma Rossi")).toBeVisible();
    await expect(chat(page, "Bob Chen")).toHaveCount(0);
    await filters.getByRole("button", { name: "All" }).click();
    await expect(filters).toHaveCount(0);

    await button(page, "Settings").click();
    await button(page, /^Shortcuts/).click();
    await expect(page.getByText("For a keyboard connected to this phone.")).toBeVisible();
    const keysOf = (page: Page, name: string) => button(page, `Change the keys of ${name}`);
    await expect(keysOf(page, "Fold the chat list")).toHaveCount(0);
    await keysOf(page, "Next network").tap();
    await expect(keysOf(page, "Next network")).toContainText("Cancel");
    await page.screenshot({ path: info.outputPath("shortcuts.png") });
    await keysOf(page, "Next network").tap();
    await expect(keysOf(page, "Next network")).not.toContainText("Press the new keys");
    // The phone has its own key for "Send", and the computer keeps its one.
    await keysOf(page, "Send").tap();
    await page.keyboard.press("Enter");
    await expect.poll(async () => (await settings(hub)).phoneEnterSends).toBe(true);
    await keysOf(page, "Send").tap();
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect.poll(async () => (await settings(hub)).phoneEnterSends ?? false).toBe(false);
    expect((await settings(hub)).enterIsSend).toBe(true);
    await button(page, /^All \d+$/).click();
    await expect(keysOf(page, "Calls")).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  });
});
