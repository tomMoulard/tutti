import { readFile } from "node:fs/promises";
import type { Page } from "@playwright/test";
import { button, dialog, expect, leaveFirstScreen, openNetwork, test } from "./hub.ts";

type Wish = { name: string; start: string; needed: string[] };
type Answer = { cookies?: Record<string, string>; error?: string };

/** Acts as the Android app. */
async function useAndroid(page: Page, open?: (wish: Wish) => Promise<Answer>, close = () => {}) {
  await page.exposeFunction("closeWindow", close);
  if (open) await page.exposeFunction("openWindow", (wish: string) => open(JSON.parse(wish)));
  await page.addInitScript((opens) => {
    const app = globalThis as unknown as {
      openWindow: (wish: string) => Promise<Answer>;
      closeWindow: () => void;
      tuttiLoggedIn: (answer: Answer) => void;
    };
    const nothing = () => undefined;
    const openLogin = (wish: string) => void app.openWindow(wish).then((answer) => app.tuttiLoggedIn(answer));
    Object.assign(globalThis, {
      TuttiShell: {
        looks: () => true,
        notifyState: () => "denied",
        takeTarget: () => "",
        colors: nothing,
        ...(opens && { openLogin, closeLogin: () => app.closeWindow() }),
      },
    });
  }, Boolean(open));
  await page.reload();
}

/** Acts as the Mac app or the iPhone app, with its real page.js. */
async function useApple(page: Page, open: (wish: Wish) => Promise<Answer>) {
  await page.exposeFunction("openWindow", async (wish: string) =>
    JSON.stringify(await open(JSON.parse(wish))),
  );
  const app = `var tuttiPermission = "denied";
    window.webkit = { messageHandlers: { tutti: { postMessage: ({ kind, id, wish }) => {
      if (kind === "login") openWindow(wish).then((answer) => tuttiLoginEnded(id, answer));
    } } } };`;
  await page.addInitScript({ content: app + (await readFile("../apps/apple/page.js", "utf8")) });
  await page.reload();
}

test.describe("in the apps", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user logs in to X on its page, and only the hub gets the cookies", async ({ page }, info) => {
    const wishes: Wish[] = [];
    await useAndroid(page, async (wish) => {
      wishes.push(wish);
      return { cookies: { auth_token: "new", ct0: "c", twid: "u%3D1" } };
    });
    await expect(page.getByRole("region", { name: "X", exact: true })).toContainText(
      "Log in on its own page",
    );
    await expect(page.getByRole("region", { name: "Discord", exact: true })).toContainText(
      "Copy a request from your browser",
    );
    await button(page, "Connect X").click();
    const form = dialog(page);
    await expect(form).toContainText("X does not permit this. It can lock or close your account.");
    await expect(form).toContainText("Tutti does not see your password.");
    await expect(form).not.toContainText("developer tools");
    await expect(form.getByLabel("The copied request")).toHaveCount(0);
    await page.screenshot({ path: info.outputPath("form.png") });
    const connect = page.waitForRequest("**/ConnectAccount");
    await form.getByRole("button", { name: "Log in to X" }).click();
    const sent = (await connect).postData();
    expect(sent).toContain("auth_token=new; ct0=c; twid=u%3D1");
    expect(sent).toContain("User-Agent: Mozilla/5.0");
    expect(wishes).toMatchObject([
      { name: "X", start: "https://x.com/i/flow/login", needed: ["auth_token", "ct0", "twid"] },
    ]);
    await expect(form).toHaveCount(0);
    expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("auth_token");
    await leaveFirstScreen(page);
    await openNetwork(page, "X");
    await expect(page.getByRole("group", { name: "@ada" })).toBeVisible();
  });

  test("a login that does not end tells the reason, and the user can still paste", async ({ page }, info) => {
    const answers: Answer[] = [
      {},
      { error: "The login took longer than 15 minutes. The page did not give twid." },
      { cookies: { auth_token: "old", ct0: "c", twid: "u%3D1" } },
    ];
    await useAndroid(page, async () => answers.shift() ?? {});
    await button(page, "Connect X").click();
    const form = dialog(page);
    const logIn = form.getByRole("button", { name: "Log in to X" });
    await logIn.click();
    await expect.poll(() => answers.length).toBe(2);
    await expect(logIn).toBeEnabled();
    await expect(form.getByRole("alert")).toHaveCount(0);
    await logIn.click();
    await expect(form).toContainText("The page did not give twid.");
    await page.screenshot({ path: info.outputPath("late.png") });
    await logIn.click();
    await expect(form).toContainText("X closed the session, so log in again");
    await form.getByRole("button", { name: "Paste a request" }).click();
    await form.getByLabel("The copied request").fill("auth_token=new; ct0=c; twid=u%3D1");
    await form.getByRole("button", { name: "Connect X" }).click();
    await expect(form).toHaveCount(0);
  });

  test("the Mac app logs in to Google for the SMS, then shows the emoji", async ({ page }, info) => {
    const names = ["SID", "HSID", "SSID", "OSID", "APISID", "SAPISID"];
    const cookies = Object.fromEntries(names.map((name) => [name, "1"]));
    await useApple(page, async () => ({ cookies }));
    await button(page, "Connect SMS").click();
    const form = dialog(page);
    await expect(form).toContainText("Device pairing");
    await page.screenshot({ path: info.outputPath("form.png") });
    await form.getByRole("button", { name: "Log in to Google" }).click();
    await expect(form).toContainText("🦊");
    await expect(form).toHaveCount(0);
  });

  test("a cancel closes the login window, and its cookies go nowhere", async ({ page }) => {
    const { promise: answer, resolve: logIn } = Promise.withResolvers<Answer>();
    let closed = 0;
    let connects = 0;
    page.on("request", (r) => {
      if (r.url().endsWith("/ConnectAccount")) connects++;
    });
    await useAndroid(
      page,
      () => answer,
      () => void closed++,
    );
    await button(page, "Connect X").click();
    const form = dialog(page);
    await form.getByRole("button", { name: "Log in to X" }).click();
    await expect(form.getByRole("button", { name: "Please wait" })).toBeVisible();
    await form.getByRole("button", { name: "Cancel" }).click();
    await expect(form).toHaveCount(0);
    await expect.poll(() => closed).toBe(1);
    logIn({ cookies: { auth_token: "new", ct0: "c", twid: "u%3D1" } });
    await leaveFirstScreen(page);
    await openNetwork(page, "X");
    await page.waitForTimeout(500);
    expect(connects).toBe(0);
  });

  test("a new login on a Mac does not get the answer of the old window", async ({ page }) => {
    await useApple(page, async () => ({}));
    const answers = await page.evaluate(async () => {
      type Sent = { kind: string; id: string };
      const app = globalThis as unknown as {
        webkit: { messageHandlers: { tutti: { postMessage: (sent: Sent) => void } } };
        tuttiOpenLogin: (wish: string) => Promise<Answer>;
        tuttiLoginEnded: (id: string, answer: string) => void;
      };
      // Page.swift closes the old window before it opens a new one.
      const open: string[] = [];
      app.webkit.messageHandlers.tutti.postMessage = ({ id }) => {
        const old = open.pop();
        if (old) app.tuttiLoginEnded(old, "{}");
        open.push(id);
      };
      const logins = [app.tuttiOpenLogin("X"), app.tuttiOpenLogin("LinkedIn")];
      app.tuttiLoginEnded(open[0] ?? "", '{"cookies":{"li_at":"1"}}');
      return Promise.all(logins);
    });
    expect(answers).toEqual([{}, { cookies: { li_at: "1" } }]);
  });

  test("an old app and a browser tell which app opens the page", async ({ page }) => {
    await button(page, "Connect Messenger").click();
    const form = dialog(page);
    await expect(form).toContainText("The Tutti app for Android, Mac, or iPhone opens the login page");
    await expect(form.getByLabel("The copied request")).toBeVisible();
    await useAndroid(page);
    await button(page, "Connect Messenger").click();
    await expect(form).toContainText("Install the new one to log in without a paste.");
    await expect(form.getByLabel("The copied request")).toBeVisible();
  });
});
