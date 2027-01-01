import { button, dialog, expect, leaveFirstScreen, openNetwork, test } from "./hub.ts";

test.describe("with the programs of the networks", () => {
  test.use({ simulated: false, bridges: "bridges" });

  test("a phone alone connects WhatsApp with a code", async ({ page }, info) => {
    await button(page, "Connect WhatsApp").click();
    const form = dialog(page);
    await expect(form).toContainText("leave the number empty");
    await form.getByLabel("Phone number").fill("+33612345678");
    await page.screenshot({ path: info.outputPath("form.png") });
    // A phone stops the requests of Tutti while WhatsApp is in front. The hub
    // gets the second one here, but its answer does not arrive.
    let requests = 0;
    await page.route("**/ConnectAccount", async (r) => {
      if (++requests !== 2) return r.continue();
      await r.fetch();
      await r.abort();
    });
    await button(page, "Show the code").click();
    await expect(form).toContainText("Enter this code in WhatsApp.");
    await expect(form).toContainText("ABCD-1234");
    await page.screenshot({ path: info.outputPath("code.png") });
    await expect(form).toHaveCount(0);
    expect(requests).toBeGreaterThan(2);
    await leaveFirstScreen(page);
    await openNetwork(page, "WhatsApp");
    await expect(page.getByRole("group", { name: "+33 6 12 34 56 78" })).toBeVisible();
  });

  test("the step with the code of WhatsApp has nothing else", async ({ page }, info) => {
    await button(page, "Connect WhatsApp").click();
    const form = page.getByRole("dialog", { name: "Add a WhatsApp number" });
    await expect(form.getByLabel("Name in Tutti")).toBeVisible();
    // The phone scans nothing, so the first code stays.
    let requests = 0;
    await page.route("**/ConnectAccount", (r) => (++requests === 1 ? r.continue() : undefined));
    await button(page, "Show the code").click();
    await expect(form).toContainText("On your phone, open WhatsApp, then Linked devices. Scan this code.");
    await expect(form.getByLabel("Name in Tutti")).toHaveCount(0);
    await expect(button(page, "Cancel")).toHaveCount(0);
    const code = form.getByLabel("QR code");
    expect(await code.boundingBox()).toMatchObject({ width: 176, height: 176 });
    expect(await code.locator("..").boundingBox()).toMatchObject({ width: 206, height: 206 });
    await page.screenshot({ path: info.outputPath("scan.png") });
  });

  test("the way back from the code to the number is no error", async ({ page }) => {
    await button(page, "Connect WhatsApp").click();
    const form = page.getByRole("dialog", { name: "Add a WhatsApp number" });
    // The phone scans nothing, so the first code stays.
    let requests = 0;
    await page.route("**/ConnectAccount", (r) => (++requests === 1 ? r.continue() : undefined));
    await button(page, "Show the code").click();
    await expect(form.getByLabel("QR code")).toBeVisible();
    await button(page, "Use the phone number").click();
    await expect(form.getByLabel("Phone number")).toBeVisible();
    await expect(button(page, "Show the code")).toBeEnabled();
    await expect(form.getByRole("alert")).toHaveCount(0);
    await expect(form).not.toContainText(/abort|cancel/i);
  });

  test("a phone that ended the pairing needs only the emoji", async ({ page }, info) => {
    await button(page, "Connect SMS").click();
    const form = dialog(page);
    await expect(form).not.toContainText("QR code");
    await expect(form.getByRole("button", { name: "Connect the phone" })).toBeDisabled();
    await form.getByLabel("The copied request").fill("curl 'https://messages.google.com/web/config'");
    await form.getByRole("button", { name: "Connect the phone" }).click();
    await expect(form).toContainText("🦊");
    await expect(form).toHaveCount(0);

    await leaveFirstScreen(page);
    await openNetwork(page, "SMS");
    await button(page, "Sign in again").click();
    await expect(form).toContainText("Tutti uses your last Google session");
    await expect(form.getByRole("textbox")).toHaveCount(0);
    await page.screenshot({ path: info.outputPath("again.png") });
    await form.getByRole("button", { name: "Use a new login" }).click();
    await expect(form.getByLabel("The copied request")).toBeVisible();
    await form.getByRole("button", { name: "Close" }).click();
    await button(page, "Sign in again").click();
    await form.getByRole("button", { name: "Sign in again" }).click();
    await expect(form).toContainText("🦊");
    await expect(form).toHaveCount(0);
    await expect(page.getByRole("region", { name: "SMS signed you out" })).toHaveCount(0);
    await expect(page.getByRole("group", { name: "ada@example.com" })).toBeVisible();
  });

  test("a Google session that ended needs a new request", async ({ page }) => {
    await button(page, "Connect SMS").click();
    const form = dialog(page);
    const request = form.getByLabel("The copied request");
    await request.fill("curl 'https://messages.google.com/web/config?ended'");
    await form.getByRole("button", { name: "Connect the phone" }).click();
    await expect(form).toHaveCount(0);

    await leaveFirstScreen(page);
    await openNetwork(page, "SMS");
    await button(page, "Sign in again").click();
    await expect(request).toHaveCount(0);
    await form.getByRole("button", { name: "Sign in again" }).click();
    await expect(form).toContainText("Google ended the session");
    await expect(request).toBeVisible();
  });

  test("the list tells how each network connects", async ({ page }) => {
    await expect(page.getByRole("region", { name: "WhatsApp", exact: true })).toContainText(
      "Scan a code with your phone",
    );
    for (const network of ["Messenger", "X", "Google Chat", "Discord"]) {
      await expect(page.getByRole("region", { name: network, exact: true })).toContainText(
        "Copy a request from your browser",
      );
    }
  });
});

test.describe("with the apps of the server", () => {
  test.use({ simulated: false, serverApps: true });

  test("Telegram asks for the phone number only, and Teams for nothing", async ({ page }, info) => {
    await button(page, "Connect Telegram").click();
    const form = dialog(page);
    const send = form.getByRole("button", { name: "Send the code" });
    await expect(send).toBeDisabled();
    await expect(form.getByLabel("API ID")).toHaveCount(0);
    await expect(form.getByLabel("API hash")).toHaveCount(0);
    await form.getByLabel("Phone number").fill("+33600000000");
    // No click here, because the hub then calls the real Telegram.
    await expect(send).toBeEnabled();
    await page.screenshot({ path: info.outputPath("telegram.png") });
    await form.getByRole("button", { name: "Close" }).click();

    await button(page, "Connect Teams").click();
    await expect(form).toContainText("Tutti shows a code, and you enter it on the page of Microsoft.");
    await expect(form.getByLabel(/ID/)).toHaveCount(0);
    await expect(form.getByRole("button", { name: "Log in with Microsoft" })).toBeEnabled();
    await page.screenshot({ path: info.outputPath("teams.png") });
  });
});
