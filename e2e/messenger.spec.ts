import {
  button,
  dialog,
  disconnect,
  expect,
  expectTarget,
  messages,
  openNetwork,
  openSettings,
  test,
} from "./hub.ts";

test.describe("with the program of Messenger", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user gives the cookies, gets a message, and answers", async ({ page }, info) => {
    await button(page, "Connect Messenger").click();
    const form = dialog(page);
    await expect(form).toContainText("Meta does not permit this. It can restrict or close your account");
    await expect(form).toContainText("A new device cannot read the older messages of these chats.");
    await expect(form.getByRole("button", { name: "Open Messenger" })).toBeVisible();
    const connect = form.getByRole("button", { name: "Connect Messenger" });
    await form.getByLabel("Cookie c_user").fill("1");
    await form.getByLabel("Cookie xs").fill("old");
    await expect(connect).toBeDisabled();
    await form.getByLabel("Cookie datr").fill("d");
    await page.screenshot({ path: info.outputPath("form.png") });
    await connect.click();
    await expect(form).toContainText("copy the cookies again");
    await form.getByLabel("Cookie xs").fill("new");
    await connect.click();
    await expect(form).toHaveCount(0);

    await button(page, "Open your chats").click();
    await page.getByRole("button", { name: /^Alice Martin/ }).click();
    // The chat tells why it has no older messages.
    await expect(messages(page)).toContainText("The older messages of this chat have end-to-end encryption");
    await expect(messages(page)).toContainText("Hello from Messenger");
    await page.getByLabel("Message", { exact: true }).fill("Hello Alice");
    await button(page, "Send by Messenger").click();
    await expect(messages(page)).toContainText("You wrote: Hello Alice");
    // Tutti wrote this line, and not the user.
    await expect(
      messages(page).getByRole("article").filter({ hasText: "end-to-end encryption" }),
    ).toHaveCount(0);
    await expect(page.getByRole("button", { name: /^Bruno Costa/ })).toContainText(
      "Tutti: [The older messages",
    );
    await page.screenshot({ path: info.outputPath("chat.png") });
    // A chat that has only this line takes an answer.
    await page.getByRole("button", { name: /^Bruno Costa/ }).click();
    await expect(messages(page)).toContainText("The older messages of this chat have end-to-end encryption");
    await expectTarget(page, "Messenger");
    await page.getByLabel("Message", { exact: true }).fill("Hello Bruno");
    await button(page, "Send by Messenger").click();
    await expect(messages(page).getByRole("article").filter({ hasText: "Hello Bruno" })).toHaveAccessibleName(
      /^You, .*, sent$/,
    );
    await expect(page.getByRole("button", { name: /^Bruno Costa/ })).toContainText("You: Hello Bruno");
    await openNetwork(page, "Messenger");
    await disconnect(page, "Ada");
    await expect(button(page, "Messenger. Not connected")).toBeVisible();
  });
});

test("the same person on Instagram and on Messenger is two chats, and an ended session needs the user", async ({
  page,
  hub,
}) => {
  await hub.call("Receive", { network: "instagram", fromAddress: "7", fromName: "Martin", body: "one" });
  await hub.call("Receive", { network: "messenger", fromAddress: "7", fromName: "Martin", body: "two" });
  const chats = page.getByRole("button", { name: /^Martin, / });
  await expect(chats).toHaveCount(2);
  await page.getByRole("button", { name: /^Martin, Messenger/ }).click();
  await expect(messages(page)).toContainText("two");
  await expectTarget(page, "Messenger");
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await button(page, "Send by Messenger").click();
  await expect.poll(() => hub.sent()).toEqual(["messenger:Hello"]);

  await hub.call("SetBehavior", { network: "messenger", linkError: "a new password", signedOut: true });
  await openSettings(page, "Networks");
  await expect(button(page, "Messenger. Signed out")).toBeVisible();
});
