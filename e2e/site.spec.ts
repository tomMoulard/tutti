import { button, expect, messages, test } from "./hub.ts";

// The hub has one address for the page and one for the API, as on a server on
// the internet. See internal/hub/site.go.
test.use({ split: true, signedIn: false });

test("the page uses an API with its own address", async ({ page, hub }) => {
  const app = new URL(page.url());
  const calls: string[] = [];
  page.on("request", (r) => calls.push(r.url()));
  const problems: string[] = [];
  page.on("console", (m) => m.type() === "error" && problems.push(m.text()));

  await page.getByLabel("Name", { exact: true }).fill("Tom");
  await page.getByLabel("Password", { exact: true }).fill("Long-password-1");
  await page.getByLabel("Password again").fill("Long-password-1");
  await button(page, "Create account").click();
  await page
    .getByRole("button", { name: /^Climbing gear, / })
    .first()
    .click();
  await expect(messages(page)).toBeVisible();

  // The browser keeps the session for the API only, and no script can read it.
  const [cookie, ...others] = await page.context().cookies();
  expect(others).toEqual([]);
  expect(cookie).toMatchObject({
    name: "__Host-tutti",
    domain: "api.tutti.localhost",
    httpOnly: true,
    secure: true,
    sameSite: "Strict",
  });

  // The open stream brings a new message without a reload.
  await hub.call("LogIn", { name: "Tom", password: "Long-password-1" });
  await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000099",
    fromName: "Zoe",
    body: "Hello from the stream",
  });
  await expect(page.getByRole("button", { name: /^Zoe, / }).first()).toBeVisible();

  // A file goes to the API and comes back.
  const upload = page.waitForResponse((r) => r.request().method() === "POST" && r.url().includes("/files?"));
  const chooser = page.waitForEvent("filechooser");
  await button(page, "Attach").click();
  await button(page, "File").click();
  await (await chooser).setFiles({ name: "note.txt", mimeType: "text/plain", buffer: Buffer.from("a note") });
  expect((await upload).status()).toBe(200);

  await page.reload();
  await expect(page.getByRole("button", { name: /^Zoe, / }).first()).toBeVisible();
  expect(problems).toEqual([]);
  expect(calls.filter((u) => u.includes("/tutti.v1.") && u.startsWith(app.origin))).toEqual([]);
});
