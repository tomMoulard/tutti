import type { Page } from "@playwright/test";
import { record } from "./coverage.ts";
import { button, dialog, expect, openSettings, test, user } from "./hub.ts";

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

test("the first user gets the chats, and logs in again after a log out", async ({ page }, info) => {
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

  await openSettings(page, "Your account");
  await page.screenshot({ path: info.outputPath("account.png") });
  await button(page, "Log out").click();
  await expect(page.getByRole("heading", { name: "Log in" })).toBeVisible();
  await expect(page.getByText(`On ${new URL(page.url()).host}`)).toBeVisible();
  await page.screenshot({ path: info.outputPath("log-in.png") });
  await field(page, "Name").fill("tom");
  await field(page, "Password").fill("a wrong password");
  await page.keyboard.press("Enter");
  await expect(page.getByText("The name or the password is not right.", { exact: true })).toBeVisible();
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
  await openSettings(page, "Your account");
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

  await openSettings(ana, "Your account");
  await expect(button(ana, "Add a person")).toHaveCount(0);
  await expect(ana.getByText("Logged in on 1 device")).toBeVisible();
  await button(ana, "Change the password").click();
  await button(ana, "Cancel").click();
  await button(ana, "Change the password").click();
  await field(ana, "Password now").fill("wrong password");
  await field(ana, "New password").fill("another password");
  await field(ana, "New password again").fill("another password");
  await expect(ana.getByText("Missing: one capital letter, one digit.")).toBeVisible();
  await expect(button(ana, "Save")).toBeDisabled();
  await field(ana, "New password").fill("Another-password-2");
  await expect(ana.getByText(/^Missing:/)).toHaveCount(0);
  await field(ana, "New password again").fill("another");
  await expect(ana.getByText("The two are not the same.")).toBeVisible();
  await field(ana, "New password again").fill("Another-password-2");
  await button(ana, "Save").click();
  await expect(ana.getByText("the current password is wrong")).toBeVisible();
  await field(ana, "Password now").fill("Password-of-Ana-1");
  await button(ana, "Save").click();
  await expect(ana.getByText("Changed today")).toBeVisible();

  // A reset logs out Ana at once, without a touch.
  await openSettings(page, "Your account");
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
  await openSettings(page, "Your account");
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

  await openSettings(page, "Your account");
  await expect(page.getByText("Logged in on 2 devices")).toBeVisible();
  await expect(page.getByText("This device", { exact: true })).toHaveCount(1);
  await expect(page.getByText("Logged in today, last seen today")).toHaveCount(2);
  await page.screenshot({ path: info.outputPath("devices.png") });
  await page.setViewportSize({ width: 390, height: 844 });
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
  await openSettings(page, "Your account");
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
  await openSettings(page, "Your account");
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
