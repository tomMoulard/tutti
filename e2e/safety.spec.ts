import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  messages,
  openMerged,
  openNetwork,
  openSettings,
  test,
} from "./hub.ts";

const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const signals = async (hub: Hub): Promise<string[]> => (await hub.call("ListSignals")).signals ?? [];
const settings = async (hub: Hub) => (await hub.call("GetSettings")).settings;
const dot =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
const day = 24 * 60 * 60;
const strip = (page: Page) => page.getByRole("button", { name: /^Send by .*\. Deletes .*\. Change$/ });
const bar = (page: Page) => page.getByRole("button", { name: /delete themselves\. .*\. Options$/ });
/** Bob writes a message that deletes itself. */
const timed = (hub: Hub, network: string, body: string, timerSeconds: number) =>
  hub.call("Receive", {
    network,
    fromAddress: "+33600000003",
    fromName: "Bob Chen",
    body,
    timerSeconds,
  });
const personOf = async (hub: Hub, name: string) =>
  (await hub.call("ListChats")).chats.find((c: { title: string }) => c.title === name).personId as string;

/** The text of the chats that the device keeps. */
const copy = (page: Page) =>
  page.evaluate(
    () =>
      new Promise<string>((done) => {
        const r = indexedDB.open("tutti-saved", 1);
        r.onsuccess = () => {
          const s = r.result.transaction("answers").objectStore("answers");
          const keys = s.getAllKeys();
          const all = s.getAll();
          all.onsuccess = () => {
            r.result.close();
            const chats = all.result.filter((_, i) => String(keys.result[i]).startsWith("GetPersonChat"));
            done(chats.map((a: { data: Uint8Array }) => new TextDecoder().decode(a.data)).join("\n"));
          };
        };
      }),
  );

test("the user sets the timer of a chat, and sees where a message deletes itself", async ({
  page,
  hub,
}, info) => {
  await timed(hub, "telegram", "I moved", 0);
  await row(page, "Bob Chen, .*Telegram").click();
  await expect(messages(page)).toContainText("I moved");
  await expect(bar(page)).toHaveCount(0);
  await expect(strip(page)).toHaveCount(0);
  await button(page, "Chat options").click();
  await button(page, "More").click();
  await button(page, "Messages that delete themselves").click();
  const sheet = dialog(page);
  await expect(sheet).toContainText("For new messages. Bob sees this change.");
  await sheet
    .getByRole("group", { name: "Timer on Telegram" })
    .getByRole("button", { name: "1 day" })
    .click();
  await expect(
    sheet.getByRole("group", { name: "Timer on Telegram" }).getByRole("button", { name: "1 day" }),
  ).toHaveAttribute("aria-pressed", "true");
  await page.screenshot({ path: info.outputPath("sheet.png") });
  await button(page, "Done").click();
  expect(await signals(hub)).toContain("telegram timer direct:+33600000003 24h0m0s");
  await expect(bar(page)).toHaveAccessibleName("Some messages delete themselves. Telegram: 1 day. Options");
  await expect(strip(page)).toHaveAccessibleName(
    "Send by Telegram. +33 6 00 00 00 03. Deletes after 1 day. Change",
  );

  // The strip is the only place with the network of the next message.
  await expect(page.locator("[data-composer] [data-network]")).toHaveCount(1);

  await page.getByLabel("Message", { exact: true }).fill("See you");
  await button(page, "Send by Telegram").click();
  await expect(messages(page).getByRole("article").last()).toContainText(/2[34] h left/);
  await page.screenshot({ path: info.outputPath("chat.png") });

  // The option of this chat keeps the copy.
  await strip(page).click();
  await button(page, "Delete after").click();
  await sheet.getByRole("radio", { name: /^Keeps its copy/ }).click();
  await expect(sheet).toContainText("Telegram does not tell Bob that you keep them.");
  await button(page, "Done").click();
  await expect(messages(page).getByRole("article").last()).toContainText(/2[34] h left on Telegram/);
  await expect(strip(page)).toHaveAccessibleName(
    "Send by Telegram. +33 6 00 00 00 03. Deletes for Bob after 1 day. Change",
  );
  await expect(
    button(
      page,
      "Tutti keeps the messages that delete themselves. Telegram: 1 day. Bob is not told. Options",
    ),
  ).toBeVisible();
  // A different option of the chat does not forget this one.
  await button(page, "Chat options").click();
  await button(page, "More").click();
  await page.getByRole("switch", { name: "Always tell me" }).click();
  await expect
    .poll(
      async () => (await hub.call("ListChats")).chats.find((c: { options?: object }) => c.options)?.options,
    )
    .toMatchObject({ keepTimed: true, alwaysNotify: true });
  await button(page, "Messages that delete themselves").click();
  // The timer changes also while the hub still saves the other choice.
  let answer = () => {};
  const answered = new Promise<void>((done) => {
    answer = done;
  });
  await page.route("**/SetChatOptions", async (r) => {
    await answered;
    await r.continue();
  });
  await sheet.getByRole("radio", { name: /^Does as in settings/ }).click();
  await sheet.getByRole("group", { name: "Timer on Telegram" }).getByRole("button", { name: "Off" }).click();
  await expect.poll(() => signals(hub)).toContain("telegram timer direct:+33600000003 0s");
  answer();
  await expect(bar(page)).toHaveCount(0);
});

test("each message has its own clock, and a phone shows all the words of the bar", async ({
  page,
  hub,
}, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await timed(hub, "signal", "The key is under the blue pot.", day);
  await timed(hub, "signal", "Can you see the van?", 40);
  await row(page, "Bob Chen, .*Signal").click();
  const clock = (body: string) => messages(page).getByRole("article").filter({ hasText: body });
  await expect(clock("blue pot")).toContainText(/2[34] h left/);
  await expect(clock("the van")).toContainText(/\d s left/);

  await bar(page).click();
  await dialog(page)
    .getByRole("radio", { name: /^Keeps its copy/ })
    .click();
  await page.screenshot({ path: info.outputPath("sheet.png") });
  await button(page, "Done").click();
  const title = page.getByText("Tutti keeps the messages that delete themselves");
  await expect(title).toBeVisible();
  expect(await title.evaluate((e) => e.scrollHeight - e.clientHeight)).toBeLessThanOrEqual(1);
  await page.screenshot({ path: info.outputPath("chat.png") });
});

test("a message goes away at the end of its time, or stays when the user wants it", async ({ page, hub }) => {
  await timed(hub, "whatsapp", "stays", 0);
  await row(page, "Bob Chen, .*WhatsApp").click();
  await expect(messages(page)).toContainText("stays");
  await timed(hub, "whatsapp", "soon gone", 4);
  const last = messages(page).getByRole("article").last();
  await expect(last).toContainText(/soon gone.*\d s left/s);
  await expect(messages(page)).not.toContainText("soon gone", { timeout: 10_000 });
  await expect(messages(page)).toContainText("stays");

  await openSettings(page, "Privacy and data");
  await expect(page.getByText("Off: Tutti deletes its copy when the time is over")).toBeVisible();
  await page.getByRole("switch", { name: "Keep messages that delete themselves" }).click();
  await expect.poll(async () => (await settings(hub)).keepTimed).toBe(true);
  await button(page, "Chats").click();
  await row(page, "Bob Chen, .*WhatsApp").click();
  await timed(hub, "whatsapp", "I keep this", 2);
  await expect(last).toContainText("Kept in Tutti. Gone from WhatsApp.");
  await expect(last).toContainText("I keep this");
});

test("without a connection, a message also goes away at the end of its time", async ({
  page,
  hub,
  context,
}) => {
  test.slow();
  await timed(hub, "whatsapp", "the code is 12", 25);
  await row(page, "Bob Chen, .*WhatsApp").click();
  await expect(messages(page)).toContainText("the code is 12");
  // The device can start without the hub, and has its copy of the chat.
  await expect.poll(() => page.evaluate(() => caches.match("/").then(Boolean))).toBe(true);
  await expect.poll(() => copy(page)).toContain("the code is 12");
  await context.setOffline(true);
  await page.reload();
  await row(page, "Bob Chen, .*WhatsApp").click();
  await expect(messages(page)).toContainText("the code is 12");
  await expect(messages(page)).not.toContainText("the code is 12", { timeout: 30_000 });
  await page.reload();
  await row(page, "Bob Chen, .*WhatsApp").click();
  await expect(page.getByText("No messages here.")).toBeVisible();
  await expect.poll(() => copy(page)).not.toContain("the code is 12");
});

/** The files that the device keeps. A new one gets a place first. */
const keptFiles = (page: Page, add?: string) =>
  page.evaluate(
    (id) =>
      new Promise<string[]>((done) => {
        const r = indexedDB.open("tutti-saved", 1);
        r.onsuccess = () => {
          const files = r.result.transaction("files", "readwrite").objectStore("files");
          if (id) files.put({ type: "image/png", data: new ArrayBuffer(12), used: Date.now() }, id);
          const keys = files.getAllKeys();
          keys.onsuccess = () => {
            r.result.close();
            done(keys.result.map(String));
          };
        };
      }),
    add,
  );

test("the device keeps no file of a message that deletes itself", async ({ page, hub }) => {
  const send = (name: string, timerSeconds: number) =>
    hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33600000003",
      fromName: "Bob Chen",
      timerSeconds,
      files: [{ name, mediaType: "image/png", data: dot }],
    });
  await send("stays.png", 0);
  await send("goes.png", day);
  await row(page, "Bob Chen, .*WhatsApp").click();
  for (const name of ["stays.png", "goes.png"])
    await expect(button(page, `Open ${name}`).locator("img")).toBeAttached();
  const { chats } = await hub.call("ListChats");
  const bob = chats.find((c: Json) => c.title === "Bob Chen" && c.networks?.includes("whatsapp"));
  const { messages: all } = await hub.call("GetPersonChat", { personId: bob.personId });
  const idOf = (name: string): string =>
    all.flatMap((m: Json) => m.attachments ?? []).find((a: Json) => a.name === name).id;
  await expect.poll(() => keptFiles(page)).toContain(idOf("stays.png"));
  await page.waitForTimeout(500); // The time to write the other one too.
  expect(await keptFiles(page)).not.toContain(idOf("goes.png"));

  // A copy from before the timer goes away.
  expect(await keptFiles(page, idOf("goes.png"))).toContain(idOf("goes.png"));
  await page.reload();
  await row(page, "Bob Chen, .*WhatsApp").click();
  await expect.poll(() => keptFiles(page)).not.toContain(idOf("goes.png"));
  expect(await keptFiles(page)).toContain(idOf("stays.png"));
});

test("each network has its own rule for the timed messages", async ({ page, hub }) => {
  await openSettings(page, "Rules by network");
  const table = page.getByRole("table", { name: "Values by network" });
  const line = table.getByRole("row", { name: /Timed messages/ });
  await expect(line).toContainText("None");
  await button(page, "Timed messages for Signal: Same").click();
  await page.getByRole("menu").getByRole("button", { name: "Keep", exact: true }).click();
  await expect(button(page, "Timed messages for Signal: Keep")).toBeVisible();
  expect((await settings(hub)).networkRules).toEqual({ signal: { keepTimed: true } });
  await button(page, "Timed messages everywhere: Delete").click();
  await page.getByRole("menu").getByRole("button", { name: "Keep", exact: true }).click();
  await expect(button(page, "Timed messages everywhere: Keep")).toBeVisible();
  await button(page, "Reset this page").click();
  await expect(button(page, "Timed messages for Signal: Same")).toBeVisible();
});

test("a group has a timer, and Instagram changes its own", async ({ page, hub }) => {
  const person = await personOf(hub, "Bob Chen");
  await timed(hub, "instagram", "a photo", 3600);
  await row(page, "Climbing(?! gear)").first().click();
  await button(page, "Chat options").click();
  await button(page, "More").click();
  await button(page, "Messages that delete themselves").click();
  await expect(dialog(page)).toContainText("The group sees this change.");
  await dialog(page)
    .getByRole("group", { name: "Timer on WhatsApp" })
    .getByRole("button", { name: "1 week" })
    .click();
  await expect(bar(page)).toHaveAccessibleName(/WhatsApp: 1 week/);
  await button(page, "Done").click();
  await strip(page).click();
  await button(page, "Delete after").click();
  await dialog(page)
    .getByRole("radio", { name: /^Deletes its copy/ })
    .click();
  await button(page, "Done").click();

  const { chats } = await hub.call("ListChats");
  const other = chats.find((c: { networks?: string[] }) => c.networks?.includes("instagram"));
  if (other.personId !== person)
    await hub.call("MergePersons", { keepPersonId: person, mergePersonId: other.personId });
  await row(page, "Bob Chen, SMS and Instagram").click();
  await bar(page).click();
  await expect(dialog(page)).toContainText("1 hour, set in Instagram");
});

test("the user blocks a person, and ends the block", async ({ page, hub }, info) => {
  await hub.call("BlockElsewhere", {
    network: "signal",
    person: { address: "+33600000099", name: "Zoe" },
    blocked: true,
  });
  await openMerged(page, "Sam Rivera");
  await page.getByRole("link", { name: "Sam Rivera" }).click();
  await button(page, /^Options of SMS,/).click();
  await expect(page.getByRole("menu").getByRole("button", { name: "Show only SMS" })).toBeVisible();
  await expect(button(page, "Block Sam Rivera on SMS")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await button(page, /^Options of WhatsApp,/).click();
  await button(page, "Block Sam Rivera on WhatsApp").click();
  await expect(dialog(page)).toContainText("The chat stays in Tutti");
  await button(page, "Cancel").click();
  expect((await signals(hub)).filter((s) => s.includes(" block "))).toEqual([]);
  await button(page, /^Options of WhatsApp,/).click();
  await button(page, "Block Sam Rivera on WhatsApp").click();
  await button(page, "Block").click();
  await expect(page.getByText("Blocked. +33 6 00 00 00 01")).toBeVisible();
  expect(await signals(hub)).toContain("whatsapp block +33600000001");
  await page.screenshot({ path: info.outputPath("person.png") });
  await button(page, /^Options of WhatsApp,/).click();
  await button(page, "Unblock Sam Rivera on WhatsApp").click();
  await expect(page.getByText("Blocked. +33 6 00 00 00 01")).toHaveCount(0);

  await button(page, /^Options of WhatsApp,/).click();
  await button(page, "Block Sam Rivera on WhatsApp").click();
  await button(page, "Block").click();
  await expect(page.getByText("Blocked. +33 6 00 00 00 01")).toBeVisible();
  await openSettings(page, "Privacy and data");
  await page.getByText("Blocked people").scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("blocked.png"), fullPage: true });
  await button(page, "Unblock Zoe on Signal").click();
  await button(page, "Unblock Sam Rivera on WhatsApp").click();
  await expect(page.getByText("Nobody", { exact: true })).toBeVisible();
  expect(await signals(hub)).toContain("signal unblock +33600000099");
});

test("only LinkedIn can end a block there, and a network without an answer is named", async ({
  page,
  hub,
}) => {
  const linkedin = { network: "linkedin", fromAddress: "ACoAA1", fromName: "Lea Roy", body: "Hello" };
  await hub.call("Receive", linkedin);
  await row(page, "Lea Roy").click();
  await page.getByRole("link", { name: "Lea Roy" }).click();
  await button(page, /^Options of LinkedIn,/).click();
  await button(page, "Block Lea Roy on LinkedIn").click();
  await expect(dialog(page)).toContainText("Only the app of LinkedIn can.");
  await button(page, "Block").click();
  await expect(page.getByText("Blocked. Lea Roy", { exact: true })).toBeVisible();
  await expect(button(page, "Unblock Lea Roy on LinkedIn")).toHaveCount(0);
  await hub.call("SetBehavior", { network: "signal", sendError: "no network" });
  await openSettings(page, "Privacy and data");
  await expect(page.getByText("Unblock in LinkedIn")).toBeVisible();
  await expect(page.getByText("No answer from Signal. The list can be incomplete.")).toBeVisible();
});

test("the header tells who is online", async ({ page, hub }) => {
  await row(page, "Dan Okafor").click();
  const link = page.getByRole("link", { name: "Dan Okafor" });
  await expect(link).toBeVisible();
  await hub.call("SetPresence", { network: "telegram", address: "@dan", online: true });
  await expect(link).toContainText("Online on Telegram");
  await hub.call("SetPresence", { network: "telegram", address: "@dan", secondsAgo: 2 * day });
  await expect(link).toContainText(/Last seen \S.* at \d/);
});

test("the page asks again who is online", async ({ page, hub }) => {
  await page.clock.install();
  await row(page, "Dan Okafor").click();
  await expect(page.getByRole("link", { name: "Dan Okafor" })).toBeVisible();
  const asks = page.waitForRequest((r) => r.url().endsWith("/GetPresence"));
  await page.clock.runFor(61_000);
  await asks;
  expect(await signals(hub)).toEqual([]);
});

test("the user changes the own profile on a network", async ({ page, hub }, info) => {
  await openSettings(page, "Networks");
  await openNetwork(page, "Telegram");
  await button(page, "Options for First account").click();
  await button(page, "Your profile").click();
  const sheet = dialog(page);
  await expect(sheet).toContainText("The people on Telegram see this.");
  await expect(sheet.getByLabel("Name", { exact: true })).toHaveValue("Owner");
  await expect(button(page, "Save")).toBeDisabled();
  await sheet.getByLabel("Name", { exact: true }).fill("Tom M");
  await sheet.getByLabel("About you").fill("At sea");
  const wide = await page.evaluate(() => {
    const canvas = document.createElement("canvas");
    canvas.width = 1920;
    canvas.height = 400;
    canvas.getContext("2d")?.fillRect(0, 0, canvas.width, canvas.height);
    return canvas.toDataURL("image/png").split(",")[1] ?? "";
  });
  const chooser = page.waitForEvent("filechooser");
  await button(page, "Choose from your photos").click();
  await (await chooser).setFiles({
    name: "a.png",
    mimeType: "image/png",
    buffer: Buffer.from(wide, "base64"),
  });
  await expect(sheet.getByRole("img", { name: "Your photo" })).toBeVisible();
  await page.screenshot({ path: info.outputPath("profile.png") });
  await button(page, "Save").click();
  await expect(sheet).toHaveCount(0);
  expect(await signals(hub)).toContain("telegram name Tom M");
  expect(await signals(hub)).toContain("telegram photo 400x400");

  await button(page, "Options for First account").click();
  await button(page, "Your profile").click();
  await expect(sheet.getByLabel("About you")).toHaveValue("At sea");
  await button(page, "Remove the photo").click();
  await expect(sheet.getByRole("img", { name: "No photo" })).toBeVisible();
  await button(page, "Save").click();
  await expect(sheet).toHaveCount(0);
});

test("the user changes the name in Tutti", async ({ page }) => {
  await openSettings(page, "Account");
  await button(page, "Change your name").click();
  await dialog(page).getByLabel("Name", { exact: true }).fill("Thomas");
  await button(page, "Save").click();
  await expect(dialog(page)).toHaveCount(0);
  await openSettings(page, "Account");
  await expect(page.getByText("Thomas", { exact: true }).first()).toBeVisible();
});
