import { button, expect, messages, startMailServer, test } from "./hub.ts";

test.describe("with real accounts", () => {
  test.use({ simulated: false });

  test("the user connects Zulip, and answers in a topic", async ({ page }, info) => {
    const server = await startMailServer();
    try {
      await button(page, "Connect Zulip").click();
      await page.getByLabel("Address of your Zulip").fill(server.zulip);
      await page.getByLabel("Your email address in Zulip").fill(server.address);
      await page.getByLabel("API key", { exact: true }).fill("wrong");
      await page.screenshot({ path: info.outputPath("zulip-form.png") });
      await button(page, "Connect Zulip").last().click();
      await expect(page.getByRole("alert")).toContainText("the API key is wrong");
      await page.getByLabel("API key", { exact: true }).fill(server.password);
      await button(page, "Connect Zulip").last().click();
      await expect(page.getByRole("region", { name: "Zulip", exact: true })).toContainText("Connected");
      await button(page, "Open your chats").click();

      await page.getByRole("button", { name: /^Alice Martin/ }).click();
      await expect(messages(page)).toContainText("Did you see the new release?");
      await page.getByLabel("Message", { exact: true }).fill("Not yet");
      await button(page, "Send by Zulip").click();
      await expect(messages(page)).toContainText("You said: Not yet");

      // The topic of the stream is a thread, and its first message has the name.
      await page.getByRole("button", { name: /^#general/ }).click();
      const first = messages(page).getByRole("article").filter({ hasText: "Who writes the notes?" });
      await expect(first).toContainText("release 2");
      await expect(messages(page)).not.toContainText("I do.");
      await page.screenshot({ path: info.outputPath("zulip-topic.png") });
      await first.getByRole("button", { name: /1 reply/ }).click();
      const thread = page.getByRole("region", { name: "Thread", exact: true });
      await expect(thread).toContainText("I do.");
      await thread.getByLabel("Reply in this thread").fill("Thank you");
      await thread
        .getByRole("button", { name: /^Reply by Zulip|^Reply/ })
        .last()
        .click();
      await expect(thread.getByRole("article").filter({ hasText: "Thank you" })).toHaveAccessibleName(
        /sent$/,
      );
    } finally {
      server.stop();
    }
  });

  test("the user connects an IRC server, and writes in a channel", async ({ page }, info) => {
    const server = await startMailServer();
    try {
      await button(page, "Connect IRC").click();
      await page.getByLabel("Server", { exact: true }).fill(server.irc);
      await page.getByLabel("Nickname", { exact: true }).fill("sam");
      await page.getByLabel("Password of the nickname").fill(server.password);
      await page.getByLabel("Channels").fill("#tutti");
      await page.screenshot({ path: info.outputPath("irc-form.png") });
      await button(page, "Connect IRC").last().click();
      await expect(page.getByRole("region", { name: "IRC", exact: true })).toContainText("Connected");
      await button(page, "Open your chats").click();

      await page.getByRole("button", { name: /^#tutti/ }).click();
      await expect(messages(page)).toContainText("You joined this channel");
      const field = page.getByLabel("Message", { exact: true });
      await field.fill("Hello all");
      await field.press("Enter");
      const mine = messages(page).getByRole("article").filter({ hasText: "Hello all" });
      await expect(mine).toHaveCount(1);
      await expect(mine).toHaveAccessibleName(/sent$/);
    } finally {
      server.stop();
    }
  });
});
