import type { Page } from "@playwright/test";
import { record } from "./coverage.ts";
import { button, dialog, expect, openSettings, test, unfold, user } from "./hub.ts";

test.use({ signedIn: false });

const chat = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });
const field = (page: Page, name: string) => page.getByLabel(name, { exact: true });

async function setUp(page: Page) {
  await field(page, "Name").fill(user.name);
  await field(page, "Password").fill(user.password);
  await field(page, "Password again").fill(user.password);
  await expect(page.getByText(/^Missing:/)).toHaveCount(0);
  await button(page, "Create account").click();
  await expect(chat(page, "Bob Chen")).toBeVisible();
}

test("the first user gets the chats, and logs in again after a log out", async ({ page, hub }, info) => {
  await expect(page.getByText("Create your account")).toBeVisible();
  await expect(button(page, "Log in")).toHaveCount(0); // Nobody can log in yet.
  await field(page, "Name").fill(user.name);
  // The page tells the rule, and which part is missing while the user types.
  await expect(
    page.getByText(
      "12 characters or more, with a small letter, a capital letter, a digit, and one other character. Your Tutti server stores your messages, so write the password down.",
    ),
  ).toBeVisible();
  await expect(page.getByText(/^Missing:/)).toHaveCount(0);
  for (const [typed, missing] of [
    ["a", "12 characters or more, one capital letter, one digit, one other character, for example &"],
    ["a long password", "one capital letter, one digit"],
    ["A LONG PASSWORD 1", "one small letter"],
    ["Longpassword12", "one other character, for example &"],
    ["aA1&", "12 characters or more"],
  ]) {
    await field(page, "Password").fill(typed);
    await field(page, "Password again").fill(typed);
    await expect(page.getByText(`Missing: ${missing}.`, { exact: true })).toBeVisible();
    await expect(button(page, "Create account")).toBeDisabled();
  }
  await page.screenshot({ path: info.outputPath("rule.png") });
  await field(page, "Password").fill(user.password);
  await field(page, "Password again").fill("something else");
  await page.screenshot({ path: info.outputPath("set-up.png") });
  await expect(page.getByText("The two passwords are not the same.")).toBeVisible();
  await expect(button(page, "Create account")).toBeDisabled();
  await setUp(page);
  await page.reload();
  await expect(chat(page, "Bob Chen")).toBeVisible();

  await openSettings(page, "Account");
  await page.screenshot({ path: info.outputPath("account.png") });
  await button(page, "Log out").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  await expect(page.getByText(`On ${new URL(hub.url).host}`, { exact: true })).toBeVisible();
  expect((await button(page, "Create an account").boundingBox())?.width).toBeCloseTo(137.8, 0);
  const size = page.viewportSize() ?? { width: 1280, height: 720 };
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByText("With your Tutti account.", { exact: true })).toBeVisible();
  await expect(page.getByText(/^On /)).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("log-in-phone.png") });
  await page.setViewportSize(size);
  await page.screenshot({ path: info.outputPath("log-in.png") });
  await field(page, "Name").fill("tom");
  await field(page, "Password").fill("a wrong password");
  await page.keyboard.press("Enter");
  const wrong = page.getByText("The name or the password is not right.", { exact: true });
  await expect(wrong).toBeVisible();
  // The user corrects the text at once, and the error goes away.
  await expect(field(page, "Password")).toBeFocused();
  await page.keyboard.press("End");
  await page.keyboard.type("x");
  await expect(wrong).toHaveCount(0);
  await field(page, "Password").fill(user.password);
  await page.keyboard.press("Enter");
  await expect(chat(page, "Bob Chen")).toBeVisible();
});

test("a different device creates the first account in the meantime", async ({ page, hub, browser }) => {
  const context = await browser.newContext();
  const phone = await context.newPage();
  const save = record(phone);
  await phone.goto(hub.url);
  await expect(phone.getByText("Create your account")).toBeVisible();
  await setUp(page);
  await field(phone, "Name").fill(user.name);
  await field(phone, "Password").fill(user.password);
  await field(phone, "Password again").fill(user.password);
  await button(phone, "Create account").click();
  await expect(phone.getByText("The first account exists already: log in.", { exact: true })).toBeVisible();
  await button(phone, "Log in").click();
  await button(phone, "Log in").click(); // The name and the password stay.
  await expect(chat(phone, "Bob Chen")).toBeVisible();
  await save();
  await context.close();
});

test("two users have separate chats", async ({ page, hub, browser }) => {
  await setUp(page);
  await openSettings(page, "Account");
  await button(page, "Add a person").click();
  await field(page, "Name").fill("Tom");
  await field(page, "Password").fill("password of ana");
  await expect(dialog(page).getByText("Missing: one capital letter, one digit.")).toBeVisible();
  await expect(button(page, "Add")).toBeDisabled();
  await field(page, "Password").fill("Password-of-Ana-1");
  await expect(dialog(page).getByText(/^Missing:/)).toHaveCount(0);
  await button(page, "Add").click();
  await expect(page.getByText("a different user has this name")).toBeVisible();
  await field(page, "Name").fill("Ana");
  await button(page, "Add").click();
  await expect(page.getByText("Ana", { exact: true })).toBeVisible();

  const context = await browser.newContext();
  const ana = await context.newPage();
  const save = record(ana);
  await ana.goto(hub.url);
  await field(ana, "Name").fill("Ana");
  await field(ana, "Password").fill("Password-of-Ana-1");
  await button(ana, "Log in").click();
  // Ana has her own example people, and does not see what Tom does.
  await chat(ana, "Bob Chen").click();
  await button(page, "Chats").click();
  await chat(page, "Bob Chen").click();
  await expect(page.getByRole("log", { name: "Messages" })).toContainText("in the train");
  await page.getByLabel("Message", { exact: true }).fill("Only from Tom");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(page.getByRole("log", { name: "Messages" })).toContainText("Only from Tom");
  await ana.reload();
  await chat(ana, "Bob Chen").click();
  await expect(ana.getByRole("log", { name: "Messages" })).toContainText("in the train");
  await expect(ana.getByRole("log", { name: "Messages" })).not.toContainText("Only from Tom");

  await openSettings(ana, "Account");
  await expect(button(ana, "Add a person")).toHaveCount(0);
  await unfold(ana);
  await expect(ana.getByText("Logged in on 1 device")).toBeVisible();
  await field(ana, "New password").fill("another password");
  await button(ana, "Empty the fields of the password").click();
  await expect(field(ana, "New password")).toHaveValue("");
  await field(ana, "Password now").fill("wrong password");
  await field(ana, "New password").fill("another password");
  await field(ana, "New password again").fill("another password");
  await expect(ana.getByText("Missing: one capital letter, one digit.")).toBeVisible();
  await expect(button(ana, "Save the password")).toBeDisabled();
  await field(ana, "New password").fill("Another-password-2");
  await expect(ana.getByText(/^Missing:/)).toHaveCount(0);
  await field(ana, "New password again").fill("another");
  await expect(ana.getByText("The two are not the same.")).toBeVisible();
  await field(ana, "New password again").fill("Another-password-2");
  await button(ana, "Save the password").click();
  await expect(ana.getByText("the current password is wrong")).toBeVisible();
  await field(ana, "Password now").fill("Password-of-Ana-1");
  await button(ana, "Save the password").click();
  await expect(ana.getByText("Your password is new.")).toBeVisible();
  await expect(field(ana, "Password now")).toHaveValue("");

  // A reset logs out Ana at once, without a touch.
  await openSettings(page, "Account");
  await unfold(page);
  await button(page, "New password for Ana").click();
  await field(page, "Password").fill("reset");
  await expect(dialog(page).getByText(/^Missing: 12 characters or more, one capital letter/)).toBeVisible();
  await expect(button(page, "Save")).toBeDisabled();
  await field(page, "Password").fill("Reset-password-3");
  await save();
  await button(page, "Save").click();
  await expect(ana.getByRole("heading", { name: "Log in" })).toBeVisible();
  await context.close();
});

test("a visitor creates an account, and finds the same data on a second device", async ({
  page,
  hub,
  browser,
}, info) => {
  await setUp(page);
  await openSettings(page, "Account");
  await button(page, "Log out").click();
  await button(page, "Create an account").click();
  await page.screenshot({ path: info.outputPath("sign-up.png") });
  await field(page, "Name").fill("Eve");
  await field(page, "Password").fill("Password-of-Eve-1");
  await field(page, "Password again").fill("Password-of-Eve-1");
  await button(page, "Create account").click();
  await chat(page, "Bob Chen").click();

  const context = await browser.newContext();
  const phone = await context.newPage();
  const save = record(phone);
  await phone.goto(hub.url);
  await button(phone, "Create an account").click();
  await button(phone, "Log in").click();
  await field(phone, "Name").fill("Eve");
  await field(phone, "Password").fill("Password-of-Eve-1");
  await button(phone, "Log in").click();
  await chat(phone, "Bob Chen").click();
  await expect(phone.getByRole("log", { name: "Messages" })).toContainText("in the train");
  // A message and an option arrive on the other device without a reload.
  await phone.getByLabel("Message", { exact: true }).fill("Written on the phone");
  await phone.keyboard.press("ControlOrMeta+Enter");
  await expect(page.getByRole("log", { name: "Messages" })).toContainText("Written on the phone");
  await openSettings(page, "Chats and messages");
  await openSettings(phone, "Chats and messages");
  const option = (p: Page) => p.getByRole("switch", { name: "Turn :) into an emoji" });
  await option(page).click();
  await expect(option(phone)).toHaveAttribute("aria-checked", "true");
  await save();
  await context.close();
});

test("a user logs out a lost device", async ({ page, hub, browser }, info) => {
  await setUp(page);
  const context = await browser.newContext({
    userAgent: "Mozilla/5.0 (Linux; Android 16; K) AppleWebKit/537.36 Chrome/140.0 Mobile Safari/537.36",
  });
  const phone = await context.newPage();
  const save = record(phone);
  await phone.goto(hub.url);
  await field(phone, "Name").fill(user.name);
  await field(phone, "Password").fill(user.password);
  await button(phone, "Log in").click();
  await expect(chat(phone, "Bob Chen")).toBeVisible();

  await openSettings(page, "Account");
  await unfold(page);
  await expect(page.getByText("Logged in on 2 devices")).toBeVisible();
  await expect(page.getByText("This device", { exact: true })).toHaveCount(1);
  await expect(page.getByText("Logged in today, last seen today")).toHaveCount(2);
  await page.screenshot({ path: info.outputPath("devices.png") });
  await page.setViewportSize({ width: 390, height: 844 });
  await unfold(page);
  await page.screenshot({ path: info.outputPath("devices-phone.png") });
  await save();
  await button(page, "Log out Chrome on Android").click();
  await expect(page.getByText("Logged in on 1 device", { exact: true })).toBeVisible();
  // The phone shows the login at once, without a touch.
  await expect(phone.getByRole("heading", { name: "Log in" })).toBeVisible();
  await context.close();
});

test("the first user closes the sign-up, and removes a person", async ({ page, hub, browser }, info) => {
  await setUp(page);
  await openSettings(page, "Account");
  for (const name of ["Claire", "Guest"]) {
    await button(page, "Add a person").click();
    await field(page, "Name").fill(name);
    await field(page, "Password").fill("A-password-for-them-1");
    await button(page, "Add").click();
    await expect(page.getByText(name, { exact: true })).toBeVisible();
  }
  const context = await browser.newContext();
  const claire = await context.newPage();
  const save = record(claire);
  await claire.goto(hub.url);
  await expect(button(claire, "Create an account")).toBeVisible();
  await unfold(page);
  const join = page.getByRole("switch", { name: "New people can join" });
  await expect(join).toHaveAttribute("aria-checked", "true");
  await join.click();
  await expect(join).toHaveAttribute("aria-checked", "false");
  await claire.reload();
  await expect(claire.getByText("Ask the person who manages it for an account.")).toBeVisible();
  await expect(button(claire, "Create an account")).toHaveCount(0);
  await field(claire, "Name").fill("Claire");
  await field(claire, "Password").fill("A-password-for-them-1");
  await button(claire, "Log in").click();
  await expect(chat(claire, "Bob Chen")).toBeVisible();
  await save();

  await button(page, "Chats").click();
  await openSettings(page, "Account");
  await expect(page.getByText("Last seen today", { exact: true })).toHaveCount(1);
  await expect(page.getByText("Never logged in")).toHaveCount(1);
  await page.screenshot({ path: info.outputPath("people.png") });
  await button(page, "Remove Claire").click();
  await expect(dialog(page)).toContainText("The networks keep their copy.");
  await button(page, "Cancel").click();
  await button(page, "Remove Claire").click();
  await page.screenshot({ path: info.outputPath("remove.png") });
  await button(page, "Remove").click();
  await expect(button(page, "Remove Claire")).toHaveCount(0);
  await expect(claire.getByRole("heading", { name: "Log in" })).toBeVisible();
  await expect(button(page, "Remove Guest")).toBeVisible();
  await context.close();
});

test("the login waits for the hub", async ({ page }) => {
  await page.route("**/GetSession", (r) => r.abort());
  await page.reload();
  await expect(page.getByText("Tutti cannot reach the hub")).toBeVisible();
  await page.unroute("**/GetSession");
  await expect(page.getByText("Create your account")).toBeVisible();
});

test("without a registration at Google and Apple, nothing about them shows", async ({ page }) => {
  await expect(button(page, "Create account")).toBeVisible();
  await expect(page.getByText(/Google|Apple/)).toHaveCount(0);
  await setUp(page);
  await openSettings(page, "Account");
  await expect(field(page, "Password now")).toBeVisible();
  await expect(page.getByText("Log in with")).toHaveCount(0);
});

test.describe("with a registration at Google", () => {
  test.use({ google: true });

  /** Selects an answer on the page of Google, and gives the page after it. */
  async function atGoogle(page: Page, answer: "Allow" | "Refuse") {
    const [google] = await Promise.all([
      page.waitForEvent("popup"),
      button(page, "Continue with Google").click(),
    ]);
    await google.getByRole("link", { name: answer }).click();
    return google;
  }

  /** Permits the login, and closes the page of the hub when its work is complete. */
  async function allow(page: Page) {
    const google = await atGoogle(page, "Allow");
    await expect(google.getByRole("heading")).toHaveText("Go back to Tutti");
    await google.close();
  }

  test("a person without a password creates an account, deletes the data, and sets a password", async ({
    page,
    hub,
  }, info) => {
    // Google opens the hub with the name of this computer. With the same name
    // here, the browser that comes back is the one that started.
    await page.goto(hub.url.replace("127.0.0.1", "localhost"));
    await expect(page.getByText("Create your account")).toBeVisible();
    await page.screenshot({ path: info.outputPath("google-sign-up.png") });
    const refused = await atGoogle(page, "Refuse");
    await expect(refused.getByRole("heading")).toHaveText("You are not logged in");
    await expect(page.getByRole("alert")).toContainText("you did not permit the access");
    await refused.close();

    // A login that the user cancels does not block the next one.
    const [left] = await Promise.all([
      page.waitForEvent("popup"),
      button(page, "Continue with Google").click(),
    ]);
    await expect(button(page, "Open the page")).toBeVisible();
    await button(page, "Cancel").click();
    await left.close();
    await expect(button(page, "Continue with Google")).toBeEnabled({ timeout: 2000 });

    await allow(page);
    await expect(page.getByText("No user has this Google account.")).toBeVisible();
    await page.screenshot({ path: info.outputPath("google-name.png") });
    await button(page, "Cancel").click();
    await expect(field(page, "Password")).toBeVisible();
    await allow(page);
    await expect(field(page, "Name")).toHaveValue("Maya Google");
    await field(page, "Name").fill("Maya");
    await button(page, "Create account").click();
    await expect(chat(page, "Bob Chen")).toBeVisible();

    await openSettings(page, "Privacy and data");
    await button(page, "Delete everything in Tutti").click();
    await expect(button(page, "Delete everything")).toBeDisabled();
    await allow(page);
    await expect(page.getByText("Google confirmed that it is you.")).toBeVisible();
    await button(page, "Delete everything").click();
    await expect(dialog(page)).toHaveCount(0);

    await openSettings(page, "Account");
    await expect(page.getByText("You log in with Google only")).toBeVisible();
    await expect(button(page, "Remove Google")).toBeDisabled();
    await page.screenshot({ path: info.outputPath("google-account.png") });
    await allow(page);
    await field(page, "New password").fill(user.password);
    await field(page, "New password again").fill(user.password);
    // The confirmation lasts some minutes only. After that, the button returns.
    await page.route(
      "**/ChangePassword",
      (r) =>
        r.fulfill({
          status: 403,
          json: { code: "permission_denied", message: "confirm that it is you first" },
        }),
      { times: 1 },
    );
    await button(page, "Save the password").click();
    await expect(page.getByRole("alert")).toContainText("confirm that it is you first");
    await allow(page);
    await button(page, "Save the password").click();
    await expect(page.getByText("Your password is new.")).toBeVisible();
    await button(page, "Remove Google").click();
    await dialog(page).getByLabel("Password now").fill(user.password);
    await button(page, "Remove").click();
    await expect(page.getByText("Not connected")).toBeVisible();
  });

  test("a user connects Google, and logs in with the code of a different browser", async ({
    page,
    mail,
  }, info) => {
    await setUp(page);
    await openSettings(page, "Account");
    await button(page, "Connect Google").click();
    await expect(button(page, "Continue with Google")).toBeDisabled();
    const proof = dialog(page).getByLabel("Password now");
    await proof.fill("a wrong password");
    await button(page, "Continue with Google").click();
    await expect(page.getByText("the current password is wrong")).toBeVisible();
    await proof.fill(user.password);

    // This page has the number of the address, and Google opens its name. For
    // the browser these are two sites, as for an app that opens a browser.
    const google = await atGoogle(page, "Allow");
    const code = google.getByRole("heading");
    await expect(code).toHaveText(/^\d{4} \d{4}$/);
    await google.screenshot({ path: info.outputPath("google-code.png") });
    const typed = page.getByLabel("The code on the page of Google");
    await typed.fill("12345");
    await expect(button(page, "Continue")).toBeDisabled();
    await typed.fill(String(await code.textContent()));
    await button(page, "Continue").click();
    await expect(page.getByText(String(mail?.address))).toBeVisible();
    await google.close();

    await button(page, "Log out").click();
    await expect(page.getByRole("heading", { name: "Log in", exact: true })).toBeVisible();
    await page.screenshot({ path: info.outputPath("google-log-in.png") });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: info.outputPath("google-log-in-phone.png") });
    const again = await atGoogle(page, "Allow");
    await typed.fill("0000 000x");
    await button(page, "Continue").click();
    await expect(page.getByRole("alert")).toContainText("this is not the code of the page");
    await expect(button(page, "Continue")).toBeEnabled();
    await typed.fill(String(await again.getByRole("heading").textContent()));
    await button(page, "Continue").click();
    await expect(chat(page, "Bob Chen")).toBeVisible();

    // A person who changes the password sees who else can log in.
    await page.setViewportSize({ width: 1280, height: 900 });
    await openSettings(page, "Account");
    await field(page, "New password").fill(user.password);
    await expect(page.getByText(`${mail?.address} can log in as you`)).toBeVisible();
    await page.getByRole("switch", { name: "Also remove Google" }).click();
    await page.screenshot({ path: info.outputPath("google-password.png") });
    await field(page, "Password now").fill(user.password);
    await field(page, "New password").fill(user.password);
    await field(page, "New password again").fill(user.password);
    await button(page, "Save the password").click();
    await expect(page.getByText("Not connected")).toBeVisible();
  });

  test("a login continues after a lost connection, and ends after too many wrong codes", async ({ page }) => {
    // A phone stops the requests of Tutti while the page of Google is in front.
    let lost = 0;
    await page.route("**/FinishLogin", (r) => (lost++ === 0 ? r.abort() : r.continue()));
    await atGoogle(page, "Allow");
    const typed = page.getByLabel("The code on the page of Google");
    for (let tries = 1; tries <= 5; tries++) {
      await typed.fill(`0000 000${"x".repeat(tries)}`);
      await button(page, "Continue").click();
      await expect(page.getByRole("alert")).toContainText(
        tries < 5 ? "this is not the code of the page" : "too many wrong codes",
      );
    }
    await expect(button(page, "Continue with Google")).toBeEnabled();
    await expect(typed).toHaveCount(0);
  });
});

test.describe("with a registration at Google and Apple", () => {
  test.use({ google: true, withAppleLogin: true });

  /** Selects an answer on the page of Apple, and gives the page after it. A sheet is the last part of the page. */
  async function atApple(page: Page, answer: "Allow" | "Refuse") {
    const [apple] = await Promise.all([
      page.waitForEvent("popup"),
      button(page, "Continue with Apple").last().click(),
    ]);
    await apple.getByRole("button", { name: answer }).click();
    return apple;
  }

  /** Permits the login, and closes the page of the hub when its work is complete. */
  async function allow(page: Page) {
    const apple = await atApple(page, "Allow");
    await expect(apple.getByText("Tutti continues with maya@privaterelay.example.")).toBeVisible();
    await apple.close();
  }

  test("a person creates an account with Apple, connects Google, and removes Apple", async ({
    page,
    hub,
  }, info) => {
    await page.goto(hub.url.replace("127.0.0.1", "localhost"));
    // The two buttons share one line.
    const boxes = await Promise.all(
      ["Google", "Apple"].map((x) => button(page, `Continue with ${x}`).boundingBox()),
    );
    expect(boxes[0]?.y).toBe(boxes[1]?.y);
    expect(boxes[0]?.width).toBe(boxes[1]?.width);
    await expect(button(page, "Continue with Google")).toHaveCSS("border-radius", "12px");
    await page.screenshot({ path: info.outputPath("sign-up.png") });
    const refused = await atApple(page, "Refuse");
    await expect(refused.getByRole("heading")).toHaveText("You are not logged in");
    await expect(page.getByRole("alert")).toContainText("you did not permit the access");
    await refused.close();

    await allow(page);
    await expect(page.getByText("No user has this Apple account.")).toBeVisible();
    await expect(field(page, "Name")).toHaveValue("Maya Apple");
    await button(page, "Create account").click();
    await expect(chat(page, "Bob Chen")).toBeVisible();

    // The operator removed the registration at Apple, so nothing can prove who is here.
    await page.route("**/ListDevices", async (route) => {
      const res = await route.fetch();
      await route.fulfill({ response: res, json: { ...(await res.json()), apple: false } });
    });
    await openSettings(page, "Account");
    await expect(page.getByText("This server cannot ask Apple who you are.")).toBeVisible();
    await page.unroute("**/ListDevices");
    await page.reload();

    await openSettings(page, "Account");
    await expect(page.getByText("You log in with Apple only")).toBeVisible();
    await expect(
      page.getByText("Google and Apple learn that you log in to Tutti. They do not see your chats."),
    ).toBeVisible();
    await page.screenshot({ path: info.outputPath("account.png") });
    // Apple proves who is at the screen, then Google gets its connection.
    await button(page, "Connect Google").click();
    await expect(button(page, "Continue with Google")).toBeDisabled();
    await allow(page);
    await expect(page.getByText("Apple confirmed that it is you.")).toBeVisible();
    const [google] = await Promise.all([
      page.waitForEvent("popup"),
      button(page, "Continue with Google").click(),
    ]);
    await google.getByRole("link", { name: "Allow" }).click();
    await expect(dialog(page)).toHaveCount(0);
    await google.close();
    await expect(page.getByText("You log in with Google and Apple only")).toBeVisible();

    await allow(page);
    await expect(page.getByText("Apple confirmed that it is you.")).toBeVisible();
    await field(page, "New password").fill(user.password);
    await field(page, "New password again").fill(user.password);
    const removesGoogle = page.getByRole("switch", { name: "Also remove Google" });
    await removesGoogle.click();
    await removesGoogle.click();
    await page.getByRole("switch", { name: "Also remove Apple" }).click();
    await button(page, "Save the password").click();
    await expect(button(page, "Connect Apple")).toBeVisible();
    await expect(button(page, "Remove Google")).toBeEnabled();
  });
});
