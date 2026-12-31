import { button, dialog, disconnect, expect, expectTarget, messages, openNetwork, test } from "./hub.ts";

test.describe("with the programs of Google Voice and X", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user gives a request of Google Voice, gets a message, and answers", async ({ page }, info) => {
    await button(page, "Connect Google Voice").click();
    const form = dialog(page);
    await expect(form).toContainText("it reaches only numbers of the United States and Canada");
    await expect(form).toContainText("The copied text opens your complete Google account");
    await expect(form).toContainText("Tutti sends no video and no voice message");
    await expect(form.getByRole("button", { name: "Open Google Voice" })).toBeVisible();
    const request = form.getByLabel("The copied request");
    const connect = form.getByRole("button", { name: "Connect Google Voice" });
    await request.fill("curl 'https://voice.google.com/'");
    await page.screenshot({ path: info.outputPath("form.png") });
    await connect.click();
    await expect(form).toContainText("this request has no session of Google");
    await request.fill("curl 'https://voice.google.com/' -b 'SID=1'");
    await connect.click();
    await expect(form).toHaveCount(0);

    await button(page, "Open your chats").click();
    await page.getByRole("button", { name: /^Alice Martin/ }).click();
    await expect(messages(page)).toContainText("[Missed call]");
    await expect(messages(page)).toContainText("Hello from Google Voice");
    await expectTarget(page, "Google Voice");
    await page.getByLabel("Message", { exact: true }).fill("Hello Alice");
    await button(page, "Send by Google Voice").click();
    await expect(messages(page)).toContainText("You wrote: Hello Alice");
    await page.screenshot({ path: info.outputPath("chat.png") });
    await openNetwork(page, "Google Voice");
    await disconnect(page, "+12025550100");
    await expect(button(page, "Google Voice. Not connected")).toBeVisible();
  });

  test("the user gives the cookies of X, and Tutti tells what it cannot read", async ({ page }, info) => {
    await button(page, "Connect X").click();
    const form = dialog(page);
    await expect(form).toContainText("X does not permit this. It can lock or close your account.");
    await expect(form).toContainText("their keys need your passcode. Tutti never asks for it.");
    await expect(form).toContainText("Tutti sends no GIF, no video, and no voice message to X");
    await expect(form.getByRole("button", { name: "Open X" })).toBeVisible();
    const connect = form.getByRole("button", { name: "Connect X" });
    await form.getByLabel("Cookie auth_token").fill("old");
    await form.getByLabel("Cookie ct0").fill("c");
    await expect(connect).toBeDisabled();
    await form.getByLabel("Cookie twid").fill("u%3D1");
    await page.screenshot({ path: info.outputPath("form.png") });
    await connect.click();
    await expect(form).toContainText("copy the cookies again");
    await form.getByLabel("Cookie auth_token").fill("new");
    await connect.click();
    await expect(form).toHaveCount(0);

    await button(page, "Open your chats").click();
    await page.getByRole("button", { name: /^Alice Martin/ }).click();
    await expect(messages(page)).toContainText("Hello from X");
    await page.getByLabel("Message", { exact: true }).fill("Hello Alice");
    await button(page, "Send by X").click();
    await expect(messages(page)).toContainText("You wrote: Hello Alice");

    await page.getByRole("button", { name: /^Bruno Costa/ }).click();
    await expect(messages(page)).toContainText("Only the app of X can show this.");
    await page.getByLabel("Message", { exact: true }).fill("Hello Bruno");
    await button(page, "Send by X").click();
    await expect(messages(page)).toContainText("X encrypts this chat");
    await page.screenshot({ path: info.outputPath("chat.png") });
    await openNetwork(page, "X");
    await disconnect(page, "@ada");
    await expect(button(page, "X. Not connected")).toBeVisible();
  });
});
