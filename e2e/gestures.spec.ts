import type { CDPSession, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  messages,
  openSettings,
  quotesInChat,
  test,
} from "./hub.ts";

const list = (page: Page) => page.getByRole("list", { name: "Chats" });
const chat = (page: Page, name: string) => list(page).getByRole("button", { name: new RegExp(`^${name}`) });
const field = (page: Page) => page.getByLabel("Message", { exact: true });
const undo = (page: Page) => button(page, "Undo the gesture");
const change = async (hub: Hub, values: Json) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...values } });
};
/** Waits until the page drew what it has. */
const settle = (page: Page) =>
  page.evaluate(
    () =>
      new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(done, 50)))),
  );
/** Changes the options, and waits until the page has them. */
const changeHere = async (page: Page, hub: Hub, values: Json) => {
  const seen = page.waitForResponse((r) => r.url().endsWith("/GetSettings"));
  await change(hub, values);
  await (await seen).finished();
  await settle(page);
};
const flags = async (hub: Hub, title: string) =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === title).flags ?? {};

type At = { x: number; y: number };
/** Moves some fingers on a touch screen. */
async function touch(cdp: CDPSession, points: At[][], hold = 0) {
  const send = (type: "touchStart" | "touchMove" | "touchEnd", at: At[]) =>
    cdp.send("Input.dispatchTouchEvent", { type, touchPoints: at.map((p, id) => ({ ...p, id })) });
  await send("touchStart", points[0] ?? []);
  if (hold) await new Promise((done) => setTimeout(done, hold));
  for (const at of points.slice(1)) await send("touchMove", at);
  await send("touchEnd", []);
}

async function middle(page: Page, name: string): Promise<At> {
  await chat(page, name).scrollIntoViewIfNeeded();
  const box = await chat(page, name).boundingBox();
  if (!box) throw new Error(`no chat ${name}`);
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
}

test("the page of the gestures has an example that takes a swipe", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 1160 });
  await openSettings(page, "Gestures");
  await page.screenshot({ path: info.outputPath("gestures.png") });
  const example = page.getByRole("img", { name: "An example chat" });
  // One time only, because the example slides back after each swipe.
  const box = await example.boundingBox();
  if (!box) throw new Error("no example");
  const drag = async (by: number, shot?: string) => {
    const from = { x: box.x + 200, y: box.y + 20 };
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    await page.mouse.move(from.x + by, from.y + 2, { steps: 8 });
    if (shot) await page.screenshot({ path: info.outputPath(shot) });
    await page.mouse.up();
  };
  await expect(button(page, "Message two fingers up: Select many")).toBeVisible();
  await button(page, "Message long swipe left: Copy").click();
  await button(page, "Delete").click();
  await expect(button(page, "Message long swipe left: Delete")).toBeVisible();
  await drag(130, "swipe.png");
  await expect(page.getByText(/^That was: Draft a reply\./)).toBeVisible();
  await drag(-290);
  await expect(page.getByText(/^That was: Hide\./)).toBeVisible();
  await change(hub, { swapSides: true });
  await expect(page.getByText(/Right: archive, then hide/)).toBeVisible();
  await drag(130);
  await expect(page.getByText(/^That was: Archive\./)).toBeVisible();
});

test("the mouse runs the actions of a chat, and the user can undo them", async ({ page, hub }) => {
  await chat(page, "Bob Chen").hover();
  await button(page, "Archive: Bob Chen").click();
  await expect(chat(page, "Bob Chen")).toHaveCount(0);
  await expect(page.getByRole("status")).toContainText("Archived");
  await undo(page).click();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await expect(undo(page)).toHaveCount(0);

  await chat(page, "Bob Chen").hover();
  await button(page, "Pin: Bob Chen").click();
  await expect(undo(page)).toBeVisible();
  await expect(list(page).getByRole("listitem").first()).toContainText("Bob Chen");
  await chat(page, "Bob Chen").hover();
  await expect(button(page, "Unpin: Bob Chen")).toBeVisible();
  // There is no model, so the user writes.
  await button(page, "Draft a reply: Bob Chen").click();
  await expect(field(page)).toBeFocused();
  await expect(messages(page)).toContainText("in the train");

  // Two clicks show the networks that can call. Nobody gets a call yet.
  await chat(page, "Dan Okafor").dblclick();
  await expect(page.getByRole("dialog", { name: /^Call/ })).toBeVisible();
  await page.keyboard.press("Escape");

  await change(hub, { noHoverActions: true, gestureUndoSeconds: 0, middleClick: "CHAT_ACTION_MUTE" });
  await chat(page, "Bob Chen").hover();
  await expect(button(page, "Unpin: Bob Chen")).toHaveCount(0);
  await chat(page, "Bob Chen").click({ button: "middle" });
  await expect.poll(async () => (await flags(hub, "Bob Chen")).muted).toBe(true);
  await expect(undo(page)).toHaveCount(0);
  // The page must have the new action before the click.
  const applied = page.waitForResponse(
    async (r) =>
      r.url().endsWith("/GetSettings") && (await r.json()).settings.middleClick === "CHAT_ACTION_READ",
  );
  await change(hub, { middleClick: "CHAT_ACTION_READ" });
  await applied;
  await settle(page);
  await chat(page, "Emma Rossi").click({ button: "middle" });
  await expect(chat(page, "Emma Rossi")).not.toHaveAccessibleName(/unread/);
  expect(await hub.sent()).toEqual([]);
});

test("a middle click opens the chat in a new window", async ({ page, context }) => {
  const opens = context.waitForEvent("page");
  await chat(page, "Bob Chen").click({ button: "middle" });
  const other = await opens;
  await expect(messages(other)).toContainText("in the train");
  expect(new URL(other.url()).search).toBe("");
});

test("two fingers on the trackpad archive a chat", async ({ page }) => {
  await chat(page, "Bob Chen").hover();
  await page.mouse.wheel(30, 0);
  await page.waitForTimeout(250);
  await expect(chat(page, "Bob Chen")).toBeVisible();
  // The fingers do not wait for the page. A pause between two moves starts the sum again.
  await Promise.all([80, 80, 80].map((x) => page.mouse.wheel(x, 0)));
  await expect(chat(page, "Bob Chen")).toHaveCount(0);
  await expect(page.getByRole("status")).toContainText("Archived");
});

test("a chat that waits above another one merges with it", async ({ page, hub }) => {
  // The complete list has a place, so it does not scroll during a move.
  await page.setViewportSize({ width: 1280, height: 1400 });
  const drag = async (wait: number, words = "Merge with", name = "Bob Chen") => {
    const from = await middle(page, name);
    await page.mouse.move(from.x, from.y);
    await page.mouse.down();
    // The pointer rests outside the chats while a slow computer finds the next place.
    await page.mouse.move(from.x, 30, { steps: 3 });
    const to = await middle(page, "Dan Okafor");
    // The two leave together, because a slow computer waits between them.
    const over = page.mouse.move(to.x, to.y, { steps: wait ? 6 : 1 });
    if (wait) await over.then(() => expect(page.getByText(`${words} Dan Okafor`)).toBeVisible());
    await Promise.all([over, page.mouse.up()]);
  };
  await drag(0);
  await expect(dialog(page)).toHaveCount(0);
  await drag(1);
  await expect(page.getByRole("dialog", { name: "Merge with Dan Okafor" })).toContainText("Bob Chen");
  await dialog(page).getByRole("button", { name: "Close" }).click();
  // The same move can make a team.
  await changeHere(page, hub, { dragMakesTeam: true });
  await drag(1, "Make a team with");
  await expect(page.getByRole("heading", { name: "New team" })).toBeVisible();
  for (const name of ["Network for Bob Chen: SMS", "Network for Dan Okafor: Telegram"])
    await expect(button(page, name)).toBeVisible();
  // The page stays beside the list, and takes the next two people.
  await drag(1, "Make a team with", "Alice Martin, WhatsApp");
  await expect(button(page, "Network for Alice Martin: WhatsApp")).toBeVisible();
  await expect(button(page, "Network for Bob Chen: SMS")).toHaveCount(0);
  await changeHere(page, hub, { dragMakesTeam: false });
  await drag(1);
  await button(page, "Merge 2 chats").click();
  await expect(chat(page, "Bob Chen")).toHaveCount(0);
  expect((await hub.call("ListMerges")).merges).toHaveLength(1);
});

test("a file that falls on a chat waits in its field", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1280, height: 1000 });
  const at = await middle(page, "Alice Martin, WhatsApp");
  const drop = (type: string) =>
    page.evaluate(
      ({ x, y, type }) => {
        const data = new DataTransfer();
        data.items.add(new File(["hello"], "plan.txt", { type: "text/plain" }));
        const event = new DragEvent(type, {
          clientX: x,
          clientY: y,
          dataTransfer: data,
          bubbles: true,
          cancelable: true,
        });
        document.elementFromPoint(x, y)?.dispatchEvent(event);
      },
      { ...at, type },
    );
  await changeHere(page, hub, { askOnDrop: true });
  await drop("dragover");
  await drop("drop");
  await expect(dialog(page)).toHaveAccessibleName("1 file for Alice Martin");
  await expect(dialog(page)).toContainText("plan.txt");
  await button(page, "Attach, do not send").click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.getByText("plan.txt")).toBeVisible();
  await button(page, "Remove plan.txt").click();
  await expect(page.getByText("plan.txt")).toHaveCount(0);
  await changeHere(page, hub, { askOnDrop: false });
  await drop("dragover");
  await drop("dragleave");
  await drop("dragover");
  await drop("drop");
  await expect(page.getByText("plan.txt")).toBeVisible();
  await expect(button(page, "Send by WhatsApp")).toBeEnabled();
  expect(await hub.sent()).toEqual([]);
});

test("a middle click can open the chat here", async ({ page, hub }) => {
  await change(hub, { middleClick: "CHAT_ACTION_OPEN" });
  await openSettings(page, "Gestures");
  await expect(button(page, "Middle click: Open here")).toBeVisible();
  await button(page, "Chats").click();
  await chat(page, "Bob Chen").click({ button: "middle" });
  await expect(messages(page)).toContainText("in the train");
});

test("a long press on the send button opens Send later", async ({ page, hub }) => {
  await chat(page, "Bob Chen").click();
  await field(page).fill("Tomorrow then");
  await button(page, "Send by SMS").click({ delay: 700 });
  await expect(page.getByRole("dialog", { name: "Send later" })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("two quick clicks on two chats open the second one", async ({ page }) => {
  await page.setViewportSize({ width: 1360, height: 1160 });
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await settle(page);
  const rows = list(page).getByRole("listitem");
  const [above, below] = [await rows.nth(0).boundingBox(), await rows.nth(1).boundingBox()];
  if (!above || !below) throw new Error("no chats");
  const x = above.x + above.width / 2;
  await page.mouse.click(x, above.y + above.height - 5);
  await page.mouse.click(x, below.y + 5);
  await expect(rows.nth(1).getByRole("button").first()).toHaveAttribute("aria-current", "true");
  await expect(messages(page)).toBeVisible();
  // The call sheet of a double tap opens a moment after the chat.
  await page.waitForTimeout(300);
  await expect(dialog(page)).toHaveCount(0);
});

test.describe("with a finger", () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 900 } });

  test("a hold shows the last messages, and two fingers open the next new chat", async ({
    page,
    context,
  }) => {
    const cdp = await context.newCDPSession(page);
    const at = await middle(page, "Bob Chen");
    await touch(cdp, [[at]], 700);
    await expect(page.getByRole("log", { name: "Last messages" })).toContainText("in the train");
    await button(page, "Close").click();
    await expect(chat(page, "Bob Chen")).toHaveAccessibleName(/1 unread/);
    await touch(cdp, [[at]], 700);
    await button(page, "Open the chat").click();
    await expect(messages(page)).toContainText("in the train");
    await button(page, "Back").click();

    const pair = (y: number) => [
      { x: 120, y },
      { x: 220, y },
    ];
    await touch(cdp, [pair(600), pair(560), pair(500), pair(440)]);
    await expect(messages(page)).toBeVisible();
    await expect(messages(page)).not.toContainText("in the train");
  });

  test("what a hold opens stays open on a slow phone", async ({ page, context }) => {
    const cdp = await context.newCDPSession(page);
    const at = await middle(page, "Bob Chen");
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [at] });
    const last = page.getByRole("log", { name: "Last messages" });
    await expect(last).toContainText("in the train");
    // The finger goes up, and a slow phone sends its click late.
    await page.evaluate(async ({ x, y }) => {
      document.dispatchEvent(new Event("touchend"));
      await new Promise((done) => setTimeout(done, 200));
      (document.elementFromPoint(x, y) as HTMLElement).click();
    }, at);
    await cdp.send("Input.dispatchTouchEvent", { type: "touchCancel", touchPoints: [] });
    await expect(last).toBeVisible();
    await button(page, "Open the chat").click();
    await expect(messages(page)).toContainText("in the train");
  });

  test("a pull at the top of the list opens the search", async ({ page, context, hub }) => {
    const cdp = await context.newCDPSession(page);
    await expect(chat(page, "Bob Chen")).toBeVisible();
    const at = { x: 195, y: 330 }; // In the list, at its top.
    const down = [0, 40, 90, 140].map((by) => [{ x: at.x, y: at.y + by }]);
    await touch(cdp, down);
    await expect(page.getByLabel("Search everything")).toBeFocused();
    await button(page, "Back").click();
    await change(hub, { pullDown: "PULL_ACTION_QUICK_ACCESS" });
    await expect(async () => {
      // Until the page has the new option, a pull opens the search again.
      if (await page.getByLabel("Search everything").isVisible()) await button(page, "Back").click();
      await touch(cdp, down);
      await expect(dialog(page)).toBeVisible({ timeout: 500 });
    }).toPass();
    await page.keyboard.press("Escape");
    await expect(dialog(page)).toHaveCount(0);
    await changeHere(page, hub, { pullDown: "PULL_ACTION_REFRESH" });
    const again = page.waitForResponse((r) => r.url().endsWith("/ListChats"));
    await touch(cdp, down);
    await again;
    await expect(dialog(page)).toHaveCount(0);
  });

  test("the gestures on a message", async ({ page, context, hub }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await quotesInChat(hub);
    await hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33677777777",
      fromName: "Vic",
      body: "Good idea",
    });
    await chat(page, "Vic").tap();
    const text = messages(page).getByText("Good idea");
    await expect(text).toBeVisible();
    const first = await text.boundingBox();
    if (!first) throw new Error("no message");
    // The two taps go to the page without the checks of a locator, because
    // a double tap has a limit of time.
    for (let i = 0; i < 2; i++)
      await page.touchscreen.tap(first.x + first.width / 2, first.y + first.height / 2);
    await expect(button(page, "👍, You. See who reacted")).toBeVisible();
    const cdp = await context.newCDPSession(page);
    // The reaction moved the message.
    const box = await text.boundingBox();
    if (!box) throw new Error("no message");
    const swipe = (steps: number[]) =>
      touch(
        cdp,
        steps.map((x) => [{ x, y: box.y + 8 }]),
      );
    await swipe([60, 90, 150, 200, 260, 320]);
    await expect(page.getByRole("dialog", { name: "Forward" })).toBeVisible();
    // With a finger: a browser that makes a fling of a quick swipe must not lose the tap after it.
    await button(page, "Close").tap();
    await expect(page.getByRole("dialog", { name: "Forward" })).toHaveCount(0);
    await swipe([330, 300, 270, 230, 190]);
    await expect(button(page, "Tomorrow morning")).toBeVisible();
    await button(page, "Close").click();
    await swipe([330, 300, 240, 180, 120, 70]);
    const copied = page.getByRole("status").filter({ hasText: "Copied" });
    await expect(copied).toBeVisible();
    // The bar is above the messages for a moment.
    await expect(copied).toHaveCount(0);
    // The message is at its place again before the next finger.
    await expect.poll(async () => (await text.boundingBox())?.x).toBe(box.x);
    await touch(cdp, [[{ x: box.x + 10, y: box.y + 8 }]], 700);
    await expect(page.getByRole("dialog", { name: "Message" })).toBeVisible();
    await button(page, "Close").click();

    // Two fingers on a message select it, and the open chat stays.
    const up = async (body: string) => {
      const at = await messages(page).getByText(body).boundingBox();
      if (!at) throw new Error("no message");
      const pair = (y: number) => [
        { x: at.x + 5, y },
        { x: at.x + 45, y },
      ];
      await touch(cdp, [pair(at.y + 8), pair(at.y - 40), pair(at.y - 100)]);
    };
    await up("Good idea");
    const bar = page.getByRole("region", { name: "Selection" });
    await expect(bar).toContainText("1 selected");
    await up("Good idea");
    await expect(bar).toContainText("1 selected");
    await button(page, "Stop the selection").click();

    await change(hub, {
      messageLongLeft: "MESSAGE_ACTION_DELETE",
      messageLongRight: "MESSAGE_ACTION_EDIT",
      messageTwoFingers: "MESSAGE_ACTION_STAR",
    });
    await page.waitForTimeout(300);
    await up("Good idea");
    await expect(messages(page)).toContainText("starred");
    // The message of a different person cannot change.
    await swipe([60, 90, 150, 200, 260, 320]);
    await expect(dialog(page)).toHaveCount(0);
    await swipe([330, 300, 240, 180, 120, 70]);
    await expect(page.getByRole("dialog", { name: "Delete this message?" })).toBeVisible();
    await button(page, "Delete").click();
    await expect(text).toHaveCount(0);
  });

  test("a swipe on a picture shows the next one of the chat", async ({ page, context, hub }, info) => {
    const data =
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const picture = (name: string) => ({ name, mediaType: "image/png", data });
    const receive = (body: string, ...files: Json[]) =>
      hub.call("Receive", { network: "whatsapp", fromAddress: "+33677777777", fromName: "Vic", body, files });
    // The picture is at the place of the chat in the list, and the test taps faster than a person:
    // the two taps are a double tap, which calls. The chat of Vic arrives after this change.
    await change(hub, { chatDoubleTap: "CHAT_ACTION_NONE" });
    await receive("first", picture("one.png"));
    await receive("no picture");
    await receive("two more", picture("two.png"), picture("three.png"));
    await chat(page, "Vic").tap();
    await button(page, "Open one.png").tap();
    const cdp = await context.newCDPSession(page);
    const shows = async (name: string) => {
      const viewer = page.getByRole("dialog", { name });
      const picture = viewer.getByRole("img", { name, exact: true });
      await expect(picture).toBeVisible();
      await expect.poll(async () => Math.round((await picture.boundingBox())?.x ?? -1)).toBe(0);
    };
    const swipe = (...steps: number[]) =>
      touch(
        cdp,
        steps.map((x) => [{ x, y: 400 }]),
      );
    const left = [330, 300, 240, 180, 120];
    const right = [60, 90, 150, 210, 270];
    await shows("one.png");
    await swipe(...right); // The first picture stays.
    await shows("one.png");
    await swipe(...left);
    await shows("two.png");
    await page.screenshot({ path: info.outputPath("picture.png") });
    await swipe(...left);
    await shows("three.png");
    await swipe(...left); // The last picture too.
    await shows("three.png");
    await swipe(...right);
    await shows("two.png");
    await swipe(...right);
    await shows("one.png");
    // A finger touches only what the screen shows. A tap in the same frame as the scroll gets lost.
    const small = page.getByRole("dialog").getByRole("button", { name: "Open three.png" });
    await small.scrollIntoViewIfNeeded();
    await settle(page);
    await small.tap();
    await shows("three.png");
    await page.keyboard.press("ArrowLeft");
    await shows("two.png");
    await page.mouse.move(200, 400);
    await page.mouse.wheel(-80, 0);
    await shows("one.png");
    // The buttons are for the message of the picture.
    await swipe(...left);
    await shows("two.png");
    await page.getByRole("dialog").getByRole("button", { name: "Reply with this" }).tap();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await expect(page.getByText("two more")).toHaveCount(2);
    expect(await hub.sent()).toEqual([]);
  });

  test("a swipe goes back to the page before", async ({ page, context, hub }, info) => {
    await quotesInChat(hub);
    await hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33677777777",
      fromName: "Vic",
      body: "Hi",
    });
    const cdp = await context.newCDPSession(page);
    const swipe = (y: number, steps: number[]) =>
      touch(
        cdp,
        steps.map((x) => [{ x, y }]),
      );
    // A slow browser can drop a tap that comes just after a swipe.
    const openVic = () =>
      expect(async () => {
        await chat(page, "Vic").tap({ timeout: 1000 });
        await expect(page.getByRole("link", { name: "Vic" })).toBeVisible({ timeout: 2000 });
      }).toPass();
    const right = [60, 75, 100, 140, 190, 230];
    // On a page of the settings, one page at a time.
    await button(page, "Settings").click();
    await page.getByRole("button", { name: "Version" }).click();
    await expect(button(page, "Back")).toBeVisible();
    await swipe(700, [60, 75, 100]); // Too short.
    await expect(button(page, "Back")).toBeVisible();
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x: 60, y: 700 }] });
    for (const x of right) {
      await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x, y: 700 }] });
    }
    await page.screenshot({ path: info.outputPath("back.png") });
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await expect(button(page, "Back")).toHaveCount(0);
    await expect(page.getByLabel("Search the settings")).toBeVisible();

    // In a chat, a message has its own swipe, and the rest of the page goes back.
    await button(page, "Chats").click();
    await openVic();
    const text = messages(page).getByText("Hi", { exact: true });
    const at = async () => ((await text.boundingBox())?.y ?? 0) + 8;
    await swipe(await at(), [60, 75, 100, 140, 180, 220]);
    await expect(page.getByRole("group", { name: "Answers" })).toBeVisible();
    await swipe(500, right);
    await expect(list(page)).toBeVisible();
    // To the left, the message goes back too with this option. Two quick taps would start a call.
    await change(hub, { chatDoubleTap: "CHAT_ACTION_NONE", messageSwipeLeft: "MESSAGE_ACTION_BACK" });
    const left = [300, 285, 260, 220, 170];
    for (const y of [250, 500, 640]) {
      await openVic();
      await expect(text).toBeVisible();
      await swipe(y, left);
      await expect(list(page)).toBeVisible();
    }
    await openVic();
    await expect(text).toBeVisible();
    await swipe(await at(), left);
    await expect(list(page)).toBeVisible();

    await change(hub, { messageSwipe: "MESSAGE_ACTION_BACK", noPageSwipe: true });
    await openVic();
    await expect(text).toBeVisible();
    await swipe(500, right);
    await expect(text).toBeVisible();
    await swipe(await at(), [60, 75, 100, 140, 180, 220]);
    await expect(list(page)).toBeVisible();

    // The left hand moves to the other side. The page of a person opens above its chat.
    await change(hub, { noPageSwipe: false, swapSides: true });
    await openVic();
    await page.getByRole("link", { name: "Vic" }).click();
    await expect(page.getByRole("heading", { name: "About this chat" }).first()).toBeVisible();
    await swipe(110, [320, 300, 260, 200, 150]);
    await expect(text).toBeVisible();
    expect(await hub.sent()).toEqual([]);
  });
});
