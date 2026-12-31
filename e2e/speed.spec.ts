import type { Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openSettings, test } from "./hub.ts";

// The speed of the client: what the page asks the hub for, what it draws again,
// and what it keeps in memory. Each test also shows that the screen is right.

const bob = { network: "sms", fromAddress: "+33600000003" };
const carol = async (hub: Hub) => {
  const { person } = await hub.call("GetPersonChat", { personId: await personOf(hub, "Carol Diaz") });
  return { network: person.identities[0].network, fromAddress: person.identities[0].address };
};
const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const bubble = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
const line = (page: Page, text: string) => messages(page).getByText(text, { exact: true });
/** The places of all the messages of the chat, also of those that are not drawn yet. */
const parts = (page: Page) => messages(page).locator('[id^="message-"]');
const personOf = async (hub: Hub, name: string) =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === name).personId as string;
const photo =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

/** Counts the calls of the page to one method of the hub. */
function calls(page: Page, method: string) {
  const all: string[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith(`/${method}`)) all.push(r.url());
  });
  return () => all.length;
}

/** The answers of one method arrive late, so many events arrive before them. */
const slow = (page: Page, method: string, ms: number) =>
  page.route(`**/${method}`, async (r) => {
    await new Promise((done) => setTimeout(done, ms));
    await r.continue();
  });

/**
 * How many times the page ran a function of the client. The build for the
 * tests counts it, so a test sees what the page draws again.
 */
const runs = (page: Page, file: string, name: string) =>
  page.evaluate(
    ([path, wanted]) => {
      type Counts = { fnMap: Record<string, { name: string }>; f: Record<string, number> };
      const all = (window as { __coverage__?: Record<string, Counts> }).__coverage__ ?? {};
      const data = Object.entries(all).find(([k]) => k.endsWith(path))?.[1];
      if (!data) throw new Error(`no counts for ${path}`);
      const ids = Object.keys(data.fnMap).filter((id) => data.fnMap[id]?.name === wanted);
      if (ids.length === 0) throw new Error(`no function ${wanted}`);
      return ids.reduce((n, id) => n + (data.f[id] ?? 0), 0);
    },
    [file, name],
  );

/** The device keeps nothing, so it loads no chat before the user opens it. */
async function keepNothing(page: Page) {
  await page.evaluate(() => localStorage.setItem("tutti-keep-nothing", "1"));
  await page.reload();
  await expect(row(page, "Bob Chen")).toBeVisible();
}

/** Gives the chat of Bob many old messages, "Old 1." is the newest. */
const oldMessages = (hub: Hub, count: number, unread = false) =>
  hub.sql(`
    INSERT INTO message (id, owner_id, conversation_id, sender_identity_id, body, sent_at, unread)
    SELECT 'old-' || n, m.owner_id, m.conversation_id, m.sender_identity_id, 'Old ' || n || '.',
      m.sent_at - make_interval(mins => n), ${unread}
    FROM (SELECT * FROM message WHERE body LIKE 'I am in the train%' ORDER BY id LIMIT 1) m,
      generate_series(1, ${count}) n`);

/** What the device keeps in one store: the names, and the records without their bytes. */
const kept = (page: Page, store: string) =>
  page.evaluate(
    (s) =>
      new Promise<Record<string, Json>>((done) => {
        const r = indexedDB.open(s === "sizes" ? "tutti-sizes" : "tutti-saved");
        // The page did not make its stores yet.
        r.onupgradeneeded = () => {
          for (const x of s === "sizes" ? ["sizes"] : ["answers", "files"]) r.result.createObjectStore(x);
        };
        r.onsuccess = () => {
          const from = r.result.transaction(s).objectStore(s);
          const keys = from.getAllKeys();
          const values = from.getAll();
          values.onsuccess = () => {
            r.result.close();
            const small = values.result.map((v) => ({ ...v, data: undefined }));
            done(Object.fromEntries(keys.result.map((k, i) => [String(k), small[i]])));
          };
        };
      }),
    store,
  );

/** Writes one record in a store of the device. A file gets some bytes. */
const put = (page: Page, store: string, id: string, value: Json) =>
  page.evaluate(
    ([s, key, v]) =>
      new Promise<void>((done) => {
        const r = indexedDB.open(s === "sizes" ? "tutti-sizes" : "tutti-saved");
        r.onsuccess = () => {
          const all = r.result.transaction(s, "readwrite");
          all.objectStore(s).put(s === "files" ? { ...v, data: new ArrayBuffer(12) } : v, key);
          all.oncomplete = () => {
            r.result.close();
            done();
          };
        };
      }),
    [store, id, value] as [string, string, Json],
  );

test("many events while the hub answers give one more load, and only for their chat", async ({
  page,
  hub,
}) => {
  await keepNothing(page);
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("in the train");
  const from = await carol(hub);
  await page.waitForTimeout(500); // The first loads end.
  const lists = calls(page, "ListChats");
  const chats = calls(page, "GetPersonChat");
  await slow(page, "ListChats", 1500);
  for (let i = 1; i <= 8; i++) await hub.call("Receive", { ...from, body: `Line ${i}.` });
  await expect(row(page, "Carol Diaz")).toContainText("Line 8.");
  // One load for the first event, and one for all the others.
  expect(lists()).toBeLessThanOrEqual(3);
  // The open chat is not the chat of Carol.
  expect(chats()).toBe(0);
  // A person who writes in a different chat does not draw this one again.
  await page.waitForTimeout(2000); // The last list is there, and the screen is still.
  const views = await runs(page, "ChatScreen.tsx", "PersonView");
  await hub.call("TypeReceived", from);
  await page.waitForTimeout(300);
  expect(await runs(page, "ChatScreen.tsx", "PersonView")).toBe(views);

  // The open chat still follows its own events.
  await hub.call("TypeReceived", bob);
  await expect(page.getByText("Bob is typing")).toBeVisible();
  await hub.call("Receive", { ...bob, body: "I am there." });
  await expect(bubble(page, "I am there.")).toBeVisible();
  expect(chats()).toBeGreaterThan(0);
});

test("an event draws only the row and the message that changed", async ({ page, hub }) => {
  await keepNothing(page);
  for (let i = 1; i <= 30; i++) await hub.call("Receive", { ...bob, body: `Line ${i}.` });
  await row(page, "Bob Chen").click();
  await expect(line(page, "Line 30.")).toBeVisible();
  await page.waitForTimeout(1000); // The messages are read now, and the screen is still.
  const rows = await runs(page, "ChatList.tsx", "ChatRow");
  const bubbles = await runs(page, "Messages.tsx", "Bubble");
  await hub.call("Receive", { ...(await carol(hub)), body: "A word from Carol." });
  await expect(row(page, "Carol Diaz")).toContainText("A word from Carol.");
  await page.waitForTimeout(500);
  // The list has 12 chats, and the open chat has more than 30 messages.
  expect((await runs(page, "ChatList.tsx", "ChatRow")) - rows).toBeLessThanOrEqual(4);
  expect((await runs(page, "Messages.tsx", "Bubble")) - bubbles).toBe(0);

  // A new message, a reaction, and a selection still show.
  await hub.call("Receive", { ...bob, body: "Line 31." });
  await expect(line(page, "Line 31.")).toBeVisible();
  await page.waitForTimeout(1000);
  expect((await runs(page, "Messages.tsx", "Bubble")) - bubbles).toBeLessThanOrEqual(8);
  await bubble(page, "Line 31.").hover();
  await bubble(page, "Line 31.").getByRole("button", { name: "More actions" }).click();
  await button(page, "More").click();
  await button(page, "Select").click();
  await expect(page.getByRole("region", { name: "Selection" })).toContainText("1 selected");
  await page.getByRole("checkbox", { name: "Select Line 30." }).click();
  await expect(page.getByRole("region", { name: "Selection" })).toContainText("2 selected");
});

test("the same options from the hub do not draw the app again", async ({ page, hub }) => {
  await expect(row(page, "Bob Chen")).toBeVisible();
  await page.waitForTimeout(500);
  const styles = () =>
    page.evaluate(() => {
      const w = window as { styleNow?: ChildNode | null };
      const now = document.getElementById("tutti-styles")?.firstChild ?? null;
      const same = w.styleNow === now;
      w.styleNow = now;
      return same;
    });
  await styles();
  const loaded = page.waitForResponse((r) => r.url().endsWith("/GetSettings"));
  await hub.call("SetChatFlags", { personId: await personOf(hub, "Bob Chen"), flags: { muted: true } });
  await loaded;
  await page.waitForTimeout(300);
  expect(await styles()).toBe(true);

  // A real change of an option still arrives.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, theme: "THEME_DARK" } });
  await expect
    .poll(() => page.evaluate(() => getComputedStyle(document.documentElement).colorScheme))
    .toBe("dark");
  expect(await styles()).toBe(false);
});

test("the device writes an answer again only when it changed", async ({ page, hub }) => {
  await expect.poll(async () => Object.keys(await kept(page, "answers"))).toContain("ListChats/{}");
  await expect.poll(async () => Object.keys(await kept(page, "answers"))).toContain("GetSettings/{}");
  await page.waitForTimeout(500);
  const before = await kept(page, "answers");
  const loaded = page.waitForResponse((r) => r.url().endsWith("/GetSettings"));
  await hub.call("SetChatFlags", { personId: await personOf(hub, "Bob Chen"), flags: { muted: true } });
  await loaded;
  // The list has the new flag, and the options are the same.
  await expect
    .poll(async () => (await kept(page, "answers"))["ListChats/{}"].at)
    .toBeGreaterThan(before["ListChats/{}"].at);
  expect((await kept(page, "answers"))["GetSettings/{}"].at).toBe(before["GetSettings/{}"].at);
});

test("a photo loads when the user sees it, and leaves the memory after the chat", async ({ page, hub }) => {
  await hub.call("Receive", {
    ...bob,
    body: "The hut",
    files: [{ name: "hut.png", mediaType: "image/png", data: photo }],
  });
  for (let i = 1; i <= 40; i++) await hub.call("Receive", { ...bob, body: `Line ${i}.` });
  const personId = await personOf(hub, "Bob Chen");
  // The messages arrive one after the other. All of them are read before the chat opens.
  await expect
    .poll(
      async () => {
        const last = (await hub.call("GetPersonChat", { personId })).messages.at(-1);
        if (last.body !== "Line 40.") return -1;
        await hub.call("MarkRead", { personId, lastMessageId: last.id });
        return (await hub.call("ListChats")).chats.find((c: Json) => c.personId === personId).unread ?? 0;
      },
      { timeout: 20_000 },
    )
    .toBe(0);
  const asked: string[] = [];
  page.on("request", (r) => {
    const { pathname } = new URL(r.url());
    if (pathname.startsWith("/files/")) asked.push(pathname.slice(7));
  });
  await row(page, "Bob Chen").click();
  await expect(line(page, "Line 40.")).toBeInViewport();
  const hut = button(page, "Open hut.png");
  await expect(hut).not.toBeInViewport();
  await page.waitForTimeout(700);
  expect(asked).toEqual([]);

  // The picture can be so far above the view that only its empty place is there.
  const sent = (await hub.call("GetPersonChat", { personId })).messages;
  const { id: hutId } = sent.find((m: Json) => m.body === "The hut");
  await messages(page).locator(`[id="message-${hutId}"]`).scrollIntoViewIfNeeded();
  await hut.scrollIntoViewIfNeeded();
  await expect(hut.locator("img")).toBeAttached();
  expect(asked).toHaveLength(1);
  const [id = ""] = asked;
  // The device keeps the size of the file apart from its bytes.
  await expect
    .poll(async () => (await kept(page, "sizes"))[id]?.size)
    .toBe(Buffer.from(photo, "base64").length);
  expect(Object.keys(await kept(page, "files"))).toEqual([id]);

  // An old file that fills the space makes place for the next one.
  await put(page, "files", "old", { type: "text/plain", used: 1 });
  await put(page, "sizes", "old", { size: 300_000_000, used: 1 });
  // The size of a file that is not here does not count.
  await put(page, "sizes", "lost", { size: 300_000_000, used: Date.now() + 60_000 });
  await hub.call("Receive", {
    ...bob,
    body: "The lake",
    files: [{ name: "lake.png", mediaType: "image/png", data: photo }],
  });
  // The view is not at the end, so the new picture waits until the user goes there.
  await button(page, "Open lake.png").scrollIntoViewIfNeeded();
  await expect(button(page, "Open lake.png").locator("img")).toBeAttached();
  await expect.poll(async () => Object.keys(await kept(page, "files")).sort()).toEqual([...asked].sort());
  expect(Object.keys(await kept(page, "sizes")).sort()).toEqual([...asked].sort());
  expect(asked).toHaveLength(2);

  // The address of the picture stops after the chat closed.
  const address = (await button(page, "Open lake.png").locator("img").getAttribute("src")) ?? "";
  const reads = (url: string) =>
    page.evaluate(
      (u) =>
        fetch(u).then(
          () => true,
          () => false,
        ),
      url,
    );
  expect(address).toMatch(/^blob:/);
  expect(await reads(address)).toBe(true);
  await row(page, "Carol Diaz").click();
  await expect(button(page, "Open lake.png")).toHaveCount(0);
  await expect.poll(() => reads(address), { timeout: 10_000 }).toBe(false);
  // The picture comes back from the device, and not from the hub.
  await row(page, "Bob Chen").click();
  await expect(button(page, "Open lake.png").locator("img")).toBeAttached();
  expect(asked).toHaveLength(2);
});

test("a photo that the user left far behind leaves the memory, and comes back with the user", async ({
  page,
  hub,
}) => {
  await page.clock.install();
  await page.reload();
  for (let i = 1; i <= 40; i++) await hub.call("Receive", { ...bob, body: `Line ${i}.` });
  await hub.call("Receive", {
    ...bob,
    body: "The hut",
    files: [{ name: "hut.png", mediaType: "image/png", data: photo }],
  });
  await row(page, "Bob Chen").click();
  // The chat moves to its first new message when it opens. A scroll before that has no effect.
  await expect(line(page, "Line 1.")).toBeInViewport();
  const hut = button(page, "Open hut.png");
  await hut.scrollIntoViewIfNeeded();
  await expect(hut.locator("img")).toBeAttached();
  const address = (await hut.locator("img").getAttribute("src")) ?? "";
  const reads = () => page.evaluate((u) => fetch(u).then(Boolean, () => false), address);
  const { height } = (await hut.boundingBox()) ?? {};

  // A short look at older messages keeps the photo.
  await line(page, "Line 5.").scrollIntoViewIfNeeded();
  await expect(hut).not.toBeInViewport();
  await page.waitForTimeout(300); // The page sees that the photo is away.
  await page.clock.runFor(20_000);
  await hut.scrollIntoViewIfNeeded();
  await page.waitForTimeout(300);
  await page.clock.runFor(40_000);
  expect(await reads()).toBe(true);
  await expect(hut.locator("img")).toHaveAttribute("src", address);

  // The chat stays open, and the user reads other messages for a long time.
  await line(page, "Line 5.").scrollIntoViewIfNeeded();
  await expect(hut).not.toBeInViewport();
  await page.waitForTimeout(300);
  await page.clock.runFor(31_000);
  await expect(hut.locator("img")).toHaveCount(0);
  await page.clock.runFor(6000);
  await expect.poll(reads).toBe(false);
  // Its place keeps its size, so the messages do not move.
  expect((await hut.boundingBox())?.height).toBe(height);
  await hut.scrollIntoViewIfNeeded();
  await expect(hut.locator("img")).toBeAttached();
  expect(await hut.locator("img").getAttribute("src")).not.toBe(address);
});

test("a page of an earlier Tutti stays open, and the new page still has its files and its log out", async ({
  page,
  hub,
  context,
}) => {
  await expect(row(page, "Bob Chen")).toBeVisible();
  // An address of the hub without the app takes the place of the earlier page.
  // It opens the database as that page did, and never closes it.
  const early = await context.newPage();
  await early.goto(`${hub.url}/files/none`);
  await page.goto("about:blank");
  await early.evaluate(
    () =>
      new Promise<void>((done, fail) => {
        const gone = indexedDB.deleteDatabase("tutti-saved");
        gone.onerror = gone.onblocked = () => fail(new Error("the database is in use"));
        gone.onsuccess = () => {
          const r = indexedDB.open("tutti-saved", 1);
          r.onupgradeneeded = () => {
            for (const x of ["answers", "files"]) r.result.createObjectStore(x);
          };
          r.onsuccess = () => {
            Object.assign(window, { stays: r.result });
            done();
          };
        };
      }),
  );
  await put(early, "files", "early", { type: "text/plain", used: 7 });

  await page.goto(hub.url);
  await hub.call("Receive", {
    ...bob,
    body: "The hut",
    files: [{ name: "hut.png", mediaType: "image/png", data: photo }],
  });
  await row(page, "Bob Chen").click();
  await button(page, "Open hut.png").scrollIntoViewIfNeeded();
  await expect(button(page, "Open hut.png").locator("img")).toBeAttached();
  // The file of the earlier page gets its size when the device counts its space.
  await expect.poll(async () => (await kept(early, "sizes")).early).toEqual({ size: 12, used: 7 });
  expect(Object.keys(await kept(early, "files"))).toHaveLength(2);

  await openSettings(page, "Account");
  await button(page, "Log out").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  for (const store of ["answers", "files", "sizes"]) expect(await kept(early, store)).toEqual({});
});

test("the page gives its database free when a different page wants to change it", async ({
  page,
  hub,
  context,
}) => {
  await expect.poll(async () => Object.keys(await kept(page, "answers"))).toContain("ListChats/{}");
  const other = await context.newPage();
  await other.goto(`${hub.url}/files/none`);
  const removed = await other.evaluate(
    () =>
      new Promise((done) => {
        const r = indexedDB.deleteDatabase("tutti-saved");
        r.onsuccess = () => done("removed");
        r.onblocked = () => done("blocked");
      }),
  );
  expect(removed).toBe("removed");
  // The page makes it again for the next answer.
  await hub.call("Receive", { ...bob, body: "I am there." });
  await expect(row(page, "Bob Chen")).toContainText("I am there.");
  await expect.poll(async () => Object.keys(await kept(other, "answers"))).toContain("ListChats/{}");
});

test("older messages arrive above, and the view stays where it is", async ({ page, hub }) => {
  await oldMessages(hub, 500);
  await keepNothing(page);
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("in the train");
  await expect(parts(page)).toHaveCount(200);
  const more = button(page, "Show older messages");
  await more.scrollIntoViewIfNeeded();
  await expect(line(page, "Old 199.")).toBeInViewport();
  await slow(page, "GetPersonChat", 600);
  await more.click();
  // The messages stay on the screen while the hub answers.
  await page.waitForTimeout(300);
  await expect(line(page, "Old 199.")).toBeInViewport();
  await expect(parts(page)).toHaveCount(501);
  await expect(line(page, "Old 199.")).toBeInViewport();
  await expect(line(page, "Old 201.")).toBeAttached();
  await expect(line(page, "in the train, call me later.")).not.toBeInViewport();
  // The hub has no more messages. The next press asks the network for them.
  const asked = page.waitForRequest((r) => r.url().endsWith("/LoadOlderMessages"));
  await more.scrollIntoViewIfNeeded();
  await more.click();
  await asked;
});

test("a long chat draws the messages near the view, and the others when the user comes", async ({
  page,
  hub,
}) => {
  await oldMessages(hub, 190);
  await keepNothing(page);
  await row(page, "Bob Chen").click();
  await expect(line(page, "Old 1.")).toBeInViewport();
  await expect(parts(page)).toHaveCount(191);
  // The view has place for about 20 messages.
  const drawn = messages(page).getByRole("article");
  await page.waitForTimeout(500);
  expect(await drawn.count()).toBeGreaterThan(30);
  expect(await drawn.count()).toBeLessThan(110);
  await expect(line(page, "Old 190.")).toHaveCount(0);

  // The way up, in steps: a message in the middle does not move when others arrive above it.
  await messages(page).hover();
  for (let i = 0; i < 25; i++) {
    await page.mouse.wheel(0, -900);
    await page.waitForTimeout(100);
  }
  await expect(line(page, "Old 190.")).toBeInViewport();
  await expect(drawn).toHaveCount(191);
  // The way back is long, and ends at the last message.
  await button(page, "Go to the last message").click();
  await expect(line(page, "Old 1.")).toBeInViewport();
  await expect(button(page, "Go to the last message")).toHaveCount(0);
});

test("a long list of chats draws the rows near the view", async ({ page, hub }) => {
  await keepNothing(page);
  await hub.sql(`
    WITH one AS (SELECT * FROM conversation WHERE identity_id IS NOT NULL AND network = 'sms' LIMIT 1),
      n AS (SELECT 'many-' || n AS id, n FROM generate_series(1, 300) n),
      p AS (INSERT INTO person (id, owner_id, name) SELECT n.id, owner_id, 'Many ' || n FROM one, n),
      i AS (INSERT INTO identity (id, owner_id, person_id, network, address, display_name)
        SELECT n.id, owner_id, n.id, network, n.id, 'Many ' || n FROM one, n),
      c AS (INSERT INTO conversation (id, owner_id, account_id, network, external_id, identity_id)
        SELECT n.id, owner_id, account_id, network, n.id, n.id FROM one, n)
    INSERT INTO message (id, owner_id, conversation_id, sender_identity_id, body, sent_at)
      SELECT n.id, owner_id, n.id, n.id, 'Hello ' || n, now() - make_interval(days => 30, mins => n) FROM one, n`);
  await page.reload();
  const list = page.getByRole("list", { name: "Chats" });
  await expect(list.locator("[data-part]")).toHaveCount(310);
  await page.waitForTimeout(500);
  const rows = list.getByRole("listitem");
  expect(await rows.count()).toBeGreaterThanOrEqual(40);
  expect(await rows.count()).toBeLessThan(100);
  // The last chat has its place, and it is there when the user comes.
  await list.locator("[data-part]").last().scrollIntoViewIfNeeded();
  await expect(row(page, "Many 300,")).toBeInViewport();
  expect(await rows.count()).toBeLessThan(150);
  // A search finds a chat that was not drawn.
  await page.getByLabel("Find a chat").fill("Many 150");
  await row(page, "Many 150,").click();
  await expect(messages(page)).toContainText("Hello 150");
});

test("a message far away shows after few loads", async ({ page, hub }) => {
  test.slow(); // The chat draws 1,600 messages.
  await oldMessages(hub, 1700);
  // The messages around it are higher than their places, and get their height on the screen.
  await hub.sql(
    "UPDATE message SET body = body || repeat(' MMMM WWWW', 40) WHERE id LIKE 'old-%' AND body <> 'Old 1500.'",
  );
  await keepNothing(page);
  const loads = calls(page, "GetPersonChat");
  await page.getByLabel("Find a chat").fill("Old 1500.");
  await page.getByLabel("Find a chat").press("Enter");
  await page.getByRole("button", { name: /Old 1500\./ }).click();
  await expect(bubble(page, "Old 1500.")).toBeInViewport({ timeout: 30_000 });
  // 200, 400, 800, and 1,600 messages. Steps of 400 need one more load.
  expect(loads()).toBe(4);
  await expect(parts(page)).toHaveCount(1600);
  await page.waitForTimeout(500);
  await expect(bubble(page, "Old 1500.")).toBeInViewport();
  // The way up draws higher messages above the view, and the view does not move for them.
  await messages(page).hover();
  for (let i = 0; i < 8; i++) {
    const top = await page.evaluate(() => {
      const all = [...document.querySelectorAll<HTMLElement>('[role="log"] [data-part]')];
      const middle = all.find((x) => x.getBoundingClientRect().bottom > innerHeight / 2);
      Object.assign(window, { middle });
      return middle?.getBoundingClientRect().top ?? 0;
    });
    await page.mouse.wheel(0, -600);
    await page.waitForTimeout(250);
    const after = await page.evaluate(() => {
      const { middle } = window as { middle?: HTMLElement };
      const empty = [...document.querySelectorAll('[data-part="waits"]')].filter((x) => {
        const { top, bottom } = x.getBoundingClientRect();
        return bottom > 0 && top < innerHeight;
      });
      return { top: middle?.getBoundingClientRect().top ?? 0, empty: empty.length };
    });
    expect(Math.abs(after.top - top - 600)).toBeLessThan(5);
    // No empty place came on the screen.
    expect(after.empty).toBe(0);
  }
});

test("a chat with more new messages than the hub gives opens at the oldest of them", async ({
  page,
  hub,
}) => {
  test.slow(); // The chat draws 5,000 messages.
  await oldMessages(hub, 5200, true);
  await keepNothing(page);
  await row(page, "Bob Chen").click();
  await expect(parts(page)).toHaveCount(5000, { timeout: 60_000 });
  await expect(page.getByText("Tutti shows the newest 5,000 messages of a chat.")).toBeVisible();
  await expect(button(page, "Show older messages")).toHaveCount(0);
  await expect(line(page, "Old 4999.")).toBeInViewport();
});
