import { once } from "node:events";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, openSettings, select, test, user } from "./hub.ts";
import { pushKeys, readBody } from "./push.ts";

// biome-ignore lint/suspicious/noExplicitAny: The answers of the hub have no types here.
type Json = any;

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
  await select(page, "Written by", "A list of names");
  await select(page, "Clear the dot", "When I answer it");
  await select(page, "Sound", "None");
  await select(page, "Sound", "Short tone");
  await page.getByRole("switch", { name: "Different sound for each network" }).click();
  await select(page, "Show the text", "Always");
  await select(page, "Buttons on the banner", "Draft, Archive");
  await select(page, "Badge counts", "Messages");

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
    summaryByNames: true,
    sound: "NOTIFY_SOUND_TONES",
    soundByNetwork: true,
    showWhenLocked: true,
    buttons: ["BANNER_BUTTON_DRAFT", "BANNER_BUTTON_ARCHIVE"],
    badgeCountsMessages: true,
  });
  const { settings } = await hub.call("GetSettings");
  expect(settings).toMatchObject({ activityDotByAnswer: true, activityHidden: ["ACTIVITY_KIND_REACTION"] });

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
  await expect(row).toContainText(/From anyone, until .+/);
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
  await change(hub, { ways: others, noBadge: true });
  await expect(page).toHaveTitle("Tutti");
  await change(hub, { ways: others });
  await expect(page).not.toHaveTitle("Tutti");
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
  await change(hub, {
    buttons: ["BANNER_BUTTON_DRAFT", "BANNER_BUTTON_REPLY", "BANNER_BUTTON_ARCHIVE", "BANNER_BUTTON_READ"],
  });
  await page.reload();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "are you there?" });
  await expect.poll(() => page.evaluate(() => (window as Json).shown.length)).toBe(1);
  const [banner] = await page.evaluate(() => (window as Json).shown);
  const { personId } = await chat(hub, "Bob Chen");
  expect(banner).toMatchObject({
    title: "Bob Chen",
    body: "are you there?",
    data: { target: `personId/${personId}` },
    actions: [{ action: "draft" }, { action: "reply" }, { action: "archive" }, { action: "read" }],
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
  await click("reply");
  await expect(page.getByLabel("Message", { exact: true })).toBeFocused();
  await button(page, "Settings").click();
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

/** The push service of a browser. It decrypts each notification of the hub. */
async function pushService() {
  const keys = pushKeys();
  const texts: string[] = [];
  const server = createServer(async (req, res) => {
    texts.push(keys.read(await readBody(req)));
    res.writeHead(201).end();
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  const { port } = server.address() as AddressInfo;
  return {
    texts,
    stop: () => server.close(),
    subscription: {
      endpoint: `http://127.0.0.1:${port}/one`,
      p256dh: [...keys.key],
      auth: [...keys.auth],
    },
  };
}

test("a notification of the Mac app still acts after the page loaded again", async ({ page, hub }) => {
  const script = readFileSync(new URL("../apps/apple/page.js", import.meta.url), "utf8");
  // It keeps the messages of page.js for Page.swift.
  await page.addInitScript(`
    var tuttiPermission = "granted";
    document.hasFocus = () => false;
    window.sent = [];
    window.webkit = { messageHandlers: { tutti: { postMessage: (m) => window.sent.push(m) } } };
    ${script}`);
  await change(hub, { buttons: ["BANNER_BUTTON_ARCHIVE", "BANNER_BUTTON_READ"] });
  const shown = (): Promise<Json[]> =>
    page.evaluate(() => (window as Json).sent.filter((m: Json) => m.kind === "notify"));
  const start = async () => {
    await page.reload();
    await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  };
  const bob = `personId/${(await chat(hub, "Bob Chen")).personId}`;
  const emma = `personId/${(await chat(hub, "Emma Rossi")).personId}`;
  await start();
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "are you there?" });
  await expect.poll(async () => (await shown()).length).toBe(1);
  await hub.call("Receive", { network: "email", fromAddress: "emma@example.com", body: "and the invoice?" });
  await expect.poll(async () => (await shown()).length).toBe(2);
  const first = await shown();
  expect(first.map((m) => m.target)).toEqual([bob, emma]);
  expect(first[0].actions).toEqual([
    { id: "archive", title: "Archive" },
    { id: "read", title: "Mark as read" },
  ]);
  expect(first[0].id).not.toBe(first[1].id);

  // A new version of the page, or Command+R. macOS still shows the two.
  await start();
  await hub.call("Receive", { network: "email", fromAddress: "emma@example.com", body: "one more" });
  await expect.poll(async () => (await shown()).length).toBe(1);
  // The new one takes the place of the one of its chat only.
  expect((await shown())[0].id).toBe(first[1].id);
  // main.swift gives the name, the button, and the target that macOS kept.
  expect((await chat(hub, "Bob Chen")).unread).toBeGreaterThan(0);
  await page.evaluate(([id, to]) => (window as Json).tuttiClicked(id, "read", to), [first[0].id, bob]);
  await expect.poll(async () => (await chat(hub, "Bob Chen")).unread ?? 0).toBe(0);
  await page.evaluate(([id, to]) => (window as Json).tuttiClicked(id, "", to), [first[1].id, emma]);
  await expect(page.getByRole("heading", { name: "Emma Rossi" })).toBeVisible();
});

test("the user tests and removes a different device", async ({ page, hub }, info) => {
  const service = await pushService();
  const { endpoint, p256dh, auth } = service.subscription;
  const other = await page.context().browser()?.newContext();
  const ask = async (method: string, data: object) => {
    const res = await other?.request.post(`${hub.url}/tutti.v1.${method}`, {
      data,
      headers: { "User-Agent": "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0" },
    });
    return res?.json();
  };
  const base64 = (bytes: number[]) => Buffer.from(bytes).toString("base64");
  const save = (asked: boolean) =>
    ask("TuttiService/SavePush", { endpoint, key: base64(p256dh), auth: base64(auth), asked });
  await ask("UserService/LogIn", user);
  await save(false);
  await openSettings(page, "Notifications");
  const remove = button(page, "Remove Firefox on Linux");
  await expect(page.getByText(/^Last seen today, \d?\d:\d\d/)).toBeVisible();
  await page.screenshot({ path: info.outputPath("devices.png"), fullPage: true });
  await button(page, "Test Firefox on Linux").click();
  await expect(page.getByText("Test sent. Did you see it?")).toBeVisible();
  expect(JSON.parse(service.texts[0] ?? "")).toMatchObject({ title: "Tutti", test: true });
  service.stop();
  await button(page, "Test Firefox on Linux").click();
  await expect(page.getByText("the service of this device did not take the test")).toBeVisible();
  await remove.click();
  await expect(remove).toHaveCount(0);
  // Its next start does not bring it back, but its user can.
  expect(await save(false)).toEqual({ removed: true });
  expect(await save(true)).toEqual({});
  await other?.close();
});

test("a notification arrives while Tutti is closed, and opens its chat", async ({ page, context, hub }) => {
  const service = await pushService();
  // The browser of a test has no push service, and no notifications without a screen.
  await context.addInitScript((s) => {
    const w = window as Json;
    if (typeof PushManager === "undefined") return;
    Object.defineProperty(Notification, "permission", { get: () => "granted" });
    let now: Json = null;
    // The test can make the start of the next page wait.
    let hold = sessionStorage.getItem("hold-push") !== null;
    sessionStorage.removeItem("hold-push");
    PushManager.prototype.getSubscription = async () => {
      if (hold) {
        hold = false;
        await new Promise((free) => {
          w.freePush = free;
        });
      }
      return now;
    };
    PushManager.prototype.subscribe = async (options?: Json) => {
      if (w.noPush) throw new Error("no push service");
      now = {
        endpoint: s.endpoint,
        options: { applicationServerKey: options.applicationServerKey.buffer },
        getKey: (name: string) => new Uint8Array(name === "auth" ? s.auth : s.p256dh).buffer,
        unsubscribe: async () => {
          now = null;
          return true;
        },
      };
      return now;
    };
  }, service.subscription);
  await page.reload();
  await openSettings(page, "Notifications");
  const add = button(page, "Add this device");
  const here = page.getByText("You are here");
  const remove = page.getByRole("button", { name: /^Remove / });
  await expect(here).toBeVisible();
  const write = (body: string) => hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });

  // The start of the page waits for the browser. The user removes the device
  // while this start still waits: it goes at once, and the start does not bring
  // it back.
  await page.evaluate(() => sessionStorage.setItem("hold-push", "1"));
  await page.reload();
  await page.waitForFunction(() => !!(window as Json).freePush);
  await openSettings(page, "Notifications");
  await expect(here).toBeVisible();
  let saves = 0;
  const count = (r: { url: () => string }) => {
    if (r.url().endsWith("/SavePush")) saves++;
  };
  page.on("request", count);
  const removed = page.waitForResponse(/RemovePush/);
  await remove.click();
  await removed;
  await expect(add).toBeVisible();
  await page.evaluate(() => (window as Json).freePush());
  await write("nobody hears this");
  await page.waitForTimeout(300); // Longer than a start that is free again.
  expect(saves).toBe(0);
  page.off("request", count);
  await page.reload();
  await openSettings(page, "Notifications");
  await expect(add).toBeVisible();
  await page.evaluate(() => {
    (window as Json).noPush = true;
  });
  await add.click();
  await expect(page.getByText("no push service")).toBeVisible();
  await page.evaluate(() => {
    (window as Json).noPush = false;
  });
  await add.click();
  await expect(here).toBeVisible();

  await page.getByRole("button", { name: /^Test / }).click();
  await expect(page.getByText("Test sent. Did you see it?")).toBeVisible();
  expect(JSON.parse(service.texts.splice(0)[0] ?? "")).toMatchObject({ title: "Tutti", test: true });

  await change(hub, { buttons: ["BANNER_BUTTON_READ"] });
  await write("are you there?");
  await expect.poll(() => service.texts.length).toBe(1);
  const { personId } = await chat(hub, "Bob Chen");
  const news = JSON.parse(service.texts[0] ?? "");
  expect(news).toMatchObject({
    title: "Bob Chen",
    body: "are you there?",
    target: `personId/${personId}`,
    silent: false,
    actions: [{ action: "read", title: "Mark as read" }],
  });
  service.stop();

  // The service worker shows it, and a click opens the chat in a new page.
  const text = await (await page.request.get(new URL("/notify.js", page.url()).href)).text();
  const other = await context.newPage();
  await other.goto(new URL("/icon-192.png", page.url()).href);
  const run = (action: string) =>
    other.evaluate(
      async ({ text, news, action }) => {
        const on: Record<string, (e: Json) => void> = {};
        const shown: Json[] = [];
        const opened: string[] = [];
        const self = {
          navigator: { userAgent: "Chrome" },
          location,
          addEventListener: (name: string, f: (e: Json) => void) => {
            on[name] = f;
          },
          clients: { matchAll: async () => [], openWindow: async (to: string) => opened.push(to) },
          registration: {
            getNotifications: async ({ tag }: Json) => shown.filter((n) => n.tag === tag).slice(-1),
            showNotification: async (title: string, options: Json) => shown.push({ title, ...options }),
          },
        };
        new Function("self", text)(self);
        const send = async (name: string, e: Json) => {
          let done: Promise<unknown> | undefined;
          on[name]?.({ ...e, waitUntil: (p: Promise<unknown>) => (done = p) });
          await done;
        };
        await send("push", { data: { json: () => news } });
        await send("push", { data: { json: () => news } }); // The open page showed it before.
        await send("notificationclick", { action, notification: { ...shown[0], close: () => undefined } });
        return { shown, opened };
      },
      { text, news, action },
    );
  const { shown, opened } = await run("");
  expect(shown).toMatchObject([
    { title: "Bob Chen", body: "are you there?", silent: false, renotify: true },
    { title: "Bob Chen", silent: true, renotify: false },
  ]);
  await other.goto(new URL(opened[0] ?? "", page.url()).href);
  await expect(other.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  expect(new URL(other.url()).search).toBe("");

  await write("one more");
  await expect.poll(async () => (await chat(hub, "Bob Chen")).unread ?? 0).toBeGreaterThan(0);
  await other.goto(new URL("/icon-192.png", page.url()).href);
  await other.goto(new URL((await run("read")).opened[0] ?? "", page.url()).href);
  await expect.poll(async () => (await chat(hub, "Bob Chen")).unread ?? 0).toBe(0);
  await other.goto(new URL("/?chat=activity", page.url()).href);
  await expect(other.getByRole("list", { name: "Activity" })).toBeVisible();
});

test("a browser that shows no banner from a page keeps its connection", async ({ page, hub }) => {
  await page.addInitScript(() => {
    document.hasFocus = () => false;
    const shown: unknown[] = [];
    // As Chrome on a phone: only the service worker can show a notification.
    class Banner {
      static permission = "granted";
      constructor() {
        throw new TypeError("Illegal constructor");
      }
    }
    // Each connection to the events of the hub.
    const streams: string[] = [];
    const real = window.fetch;
    window.fetch = (to, init) => {
      if (String(to instanceof Request ? to.url : to).endsWith("/Subscribe")) streams.push("");
      return real(to, init);
    };
    Object.assign(window, { shown, streams, Notification: Banner });
    ServiceWorkerRegistration.prototype.showNotification = async (title, options) => {
      shown.push({ title, ...options });
    };
  });
  await page.reload();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "are you there?" });
  await expect.poll(() => page.evaluate(() => (window as Json).shown)).toMatchObject([{ title: "Bob Chen" }]);
  await page.waitForTimeout(1500); // A lost connection starts again after one second.
  expect(await page.evaluate(() => (window as Json).streams.length)).toBe(1);
});

/** Does what Page.swift and App.swift do on an iPhone. */
const useIPhone = async (page: Page, answer: object) => {
  const script = readFileSync(new URL("../apps/apple/page.js", import.meta.url), "utf8");
  await page.addInitScript(`
    var tuttiPermission = "granted";
    window.tuttiIsPhone = true;
    window.sent = [];
    window.webkit = { messageHandlers: { tutti: { postMessage: (m) => {
      window.sent.push(m.kind);
      if (m.kind === "push") setTimeout(() => tuttiPushed(${JSON.stringify(JSON.stringify(answer))}));
    } } } };
    ${script}`);
  await page.reload();
};

test.describe("with a key of Apple", () => {
  test.use({ withApple: true });

  test("the iPhone app gets the notifications while it is closed", async ({ page, hub, apple }) => {
    const keys = pushKeys();
    const id = "0a".repeat(32);
    await useIPhone(page, { id, key: keys.key.toString("base64"), auth: keys.auth.toString("base64") });
    await openSettings(page, "Notifications");
    await expect(page.getByText("You are here")).toBeVisible();
    await expect(page.getByText("The notifications go through Apple. It cannot read them.")).toBeVisible();
    const write = (body: string) =>
      hub.call("Receive", { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen", body });
    await write("are you there?");
    await expect.poll(() => apple?.messages.length).toBe(1);
    expect(apple?.messages[0]?.device).toBe(id);
    const text = JSON.parse(keys.read(Buffer.from(apple?.messages[0]?.text ?? "", "base64")));
    expect(text).toMatchObject({ title: "Bob Chen", body: "are you there?", silent: false });

    await page.getByRole("button", { name: /^Remove / }).click();
    await expect(button(page, "Add this device")).toBeVisible();
    expect(await page.evaluate(() => (window as Json).sent)).toContain("pushStop");
    await write("nobody hears this");
    await expect(button(page, "Add this device")).toBeVisible();
    expect(apple?.messages).toHaveLength(1);
  });
});

test("the iPhone app tells that the server has no key of Apple", async ({ page }) => {
  await useIPhone(page, { error: "unused" });
  await openSettings(page, "Notifications");
  await expect(page.getByText("This server has no key of Apple")).toBeVisible();
  await expect(button(page, "Add this device")).toHaveCount(0);
});

test("a phone shows only the options that a phone needs", async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openSettings(page, "Notifications");
  await expect(page.getByText("Quiet hours", { exact: true })).toBeVisible();
  for (const name of ["Bundles", "Activity", "Words that always tell you", "Look and sound"])
    await expect(page.getByText(name, { exact: true })).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("notifications-phone.png"), fullPage: true });
});

test("the Focus of an iPhone opens its space", async ({ page, hub }) => {
  await useIPhone(page, {});
  await openSettings(page, "Spaces");
  for (const name of ["Work", "Private"]) {
    await button(page, "Add a space").click();
    await expect(button(page, name).first()).toBeVisible();
  }
  const { spaces } = await hub.call("ListSpaces");
  const hours = { weekdays: [1], startMinute: 540, endMinute: 1080 };
  await hub.call("SaveSpace", { space: { ...spaces[0], hours } });
  await page.reload();
  await openSettings(page, "Spaces");
  const follow = page.getByRole("switch", { name: "Follow the Focus of this device" });
  await expect(follow).toHaveAttribute("aria-checked", "false");
  await expect(page.getByText("Work Focus opens Work")).toBeVisible();
  await follow.click();
  await expect(page.getByText("In the iPhone settings, add Tutti to the filters of a Focus")).toBeVisible();
  const focus = (name: string) => page.evaluate((n) => (window as Json).tuttiFocus(n), name);
  const title = (name: string) => button(page, `Space: ${name}. Change`);
  await button(page, "Chats").click();
  const before = await page.getByRole("button", { name: /^Space: / }).getAttribute("aria-label");
  await focus("Private");
  await expect(title("Private")).toBeVisible();
  await focus("work");
  await expect(title("Work")).toBeVisible();
  await focus("");
  await expect(button(page, before ?? "")).toBeVisible();
});

test("a browser has no Focus to follow", async ({ page }) => {
  await openSettings(page, "Spaces");
  await button(page, "Add a space").click();
  await expect(button(page, "Work").first()).toBeVisible();
  await expect(page.getByText("Follow the Focus of this device")).toHaveCount(0);
});
