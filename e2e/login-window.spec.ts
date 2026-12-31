import { readFile } from "node:fs/promises";
import type { Browser, Page } from "@playwright/test";
import { button, dialog, expect, openNetwork, test } from "./hub.ts";

type Wish = { name: string; start: string; site: string; needed: string[]; optional: string[] };
type Answer = { cookies?: Record<string, string>; error?: string };

const password = "The password of the network";

/** Acts as the login window: the user logs in on a simulated website, which has its own cookies. */
async function logInThere(browser: Browser, wish: Wish, values: Record<string, string>): Promise<Answer> {
  const context = await browser.newContext();
  await context.route("**/*", async (route) => {
    const sends = route.request().method() === "POST";
    const cookies = Object.entries({ ...values, tracking: "private" }).map(
      ([name, value]) => `${name}=${value}; Path=/; Secure; HttpOnly`,
    );
    await route.fulfill({
      contentType: "text/html",
      headers: sends ? { "set-cookie": cookies.join("\n") } : {},
      body: sends
        ? "Welcome"
        : `<form method="post" action="${wish.site}"><label>Password <input type="password" name="p"></label><button>Log in</button></form>`,
    });
  });
  const page = await context.newPage();
  await page.goto(wish.start);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Log in" }).click();
  await expect(page.getByText("Welcome")).toBeVisible();
  const wanted = [...wish.needed, ...wish.optional];
  const all = (await context.cookies(wish.site)).filter((c) => wanted.includes(c.name));
  await context.close();
  return { cookies: Object.fromEntries(all.map((c) => [c.name, c.value])) };
}

/** Acts as the Android app. */
async function useAndroid(page: Page, open?: (wish: Wish) => Promise<Answer>) {
  if (open) await page.exposeFunction("openWindow", (wish: string) => open(JSON.parse(wish)));
  await page.addInitScript((opens) => {
    const app = globalThis as unknown as {
      openWindow: (wish: string) => Promise<Answer>;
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
        ...(opens && { openLogin }),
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
    window.webkit = { messageHandlers: { tutti: { postMessage: ({ kind, wish }) => {
      if (kind === "login") openWindow(wish).then((answer) => tuttiLoginEnded(answer));
    } } } };`;
  await page.addInitScript({ content: app + (await readFile("../apps/apple/page.js", "utf8")) });
  await page.reload();
}

test.describe("in the apps", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user logs in to X on its page, and Tutti gets only the cookies of the login", async ({
    page,
    browser,
  }, info) => {
    const values = { auth_token: "new", ct0: "c", twid: "u%3D1" };
    await useAndroid(page, (wish) => logInThere(browser, wish, values));
    await expect(page.getByRole("region", { name: "X", exact: true })).toContainText(
      "Log in on its own page",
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
    expect(sent).not.toContain("tracking");
    expect(sent).not.toContain(password);
    await expect(form).toHaveCount(0);
    expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain("auth_token");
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

  test("the Mac app logs in to Google for the SMS, then shows the emoji", async ({ page, browser }, info) => {
    const names = ["SID", "HSID", "SSID", "OSID", "APISID", "SAPISID"];
    const values = Object.fromEntries(names.map((name) => [name, "1"]));
    await useApple(page, (wish) => logInThere(browser, wish, values));
    await button(page, "Connect SMS").click();
    const form = dialog(page);
    await expect(form).toContainText("Device pairing");
    await page.screenshot({ path: info.outputPath("form.png") });
    await form.getByRole("button", { name: "Log in to Google" }).click();
    await expect(form).toContainText("🦊");
    await expect(form).toHaveCount(0);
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
