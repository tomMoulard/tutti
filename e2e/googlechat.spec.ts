import { button, dialog, disconnect, expect, expectTarget, messages, openNetwork, test } from "./hub.ts";

test.describe("with the program of Google Chat", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user gives a request of Google Chat, and answers a person and a space", async ({
    page,
  }, info) => {
    await button(page, "Connect Google Chat").click();
    const form = dialog(page);
    await expect(form).toContainText("it cannot load older ones");
    await expect(form).toContainText("Open a private window of Firefox");
    await expect(form).toContainText("This connection is not official");
    await expect(form).toContainText("The copied text opens your complete Google account");
    await expect(form.getByRole("button", { name: "Open Google Chat" })).toBeVisible();
    await expect(form.getByRole("button", { name: "Open the key of the page" })).toBeVisible();
    const request = form.getByLabel("The copied request");
    const connect = form.getByRole("button", { name: "Connect Google Chat" });
    await request.fill("curl 'https://chat.google.com/' -b 'SID=old'");
    await expect(connect).toBeDisabled();
    await form.getByRole("textbox", { name: "The key of the page" }).fill("key");
    await page.screenshot({ path: info.outputPath("form.png") });
    await connect.click();
    await expect(form).toContainText("Google ended the session, so copy the request again");
    await request.fill("curl 'https://chat.google.com/' -b 'SID=new'");
    await connect.click();
    await expect(form).toHaveCount(0);

    await button(page, "Open your chats").click();
    await page.getByRole("button", { name: /^Alice Martin/ }).click();
    await expect(messages(page)).toContainText("Hello from Google Chat");
    await expectTarget(page, "Google Chat");
    const field = page.getByLabel("Message", { exact: true });
    await field.fill("Hello Alice");
    await button(page, "Send by Google Chat").click();
    await expect(messages(page)).toContainText("You wrote: Hello Alice");
    await page.screenshot({ path: info.outputPath("chat.png") });

    await page.getByRole("button", { name: /^Climbing/ }).click();
    const question = messages(page).getByRole("article").filter({ hasText: "Who has a rope?" }).first();
    await question.hover();
    await question.getByRole("button", { name: "Reply", exact: true }).click();
    await field.fill("Me too");
    await field.press("Enter");
    await expect(messages(page)).toContainText("You answered 1/1: Me too");
    await page.screenshot({ path: info.outputPath("space.png") });

    await openNetwork(page, "Google Chat");
    await disconnect(page, "ada@example.com");
    await expect(button(page, "Google Chat. Not connected")).toBeVisible();
  });
});
