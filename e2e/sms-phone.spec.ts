import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  leaveFirstScreen,
  openNetwork,
  openSettings,
  test,
} from "./hub.ts";

type Sms = { address: string; body: string; at: number; mine?: boolean; read?: boolean; ref?: string };
type Order = { id: string; to: string; body?: string };

/**
 * Makes the page the one of an Android phone with SMS, and does what apps/android/src/app/tutti/Texts.java does.
 * It lives outside of the page, as the app does.
 */
async function usePhone(page: Page, hub: Hub, answers: boolean[]) {
  const phone = { sent: [] as string[], settings: 0, news: [] as Sms[], stopped: 0 };
  let line = new AbortController();
  let results: Json[] = [];
  let secret = "";
  const request = (body?: string) =>
    fetch(`${hub.url}/phone/sms`, {
      method: body ? "POST" : "GET",
      body,
      headers: { Authorization: `Bearer ${secret}` },
      signal: line.signal,
    });
  const obey = ({ id, to, body }: Order): Json => {
    if (body === undefined) return { id, messages: [] };
    phone.sent.push(`${to}: ${body}`);
    return { id, message: { address: to, body, at: Date.now(), mine: true, read: true, ref: id } };
  };
  const report = async () => {
    const res = await request(JSON.stringify({ region: "FR", messages: phone.news, results }));
    if (!res.ok) return;
    const { orders, refused } = (await res.json()) as { orders: Order[]; refused: boolean };
    if (!refused) phone.news = [];
    results = orders.map(obey);
    if (results.length > 0) await report();
  };
  const listen = async () => {
    try {
      for await (const part of (await request()).body ?? []) {
        if (Buffer.from(part).toString().includes("data:")) await report();
      }
    } catch {
      // The test or the page ended it.
    }
  };
  const stop = () => {
    phone.stopped++;
    line.abort();
  };
  await page.exposeFunction("phoneAnswers", () => answers.shift() ?? false);
  await page.exposeFunction("phoneSettings", () => void phone.settings++);
  await page.exposeFunction("phoneStop", stop);
  await page.exposeFunction("phoneStart", (now: string) => {
    secret = now;
    line = new AbortController();
    void listen();
  });
  await page.addInitScript(() => {
    const g = globalThis as Json;
    let allowed = false;
    g.allow = () => {
      allowed = true;
    };
    g.TuttiShell = {
      looks: () => false,
      notifyState: () => "denied",
      takeTarget: () => "",
      colors: () => undefined,
      phoneName: () => "Pixel 8",
      mayUseSms: () => allowed,
      askForSms: async () => {
        allowed ||= await g.phoneAnswers();
        g.tuttiSms(allowed);
      },
      startSms: (secret: string) => void g.phoneStart(secret),
      stopSms: () => void g.phoneStop(),
      openSettings: () => void g.phoneSettings(),
    };
  });
  await page.reload();
  return phone;
}

test.describe("on an Android phone", () => {
  test.use({ simulated: false, bridges: "bridges", viewport: { width: 390, height: 844 } });

  test("the phone carries its own SMS", async ({ page, hub }, info) => {
    const phone = await usePhone(page, hub, [true]);
    phone.news = [{ address: "06 00 00 00 01", body: "Beer tonight?", at: Date.now() }];
    await button(page, "Connect SMS").click();
    const form = dialog(page);
    await expect(form.getByRole("heading", { name: "SMS on this phone" })).toBeVisible();
    await expect(form).toContainText("Only when you press send, with your phone plan");
    await page.screenshot({ path: info.outputPath("ask.png") });
    await button(page, "Continue").click();
    const works = form.getByRole("status");
    await expect(works).toContainText("SMS works on this phone");
    expect((await works.boundingBox())?.height).toBeCloseTo(70, 0);
    expect((await works.getByText("SMS works on this phone").boundingBox())?.x).toBe(64);
    await page.screenshot({ path: info.outputPath("works.png") });
    await button(page, "Done").click();
    await expect(form).toHaveCount(0);

    await button(page, /^Open Tutti|^Done|^Continue/)
      .first()
      .click();
    await button(page, /^\+33 6 00 00 00 01, SMS/).click();
    await page.getByRole("textbox", { name: /^Message/ }).fill("Yes");
    await button(page, "Send by SMS").click();
    await expect.poll(() => phone.sent).toEqual(["+33600000001: Yes"]);
    await page.screenshot({ path: info.outputPath("chat.png") });
  });

  test("the phone stops when the user logs out", async ({ page, hub }) => {
    const phone = await usePhone(page, hub, [true]);
    await button(page, "Connect SMS").click();
    await button(page, "Continue").click();
    await expect(dialog(page).getByRole("status")).toContainText("SMS works on this phone");
    await button(page, "Done").click();
    await leaveFirstScreen(page);
    await openNetwork(page, "SMS");
    await expect(page.getByRole("group", { name: "Pixel 8" })).toBeVisible();
    await button(page, "Back").click();
    await button(page, "Back").click();
    await openSettings(page, "Account");
    await button(page, "Log out").click();
    await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
    expect(phone.stopped).toBeGreaterThan(0);
  });

  test("a phone without the permission tells where to allow it", async ({ page, hub }, info) => {
    const phone = await usePhone(page, hub, [false]);
    await button(page, "Connect SMS").click();
    await button(page, "Continue").click();
    await expect(page.getByRole("alert")).toContainText("Tutti cannot read or send SMS");
    await page.screenshot({ path: info.outputPath("denied.png") });
    await button(page, "Open the Android settings").click();
    await expect.poll(() => phone.settings).toBe(1);
    const comeBack = () => page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await comeBack();
    await expect(page.getByRole("alert")).toBeVisible();
    await page.evaluate(() => (globalThis as Json).allow());
    await comeBack();
    await expect(dialog(page).getByRole("status")).toContainText("SMS works on this phone");
  });

  test("the page tells that the server does not hear the phone", async ({ page, hub }) => {
    test.setTimeout(120_000);
    await usePhone(page, hub, [true]);
    await page.evaluate(() => {
      (globalThis as Json).TuttiShell.startSms = () => undefined;
    });
    await button(page, "Connect SMS").click();
    await button(page, "Continue").click();
    await expect(dialog(page).getByRole("status")).toContainText("Connecting this phone");
    await expect(page.getByRole("alert")).toContainText("the phone does not answer", { timeout: 60_000 });
  });

  test("Google Messages is the other way, also for its own account", async ({ page, hub }) => {
    await usePhone(page, hub, []);
    await button(page, "Connect SMS").click();
    await button(page, "Use Google Messages instead").click();
    const form = dialog(page);
    await form.getByLabel("The copied request").fill("curl 'https://messages.google.com/web/config'");
    await form.getByRole("button", { name: "Connect the phone" }).click();
    await expect(form).toHaveCount(0);
    await leaveFirstScreen(page);
    await openNetwork(page, "SMS");
    await button(page, "Sign in again").click();
    await expect(form).toContainText("Tutti uses your last Google session");
  });
});
