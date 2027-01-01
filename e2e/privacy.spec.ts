import type { Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  lockAgain,
  messages,
  openHidden,
  openSettings,
  select,
  test,
  user,
} from "./hub.ts";

const passphrase = "open sesame";
const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const lock = (page: Page) => page.getByRole("region", { name: "Lock", exact: true });

const flip = async (page: Page, name: string) => {
  const s = page.getByRole("switch", { name, exact: true });
  const before = await s.getAttribute("aria-checked");
  await s.click();
  await expect(s).toHaveAttribute("aria-checked", before === "true" ? "false" : "true");
};
const options = async (hub: Hub) => (await hub.call("GetSettings")).settings;

/** Sets the passphrase, and opens the options of the hidden chats. */
async function openPrivacy(page: Page, hub: Hub) {
  await hub.call("SetPassphrase", { new: passphrase });
  await openSettings(page, "Privacy and data");
  await openHidden(page, passphrase);
  await expect(button(page, lockAgain)).toBeVisible();
}

test("each option of the privacy page stays, and needs the passphrase", async ({ page, hub }, info) => {
  await openSettings(page, "Privacy and data");
  await expect(page.getByText("Set a passphrase below first")).toBeVisible();
  await flip(page, "Blur Tutti in the app switcher");
  await flip(page, "Block screenshots");
  await page.setViewportSize({ width: 1360, height: 1500 });
  await page.screenshot({ path: info.outputPath("privacy.png"), fullPage: true });
  await openPrivacy(page, hub);
  await select(page, "Lock Tutti", "After 5 minutes");
  await expect(page.getByText("Open with", { exact: true })).toBeVisible();
  await select(page, "Lock again by itself", "After 1 hour");
  await select(page, "When unlocked, show them", "In their own section");
  await select(page, "Forward from hidden chats", "Never");
  await select(page, "Notifications of hidden chats", "Name only");
  await select(page, "Find them in search", "Never");
  await flip(page, "Their photos go to the camera roll");
  await flip(page, "The assistant can read them by itself");
  await page.screenshot({ path: info.outputPath("privacy-open.png"), fullPage: true });
  expect(await options(hub)).toMatchObject({
    showInSwitcher: true,
    blockScreenshots: true,
    lockMinutes: 5,
    autoLockMinutes: 60,
    hiddenApart: true,
    hiddenForward: "HIDDEN_FORWARD_NEVER",
    hiddenNameOnly: true,
    hiddenNotInSearch: true,
    assistantReadsHidden: true,
    hiddenCameraRoll: true,
  });
  await button(page, "Reset this page").click();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await button(page, lockAgain).click();
  await expect(page.getByText("These options are locked", { exact: true })).toBeVisible();
  await expect(page.getByText("They tell which chats you hide.")).toBeVisible();
  await expect(button(page, "Change the passphrase")).toHaveCount(0);
  // The menu of the lock asks for the passphrase after the choice.
  await expect(page.getByText("Open with", { exact: true })).toBeVisible();
  await button(page, "Lock Tutti: Never").click();
  await page.getByRole("menu").getByRole("button", { name: "After 1 hour" }).click();
  await dialog(page).getByLabel("Passphrase", { exact: true }).fill(passphrase);
  await button(page, "Unlock").click();
  await expect(dialog(page)).toHaveCount(0);
  await expect.poll(async () => (await options(hub)).lockMinutes).toBe(60);
});

test("the screen locks after a time, and opens with the passphrase", async ({ page, hub, context }, info) => {
  await page.clock.install();
  await openPrivacy(page, hub);
  await select(page, "Lock Tutti", "After 1 minute");
  await button(page, "Chats").click();
  await row(page, "Bob Chen").click();
  await expect(messages(page)).toContainText("in the train");
  await page.clock.runFor(40_000);
  await page.keyboard.press("Shift"); // A key starts the time again.
  await page.clock.runFor(40_000);
  await expect(messages(page)).toBeVisible();
  await page.clock.runFor(30_000);
  await expect(lock(page)).toBeVisible();
  await expect(page.getByText("in the train")).toHaveCount(0);

  // A new page is locked too.
  await page.reload();
  await expect(lock(page)).toBeVisible();
  const text = page.getByLabel("Passphrase", { exact: true });
  await text.fill("wrong one");
  // A second Enter does not use one more try.
  const answer = Promise.withResolvers<void>();
  await page.route("**/Unlock", async (r) => {
    await answer.promise;
    await r.continue();
  });
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  answer.resolve();
  await expect(page.getByRole("alert")).toHaveText("This passphrase is not right.You can try 4 more times.");
  await expect(text).toBeFocused();
  // On a phone, the two sentences stand beside each other, and the icon is in their middle.
  const size = page.viewportSize() ?? { width: 1280, height: 720 };
  await page.setViewportSize({ width: 393, height: 852 });
  const box = async (of: Locator) => (await of.boundingBox()) ?? { x: 0, y: 0, width: 0, height: 0 };
  const alert = page.getByRole("alert");
  const wrong = await box(alert.getByText("This passphrase is not right."));
  const left = await box(alert.getByText("You can try 4 more times."));
  const icon = await box(alert.locator("svg"));
  expect(wrong.height).toBeCloseTo(40.6, 0);
  expect(left.height).toBe(wrong.height);
  expect(left.y).toBe(wrong.y);
  expect(left.x - wrong.x - wrong.width).toBeAbout(8);
  expect(icon.y + icon.height / 2).toBeCloseTo(wrong.y + wrong.height / 2, 0);
  await page.screenshot({ path: info.outputPath("wrong-passphrase.png") });
  await page.setViewportSize(size);
  await text.fill(passphrase);
  await button(page, "Unlock").click();
  await expect(row(page, "Bob Chen")).toBeVisible();
  // The screen is open, and the hidden chats stay closed.
  await expect(button(page, "Show hidden chats")).toBeVisible();

  // The password of the account also opens it, after a log out.
  await page.clock.runFor(70_000);
  await expect(lock(page)).toBeVisible();
  await button(page, "Log out").click();
  const question = page.getByRole("dialog", { name: "Log out of Tutti?" });
  await expect(question).toContainText("You need your name and account password to come back.");
  expect((await box(question.getByRole("button", { name: "Cancel" }))).width).toBeAbout(78.8);
  expect((await box(button(page, "Log out now"))).width).toBeAbout(82.9);
  await question.getByRole("button", { name: "Cancel" }).click();
  // A user who never had a password comes back with the connected account.
  await page.route("**/ListDevices", (r) =>
    r.fulfill({ json: { noPassword: true, googleAddress: "sam@example.com" } }),
  );
  await button(page, "Log out").click();
  await expect(question).toContainText("You need your Google account to come back.");
  await button(page, "Log out now").click();
  await page.getByLabel("Name", { exact: true }).fill(user.name);
  await page.getByLabel("Password", { exact: true }).fill(user.password);
  await page.keyboard.press("Enter");
  await expect(row(page, "Bob Chen")).toBeVisible();
  await hub.logIn(context);
});

/** Hides or shows the page, as a change of the tab does. */
const setVisible = (page: Page, state: "hidden" | "visible") =>
  page.evaluate((now) => {
    Object.defineProperty(document, "visibilityState", { value: now, configurable: true });
    document.dispatchEvent(new Event("visibilitychange"));
  }, state);

test("a lock can come as soon as the user leaves, or never", async ({ page, hub }) => {
  await openPrivacy(page, hub);
  await select(page, "Lock again by itself", "Never");
  await setVisible(page, "hidden");
  await setVisible(page, "visible");
  await expect(button(page, lockAgain)).toBeVisible();
  await select(page, "Lock again by itself", "At once");
  await button(page, "Chats").click();
  await expect(page.getByText("Hidden chats are visible until you leave Tutti")).toBeVisible();
  await setVisible(page, "hidden");
  await expect(button(page, "Show hidden chats")).toBeVisible();
  await button(page, "Show hidden chats").click();
  await expect(dialog(page)).toContainText("They stay visible until you leave Tutti.");
  await page.keyboard.press("Escape");

  await button(page, "Settings").click();
  await openHidden(page, passphrase);
  await setVisible(page, "visible");
  await select(page, "Lock Tutti", "At once");
  await setVisible(page, "hidden");
  await expect(lock(page)).toBeVisible();
  // The lock stays when the user comes back, and in a new page.
  await setVisible(page, "visible");
  await page.reload();
  await expect(lock(page)).toBeVisible();
});

test("the file window and the camera of a phone do not lock Tutti", async ({ page, hub }) => {
  await openPrivacy(page, hub);
  await select(page, "Lock Tutti", "At once");
  await select(page, "Lock again by itself", "At once");
  await button(page, "Chats").click();
  await row(page, "Bob Chen").click();
  await button(page, "Attach").click();
  const chooser = page.waitForEvent("filechooser");
  await dialog(page).getByRole("button", { name: "File", exact: true }).click();
  const file = await chooser;
  await setVisible(page, "hidden");
  await setVisible(page, "visible");
  await file.setFiles({ name: "plan.txt", mimeType: "text/plain", buffer: Buffer.from("hello") });
  await expect(dialog(page)).toContainText("plan.txt");
  // The hidden chats are still open too.
  await expect(page.getByText("Hidden chats are visible until you leave Tutti")).toBeVisible();
  await setVisible(page, "hidden");
  await expect(lock(page)).toBeVisible();
});

test("the phone opens the locked screen, and a notification opens its chat after that", async ({
  page,
  hub,
}) => {
  await openPrivacy(page, hub);
  await select(page, "Lock Tutti", "After 5 minutes");
  const { chats } = await hub.call("ListChats");
  const bob = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  await page.evaluate(() => {
    for (const k of Object.keys(localStorage)) if (k.endsWith("last-touch")) localStorage.setItem(k, "1");
  });
  await page.addInitScript((target) => {
    const g = globalThis as unknown as Record<string, unknown>;
    let next = target;
    let ok = false;
    const covers: unknown[] = [];
    const bars: string[] = [];
    Object.assign(g, {
      covers,
      bars,
      TuttiShell: {
        looks: () => true,
        notifyState: () => "granted",
        colors: (color: string) => bars.push(color),
        takeTarget: () => {
          const t = next;
          next = "";
          return t;
        },
        cover: (...args: unknown[]) => covers.push(args),
        confirm: () => {
          (g.tuttiConfirmed as (ok: boolean) => void)(ok);
          ok = true;
        },
      },
    });
  }, `personId/${bob}`);
  await page.reload();
  await expect(lock(page)).toBeVisible();
  const covers = () => page.evaluate(() => (globalThis as unknown as { covers: unknown[] }).covers);
  expect((await covers()).at(-1)).toEqual([false, true]);
  // The bars of the phone and the area behind the page have the color of the page.
  const colors = () =>
    page.evaluate(() => [
      (globalThis as unknown as { bars: string[] }).bars.at(-1),
      getComputedStyle(document.documentElement).backgroundColor,
    ]);
  expect(await colors()).toEqual(["#F7F7F6", "rgb(247, 247, 246)"]);
  // The check of the phone comes first, and the passphrase has its own field.
  await expect(lock(page).getByRole("button")).toHaveText([
    "Use your fingerprint",
    "Use your passphrase",
    "Log out",
  ]);
  await button(page, "Use your fingerprint").click();
  await expect(page.getByRole("alert")).toContainText("The phone did not confirm");
  await button(page, "Use your fingerprint").click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  expect(await colors()).toEqual(["#FFFFFF", "rgb(255, 255, 255)"]);
});

test("the page is not clear while a different tab is in front", async ({ page, hub }) => {
  const show = (state: string) =>
    page.evaluate((s) => {
      Object.defineProperty(document, "visibilityState", { value: s, configurable: true });
      document.dispatchEvent(new Event("visibilitychange"));
      return document.documentElement.style.filter;
    }, state);
  await expect(row(page, "Bob Chen")).toBeVisible();
  expect(await show("hidden")).toContain("blur");
  expect(await show("visible")).toBe("");
  await hub.call("UpdateSettings", { settings: { ...(await options(hub)), showInSwitcher: true } });
  await expect.poll(() => show("hidden")).toBe("");
});

test("the hidden chats have their group, and a forward asks first", async ({ page, hub }) => {
  await openPrivacy(page, hub);
  await select(page, "When unlocked, show them", "In their own section");
  await button(page, "Chats").click();
  await row(page, "Bob Chen").click();
  await button(page, "Chat options").click();
  await button(page, "Hide").click();
  // The language of this chat does nothing now, and the sheet tells it.
  await button(page, "Translate messages into: As in settings, off").click();
  await button(page, "Deutsch").click();
  await button(page, "Done").click();
  await expect(dialog(page)).toContainText("A hidden chat has no automatic translation");
  await button(page, "Close").click();
  await expect(button(page, "Hidden chats")).toBeVisible();
  const search = page.getByLabel("Find a chat");
  await search.fill("Bob");
  await expect(row(page, "Bob Chen").first()).toBeVisible();
  await search.fill("");
  await button(page, "Hidden chats").hover();
  await button(page, "Menu of Hidden").click();
  await expect(page.getByRole("menu").getByText("Organise sections")).toBeVisible();
  await page.keyboard.press("Escape");

  const message = messages(page).getByRole("article").filter({ hasText: "in the train" });
  await message.hover();
  await message.getByRole("button", { name: "Forward" }).click();
  const sheet = page.getByRole("dialog", { name: "Forward" });
  await sheet.getByLabel("Find a person or a team").fill("carol");
  await sheet.getByRole("checkbox", { name: /^Carol Diaz/ }).click();
  await sheet.getByRole("button", { name: "Forward the message" }).click();
  await expect(sheet.getByRole("alert")).toContainText("This comes from a hidden chat.");
  expect(await hub.sent()).toEqual([]);
  await sheet.getByRole("button", { name: "Forward anyway" }).click();
  await expect(sheet).toHaveCount(0);
  await expect.poll(async () => (await hub.sent()).length).toBe(1);

  await openSettings(page, "Privacy and data");
  await expect(
    page.getByRole("group", { name: "Hidden now" }).getByText("Bob Chen", { exact: true }),
  ).toBeVisible();
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Dan Okafor");
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await expect(page.getByText(/^(Bob Chen and Dan Okafor|Dan Okafor and Bob Chen)$/)).toBeVisible();
});

test("old messages and files go away, after a question", async ({ page, hub }, info) => {
  await openSettings(page, "Privacy and data");
  await expect(page.getByRole("group", { name: "Space used" })).toContainText("0 B of files");
  await expect(button(page, "Clean up")).toBeDisabled();
  await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000003",
    body: "a file",
    files: [{ name: "a.txt", mediaType: "text/plain", data: "aGVsbG8=" }],
  });
  await button(page, "Chats").click();
  await row(page, "Bob Chen").click();
  const wait = page.waitForEvent("download");
  await messages(page).getByRole("button", { name: "Download a.txt" }).click();
  await wait;
  await openSettings(page, "Privacy and data");
  await button(page, "Clean up").click();
  await expect(page.getByText("5 B are free again.")).toBeVisible();

  await button(page, "1 year").click();
  await expect(dialog(page)).toHaveAttribute("aria-label", "Keep messages for 1 year?");
  await expect(dialog(page)).toContainText(/No message is from before .+ \d{4}\. Tutti deletes/);
  await expect(dialog(page)).toContainText("Pinned messages stay. The networks keep their copy.");
  await button(page, "Keep all messages").click();
  expect((await options(hub)).keepDays).toBeUndefined();
  // On a phone, the buttons are one below the other, and the deletion is first.
  const size = page.viewportSize();
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "1 year").click();
  const top = async (name: string) => (await button(page, name).boundingBox())?.y ?? 0;
  expect(await top("Keep all messages")).toBeGreaterThan((await top("Delete, then keep 1 year")) + 40);
  await page.screenshot({ path: info.outputPath("keep-phone.png") });
  await button(page, "Keep all messages").click();
  if (size) await page.setViewportSize(size);
  await button(page, "1 year").click();
  await button(page, "Delete, then keep 1 year").click();
  await expect(button(page, "1 year")).toHaveAttribute("aria-pressed", "true");
  expect((await options(hub)).keepDays).toBe(365);
  await button(page, "Always").click();
  await expect(button(page, "Always")).toHaveAttribute("aria-pressed", "true");
  // A different device can set a number that is not in the list.
  await hub.call("UpdateSettings", { settings: { ...(await options(hub)), keepDays: 60 } });
  await expect(button(page, "60 days")).toHaveAttribute("aria-pressed", "true");
});

test("the user deletes everything with the password", async ({ page, hub }) => {
  await hub.call("CreateTopic", { name: "Trains" });
  await page.evaluate(() => {
    localStorage.setItem("tutti-view", '"x"');
    localStorage.setItem("tutti-01a2b96e-65d0-7501-ad5e-42b63d58113a-view", '"of Ana"');
  });
  await openSettings(page, "Privacy and data");
  await button(page, "Delete everything in Tutti").click();
  // The deletion waits for the password in pale red, and not in gray.
  const last = button(page, "Delete everything");
  await expect(last).toBeDisabled();
  await expect(last).toHaveCSS("opacity", "0.4");
  const password = page.getByLabel("Account password");
  await password.fill("wrong");
  await button(page, "Delete everything").click();
  await expect(dialog(page).getByRole("alert")).toContainText("The current password is wrong.");
  expect((await hub.call("ListTopics")).topics.length).toBeGreaterThan(0);
  await password.fill(user.password);
  await button(page, "Delete everything").click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(button(page, "Settings")).toBeVisible();
  await expect
    .poll(async () => ((await hub.call("ListTopics")).topics ?? []).map((t: { name: string }) => t.name))
    .not.toContain("Trains");
  expect(await page.evaluate(() => Object.values(localStorage).join())).toContain("of Ana");
  expect(await page.evaluate(() => localStorage.getItem("tutti-view"))).toBeNull();
});

test("a button of a notification acts one time, also after the screen was locked", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const bob = chats.find((c: { title: string }) => c.title === "Bob Chen").personId;
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "are you there?" });
  let reads = 0;
  page.on("request", (r) => {
    if (r.url().endsWith("/MarkChatsRead")) reads++;
  });
  await page.clock.install();
  await openPrivacy(page, hub);
  await select(page, "Lock Tutti", "After 1 minute");
  await button(page, "Chats").click();
  await expect(row(page, "Bob Chen")).toBeVisible();
  await page.clock.runFor(70_000);
  await expect(lock(page)).toBeVisible();
  // The button of a notification, as the service worker tells it.
  await page.evaluate(
    (target) =>
      navigator.serviceWorker.dispatchEvent(
        new MessageEvent("message", { data: { target, button: "read" } }),
      ),
    `personId/${bob}`,
  );
  // Nothing changes behind the lock.
  await page.waitForTimeout(1500);
  expect(reads).toBe(0);
  await page.getByLabel("Passphrase", { exact: true }).fill(passphrase);
  await button(page, "Unlock").click();
  await expect(row(page, "Bob Chen")).toBeVisible();
  await expect.poll(() => reads).toBe(1);
  await page.waitForTimeout(1500);
  expect(reads).toBe(1);
});

test("the user selects the chats that the assistant reads", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: {
      ...settings,
      assistant: { level: "ASSISTANT_LEVEL_ALONE" },
      networkRules: { slack: { assistant: "ASSISTANT_LEVEL_OFF" } },
    },
  });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SetChatOptions", { personId, options: { assistant: "ASSISTANT_LEVEL_OFF" } });
  await openSettings(page, "Privacy and data");
  await expect(page.getByText("Never, it gets the names only")).toBeVisible();
  await expect(page.getByRole("button", { name: /^Chats of the assistant: All but \d+$/ })).toBeVisible();
  await page.route("**/SetChatOptions", (r) => r.abort());
  const readAll = async () => {
    await page.getByRole("button", { name: /^Chats of the assistant: / }).click();
    await page.getByRole("menu").getByRole("button", { name: "All", exact: true }).click();
  };
  await readAll();
  await expect(page.getByRole("alert")).toBeVisible();
  await expect(button(page, "Chats of the assistant: All but 1")).toBeVisible();
  await page.unroute("**/SetChatOptions");
  await readAll();
  await expect(button(page, "Chats of the assistant: All")).toBeVisible();

  // The assistant reads what had "Do nothing", and still does nothing there by itself.
  expect((await options(hub)).networkRules?.slack?.assistant).toBe("ASSISTANT_LEVEL_DRAFT");
  const after = (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === "Bob Chen");
  expect(after.options?.assistant).toBe("ASSISTANT_LEVEL_DRAFT");
  expect((await options(hub)).assistant.level).toBe("ASSISTANT_LEVEL_ALONE");

  // The page of the assistant has the list.
  await button(page, "Chats of the assistant: All").click();
  await page.getByRole("menu").getByRole("button", { name: "Only the ones I pick" }).click();
  await expect(page.getByRole("heading", { name: "Assistant" }).first()).toBeVisible();
  await button(page, "Privacy and data").click();
  await expect(button(page, "Chats of the assistant: Only the ones I pick")).toBeVisible();
});

test("an open hidden chat does not count as a chat that the assistant cannot read", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await openPrivacy(page, hub);
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await expect(page.getByText("Bob Chen")).toBeVisible();
  await expect(button(page, "Chats of the assistant: All")).toBeVisible();
});

test("a phone shows the open hidden chats first", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const top = async (text: string) =>
    (await page.getByText(text, { exact: true }).first().boundingBox())?.y ?? 0;
  await hub.call("SetPassphrase", { new: passphrase });
  await openSettings(page, "Privacy and data");
  expect(await top("Lock")).toBeLessThan(await top("Hidden chats"));
  await openHidden(page, passphrase);
  await expect(button(page, lockAgain)).toBeVisible();
  expect(await top("Hidden chats")).toBeLessThan(await top("Passkeys"));
  expect(await top("Passkeys")).toBeLessThan(await top("Lock"));
  await page.screenshot({ path: info.outputPath("privacy-phone.png"), fullPage: true });
});

test("the passphrase only is an option of the advanced page", async ({ page, hub }) => {
  await openPrivacy(page, hub);
  await openSettings(page, "Advanced");
  await flip(page, "Open Tutti with the passphrase only");
  await expect.poll(async () => (await options(hub)).lockPassphraseOnly).toBe(true);
  await openSettings(page, "Privacy and data");
  await expect(page.getByText("Passphrase", { exact: true })).toHaveCount(3);
});
