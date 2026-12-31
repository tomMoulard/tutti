import { button, dialog, disconnect, expect, messages, openNetwork, test } from "./hub.ts";

test.describe("with the program of Discord", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("the user gives a request of Discord, and answers a person, a group, and a channel", async ({
    page,
  }, info) => {
    await button(page, "Connect Discord").click();
    const form = dialog(page);
    await expect(form).toContainText("only the messages that Discord notifies you about");
    await expect(form).toContainText("Discord does not permit this. It can close your account");
    await expect(form).toContainText("The copied text opens your complete Discord account");
    await expect(form).toContainText('Click the request with the name "messages"');
    await expect(form.getByRole("button", { name: "Open Discord" })).toBeVisible();
    const request = form.getByLabel("The copied request");
    const connect = form.getByRole("button", { name: "Connect Discord" });
    await expect(connect).toBeDisabled();
    await request.fill("curl 'https://discord.com/' -H 'authorization: old'");
    await page.screenshot({ path: info.outputPath("form.png") });
    await connect.click();
    await expect(form).toContainText("Discord ended the session, so copy the request again");
    await request.fill("curl 'https://discord.com/' -H 'authorization: new'");
    await connect.click();
    await expect(form).toHaveCount(0);

    await button(page, "Open Tutti").click();
    const chats = {
      "Alice Martin": "Hello from Discord",
      Trip: "We leave at 8",
      "#general, Climbers": "Who has a rope?",
    };
    for (const [name, text] of Object.entries(chats)) {
      await page.getByRole("button", { name: new RegExp(`^${name}`) }).click();
      await expect(messages(page)).toContainText(text);
      const field = page.getByLabel("Message", { exact: true });
      await field.fill(`Hello ${name}`);
      await field.press("Enter");
      await expect(messages(page)).toContainText(`You wrote: Hello ${name}`);
    }
    await page.screenshot({ path: info.outputPath("channel.png") });

    await openNetwork(page, "Discord");
    await disconnect(page, "ada");
    await expect(button(page, "Discord. Not connected")).toBeVisible();
  });
});
