import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, messages, openSettings, test, user } from "./hub.ts";

const field = "Message";
const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const bar = (page: Page) => page.getByText(/^This computer is offline$|^Your Tutti server does not answer$/);
const personOf = async (hub: Hub, name: string) =>
  (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === name).personId as string;

const stores = (db: string) => (db === "tutti-saved" ? ["answers", "files"] : ["sizes"]);

/** The names of all that the device keeps. */
const saved = (page: Page, store = "answers", db = "tutti-saved") =>
  page.evaluate(
    ([s, name, all]) =>
      new Promise<string[]>((done) => {
        const r = indexedDB.open(name, 1);
        r.onupgradeneeded = () => {
          for (const x of all) r.result.createObjectStore(x);
        };
        r.onsuccess = () => {
          const keys = r.result.transaction(s).objectStore(s).getAllKeys();
          keys.onsuccess = () => {
            r.result.close();
            done(keys.result.map(String));
          };
        };
      }),
    [store, db, stores(db)] as const,
  );

/** The text of the answers that the device keeps, for the names with this start. */
const savedText = (page: Page, start = "") =>
  page.evaluate(
    (start) =>
      new Promise<string>((done) => {
        const r = indexedDB.open("tutti-saved", 1);
        r.onsuccess = () => {
          const s = r.result.transaction("answers").objectStore("answers");
          const keys = s.getAllKeys();
          const all = s.getAll();
          all.onsuccess = () => {
            r.result.close();
            const texts = all.result.map((a: { data?: Uint8Array }, i) =>
              String(keys.result[i]).startsWith(start) && a.data ? new TextDecoder().decode(a.data) : "",
            );
            done(texts.join("\n"));
          };
        };
      }),
    start,
  );

/** Writes one value on the device, or removes it. A file is only its size. */
const put = (page: Page, db: string, store: string, key: string, value?: object) =>
  page.evaluate(
    ([db, store, key, value, all]) =>
      new Promise<void>((done) => {
        const r = indexedDB.open(db, 1);
        r.onupgradeneeded = () => {
          for (const x of all) r.result.createObjectStore(x);
        };
        r.onsuccess = () => {
          const s = r.result.transaction(store, "readwrite").objectStore(store);
          const file = value &&
            "bytes" in value && { ...value, data: new ArrayBuffer(value.bytes as number) };
          const q = value ? s.put(file || value, key) : s.delete(key);
          q.onsuccess = () => {
            r.result.close();
            done();
          };
        };
      }),
    [db, store, key, value, stores(db)] as const,
  );
const savedChats = async (page: Page) => (await saved(page)).filter((k) => /^Get(Person|Team)Chat/.test(k));

/** Waits until the device can open Tutti without the hub. */
async function ready(page: Page, hub: Hub) {
  const { chats } = await hub.call("ListChats");
  const count = chats.filter((c: { lastAt?: string }) => c.lastAt).length;
  await expect.poll(async () => (await savedChats(page)).length, { timeout: 15_000 }).toBe(count);
  await expect.poll(() => page.evaluate(() => caches.match("/").then(Boolean))).toBe(true);
}

test("without a connection, the user opens Tutti, reads, and writes", async ({
  page,
  hub,
  context,
}, info) => {
  test.slow(); // The page starts many times, and the computer of GitHub is slow.
  await ready(page, hub);
  await context.setOffline(true);
  await expect(bar(page)).toBeVisible();
  await page.reload();
  // This chat was never open on this device.
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("in the train");
  await expect(bar(page)).toBeVisible();
  await page.getByLabel(field, { exact: true }).fill("See you there");
  await page.screenshot({ path: info.outputPath("offline.png") });

  // The draft stays after a new start.
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("See you there");
  expect(await hub.sent()).toEqual([]);

  await context.setOffline(false);
  await expect(bar(page)).toHaveCount(0);
  // A draft is not a message that the user sent.
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:See you there"]);
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("See you there");
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("");
});

test("a message that the hub has is on its way, also when this device has no connection", async ({
  page,
  hub,
  context,
}) => {
  await ready(page, hub);
  const personId = await personOf(hub, "Bob Chen");
  const { messageId } = await hub.call("SendMessage", { personId, network: "sms", body: "On my way" });
  await expect.poll(hub.sent).toEqual(["sms:On my way"]);
  // The answer of the hub is from before the end of the send.
  const queued = async () => {
    const json = await hub.call("GetPersonChat", { personId });
    for (const m of json.messages) for (const d of m.deliveries ?? []) d.status = "DELIVERY_STATUS_QUEUED";
    return json;
  };
  let json = await queued();
  await page.route("**/GetPersonChat", (r) => r.fulfill({ json }));
  await page.reload();
  await row(page, "Bob Chen").click();
  const mine = messages(page).getByRole("article").filter({ hasText: "On my way" });
  await expect(mine.getByText("Sending", { exact: true })).toBeVisible();
  await context.setOffline(true);
  await expect(bar(page)).toBeVisible();
  // The hub sends it without this device, so nothing waits here.
  await expect(mine.getByText("Sending", { exact: true })).toBeVisible();
  await context.setOffline(false);
  await expect(bar(page)).toHaveCount(0);

  // The line keeps all that it tells more than the time.
  await hub.call("PinMessage", { messageId, pinned: true });
  json = await queued();
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(mine.getByText(/^\d\d:\d\d.*, pinned, waiting$/)).toBeVisible();
});

test("a chat from the device moves to its first new message when the hub answers", async ({
  page,
  hub,
  context,
}) => {
  await ready(page, hub);
  await context.setOffline(true);
  await page.reload();
  await row(page, "Carol Diaz").click();
  await expect(messages(page)).toBeVisible();
  const { person } = await hub.call("GetPersonChat", { personId: await personOf(hub, "Carol Diaz") });
  const { network, address } = person.identities[0];
  for (let i = 1; i <= 40; i++)
    await hub.call("Receive", { network, fromAddress: address, body: `Line ${i}.` });
  await context.setOffline(false);
  await expect(messages(page).getByText("Line 1.", { exact: true })).toBeInViewport();
  await expect(messages(page).getByText("Line 40.", { exact: true })).not.toBeInViewport();
  await expect(row(page, "Carol Diaz")).toHaveAccessibleName(/, \d+ unread$/);
});

test("the device keeps files, and nothing of a hidden chat", async ({ page, hub, context }) => {
  const passphrase = "open sesame";
  await ready(page, hub);
  const bob = await personOf(hub, "Bob Chen");
  expect(await saved(page)).toContain(`GetPersonChat/${bob}`);
  await page
    .getByRole("button", { name: /^Climbing gear/ })
    .first()
    .click();
  await hub.call("SetPassphrase", { new: passphrase });
  await hub.call("SetChatFlags", { personId: bob, flags: { hidden: true } });
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await expect.poll(() => saved(page)).not.toContain(`GetPersonChat/${bob}`);

  // The hidden chat is open now. Its messages and its draft stay in memory.
  await button(page, "Show hidden chats").click();
  await page.getByLabel("Passphrase", { exact: true }).fill(passphrase);
  await dialog(page).getByRole("button", { name: "Unlock", exact: true }).click();
  await row(page, "Bob Chen").click();
  await page.getByLabel(field, { exact: true }).fill("A secret");
  await expect(messages(page)).toContainText("in the train");
  expect(await saved(page)).not.toContain(`GetPersonChat/${bob}`);
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("A secret");
  await page.reload();
  await expect(row(page, "Carol Diaz")).toBeVisible();
  await context.setOffline(true);
  await page.reload();
  await expect(row(page, "Carol Diaz")).toBeVisible();
  await expect(row(page, "Bob Chen")).toHaveCount(0);
});

test("a log out, and the option of the device, remove the copy", async ({ page, hub, context }) => {
  test.slow(); // The page starts six times.
  await ready(page, hub);
  await openSettings(page, "Privacy and data");
  const option = page.getByRole("switch", { name: "Keep a copy on this device" });
  await option.click();
  await expect(option).toHaveAttribute("aria-checked", "false");
  await expect.poll(() => saved(page)).toEqual([]);
  await page.reload();
  await expect(row(page, "Bob Chen")).toBeVisible();
  await page.waitForTimeout(2500); // The copy starts after a moment.
  expect(await saved(page)).toEqual([]);
  await openSettings(page, "Privacy and data");
  await option.click();
  await button(page, "Chats").click();
  await page.reload();
  await ready(page, hub);

  await row(page, "Bob Chen").click();
  await page.getByLabel(field, { exact: true }).fill("Not ready");
  await openSettings(page, "Your account");
  await button(page, "Log out").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  expect(await saved(page)).toEqual([]);
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("Not ready");

  // A session that ended on a different device also removes it.
  await page.getByLabel("Name", { exact: true }).fill(user.name);
  await page.getByLabel("Password", { exact: true }).fill(user.password);
  await page.keyboard.press("Enter");
  await expect(row(page, "Bob Chen")).toBeVisible();
  await expect.poll(() => saved(page)).toContain("ListChats/{}");
  await context.clearCookies();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  expect(await saved(page)).toEqual([]);
});

test("the lock of the screen covers the copy, also when a different device turned it on", async ({
  page,
  hub,
  context,
}) => {
  await ready(page, hub);
  const lock = page.getByRole("region", { name: "Lock", exact: true });
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage)) if (k.endsWith("last-touch")) localStorage.setItem(k, "1");
  });
  await page.goto("about:blank");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, lockMinutes: 5 } });
  await hub.call("SetPassphrase", { new: "open sesame" });
  await page.goto(hub.url);
  await expect(lock).toBeVisible();
  await context.setOffline(true);
  await page.reload();
  await expect(lock).toBeVisible();
  await expect(row(page, "Bob Chen")).toHaveCount(0);
});

test("a lock without a connection removes the hidden chats from the screen", async ({
  page,
  hub,
  context,
}) => {
  const passphrase = "open sesame";
  await ready(page, hub);
  const bob = await personOf(hub, "Bob Chen");
  await hub.call("SetPassphrase", { new: passphrase });
  await hub.call("SetChatFlags", { personId: bob, flags: { hidden: true } });
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await button(page, "Show hidden chats").click();
  await page.getByLabel("Passphrase", { exact: true }).fill(passphrase);
  await dialog(page).getByRole("button", { name: "Unlock", exact: true }).click();
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("in the train");

  await context.setOffline(true);
  await button(page, "Lock hidden chats").click();
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await expect(page.getByText("in the train")).toHaveCount(0);
  await expect(page.getByText("Bob Chen")).toHaveCount(0);
  await expect(button(page, "Lock hidden chats")).toHaveCount(0);
});

test("two windows keep the drafts of each other, and a text that one sent is new in the other", async ({
  page,
  hub,
  context,
}) => {
  const text = (p: Page) => p.getByLabel(field, { exact: true });
  await row(page, "Bob Chen").click();
  await text(page).fill("hello");
  const other = await context.newPage();
  await other.goto(hub.url);
  await row(other, "Carol Diaz").click();
  await text(other).fill("for Carol");
  await row(page, "Climbing gear").first().click();
  await text(page).fill("for the team");
  // The second window writes its own drafts, and those of the first one stay.
  await text(other).fill("for Carol, again");
  const drafts = () => page.evaluate(() => localStorage.getItem("tutti-drafts") ?? "");
  await expect.poll(drafts).toContain("for Carol, again");
  expect(await drafts()).toContain("for the team");
  expect(await drafts()).toContain("hello");
  // The list of the chats loads again before this window hears of a newer draft.
  const write = (from: string, to: string) =>
    page.evaluate(
      ([from = "", to = ""]) => {
        const all = localStorage.getItem("tutti-drafts") ?? "";
        localStorage.setItem("tutti-drafts", all.replace(from, to));
      },
      [from, to],
    );
  await write("hello", "hello again");
  await hub.call("Receive", { network: "slack", fromAddress: "U0CAROL", body: "Are you there?" });
  await expect(row(page, "Carol Diaz")).toContainText("Are you there?");
  expect(await drafts()).toContain("hello again");
  await write("hello again", "hello");

  // The two windows show the same draft. The first one sends it.
  await row(other, "Bob Chen").click();
  await expect(text(other)).toHaveValue("hello");
  await row(page, "Bob Chen").click();
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:hello"]);
  await expect.poll(drafts).not.toContain("hello");
  await text(other).fill("a new question");
  await button(other, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:hello", "sms:a new question"]);
  await expect(text(other)).toHaveValue("");
});

test("a text that a different window sent goes one time, also when this window sends it again", async ({
  page,
  hub,
  context,
}) => {
  const text = (p: Page) => p.getByLabel(field, { exact: true });
  await row(page, "Bob Chen").click();
  await text(page).fill("hello");
  const other = await context.newPage();
  await other.goto(hub.url);
  await row(other, "Bob Chen").click();
  await expect(text(other)).toHaveValue("hello");
  const mark = row(other, "Bob Chen").locator('path[d^="M4 5h12M4 9h7"]');
  await expect(mark).toHaveCount(1);
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:hello"]);
  // The second window knows that the draft left, and its field still has the text.
  await expect(mark).toHaveCount(0);
  await expect(text(other)).toHaveValue("hello");
  await button(other, "Send by SMS").click();
  await expect(text(other)).toHaveValue("");
  expect(await hub.sent()).toEqual(["sms:hello"]);
  // The next text of this window is a new message.
  await text(other).fill("and one more");
  await button(other, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:hello", "sms:and one more"]);
});

test("a draft from an older version keeps its text, and so do the ones after it", async ({ page }) => {
  const text = page.getByLabel(field, { exact: true });
  for (const [name, draft] of [
    ["Bob Chen", "an answer"],
    ["Carol Diaz", "a question"],
  ] as const) {
    await row(page, name).click();
    await text.fill(draft);
  }
  const drafts = () => page.evaluate(() => localStorage.getItem("tutti-drafts") ?? "{}");
  await expect.poll(drafts).toContain("a question");
  await page.evaluate(() => {
    const all = JSON.parse(localStorage.getItem("tutti-drafts") ?? "{}");
    // The reactions had only names, without the persons.
    for (const d of Object.values<{ reply?: object }>(all))
      d.reply = { id: "old", body: "Lunch?", reactions: [{ emoji: "👍", names: ["Alice"] }] };
    localStorage.setItem("tutti-drafts", JSON.stringify(all));
  });
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(text).toHaveValue("an answer");
  await row(page, "Carol Diaz").click();
  await expect(text).toHaveValue("a question");
});

test("a possibly sent draft of an older version does not leave a second time", async ({ page, hub }) => {
  const text = page.getByLabel(field, { exact: true });
  const drafts = () => page.evaluate(() => localStorage.getItem("tutti-drafts") ?? "{}");
  await row(page, "Bob Chen").click();
  await text.fill("hello");
  await expect.poll(drafts).toContain("hello");
  const [[chat, draft]] = Object.entries<{ picked: string }>(JSON.parse(await drafts())) as [
    [string, { picked: string }],
  ];
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:hello"]);
  await expect.poll(drafts).toBe("{}");
  // The older version had no subject.
  const possiblySent = { text: "hello", target: draft.picked, files: [] };
  await page.evaluate(
    (all) => localStorage.setItem("tutti-drafts", all),
    JSON.stringify({ [chat]: { ...draft, possiblySent } }),
  );
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(text).toHaveValue("hello");
  await button(page, "Send by SMS").click();
  await expect(text).toHaveValue("");
  expect(await hub.sent()).toEqual(["sms:hello"]);
});

test("a new chat list does not bring back a draft that a different window sent", async ({
  page,
  hub,
  context,
}) => {
  await row(page, "Bob Chen").click();
  await page.getByLabel(field, { exact: true }).fill("hello");
  const other = await context.newPage();
  // A slow computer tells this window late that the draft left.
  await other.addInitScript(() =>
    window.addEventListener("storage", (e) => e.stopImmediatePropagation(), { capture: true }),
  );
  await other.goto(hub.url);
  await expect(row(other, "Bob Chen")).toBeVisible();
  await button(page, "Send by SMS").click();
  await expect(row(other, "Bob Chen")).toContainText("hello");
  expect(await page.evaluate(() => localStorage.getItem("tutti-drafts") ?? "")).not.toContain("hello");
});

test("the draft of a thread stays on the disk for each team of a chat", async ({ page, hub }) => {
  const disk = () => page.evaluate(() => localStorage.getItem("tutti-drafts") ?? "");
  // Two groups with the same people are one chat. The list names it with one of them.
  for (const body of ["Where do we meet?", "And at what time?"]) {
    const { groupId } = await hub.call("CreateGroup", {
      network: "slack",
      title: "Desk",
      members: [{ address: "U1", name: "Sam Fox" }],
    });
    await hub.call("Receive", { network: "slack", groupId, fromAddress: "U1", body });
  }
  await expect(row(page, "Desk")).toHaveCount(1);
  await row(page, "Desk").click();
  const reply = page.getByLabel("Reply in this thread", { exact: true });
  const one = (body: string) => messages(page).getByRole("article").filter({ hasText: body });
  await one("Where do we meet?").hover();
  await one("Where do we meet?").getByLabel("Reply in a thread").click();
  await reply.fill("In the hall");
  await expect.poll(disk).toContain("In the hall");
  await one("And at what time?").hover();
  await one("And at what time?").getByLabel("Reply in a thread").click();
  await expect(reply).toHaveValue("");
  await reply.fill("At nine");
  await expect.poll(disk).toContain("At nine");
  expect(await disk()).toContain("In the hall");
});

test("a chat that ends with an answer to only one person of an email is not loaded again", async ({
  page,
  hub,
}) => {
  const mail = { network: "email:me@northlight.example", fromAddress: "ines@northlight.example" };
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  await hub.call("Receive", { ...mail, fromName: "Inès Carrel", subject: "Hello", body: "Only for you." });
  await hub.call("Receive", {
    ...mail,
    fromName: "Inès Carrel",
    subject: "Lease for rue Oberkampf",
    body: "Here is the lease.",
    copy: [{ address: "camille@agence.example", name: "Camille Roy" }],
  });
  await page.getByRole("button", { name: /^Inès Carrel, Camille Roy: Lease for rue Oberkampf/ }).click();
  await button(page, "Reply to only Inès").click();
  await page.getByLabel(field, { exact: true }).fill("Between us");
  await button(page, "Send by email to Only Inès").click();
  await expect(messages(page)).toContainText("Only Inès got this");
  // The chat with Inès shows this answer after her last message, and the list does not count it.
  const ines = await personOf(hub, "Inès Carrel");
  await expect
    .poll(() => savedText(page, `GetPersonChat/${ines}`), { timeout: 15_000 })
    .toContain("Between us");
  await ready(page, hub);

  const loads: string[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/GetPersonChat")) loads.push(r.postData() ?? "");
  });
  await page.reload();
  await expect(row(page, "Inès Carrel").first()).toBeVisible();
  await page.waitForTimeout(4000); // The device looks at its copies after a moment.
  expect(loads.filter((body) => body.includes(ines))).toEqual([]);
});

test("the draft of a chat that hides while the hidden chats are locked leaves the disk", async ({
  page,
  hub,
}) => {
  const disk = () => page.evaluate(() => JSON.stringify(localStorage));
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "Desk",
    members: [{ address: "U1", name: "Sam Fox" }],
  });
  await hub.call("Receive", { network: "slack", groupId, fromAddress: "U1", body: "Where do we meet?" });
  await hub.call("SetPassphrase", { new: "open sesame" });
  await row(page, "Desk").click();
  await messages(page).getByText("Where do we meet?").hover();
  await button(page, "Reply in a thread").click();
  await page.getByLabel("Reply in this thread", { exact: true }).fill("In the secret room");
  await row(page, "Bob Chen").click();
  await page.getByLabel(field, { exact: true }).fill("A secret plan");
  await expect.poll(disk).toContain("A secret plan");
  expect(await disk()).toContain("In the secret room");

  const { chats } = await hub.call("ListChats");
  const desk = chats.find((c: { title: string }) => c.title === "Desk").teamId;
  await hub.call("SetChatFlags", { personId: await personOf(hub, "Bob Chen"), flags: { hidden: true } });
  await hub.call("SetChatFlags", { teamId: desk, flags: { hidden: true } });
  await expect(row(page, "Bob Chen")).toHaveCount(0);
  await expect(row(page, "Desk")).toHaveCount(0);
  await expect.poll(disk).not.toContain("A secret plan");
  await expect.poll(disk).not.toContain("In the secret room");
});

test("the threads of a chat that hides leave the device, also without a copy of the chat", async ({
  page,
  hub,
}) => {
  const words = "Here is the first page";
  await ready(page, hub);
  await button(page, "Threads").click();
  await expect(page.getByRole("region", { name: "Thread in Carol Diaz" })).toContainText(words);
  await button(page, "Chats").click();
  await expect(row(page, "Bob Chen")).toBeVisible();
  // As for a chat that is not one of the newest: the device has no copy of it.
  const carol = await personOf(hub, "Carol Diaz");
  await put(page, "tutti-saved", "answers", `GetPersonChat/${carol}`);
  await expect.poll(() => savedText(page, "ListThreads")).toContain(words);

  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", { personId: carol, flags: { hidden: true } });
  await expect(row(page, "Carol Diaz")).toHaveCount(0);
  await expect.poll(() => savedText(page), { timeout: 15_000 }).not.toContain(words);
});

test("the copy of a chat follows an edit, and a deletion while Tutti was closed", async ({ page, hub }) => {
  await ready(page, hub);
  const bob = await personOf(hub, "Bob Chen");
  const copy = () => savedText(page, `GetPersonChat/${bob}`);
  const got = await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000003",
    body: "The code is 1234",
  });
  await expect.poll(copy, { timeout: 15_000 }).toContain("The code is 1234");
  // The time of the last message and the number of new ones stay the same.
  await hub.call("EditReceived", { network: "sms", ...got, body: "The code is gone" });
  await expect.poll(copy, { timeout: 15_000 }).toContain("The code is gone");

  const { messages: all } = await hub.call("GetPersonChat", { personId: bob });
  const last = all.at(-1).id;
  await hub.call("MarkRead", { personId: bob, lastMessageId: last });
  const unread = async () =>
    (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === "Bob Chen").unread ?? 0;
  await expect.poll(unread).toBe(0);
  await page.waitForTimeout(3000); // The copy follows after a moment.
  await page.goto("about:blank");
  await hub.call("DeleteMessage", { messageId: last });
  await page.goto(hub.url);
  await expect(row(page, "Bob Chen")).toBeVisible();
  await expect.poll(copy, { timeout: 15_000 }).not.toContain("The code is gone");
});

test("the oldest files make place for a new one, and no file is read or written for that", async ({
  page,
  hub,
}) => {
  const photo =
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
  const calls = (name: string) =>
    page.evaluate((n) => (window as unknown as { calls: string[] }).calls.filter((c) => c === n), name);
  await page.addInitScript(() => {
    const calls: string[] = [];
    Object.assign(window, { calls });
    for (const name of ["getAll", "put"] as const) {
      const real = IDBObjectStore.prototype[name] as (...args: unknown[]) => IDBRequest;
      Object.assign(IDBObjectStore.prototype, {
        [name](this: IDBObjectStore, ...args: unknown[]) {
          calls.push(`${this.transaction.db.name}/${this.name}.${name}`);
          return real.apply(this, args);
        },
      });
    }
  });
  await page.reload();
  await expect(row(page, "Bob Chen")).toBeVisible();
  // One file is over the limit by itself. One is from a version that kept no sizes.
  await put(page, "tutti-saved", "files", "old", { type: "text/plain", bytes: 10, used: 1 });
  await put(page, "tutti-sizes", "sizes", "old", { size: 300_000_001, used: 1 });
  await put(page, "tutti-saved", "files", "early", { type: "text/plain", bytes: 20, used: 2 });
  await page.evaluate(() => (window as unknown as { calls: string[] }).calls.splice(0));
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33699999999",
    fromName: "Nora Photo",
    body: "Look at these",
    files: [
      { name: "one.png", mediaType: "image/png", data: photo },
      { name: "two.png", mediaType: "image/png", data: photo },
    ],
  });
  await row(page, "Nora Photo").click();
  await expect.poll(() => saved(page, "files"), { timeout: 15_000 }).not.toContain("old");
  const kept = await saved(page, "files");
  expect(kept).toContain("early");
  expect(kept.length).toBeGreaterThanOrEqual(3);
  await expect.poll(() => saved(page, "sizes", "tutti-sizes")).toEqual(expect.arrayContaining(kept));
  expect(await saved(page, "sizes", "tutti-sizes")).not.toContain("old");
  expect(await calls("tutti-saved/files.getAll")).toEqual([]);

  // A file from the device shows again, and only its time of use changes.
  await page.reload();
  await row(page, "Nora Photo").click();
  await expect.poll(async () => (await calls("tutti-sizes/sizes.put")).length).toBeGreaterThanOrEqual(2);
  expect(await calls("tutti-saved/files.put")).toEqual([]);
});

test("a search in a closed space keeps the copy and the drafts of the open one", async ({ page, hub }) => {
  const { accounts } = await hub.call("ListAccounts");
  const isWork = (a: { network: string }) => ["slack", "email"].includes(a.network);
  const save = async (name: string, list: { id: string }[]) =>
    (await hub.call("SaveSpace", { space: { name, accountIds: list.map((a) => a.id) } })).space.id;
  await save(
    "Work",
    accounts.filter((a: { network: string }) => isWork(a)),
  );
  const home = await save(
    "Private",
    accounts.filter((a: { id: string; network: string }) => a.id && !isWork(a)),
  );
  await hub.call("OpenSpace", { spaceId: home });
  const bob = `GetPersonChat/${await personOf(hub, "Bob Chen")}`;
  await expect.poll(() => saved(page), { timeout: 15_000 }).toContain(bob);

  const list = page.getByLabel("Find a chat");
  await list.fill("bob");
  await list.press("Enter");
  const answer = page.waitForResponse(
    (r) => r.url().endsWith("/ListChats") && r.request().postData()?.includes("spaceId") === true,
  );
  await page.getByRole("group", { name: "Where to search" }).getByRole("button", { name: "Work" }).click();
  await answer;
  await page.waitForTimeout(2500); // The device cleans its copy a moment after a new list.
  expect(await saved(page)).toContain(bob);

  await page.getByRole("group", { name: "Where to search" }).getByRole("button", { name: "Private" }).click();
  await page.getByRole("list", { name: "People" }).getByRole("button", { name: "Bob Chen" }).click();
  await page.getByLabel(field, { exact: true }).fill("See you at the station");
  await page.waitForTimeout(1000); // The draft goes to the disk.
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("See you at the station");
});
