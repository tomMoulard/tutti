import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, messages, openSettings, test, user } from "./hub.ts";

const field = "Message";
const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const bar = (page: Page) => page.getByText("No connection to Tutti.");
const personOf = async (hub: Hub, name: string) =>
  (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === name).personId as string;

/** The names of all that the device keeps. */
const saved = (page: Page, store = "answers") =>
  page.evaluate(
    (s) =>
      new Promise<string[]>((done) => {
        const r = indexedDB.open("tutti-saved", 1);
        r.onupgradeneeded = () => {
          for (const x of ["answers", "files"]) r.result.createObjectStore(x);
        };
        r.onsuccess = () => {
          const all = r.result.transaction(s).objectStore(s).getAllKeys();
          all.onsuccess = () => {
            r.result.close();
            done(all.result.map(String));
          };
        };
      }),
    store,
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
  await button(page, "Send by SMS").click();
  await expect(page.getByRole("alert")).toContainText("Tutti cannot reach the hub.");

  // The draft stays after a new start.
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("See you there");
  expect(await hub.sent()).toEqual([]);

  await context.setOffline(false);
  await expect(bar(page)).toHaveCount(0);
  // Tutti does not send by itself.
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send by SMS").click();
  await expect.poll(hub.sent).toEqual(["sms:See you there"]);
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("See you there");
  await expect(page.getByLabel(field, { exact: true })).toHaveValue("");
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
