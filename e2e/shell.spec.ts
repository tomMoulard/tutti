import type { Page } from "@playwright/test";
import {
  button,
  expect,
  type Hub,
  type Json,
  messages,
  nextMessage,
  openActions,
  openHidden,
  openSettings,
  stopLinks,
  test,
  user,
} from "./hub.ts";
import { pushKeys } from "./push.ts";

type Calls = { name: string; args: unknown[] }[];
type WithPush = { answer: object; tuttiPush: (a: object) => void; TuttiShell: object };

/**
 * Does what the Android app does, and keeps each call. An app with Firebase
 * has push, which is its answer to the page. Some targets can wait at the start.
 */
async function useShell(page: Page, waits: string[] = [], push?: object) {
  await page.addInitScript(
    ({ waits, push }) => {
      const calls: Calls = [];
      let next = waits.shift() ?? "";
      let state = "default";
      const keep =
        (name: string) =>
        (...args: unknown[]) => {
          calls.push({ name, args });
          return 7;
        };
      Object.assign(globalThis, {
        calls,
        touch: (to: string) => {
          next = to;
          (globalThis as unknown as { tuttiOpen: () => void }).tuttiOpen();
        },
        TuttiShell: {
          looks: () => false,
          notifyState: () => state,
          askToNotify: () => {
            state = "granted";
            (globalThis as unknown as { tuttiPermission: () => void }).tuttiPermission();
          },
          takeTarget: () => {
            const t = next;
            next = waits.shift() ?? "";
            return t;
          },
          ...Object.fromEntries(
            ["notify", "saveStart", "savePart", "saveEnd", "colors"].map((n) => [n, keep(n)]),
          ),
        },
      });
      if (!push) return;
      const g = globalThis as unknown as WithPush;
      g.answer = push;
      state = "granted";
      Object.assign(g.TuttiShell, {
        notifyWith: () => undefined,
        pushStart: () => {
          calls.push({ name: "pushStart", args: [] });
          setTimeout(() => g.tuttiPush(g.answer));
        },
        pushStop: () => calls.push({ name: "pushStop", args: [] }),
      });
    },
    { waits, push },
  );
  await page.reload();
}

test("the app opens its settings when it cannot see where the user is", async ({ page }) => {
  await useShell(page);
  await page.addInitScript(() => {
    const g = globalThis as unknown as { calls: Calls; TuttiShell: Record<string, unknown> };
    g.TuttiShell.openSettings = () => g.calls.push({ name: "openSettings", args: [] });
  });
  await page.reload();
  await open(page, "Bob Chen");
  await expect(nextMessage(page)).toBeVisible();
  await page.keyboard.press("Alt+Shift+g");
  await expect(page.getByRole("status")).toContainText("Allow it in the phone settings");
  await button(page, "Open settings").click();
  expect(await calls(page, "openSettings")).toEqual([[]]);
});

const open = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) }).click();

const calls = (page: Page, name: string) =>
  page.evaluate(
    (n) => (globalThis as unknown as { calls: Calls }).calls.filter((c) => c.name === n).map((c) => c.args),
    name,
  );
const back = (page: Page) =>
  page.evaluate(() => (globalThis as unknown as { tuttiBack: () => boolean }).tuttiBack());

test("the back button of the phone closes one thing at a time", async ({ page }) => {
  await page.setViewportSize({ width: 412, height: 860 });
  await useShell(page);
  const list = page.getByRole("list", { name: "Chats" });
  await expect(list).toBeVisible();
  expect(await back(page)).toBe(false);

  await open(page, "Bob Chen");
  await expect(messages(page)).toBeVisible();
  await nextMessage(page).click();
  await expect(page.getByRole("menu")).toBeVisible();
  expect(await back(page)).toBe(true);
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(messages(page)).toBeVisible();
  expect(await back(page)).toBe(true);
  await expect(list).toBeVisible();

  await button(page, "Settings").click();
  await page.getByRole("button", { name: /^Notifications/ }).click();
  await expect(page.getByText("Android stops Tutti")).toBeVisible();
  await button(page, "Permit notifications").click();
  await expect(button(page, "Permit notifications")).toHaveCount(0);
  expect(await back(page)).toBe(true);
  await expect(page.getByText("Android stops Tutti")).toHaveCount(0);
  expect(await back(page)).toBe(true);
  await expect(list).toBeVisible();
  expect(await back(page)).toBe(false);
});

test("the back button of the phone closes a page inside a chat before the chat", async ({ page }) => {
  await page.setViewportSize({ width: 412, height: 860 });
  await useShell(page);
  const list = page.getByRole("list", { name: "Chats" });
  const thread = page.getByRole("region", { name: "Thread" });
  await open(page, "Carol Diaz");
  const mockups = messages(page).getByRole("article").filter({ hasText: "I pushed the new mockups" });
  await expect(mockups).toBeVisible();

  // The page of the person is in the place of the chat.
  await page.getByRole("link", { name: "Carol Diaz" }).click();
  await expect(messages(page)).toHaveCount(0);
  expect(await back(page)).toBe(true);
  await expect(mockups).toBeVisible();

  // A selection started after the chat came back, so it is the newest thing.
  await openActions(mockups);
  await button(page, "Select").click();
  const bar = page.getByRole("region", { name: "Selection" });
  await expect(bar).toBeVisible();
  expect(await back(page)).toBe(true);
  await expect(bar).toHaveCount(0);
  await expect(mockups).toBeVisible();

  // A thread is in the place of the chat too.
  await (await openActions(mockups)).getByRole("button", { name: "Reply in a thread" }).click();
  await expect(thread).toBeVisible();
  expect(await back(page)).toBe(true);
  await expect(thread).toHaveCount(0);
  await expect(mockups).toBeVisible();

  expect(await back(page)).toBe(true);
  await expect(list).toBeVisible();
  expect(await back(page)).toBe(false);
});

test("the buttons of notifications that started the phone app wait for the chats", async ({ page, hub }) => {
  const person = async (name: string) =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === name);
  const bob = (await person("Bob Chen")).personId;
  const dan = (await person("Dan Okafor")).personId;
  // Android stopped the app, and the user pressed two buttons. The page asks
  // for them at its start, before it has the chats.
  await useShell(page, [`personId/${bob}#archive`, `personId/${dan}#archive`]);
  await expect.poll(async () => (await person("Bob Chen")).flags?.archived).toBe(true);
  await expect.poll(async () => (await person("Dan Okafor")).flags?.archived).toBe(true);
});

test("a late press on the phone reads what its notification told, and nothing newer", async ({
  page,
  hub,
}) => {
  const bob = async () =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === "Bob Chen");
  const write = (body: string) => hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, notifications: { buttons: ["BANNER_BUTTON_READ"] } },
  });
  await useShell(page);
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await page.evaluate(() => {
    const g = globalThis as unknown as { calls: Calls; TuttiShell: Record<string, unknown> };
    g.TuttiShell.notifyState = () => "granted";
    g.TuttiShell.notifyWith = (...args: unknown[]) => g.calls.push({ name: "notifyWith", args });
  });
  // The options can arrive after the first message. The press is on the
  // notification of the last message, because a later one stays unread.
  let press = "";
  let count = 0;
  await expect(async () => {
    const text = `the user sees ${++count}`;
    await write(text);
    await expect(async () => {
      const shown = (await calls(page, "notifyWith")).find(([, body]) => body === text);
      const [, , target, options] = shown ?? [];
      press = `${target}#${JSON.parse(String(options)).buttons[0].id}`;
    }).toPass({ timeout: 1000 });
  }).toPass();
  // Android stops the app, and Bob continues.
  await page.goto("about:blank");
  for (const body of ["one", "two", "three"]) await write(body);
  await expect.poll(async () => (await bob()).unread).toBeGreaterThan(3);
  await page.goto(hub.url);
  await useShell(page, [press]);
  await expect.poll(async () => (await bob()).unread).toBe(3);
});

test("a press on the phone waits for the hub, and changes no other option of the chat", async ({
  page,
  hub,
}) => {
  const chat = async (name: string) =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === name);
  const bob = (await chat("Bob Chen")).personId;
  const dan = (await chat("Dan Okafor")).personId;
  await expect(page.getByRole("button", { name: /^Bob Chen/ })).toBeVisible();
  // The hub is away. The page opens with the chats of the device.
  const away = "**/tutti.v1.TuttiService/*";
  await page.route(away, (r) => r.abort());
  await useShell(page, [`personId/${bob}#archive`, `personId/${dan}#archive`]);
  await expect(page.getByRole("button", { name: /^Bob Chen/ })).toBeVisible();
  // The user changes the chats on the computer, and the phone does not know it.
  await hub.call("SetChatFlags", { personId: bob, flags: { muted: true } });
  await hub.call("SetChatFlags", { personId: dan, flags: { archived: true, pinned: true } });
  // The page loads again before the hub is back: the press is still there.
  await page.reload();
  await expect(page.getByRole("button", { name: /^Bob Chen/ })).toBeVisible();
  await page.unroute(away);
  await expect.poll(async () => (await chat("Bob Chen")).flags).toEqual({ archived: true, muted: true });
  await expect(page.getByRole("button", { name: "Undo the gesture" })).toBeVisible();
  expect((await chat("Dan Okafor")).flags).toEqual({ archived: true, pinned: true });
});

test("the buttons of notifications wait behind the lock", async ({ page, hub }) => {
  const chat = async (name: string) =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === name);
  const bob = (await chat("Bob Chen")).personId;
  const dan = (await chat("Dan Okafor")).personId;
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, lockMinutes: 5 } });
  await hub.call("SetPassphrase", { new: "open sesame" });
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage)) if (k.endsWith("last-touch")) localStorage.setItem(k, "1");
  });
  await useShell(page, [`personId/${bob}#archive`, `personId/${dan}#archive`]);
  await expect(page.getByRole("region", { name: "Lock", exact: true })).toBeVisible();
  expect((await chat("Bob Chen")).flags?.archived ?? false).toBe(false);
  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await button(page, "Unlock").click();
  await expect.poll(async () => (await chat("Bob Chen")).flags?.archived).toBe(true);
  await expect.poll(async () => (await chat("Dan Okafor")).flags?.archived).toBe(true);
});

test("the phone app shows the notifications and saves the files", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const bob = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  await useShell(page, [`personId/${bob}`]);
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  expect((await calls(page, "colors"))[0]).toEqual([expect.stringMatching(/^#[0-9a-f]{6}$/i), false]);

  await page.evaluate(() => {
    (globalThis as unknown as { TuttiShell: { notifyState: () => string } }).TuttiShell.notifyState = () =>
      "granted";
  });
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000001", body: "hello" });
  await expect.poll(async () => (await calls(page, "notify")).length).toBe(1);
  const [[, body, target]] = await calls(page, "notify");
  expect(body).toContain("hello");
  await page.evaluate(
    (to) => (globalThis as unknown as { touch: (t: string) => void }).touch(to),
    String(target),
  );
  await expect(messages(page)).toContainText("hello");

  // A newer app also gets the options, and Do Not Disturb stops the sound.
  await page.evaluate(() => {
    const g = globalThis as unknown as { calls: Calls; TuttiShell: Record<string, unknown> };
    g.TuttiShell.isQuiet = () => true;
    g.TuttiShell.notifyWith = (...args: unknown[]) => g.calls.push({ name: "notifyWith", args });
  });
  const { settings } = await hub.call("GetSettings");
  const notifications = {
    ways: { person: { banner: false, sound: true, phone: true, watch: false } },
    buttons: ["BANNER_BUTTON_DRAFT", "BANNER_BUTTON_READ"],
    showWhenLocked: true,
  };
  await hub.call("UpdateSettings", { settings: { ...settings, notifications } });
  await expect(async () => {
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000001", body: "again" });
    const last = (await calls(page, "notifyWith")).at(-1);
    expect(last?.[2]).toBe(target);
    expect(JSON.parse(String(last?.[3]))).toEqual({
      id: expect.stringMatching(/./),
      silent: false,
      local: true,
      public: true,
      buttons: [
        { id: "draft", label: "Draft a reply", opens: true },
        { id: expect.stringMatching(/^read@\d{13}$/), label: "Mark as read", opens: false },
      ],
    });
  }).toPass();

  await openSettings(page, "Privacy and data");
  await button(page, "Export everything").click();
  await expect.poll(async () => (await calls(page, "saveEnd")).length).toBe(1);
  expect(await calls(page, "saveStart")).toEqual([
    [expect.stringMatching(/^tutti-.*\.zip$/), "application/zip"],
  ]);
  const [[id, data]] = await calls(page, "savePart");
  expect(id).toBe(7);
  expect(Buffer.from(String(data), "base64").subarray(0, 2).toString()).toBe("PK");
});

test("new photos go to the photos of the phone, one time", async ({ page, hub }) => {
  test.slow(); // The page opens many times.
  const photo = (name: string) =>
    hub.call("Receive", {
      network: "telegram",
      fromAddress: "@dan",
      body: name,
      files: [{ name, mediaType: "image/png", data: Buffer.from(name).toString("base64") }],
    });
  const settings = async (values: object) => {
    const now = (await hub.call("GetSettings")).settings;
    await hub.call("UpdateSettings", { settings: { ...now, ...values } });
  };
  const listed = async () => (await hub.call("ListCameraRoll")).photos?.map((p: { name: string }) => p.name);
  /** The app with the photos. The phone can refuse a photo. */
  const start = async (refuses = false) => {
    await page.addInitScript((no) => {
      const g = globalThis as unknown as { calls: Calls; TuttiShell: Record<string, unknown> };
      g.TuttiShell.photoStart = (...args: unknown[]) => {
        g.calls.push({ name: "photoStart", args });
        return 8;
      };
      g.TuttiShell.saveEnd = (...args: unknown[]) => {
        g.calls.push({ name: "saveEnd", args });
        return !no;
      };
    }, refuses);
    await page.reload();
    await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  };
  /** The names without the part that makes each one different. */
  const saved = async () =>
    (await calls(page, "photoStart")).map(([name]) => String(name).replace(/ [0-9a-f]{12}\./, "."));

  // An app from before this method saves nothing, and the settings say why.
  await useShell(page);
  await openSettings(page, "Chats and messages");
  const row = page.getByRole("group", { name: "Save photos to the camera roll" });
  await expect(row).toContainText("Install the new phone app first. Each chat can differ.");
  await settings({ cameraRoll: true });
  await photo("before.png");
  await expect.poll(listed).toContain("before.png");
  await page.setViewportSize({ width: 1280, height: 900 });

  // At the first start, all the photos are old.
  await start();
  await openSettings(page, "Chats and messages");
  await expect(row).toContainText("Each chat can differ.");
  const known = () =>
    page.evaluate(() =>
      Object.keys(JSON.parse(localStorage["tutti-camera-roll"] ?? "{}")).filter((id) => id !== "start"),
    );
  await expect.poll(async () => (await known()).length).toBe((await listed()).length);
  await photo("kitchen.png");
  await expect.poll(saved).toEqual(["kitchen.png"]);
  await expect.poll(async () => (await calls(page, "saveEnd")).length).toBe(1);
  expect(await calls(page, "photoStart")).toEqual([
    [expect.stringMatching(/^kitchen [0-9a-f]{12}\.png$/), "image/png"],
  ]);
  const [[id, data]] = await calls(page, "savePart");
  expect([id, Buffer.from(String(data), "base64").toString()]).toEqual([8, "kitchen.png"]);

  // The page of the person keeps the next photos in Tutti.
  await button(page, "Chats").click();
  await open(page, "Dan Okafor");
  await page.getByRole("link", { name: "Dan Okafor" }).click();
  const own = page.getByRole("switch", { name: "Save photos to your camera roll" });
  await expect(own).toHaveAttribute("aria-checked", "true");
  await own.click();
  await expect(own).toHaveAttribute("aria-checked", "false");
  await expect(page.getByText("Off: they stay in Tutti")).toBeVisible();
  await photo("private.png");
  await expect.poll(async () => (await listed()).at(-1)).toBe("private.png");
  await expect.poll(async () => (await known()).length).toBe((await listed()).length);
  expect(await saved()).toEqual(["kitchen.png"]);
  await button(page, "Back").click();

  // The options of the chat have the same choice.
  await page.keyboard.press("Alt+o");
  const sheet = page.getByRole("dialog", { name: "Chat options" });
  await expect(sheet.getByRole("button", { name: "Do not save" })).toHaveAttribute("aria-pressed", "true");
  await expect(sheet).toContainText(
    "Do not save: the photos of Dan stay in Tutti. You can still save one by hand.",
  );
  await sheet.getByRole("button", { name: "Save", exact: true }).click();
  await expect(sheet).toContainText("Save: the Android app saves each new photo on the phone.");
  const options = async () =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === "Dan Okafor").options;
  await expect.poll(options).toMatchObject({ cameraRoll: true });
  await sheet
    .getByRole("group", { name: "Photos in your camera roll" })
    .getByRole("button", { name: "Default", exact: true })
    .click();
  await expect(sheet.getByRole("group", { name: "Photos in your camera roll" })).toContainText(
    "Default: as in the settings.",
  );

  // Many networks give one name to all the photos, and a phone takes it a few times only.
  await start();
  await photo("picture.png");
  await photo("picture.png");
  await expect.poll(saved).toEqual(["picture.png", "picture.png"]);
  expect(new Set((await calls(page, "photoStart")).map(([name]) => name)).size).toBe(2);

  // Without a connection, all the photos wait, and the next list brings them.
  const asked: string[] = [];
  await page.route("**/files/*", (route) => {
    asked.push(route.request().url());
    return route.abort();
  });
  await photo("tunnel.png");
  await expect.poll(() => asked.length).toBeGreaterThan(0);
  await photo("bridge.png");
  await expect.poll(async () => (await listed()).at(-1)).toBe("bridge.png");
  expect(await saved()).toHaveLength(2);
  await page.unroute("**/files/*");
  await photo("station.png");
  await expect
    .poll(async () => (await saved()).slice(2))
    .toEqual(["tunnel.png", "bridge.png", "station.png"]);

  // A photo that the phone refuses waits, and the other ones continue.
  await start(true);
  expect(await saved()).toEqual([]);
  await photo("full.png");
  await expect.poll(saved).toEqual(["full.png"]);
  await photo("later.png");
  await expect.poll(saved).toEqual(["full.png", "later.png"]);
  await page.evaluate(() => {
    const g = globalThis as unknown as { TuttiShell: { saveEnd: () => boolean } };
    g.TuttiShell.saveEnd = () => true;
    const now = Date.now;
    Date.now = () => now() + 11 * 60_000;
  });
  await photo("after.png");
  await expect.poll(async () => (await saved()).slice(2)).toEqual(["full.png", "later.png", "after.png"]);
  await start();
  await photo("last.png");
  await expect.poll(saved).toEqual(["last.png"]);

  // A photo from before the first start is old, also when the phone sees it later.
  await photo("secret.png");
  await expect.poll(saved).toEqual(["last.png", "secret.png"]);
  await page.evaluate(() => {
    localStorage["tutti-camera-roll"] = JSON.stringify({ start: Date.now() });
  });
  await start();
  await expect.poll(async () => (await known()).length).toBe((await listed()).length);
  expect(await saved()).toEqual([]);

  // An older version forgot its photos after 8 days, and also its first start.
  // The phone has these photos.
  await page.evaluate(() => {
    localStorage["tutti-camera-roll"] = "{}";
  });
  let age = 20;
  await page.route("**/ListCameraRoll", async (r) => {
    const { photos } = await (await r.fetch()).json();
    const receivedAt = new Date(Date.now() - age * 24 * 3600_000).toISOString();
    await r.fulfill({ json: { photos: photos.map((p: object) => ({ ...p, save: true, receivedAt })) } });
  });
  await start();
  await expect.poll(async () => (await known()).length).toBe((await listed()).length);
  expect(await saved()).toEqual([]);
  age = 5;
  await photo("waits.png");
  await expect.poll(saved).toEqual(["waits.png"]);
});

test("a new version of the web app opens without a click, but not while the user writes", async ({
  page,
}) => {
  const comesBack = () => page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await open(page, "Bob Chen");
  await page.evaluate(() => Object.assign(globalThis, { old: true }));
  const isOld = () => page.evaluate(() => "old" in globalThis);
  await comesBack();
  const field = page.getByLabel("Message", { exact: true });
  await field.fill("wait");
  // The hub now has a page with a different script.
  await page.route("**/", async (r) => {
    const answer = await r.fetch();
    const body = (await answer.text()).replace("</body>", '<script src="/new.js"></script></body>');
    await r.fulfill({ response: answer, body });
  });
  const looked = page.waitForResponse((r) => new URL(r.url()).pathname === "/");
  await comesBack();
  expect((await looked).headers()["cache-control"]).toBe("no-cache");
  await page.waitForTimeout(500);
  expect(await isOld()).toBe(true);
  await field.fill("");
  await expect.poll(isOld, { timeout: 8000 }).toBe(false);
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
});

test("the settings show the version, and load the latest one", async ({ page, hub }, info) => {
  await openSettings(page, "Version");
  await expect(page.getByText(/^Tutti 0\.1\.\d+$/)).toBeVisible();
  await expect(page.getByText("Loaded today", { exact: true })).toBeVisible();
  const status = page.getByRole("status").filter({ hasText: "version" });
  await expect(status).toContainText("This is the newest version");
  await expect(page.getByRole("group", { name: "Checked for a new version" })).toContainText(
    /Today at \d?\d:\d\d/,
  );
  await expect(page.getByRole("button", { name: "Version" })).toHaveText(/^Version0\.1\.\d+$/);

  await page.route("**/", (r) => r.abort());
  await button(page, "Check now").click();
  await expect(page.getByText("Tutti does not answer.")).toBeVisible();
  await page.unroute("**/");

  // The hub now has a page with a different script and a different version. The
  // service worker also gets it.
  await page.context().route("**/", async (r) => {
    const answer = await r.fetch();
    const body = (await answer.text())
      .replace("</body>", '<script src="/new.js"></script></body>')
      .replace(/content="0\.1\.\d+"/, 'content="0.1.9999"')
      .replace('name="tutti-changes" content="', "$&fff1234567 a chat can sing &amp; dance\n");
    await r.fulfill({ response: answer, body });
  });
  await button(page, "Check now").click();
  await expect(page.getByRole("heading", { name: "Tutti 0.1.9999" })).toBeVisible();
  // Only the change that this device does not have.
  await expect(page.getByRole("list", { name: "New in 0.1.9999" }).getByRole("listitem")).toHaveText([
    /A chat can sing & dance$/,
  ]);
  await expect(page.getByRole("button", { name: "Version", exact: true })).toContainText(
    ", a newer one is ready",
  );
  await page.screenshot({ path: info.outputPath("version.png") });
  // The server has the new version, so this device needs only the page.
  const manual = { commands: "./update.sh", updates: { running: false } };
  await page.route("**/GetServer", (r) => r.fulfill({ json: manual }));
  await page.evaluate(() => dispatchEvent(new Event("online")));
  await button(page, "Networks").click();
  await button(page, "Version").first().click();
  await expect(page.getByRole("group", { name: "Commands for a new version" })).toContainText("./update.sh");
  // The commands are in the card of the new version.
  await expect(page.getByText("The update script is not running")).toBeVisible();
  // The test cannot look at a page that goes away, so the page writes what it shows.
  await page.evaluate(() => {
    const look = () => {
      const all = [...document.querySelectorAll('[role="status"]')].map((e) => e.textContent);
      if (all.includes("Tutti loads version 0.1.9999")) sessionStorage.setItem("loads", "shown");
    };
    new MutationObserver(look).observe(document.body, { childList: true, subtree: true });
  });
  await button(page, "Load version 0.1.9999").click();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  expect(await page.evaluate(() => sessionStorage.getItem("loads"))).toBe("shown");
  await openSettings(page, "Version");
  await expect(page.getByText("Tutti 0.1.9999", { exact: true })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("the version page tells how the server gets a new version", async ({ page, context }, info) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const copied = () => page.evaluate(() => navigator.clipboard.readText());
  const row = (name: string) => page.getByRole("group", { name, exact: true });
  await openSettings(page, "Version");
  await expect(row("Server started")).toContainText(/(Today|Yesterday) at \d?\d:\d\d/);
  // This hub runs without Docker.
  await expect(page.getByText("Docker image")).toHaveCount(0);
  await expect(page.getByText("Automatic updates")).toHaveCount(0);
  await expect(button(page, "Copy")).toHaveCount(0);

  const yesterday = new Date();
  yesterday.setDate(yesterday.getDate() - 1);
  yesterday.setHours(4, 0, 0, 0);
  const server = {
    startedAt: yesterday.toISOString(),
    image: "tutti:0.1.12",
    commands: "./update.sh",
    updates: { running: true, updatedAt: yesterday.toISOString(), version: "0.1.12" },
  };
  await page.route("**/GetServer", (r) => r.fulfill({ json: server }));
  const again = async () => {
    await page.reload();
    await openSettings(page, "Version");
  };
  await again();
  await expect(page.getByText("Docker image")).toBeVisible();
  await expect(page.getByText("tutti:0.1.12", { exact: true })).toBeVisible();
  await expect(page.getByText("Running. Looks for a new version every 5 minutes")).toBeVisible();
  await expect(page.getByText(/^Yesterday at 0?4:00.*, version 0\.1\.12$/)).toBeVisible();
  await expect(button(page, "Set it up")).toHaveCount(0);
  // The script gets each version, so there is nothing to do by hand.
  await expect(page.getByText("The update script is not running")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("server.png") });

  server.updates.running = false;
  await again();
  await expect(page.getByText("Not running", { exact: true })).toBeVisible();
  const byHand = row("Commands for a new version");
  await byHand.getByRole("button", { name: "Copy" }).click();
  await expect(byHand.getByRole("button", { name: "Copied" })).toBeVisible();
  await expect(byHand.getByRole("button", { name: "Copy", exact: true })).toBeVisible();
  expect(await copied()).toBe("./update.sh");
  // The steps are in the repository.
  const opened = await stopLinks(page);
  await openSettings(page, "Version");
  await button(page, "Set it up").click();
  expect(await opened()).toEqual([
    "https://github.com/tomMoulard/tutti/blob/main/deploy/README.md#a-new-version",
  ]);
  await page.setViewportSize({ width: 390, height: 1100 });
  await page.screenshot({ path: info.outputPath("server-phone.png") });
  // Only the administrator can start a command on the server.
  server.commands = "";
  await again();
  await expect(page.getByText("Not running", { exact: true })).toBeVisible();
  await expect(button(page, "Set it up")).toHaveCount(0);
  await expect(byHand).toHaveCount(0);
});

/** Signs as the secure chip of the phone does. */
async function usePhoneKey(page: Page) {
  await page.addInitScript(() => {
    const app = (globalThis as unknown as { TuttiShell?: Record<string, unknown> }).TuttiShell;
    if (!app) return;
    const text = (b: ArrayBuffer | Uint8Array) => btoa(String.fromCharCode(...new Uint8Array(b)));
    /** The signature of a browser is two numbers, and Android writes them in DER. */
    const der = (raw: Uint8Array) => {
      const n = (part: Uint8Array) => {
        const at = part.findIndex((x) => x !== 0);
        const short = [...part.slice(at)];
        const v = (short[0] ?? 0) > 127 ? [0, ...short] : short;
        return [2, v.length, ...v];
      };
      const all = [...n(raw.slice(0, 32)), ...n(raw.slice(32))];
      return new Uint8Array([48, all.length, ...all]);
    };
    const kind = { name: "ECDSA", namedCurve: "P-256" };
    const pairs = new Map<string, CryptoKeyPair>();
    app.sign = async (keys: string, words: string, create: boolean) => {
      const page = globalThis as unknown as { tuttiSigned: (a: object) => void; refuse?: boolean };
      // The new key exists before the question, as on the phone.
      if (create) pairs.set(keys, await crypto.subtle.generateKey(kind, true, ["sign", "verify"]));
      if (page.refuse) return page.tuttiSigned({ error: "The phone did not confirm that it is you." });
      const pair = keys.split(",").flatMap((k) => pairs.get(k) ?? [])[0];
      if (!pair) return page.tuttiSigned({ error: "This phone has no key for Tutti." });
      const how = { name: "ECDSA", hash: "SHA-256" };
      const raw = await crypto.subtle.sign(how, pair.privateKey, new TextEncoder().encode(words));
      page.tuttiSigned({
        publicKey: create ? text(await crypto.subtle.exportKey("spki", pair.publicKey)) : undefined,
        signature: text(der(new Uint8Array(raw))),
      });
    };
  });
  await page.reload();
}

test("a finger on the phone opens the hidden chats", async ({ page, hub }) => {
  await hub.call("SetPassphrase", { new: "open sesame" });
  await useShell(page);
  await openSettings(page, "Privacy and data");
  await openHidden(page, "open sesame");
  await expect(page.getByText("This version of the Android app cannot do this.")).toBeVisible();

  await usePhoneKey(page);
  await openSettings(page, "Privacy and data");
  await openHidden(page, "open sesame");
  await button(page, "Add a passkey").click();
  await page.getByLabel("Name of this device").fill("my phone");
  const refuse = (on: boolean) =>
    page.evaluate((x) => Object.assign(globalThis, { refuse: x }) && undefined, on);
  await refuse(true);
  await button(page, "Add").click();
  await expect(page.getByRole("alert")).toContainText("The phone did not confirm that it is you.");
  await refuse(false);
  await button(page, "Add").click();
  await expect(button(page, "Remove my phone")).toBeVisible();
  // A second try that stops leaves the first key.
  await button(page, "Add a passkey").click();
  await page.getByLabel("Name of this device").fill("again");
  await refuse(true);
  await button(page, "Add").click();
  await expect(page.getByRole("alert")).toBeVisible();
  await refuse(false);

  await button(page, "Chats").click();
  await button(page, "Lock now").click();
  await button(page, "Show hidden chats").click();
  await button(page, "Use your fingerprint").click();
  await expect(button(page, "Lock now")).toBeVisible();
});

type SharedFile = { name: string; type: string; data?: string; size?: number; error?: string };
type Share = { text: string; files: SharedFile[] };

/**
 * Shares as another app of the phone does. The simulated app keeps what was
 * shared until the page ends it, also when the page loads again, and gives a
 * file three bytes at a time.
 */
async function useSharing(page: Page, first?: Share) {
  await page.addInitScript((start) => {
    const g = globalThis as unknown as {
      calls: Calls;
      TuttiShell: Record<string, unknown>;
      tuttiShared?: () => void;
      tuttiSharedPart?: (part: object) => void;
      share: (what: Share) => void;
    };
    let id = 0;
    let now: Share | undefined;
    const bytes = (f?: SharedFile) => atob(f?.data ?? "");
    g.share = (what) => {
      id++;
      now = what;
      g.tuttiShared?.();
    };
    g.TuttiShell.shared = () =>
      now
        ? JSON.stringify({
            id,
            text: now.text,
            files: now.files.map((f) => ({
              name: f.name,
              type: f.type,
              size: f.size ?? bytes(f).length,
              error: f.error,
            })),
          })
        : "";
    g.TuttiShell.sharedPart = (of: number, file: number, at: number) => {
      const f = now?.files[file];
      const all = bytes(f);
      const answer =
        of !== id || f?.data === undefined
          ? { error: `The phone cannot read ${f?.name}.` }
          : { data: btoa(all.slice(at, at + 3)), last: at + 3 >= all.length };
      // The answer of the phone arrives later, from a different thread.
      setTimeout(() => g.tuttiSharedPart?.({ id: of, file, at, ...answer }), 0);
    };
    g.TuttiShell.sharedEnd = (of: number) => {
      g.calls.push({ name: "sharedEnd", args: [of] });
      if (of !== id) return;
      now = undefined;
      // The app is not the page, so it knows this after the page loaded again.
      sessionStorage.setItem("test-share-ended", "yes");
    };
    if (start && !sessionStorage.getItem("test-share-ended")) g.share(start);
  }, first);
  await page.reload();
}

const share = (page: Page, what: Share) =>
  page.evaluate((x) => (globalThis as unknown as { share: (what: Share) => void }).share(x), what);
const sendTo = (page: Page) => page.getByRole("dialog", { name: "Send to" });
const composer = (page: Page) => page.getByLabel("Message", { exact: true });

test("a photo and a text from another app go to the chat that the user selects, and wait for Send", async ({
  page,
  hub,
}, info) => {
  await page.setViewportSize({ width: 412, height: 860 });
  await useShell(page);
  await useSharing(page);
  const picture = Buffer.from("a picture of the garden").toString("base64");
  await share(page, {
    text: "Look at the garden",
    files: [
      { name: "garden.png", type: "image/png", data: picture },
      {
        name: "film.mp4",
        type: "video/mp4",
        size: 30 << 20,
        error: "film.mp4 is larger than 25 MB. Tutti cannot send it.",
      },
    ],
  });
  const sheet = sendTo(page);
  await expect(sheet).toContainText("garden.png, 23 B");
  await expect(sheet).toContainText("Look at the garden");
  await expect(sheet.getByRole("alert")).toHaveText("film.mp4 is larger than 25 MB. Tutti cannot send it.");
  await expect(sheet.getByRole("status")).toContainText("nothing leaves before you send it");
  await page.screenshot({ path: info.outputPath("share.png") });
  // A network without files cannot take the photo.
  await sheet.getByLabel("Find a person or a team").fill("bob");
  await expect(sheet).toContainText("SMS cannot carry files");
  await expect(sheet.getByRole("button", { name: "Bob Chen", exact: true })).toHaveCount(0);
  await sheet.getByLabel("Find a person or a team").fill("carol");
  await sheet.getByRole("button", { name: "Carol Diaz", exact: true }).click();

  await expect(sheet).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Carol Diaz" })).toBeVisible();
  await expect(composer(page)).toHaveValue("Look at the garden");
  const files = page.getByRole("list", { name: "Files" });
  await expect(files.getByRole("listitem")).toHaveCount(1);
  await expect(files).toContainText("garden.png");
  // The app forgets the share, and nothing left.
  expect(await calls(page, "sharedEnd")).toEqual([[1]]);
  expect(await hub.sent()).toEqual([]);

  await button(page, "Send by Slack").click();
  await expect.poll(hub.sent).toEqual(["slack:Look at the garden"]);
  const { messages: left } = await hub.call("ListSent");
  expect(left[0].fileNames).toEqual(["garden.png"]);
  await expect(sendTo(page)).toHaveCount(0);
});

test("a cancel forgets what another app shared", async ({ page, hub }) => {
  await useShell(page);
  await useSharing(page);
  await share(page, { text: "https://example.com/a-link", files: [] });
  await expect(sendTo(page)).toContainText("https://example.com/a-link");
  await sendTo(page).getByRole("button", { name: "Close" }).click();
  await expect(sendTo(page)).toHaveCount(0);
  expect(await calls(page, "sharedEnd")).toEqual([[1]]);
  await open(page, "Bob Chen");
  await expect(composer(page)).toHaveValue("");
  await page.reload();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await expect(sendTo(page)).toHaveCount(0);

  // The back button of the phone cancels too.
  await share(page, { text: "second", files: [] });
  await expect(sendTo(page)).toBeVisible();
  expect(await back(page)).toBe(true);
  await expect(sendTo(page)).toHaveCount(0);

  // A file that the phone cannot read leaves nothing to send.
  await share(page, { text: "", files: [{ name: "gone.pdf", type: "application/pdf", size: -1 }] });
  await expect(sendTo(page).getByRole("alert")).toHaveText("The phone cannot read gone.pdf.");
  await expect(sendTo(page)).toContainText("Tutti has nothing to send.");
  await expect(sendTo(page).getByLabel("Find a person or a team")).toHaveCount(0);
  await sendTo(page).getByRole("button", { name: "Close" }).click();

  // A text goes to a team too, and it waits there.
  await share(page, { text: "for the team", files: [] });
  await sendTo(page).getByRole("button", { name: "Climbing", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Climbing" })).toBeVisible();
  await expect(composer(page)).toHaveValue("for the team");
  expect(await hub.sent()).toEqual([]);
});

test("a share waits behind the lock, and a hidden chat is not in its list", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const bob = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, lockMinutes: 5 } });
  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", { personId: bob, flags: { hidden: true } });
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage)) if (k.endsWith("last-touch")) localStorage.setItem(k, "1");
  });
  await useShell(page);
  // The share starts the app.
  await useSharing(page, { text: "after the lock", files: [] });
  await expect(page.getByRole("region", { name: "Lock", exact: true })).toBeVisible();
  await expect(sendTo(page)).toHaveCount(0);
  await expect(page.getByText("after the lock")).toHaveCount(0);

  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await button(page, "Unlock").click();
  await expect(sendTo(page)).toContainText("after the lock");
  expect(await calls(page, "sharedEnd")).toEqual([]);
  // The screen is open, and the hidden chats stay closed.
  await expect(sendTo(page).getByRole("button", { name: "Carol Diaz", exact: true })).toBeVisible();
  await sendTo(page).getByLabel("Find a person or a team").fill("bob");
  await expect(sendTo(page).getByRole("button", { name: "Carol Diaz", exact: true })).toHaveCount(0);
  await expect(sendTo(page).getByText("Bob Chen")).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

test("a log out forgets what another app shared, so the next user does not get it", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, lockMinutes: 5 } });
  await hub.call("SetPassphrase", { new: "open sesame" });
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage)) if (k.endsWith("last-touch")) localStorage.setItem(k, "1");
  });
  await useShell(page);
  await useSharing(page, { text: "only for the first user", files: [] });
  const lock = page.getByRole("region", { name: "Lock", exact: true });
  await expect(lock).toBeVisible();
  // The share waits in the app, and the user leaves without a look at it.
  await button(page, "Log out").click();
  await button(page, "Log out now").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  expect(await page.evaluate(() => sessionStorage.getItem("test-share-ended"))).toBe("yes");

  await page.getByLabel("Name", { exact: true }).fill("tom");
  await page.getByLabel("Password", { exact: true }).fill(user.password);
  await page.keyboard.press("Enter");
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await expect(sendTo(page)).toHaveCount(0);
  await expect(page.getByText("only for the first user")).toHaveCount(0);
});

test("the home screen of a phone gets a name and an icon", async ({ page, hub }) => {
  const links = await page.locator('link[rel="manifest"], link[rel="apple-touch-icon"]').all();
  expect(links).toHaveLength(2);
  const { icons, display } = await (await page.request.get(`${hub.url}/manifest.json`)).json();
  expect(display).toBe("standalone");
  for (const src of ["/apple-touch-icon.png", ...icons.map((i: { src: string }) => i.src)])
    expect((await page.request.get(hub.url + src)).headers()["content-type"]).toBe("image/png");
});

/**
 * Gives the app of useShell its own connection to the hub, which is the real
 * one. It lives outside of the page, so it stays after a new start of the page.
 */
async function useOwnConnection(page: Page, hub: Hub) {
  const keys = pushKeys();
  const id = "0a".repeat(32);
  const phone = { shown: [] as Json[], open: 0, asked: 0 };
  let line = new AbortController();
  const connect = async () => {
    line.abort();
    line = new AbortController();
    const headers = { Authorization: `Bearer ${id}` };
    const res = await fetch(`${hub.url}/phone`, { headers, signal: line.signal });
    if (!res.ok) return;
    phone.open++;
    let text = "";
    try {
      for await (const part of res.body ?? []) {
        text += Buffer.from(part).toString();
        const events = text.split("\n\n");
        text = events.pop() ?? "";
        for (const e of events) {
          const data = e.split("data: ")[1];
          if (data) phone.shown.push(JSON.parse(keys.read(Buffer.from(data, "base64"))));
        }
      }
    } catch {
      // The phone or the hub ended it.
    }
    phone.open--;
  };
  await page.exposeFunction("phoneStart", () => void connect());
  await page.exposeFunction("phoneStop", () => line.abort());
  await page.exposeFunction("phoneAsked", () => void phone.asked++);
  const address = { id, key: keys.key.toString("base64"), auth: keys.auth.toString("base64") };
  await page.addInitScript((address) => {
    const g = globalThis as Json;
    let sleeps = true;
    g.TuttiShell.notifyState = () => "granted";
    Object.assign(g.TuttiShell, {
      directAddress: () => JSON.stringify(address),
      directStart: () => void g.phoneStart(),
      directStop: () => void g.phoneStop(),
      directSleeps: () => sleeps,
      askToStayAwake: () => {
        sleeps = false;
        g.phoneAsked();
        setTimeout(() => g.tuttiBattery());
      },
    });
  }, address);
  await page.reload();
  return phone;
}

const thisPhone = (page: Page) => page.getByText("You are here");
const addPhone = (page: Page) => button(page, "Add this device");
const removePhone = (page: Page) => page.getByRole("button", { name: /^Remove (?!a )/ }).last();
const ownConnection = "The app keeps a connection to your server. Android shows a small notification for it.";

test("without Firebase, the phone app keeps its own connection for the notifications", async ({
  page,
  hub,
}) => {
  await useShell(page);
  const phone = await useOwnConnection(page, hub);
  const write = (body: string) =>
    hub.call("Receive", { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen", body });
  await openSettings(page, "Notifications");
  await expect(thisPhone(page)).toBeVisible();
  await expect(page.getByText(ownConnection)).toBeVisible();
  await expect(page.getByText("no Firebase")).toHaveCount(0);
  await expect.poll(() => phone.open).toBe(1);
  await write("are you there?");
  await expect.poll(() => phone.shown.length).toBe(1);
  expect(phone.shown[0]).toMatchObject({ title: "Bob Chen", body: "are you there?", silent: false });

  // Android can hold the messages back. The page tells why it asks, one time.
  await expect(page.getByText("To save the battery")).toBeVisible();
  expect(phone.asked).toBe(0);
  await button(page, "Permit it").click();
  await expect(page.getByText("To save the battery")).toHaveCount(0);
  expect(phone.asked).toBe(1);

  await removePhone(page).click();
  await expect(addPhone(page)).toBeVisible();
  await expect.poll(() => phone.open).toBe(0);
  await write("nobody hears this");
  // The page shows it, so the hub is done with it.
  await expect.poll(async () => JSON.stringify(await calls(page, "notify"))).toContain("nobody hears this");
  await addPhone(page).click();
  await expect(thisPhone(page)).toBeVisible();
  await expect.poll(() => phone.open).toBe(1);
  await write("and now?");
  await expect.poll(() => phone.shown.length).toBe(2);
  expect(phone.shown[1]).toMatchObject({ body: "and now?" });

  await openSettings(page, "Account");
  await button(page, "Log out").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  await expect.poll(() => phone.open).toBe(0);
});

test.describe("with Firebase", () => {
  test.use({ withFirebase: true });

  test("the phone app follows the server to Firebase and back, without a word of the user", async ({
    page,
    hub,
    firebase,
  }) => {
    test.slow(); // The page waits ten seconds for an answer of Firebase.
    let hasFirebase = false;
    await page.route("**/GetPushKey", async (route) => {
      const res = await route.fetch();
      await route.fulfill({ response: res, json: { ...(await res.json()), firebase: hasFirebase } });
    });
    const keys = pushKeys();
    await useShell(page, [], {
      id: "installation-ID_1",
      key: keys.key.toString("base64"),
      auth: keys.auth.toString("base64"),
    });
    const phone = await useOwnConnection(page, hub);
    const visit = async () => {
      await button(page, "Chats").click();
      await openSettings(page, "Notifications");
    };
    const write = (body: string) =>
      hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
    await visit();
    await expect(page.getByText(ownConnection)).toBeVisible();
    await expect.poll(() => phone.open).toBe(1);

    hasFirebase = true;
    await visit();
    await expect.poll(() => phone.open).toBe(0);
    await write("with Firebase");
    await expect.poll(() => firebase?.messages.length).toBe(1);
    await visit();
    await expect(page.getByText("The notifications go through Firebase")).toBeVisible();

    // The first try fails, and the next visit tries again.
    hasFirebase = false;
    const failed = page.waitForRequest("**/SavePush");
    await page.route("**/SavePush", (route) => route.abort(), { times: 1 });
    await visit();
    await failed;
    await visit();
    await expect.poll(() => phone.open).toBe(1);
    await write("without Firebase");
    await expect.poll(() => phone.shown.at(-1)?.body).toBe("without Firebase");

    // This phone has no services of Google, so Firebase never answers.
    hasFirebase = true;
    await page.addInitScript(() => {
      (globalThis as Json).TuttiShell.pushStart = () => undefined;
    });
    await page.reload();
    await visit();
    await expect(page.getByText(ownConnection)).toBeVisible({ timeout: 15_000 });
    await expect(thisPhone(page)).toBeVisible();
    await write("without Google");
    await expect.poll(() => phone.shown.at(-1)?.body).toBe("without Google");
    expect(firebase?.messages).toHaveLength(1);
  });

  test("an app with a different Firebase project keeps its own connection", async ({ page, hub }) => {
    await useShell(page, [], { error: "unused" });
    const phone = await useOwnConnection(page, hub);
    const useProject = async (project: string) => {
      await page.addInitScript((project) => {
        (globalThis as Json).TuttiShell.pushProject = () => project;
      }, project);
      await page.reload();
      await openSettings(page, "Notifications");
    };
    await useProject("a-different-project");
    await expect(page.getByText(ownConnection)).toBeVisible();
    await expect.poll(() => phone.open).toBe(1);
    expect(await calls(page, "pushStart")).toEqual([]);

    await useProject("tutti-test");
    await expect.poll(async () => (await calls(page, "pushStart")).length).toBeGreaterThan(0);
  });

  test("the phone app gets the notifications while it is closed", async ({ page, hub, firebase }) => {
    const keys = pushKeys();
    const address = {
      id: "installation-ID_1",
      key: keys.key.toString("base64"),
      auth: keys.auth.toString("base64"),
    };
    await useShell(page, [], address);
    const write = (body: string) =>
      hub.call("Receive", { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen", body });
    const texts = () =>
      (firebase?.messages ?? []).map((m) => keys.read(Buffer.from(m.data.text, "base64url")));

    // The start of the page is sufficient, because the user wants it from the start.
    await openSettings(page, "Notifications");
    await expect(thisPhone(page)).toBeVisible();
    await expect(page.getByText("The notifications go through Firebase")).toBeVisible();
    await expect(page.getByText("Android stops Tutti")).toHaveCount(0);
    await write("are you there?");
    await expect.poll(async () => texts().length).toBe(1);
    expect(firebase?.messages[0]?.fid).toBe(address.id);
    expect(JSON.parse(texts()[0] ?? "")).toMatchObject({ body: "are you there?", silent: false });

    // The options arrive with the notification, also when another device changed them.
    const { settings } = await hub.call("GetSettings");
    const notifications = {
      ways: { person: { banner: true, sound: true, phone: true, watch: false } },
      showWhenLocked: true,
    };
    await hub.call("UpdateSettings", { settings: { ...settings, notifications } });
    const asked = (await calls(page, "pushStart")).length;
    await write("do not show this on the watch");
    await expect.poll(async () => texts().length).toBe(2);
    expect(JSON.parse(texts()[1] ?? "")).toMatchObject({ local: true, public: true });
    expect(await calls(page, "pushStart")).toHaveLength(asked);

    // The user turns it off, and a problem of the phone shows when it comes back.
    await removePhone(page).click();
    await expect(addPhone(page)).toBeVisible();
    expect(await calls(page, "pushStop")).toHaveLength(1);
    await write("nobody hears this");
    await page.evaluate(() => {
      (globalThis as unknown as { answer: object }).answer = {
        error: "The phone has no Google Play services.",
      };
    });
    await addPhone(page).click();
    await expect(page.getByText("The phone has no Google Play services.")).toBeVisible();
    await expect(addPhone(page)).toBeVisible();
    expect(texts()).toHaveLength(2);
  });
});

test("the phone app tells that Android blocks the notifications", async ({ page }) => {
  await useShell(page);
  await page.evaluate(() => {
    (globalThis as Json).TuttiShell.notifyState = () => "denied";
  });
  await openSettings(page, "Notifications");
  await expect(
    page.getByText("Android blocks the notifications of Tutti. Permit them in the settings of the phone."),
  ).toBeVisible();
});

test("an old phone app tells that the server has no Firebase", async ({ page }) => {
  await useShell(page, [], { error: "unused" });
  await openSettings(page, "Notifications");
  await expect(page.getByText("This server has no Firebase")).toBeVisible();
  await expect(addPhone(page)).toHaveCount(0);
  expect(await calls(page, "pushStart")).toEqual([]);
});

test.describe("before the login", () => {
  test.use({ signedIn: false });

  type WithServers = { calls: Calls; tuttiServer: (problem: string) => void; TuttiShell: object };

  /** The app can open the hosted server and one of the user. */
  async function useServers(page: Page, hosted: string, own = "") {
    await useShell(page);
    await page.addInitScript(
      (servers) => {
        const g = globalThis as unknown as WithServers;
        Object.assign(g.TuttiShell, {
          servers: () => JSON.stringify(servers),
          openServer: (address: string) => g.calls.push({ name: "openServer", args: [address] }),
        });
      },
      { hosted, own },
    );
    await page.reload();
  }
  const address = (page: Page) => page.getByLabel("Address of your Tutti server");
  const password = (page: Page) => page.getByLabel("Password", { exact: true });

  const server = (page: Page, now: string) => button(page, `Tutti server: ${now}`);
  const select = async (page: Page, now: string, wanted: string) => {
    await server(page, now).click();
    await page.getByRole("menu", { name: "Tutti server" }).getByRole("button", { name: wanted }).click();
  };

  test("the user of the hosted Tutti selects an own server", async ({ page, hub }, info) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await hub.call("SetUp", user);
    await useServers(page, hub.url);
    await expect(page.getByText(`On ${new URL(hub.url).host}`, { exact: true })).toBeVisible();
    await page.screenshot({ path: info.outputPath("hosted-log-in.png") });
    await button(page, "Create an account").click();
    await expect(page.getByText("The people who run Tutti could read your messages.")).toBeVisible();
    await page.screenshot({ path: info.outputPath("hosted-sign-up.png") });

    // The password belongs to the server of this page, so there is no field for it now.
    await select(page, hub.url, "Self-hosted server");
    await expect(password(page)).toHaveCount(0);
    await expect(button(page, "Continue")).toBeDisabled();
    for (const wrong of ["http://tutti.home.example", "tutti home", "https://"]) {
      await address(page).fill(wrong);
      await expect(button(page, "Continue")).toBeDisabled();
    }
    await address(page).fill(" Tutti.home.example/ ");
    await page.screenshot({ path: info.outputPath("own-server.png") });
    await button(page, "Continue").click();
    expect(await calls(page, "openServer")).toEqual([["https://tutti.home.example"]]);
    // A late answer replaces the page, so the user cannot start something different.
    await expect(page.getByText("Tutti looks for this server.")).toBeVisible();
    await expect(button(page, "Cancel")).toBeDisabled();
    await expect(address(page)).not.toBeEditable();
    await page.evaluate(() =>
      (globalThis as unknown as WithServers).tuttiServer(
        "There is no Tutti at this address, or it does not answer.",
      ),
    );
    await expect(page.getByRole("alert")).toContainText("There is no Tutti at this address");
    await expect(button(page, "Continue")).toBeEnabled();
    await button(page, "Cancel").click();
    await expect(password(page)).toBeVisible();
  });

  test("the page of an own server has the hosted one first in its menu", async ({ page, hub }, info) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await hub.call("SetUp", user);
    await useServers(page, "https://app.example.com", hub.url);
    await password(page).fill(user.password);
    await server(page, hub.url).click();
    await expect(page.getByRole("menu").getByRole("button")).toHaveText([
      "app.example.com",
      hub.url,
      "Self-hosted server",
    ]);
    await page.screenshot({ path: info.outputPath("menu.png") });
    await page.getByRole("menu").getByRole("button", { name: "app.example.com" }).click();
    await expect(password(page)).toHaveCount(0);
    expect(await calls(page, "openServer")).toEqual([["https://app.example.com"]]);
  });

  test("a server that does not answer still permits a different one", async ({ page, hub }) => {
    await page.route("**/GetSession", (r) => r.abort());
    await useServers(page, "https://app.example.com", hub.url);
    await expect(page.getByText("Tutti cannot reach the hub")).toBeVisible();
    await select(page, hub.url, "app.example.com");
    expect(await calls(page, "openServer")).toEqual([["https://app.example.com"]]);
  });

  test.describe("with a login of Google", () => {
    test.use({ google: true });

    test("the form is complete again after a login that the user left", async ({ page, hub }) => {
      await hub.call("SetUp", user);
      await useServers(page, hub.url);
      await button(page, "Continue with Google").click();
      await expect(button(page, "Open the page")).toBeVisible();
      await expect(password(page)).toHaveCount(0);
      await select(page, hub.url, "Self-hosted server");
      await address(page).fill(hub.url);
      await button(page, "Continue").click();
      await expect(password(page)).toBeVisible();
      await expect(button(page, "Create an account")).toBeVisible();
    });
  });

  test("a browser goes to an own server, also to one at home", async ({ page, hub }) => {
    await hub.call("SetUp", user);
    await page.reload();
    await expect(password(page)).toBeVisible();
    await page.route("http://tutti.home.example/", (r) => r.fulfill({ body: "The own server" }));
    await select(page, hub.url, "Self-hosted server");
    await address(page).fill("javascript://tutti.home.example");
    await expect(button(page, "Continue")).toBeDisabled();
    await address(page).fill("http://tutti.home.example");
    await address(page).press("Enter");
    await expect(page.getByText("The own server")).toBeVisible();
  });

  test("an app for one server tells that a different one opens in the browser", async ({ page, hub }) => {
    await useShell(page);
    await select(page, hub.url, "Self-hosted server");
    await expect(page.getByText("This app opens one server only")).toBeVisible();
  });
});
