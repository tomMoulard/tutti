import {
  button,
  dialog,
  expect,
  expectTarget,
  messages,
  openSettings,
  startMailServer,
  test,
} from "./hub.ts";

test.describe("with a real account", () => {
  test.use({ simulated: false });

  test("the user connects Bluesky with an app password, and answers a person and a group", async ({
    page,
  }, info) => {
    const server = await startMailServer();
    try {
      await button(page, "Connect Bluesky").click();
      const form = dialog(page);
      await expect(form).toContainText('select "Allow access to your direct messages"');
      await expect(form).toContainText("The messages have no end-to-end encryption");
      await expect(form.getByRole("button", { name: "Open the app passwords" })).toBeVisible();
      const connect = form.getByRole("button", { name: "Connect Bluesky" });
      await form.getByLabel("Your handle in Bluesky").fill(server.blueskyHandle);
      await form.getByLabel("App password", { exact: true }).fill("the password of my account");
      await form.getByLabel("Address of your server").fill(server.bluesky);
      await connect.click();
      await expect(form).toContainText("this is not an app password");
      await page.screenshot({ path: info.outputPath("form.png") });
      await form.getByLabel("App password", { exact: true }).fill(server.blueskyPassword);
      await connect.click();
      await expect(form).toHaveCount(0);
      await expect(page.getByRole("region", { name: "Bluesky", exact: true })).toContainText("Connected");
      await button(page, "Open your chats").click();

      await page.getByRole("button", { name: /^Alice Martin/ }).click();
      await expect(messages(page)).toContainText("Did you read my last post?");
      const field = page.getByLabel("Message", { exact: true });
      await field.fill("Not yet");
      await button(page, "Send by Bluesky").click();
      await expect(messages(page)).toContainText("You said: Not yet");
      await expect(
        messages(page)
          .getByRole("article")
          .filter({ hasText: /^Not yet/ }),
      ).toHaveCount(1);
      await page.screenshot({ path: info.outputPath("chat.png") });

      await page.getByRole("button", { name: /^Climbing/ }).click();
      await expect(messages(page)).toContainText("Who has a rope?");
      await field.fill("I have one");
      await field.press("Enter");
      const mine = messages(page).getByRole("article").filter({ hasText: "I have one" });
      await expect(mine).toHaveCount(1);
      await expect(mine).toHaveAttribute("aria-label", /, sent$/);
    } finally {
      server.stop();
    }
  });
});

test("a chat of Bluesky sends no file, and an ended session needs the user", async ({ page, hub }, info) => {
  await hub.call("Receive", {
    network: "bluesky",
    fromAddress: "did:plc:noor",
    fromName: "Noor Haddad",
    body: "Hello",
  });
  await page.getByRole("button", { name: /^Noor Haddad, Bluesky/ }).click();
  await expectTarget(page, "Bluesky");
  await page.screenshot({ path: info.outputPath("simulated.png") });
  await page.getByLabel("Message", { exact: true }).fill("Hi Noor");
  await button(page, "Send by Bluesky").click();
  await expect.poll(() => hub.sent()).toEqual(["bluesky:Hi Noor"]);

  await page.getByLabel("Message", { exact: true }).evaluate((el) => {
    const data = new DataTransfer();
    data.items.add(new File(["a"], "rope.txt", { type: "text/plain" }));
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
  });
  await expect(page.getByText("Bluesky cannot carry files")).toBeVisible();

  await hub.call("SetBehavior", {
    network: "bluesky",
    linkError: "make a new app password",
    signedOut: true,
  });
  await openSettings(page, "Networks");
  await expect(button(page, "Bluesky. Signed out")).toBeVisible();
});

test("the switch for read messages tells that only the user sees them in Bluesky", async ({ page }) => {
  await openSettings(page, "Networks");
  await button(page, /^Bluesky\. /).click();
  const reads = page.getByRole("switch", { name: "Mark messages as read in Bluesky too" });
  await expect(page.getByText("Other people do not see it.")).toBeVisible();
  await expect(page.getByRole("switch", { name: "Tell people you read their message" })).toHaveCount(0);
  await reads.click();
  await expect(reads).toHaveAttribute("aria-checked", "true");
});
