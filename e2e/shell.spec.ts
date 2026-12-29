import type { Page } from "@playwright/test";
import { button, expect, messages, openSettings, test } from "./hub.ts";

type Calls = { name: string; args: unknown[] }[];

/** Does what the Android app does, and keeps each call. */
async function useShell(page: Page, target = "") {
  await page.addInitScript((first) => {
    const calls: Calls = [];
    let next = first;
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
          next = "";
          return t;
        },
        ...Object.fromEntries(
          ["notify", "saveStart", "savePart", "saveEnd", "colors"].map((n) => [n, keep(n)]),
        ),
      },
    });
  }, target);
  await page.reload();
}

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
  await page.getByRole("button", { name: /^Next message: / }).click();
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

test("the phone app shows the notifications and saves the files", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const bob = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  await useShell(page, `personId/${bob}`);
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
      silent: false,
      local: true,
      public: true,
      buttons: [
        { id: "draft", label: "Draft a reply", opens: true },
        { id: "read", label: "Mark as read", opens: false },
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
  const status = page.getByRole("status").filter({ hasText: "version" });
  await expect(status).toHaveText("You have the latest version.");

  await page.route("**/", (r) => r.abort());
  await button(page, "Look for a new version").click();
  await expect(page.getByText("Tutti does not answer.")).toBeVisible();
  await page.unroute("**/");

  // The hub now has a page with a different script and a different version.
  await page.route("**/", async (r) => {
    const answer = await r.fetch();
    const body = (await answer.text())
      .replace("</body>", '<script src="/new.js"></script></body>')
      .replace(/content="0\.1\.\d+"/, 'content="0.1.9999"');
    await r.fulfill({ response: answer, body });
  });
  await button(page, "Look for a new version").click();
  await expect(page.getByText(/^Tutti 0\.1\.9999 is ready/)).toBeVisible();
  await page.screenshot({ path: info.outputPath("version.png") });
  await button(page, "Load the latest version").click();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await openSettings(page, "Version");
  await expect(page.getByText("Tutti 0.1.9999", { exact: true })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});
