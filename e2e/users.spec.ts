import type { Page } from "@playwright/test";
import { record } from "./coverage.ts";
import { button, expect, openSettings, test, user } from "./hub.ts";

test.use({ signedIn: false });

const chat = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });
const field = (page: Page, name: string) => page.getByLabel(name, { exact: true });

async function setUp(page: Page) {
  await field(page, "Name").fill(user.name);
  await field(page, "Password").fill(user.password);
  await field(page, "Password again").fill(user.password);
  await button(page, "Create the account").click();
  await expect(chat(page, "Bob Chen")).toBeVisible();
}

test("the first user gets the chats, and logs in again after a log out", async ({ page }, info) => {
  await expect(page.getByText("Create your account")).toBeVisible();
  await page.getByRole("tab", { name: "Log in" }).click();
  await expect(page.getByText("This Tutti has no account yet.")).toBeVisible();
  await page.getByRole("tab", { name: "Sign up" }).click();
  await field(page, "Name").fill(user.name);
  await field(page, "Password").fill(user.password);
  await field(page, "Password again").fill("something else");
  await page.screenshot({ path: info.outputPath("set-up.png") });
  await button(page, "Create the account").click();
  await expect(page.getByText("The two passwords are different.")).toBeVisible();
  await setUp(page);
  await page.reload();
  await expect(chat(page, "Bob Chen")).toBeVisible();

  await openSettings(page, "Your account");
  await page.screenshot({ path: info.outputPath("account.png") });
  await button(page, "Log out").click();
  await expect(page.getByText("Log in to Tutti")).toBeVisible();
  await page.screenshot({ path: info.outputPath("log-in.png") });
  await field(page, "Name").fill("tom");
  await field(page, "Password").fill("a wrong password");
  await page.keyboard.press("Enter");
  await expect(page.getByText("the name or the password is wrong")).toBeVisible();
  await field(page, "Password").fill(user.password);
  await page.keyboard.press("Enter");
  await expect(chat(page, "Bob Chen")).toBeVisible();
});

test("two users have separate chats", async ({ page, hub, browser }) => {
  await setUp(page);
  await openSettings(page, "Your account");
  await button(page, "Add a user").click();
  await field(page, "Name").fill("Tom");
  await field(page, "Password").fill("password of Ana");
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
  await field(ana, "Password").fill("password of Ana");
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
  await expect(button(ana, "Add a user")).toHaveCount(0);
  await field(ana, "Current password").fill("wrong password");
  await field(ana, "New password").fill("another password");
  await button(ana, "Change password").click();
  await expect(ana.getByText("the current password is wrong")).toBeVisible();
  await field(ana, "Current password").fill("password of Ana");
  await button(ana, "Change password").click();
  await expect(ana.getByText("Your password is new.")).toBeVisible();

  // A reset logs out Ana at once, without a touch.
  await openSettings(page, "Your account");
  await button(page, "New password for Ana").click();
  await field(page, "Password").fill("reset password");
  await save();
  await button(page, "Save").click();
  await expect(ana.getByText("Log in to Tutti")).toBeVisible();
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
  await page.getByRole("tab", { name: "Sign up" }).click();
  await page.screenshot({ path: info.outputPath("sign-up.png") });
  await field(page, "Name").fill("Eve");
  await field(page, "Password").fill("password of Eve");
  await field(page, "Password again").fill("password of Eve");
  await button(page, "Create the account").click();
  await chat(page, "Bob Chen").click();

  const context = await browser.newContext();
  const phone = await context.newPage();
  const save = record(phone);
  await phone.goto(hub.url);
  await phone.getByRole("tab", { name: "Sign up" }).click();
  await phone.getByRole("tab", { name: "Log in" }).click();
  await field(phone, "Name").fill("Eve");
  await field(phone, "Password").fill("password of Eve");
  await button(phone, "Log in").click();
  await chat(phone, "Bob Chen").click();
  await expect(phone.getByRole("log", { name: "Messages" })).toContainText("in the train");
  // A message and an option arrive on the other device without a reload.
  await phone.getByLabel("Message", { exact: true }).fill("Written on the phone");
  await phone.keyboard.press("ControlOrMeta+Enter");
  await expect(page.getByRole("log", { name: "Messages" })).toContainText("Written on the phone");
  await openSettings(page, "Chats and messages");
  await openSettings(phone, "Chats and messages");
  const option = (p: Page) => p.getByRole("switch", { name: /^Show the replies in the chat/ });
  await option(page).click();
  await expect(option(phone)).toHaveAttribute("aria-checked", "true");
  await save();
  await context.close();
});

test("the login waits for the hub", async ({ page }) => {
  await page.route("**/GetSession", (r) => r.abort());
  await page.reload();
  await expect(page.getByText("Tutti cannot reach the hub")).toBeVisible();
  await page.unroute("**/GetSession");
  await expect(page.getByText("Create your account")).toBeVisible();
});
