import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  messages,
  openActions,
  openSettings,
  recording,
  setPassphrase,
  test,
  unfold,
} from "./hub.ts";

// This device translates the messages. The program and the packs of e2e/device
// take the place of the real ones, and nothing comes from the internet.

// A request that goes through the service worker does not stop at page.route.
test.use({ deviceFiles: true, serviceWorkers: "block" });

const change = async (hub: Hub, values: object) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...values } });
};
const bob = "+33600000003";
const french = "Tu es libre demain soir pour manger ensemble ?";
const german = "Hast du heute Abend Zeit für ein Bier?";
const swedish = "Hej, ska vi ses imorgon?";
const receive = (hub: Hub, body: string, files?: object[]) =>
  hub.call("Receive", { network: "sms", fromAddress: bob, body, files });
const openBob = (page: Page) =>
  page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Bob Chen/ })
    .click();
const message = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
const pack = (page: Page, name: string) => dialog(page).getByRole("button", { name, exact: true });
const download = (page: Page) => dialog(page).getByRole("button", { name: /^Download/ });
const get = (language: string) => `Get ${language} for this device`;

/** Each request that gives a message to the hub for a translation. */
function asked(page: Page) {
  const urls: string[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/TranslateMessage")) urls.push(r.url());
  });
  return urls;
}

test.beforeEach(({ hub }) => change(hub, { autoTranslate: true, translateOnDevice: true }));

test("the first message in a language asks before the download, and then all have a translation", async ({
  page,
  hub,
}) => {
  const requests = asked(page);
  const files: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/device/")) files.push(r.url());
  });
  await receive(hub, french);
  await receive(hub, "On se retrouve devant le cinéma à huit heures.");
  await receive(hub, "See you tomorrow evening at the restaurant.");
  await openBob(page);
  // One of the two messages in French asks.
  await expect(button(page, get("French"))).toHaveCount(1);
  await expect(messages(page).getByText("In French", { exact: true })).toBeVisible();
  await button(page, get("French")).click();
  await expect(pack(page, "French")).toHaveAttribute("aria-pressed", "true");
  await expect(pack(page, "French")).toContainText("26.2 MB");
  await expect(pack(page, "English")).toHaveCount(0);
  await expect(button(page, "Download 31.3 MB")).toBeVisible();
  await pack(page, "German").click();
  await expect(button(page, "Download 56.8 MB")).toBeVisible();
  await pack(page, "German").click();
  await button(page, "Cancel").click();
  expect(files).toEqual([]);

  await button(page, get("French")).click();
  await download(page).click();
  await expect(messages(page).getByText("Translated from French")).toHaveCount(2);
  await expect(messages(page)).toContainText(`[fr-en] ${french}`);
  await expect(message(page, "See you tomorrow")).not.toContainText("Translated");
  expect(files).toHaveLength(6);

  const about = await message(page, french).getByText("Translated from French").boundingBox();
  const original = message(page, french).getByText("Show original", { exact: true });
  const space = ((await original.boundingBox())?.x ?? 0) - (about?.x ?? 0) - (about?.width ?? 0);
  expect(space).toBeCloseTo(12, 0);
  await original.click();
  await expect(message(page, french)).not.toContainText("[fr-en]");
  await message(page, french).getByRole("button", { name: "Translate", exact: true }).click();
  await expect(message(page, french)).toContainText("[fr-en]");
  expect(requests).toEqual([]);
});

test("a message with many marks shows the offer, and its translation is behind the dots", async ({
  page,
  hub,
}) => {
  await receive(hub, french);
  await openBob(page);
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  const { messages: list } = await hub.call("GetPersonChat", { personId });
  const messageId = list.at(-1).id;
  await hub.call("PinMessage", { messageId, pinned: true });
  await hub.call("StarMessage", { messageId, starred: true });
  await hub.call("SetReminder", { messageId, at: new Date(Date.now() + 3_600_000).toISOString() });
  await expect(button(page, "More about this message")).toBeVisible();
  await button(page, get("French")).click();
  await download(page).click();
  await expect(message(page, french)).toContainText("[fr-en]");
  await button(page, "More about this message").click();
  await expect(dialog(page)).toContainText("From French");
  await button(page, "Show original").click();
  await expect(message(page, french)).not.toContainText("[fr-en]");
});

test("two languages without a pack of their own go through English, and a link stays", async ({
  page,
  hub,
}) => {
  await change(hub, { translateInto: "French" });
  const link = "https://example.com/karte?tisch=2";
  await receive(hub, `${german} ${link} ${link}.`);
  await openBob(page);
  await button(page, get("German")).click();
  await expect(pack(page, "German")).toContainText("51.2 MB");
  await download(page).click();
  await expect(message(page, german)).toContainText(`[en-fr] [de-en] ${german} ${link} ${link}.`);

  // The device keeps two pairs in its memory, and removes them for a third one.
  await change(hub, { translateInto: "Japanese" });
  await button(page, get("German")).click();
  await download(page).click();
  await expect(message(page, german)).toContainText(`[en-ja] [de-en] ${german}`);
});

test("the menu of a message translates also without the option for all messages", async ({ page, hub }) => {
  await change(hub, { autoTranslate: false, languages: ["English", "German"] });
  const requests = asked(page);
  await receive(hub, french);
  await openBob(page);
  const translate = async (language: string, text = french) => {
    await openActions(message(page, text));
    await button(page, `Translate into ${language}`).click();
  };
  await translate("English");
  await expect(pack(page, "French")).toHaveAttribute("aria-pressed", "true");
  await download(page).click();
  await expect(message(page, french)).toContainText("Translated from French");
  await translate("German");
  await button(page, "Cancel").click();
  await expect(message(page, french)).toContainText("[fr-en]");

  await receive(hub, "See you tomorrow evening at the restaurant.");
  await translate("English", "See you tomorrow");
  await expect(message(page, "See you tomorrow")).toContainText("Translated from English");
  await receive(hub, "12345");
  await translate("English", "12345");
  await expect(message(page, "12345")).toContainText(
    "This device does not know the language of this message.",
  );
  await receive(hub, swedish);
  await translate("English", swedish);
  await expect(message(page, swedish)).toContainText(
    "This device does not know the language of this message.",
  );
  await expect(dialog(page)).toHaveCount(0);
  expect(requests).toEqual([]);
});

test("a device tells that it has no pack into a language, and offers no download", async ({ page, hub }) => {
  await change(hub, { languages: ["Swedish"] });
  await receive(hub, french);
  await openBob(page);
  await expect(messages(page)).toContainText("No translation: This device cannot translate into Swedish.");
  await expect(button(page, get("French"))).toHaveCount(0);
  await openSettings(page, "Chats and messages");
  await unfold(page);
  await expect(page.getByRole("group", { name: "Where Tutti translates" })).toContainText(
    "This device cannot translate into Swedish. No message goes to a server.",
  );
  await expect(button(page, "Get languages for translations")).toHaveCount(0);
});

test("a damaged pack does not stop the translation from a different language", async ({ page, hub }) => {
  await page.route("**/device/model.fren.*", (r) => r.fulfill({ body: "damaged" }));
  // The damage stops the program. It starts again so slowly that the next pack arrives before.
  let starts = 0;
  await page.route("**/translate-*.js", async (r) => {
    if (++starts > 1) await new Promise((done) => setTimeout(done, 2000));
    await r.continue();
  });
  await receive(hub, french);
  await receive(hub, german);
  await openBob(page);
  await button(page, get("French")).click();
  await download(page).click();
  await expect(message(page, french)).toContainText("This device cannot translate this message.");
  await button(page, get("German")).click();
  await download(page).click();
  await expect(message(page, german)).toContainText(`[de-en] ${german}`);
});

test("a voice message becomes text, and then the text has a translation", async ({ page, hub }) => {
  await change(hub, { voiceTextOnDevice: true });
  await receive(hub, "", [
    { name: "french.wav", mediaType: "audio/x-wav", data: recording(0.75).toString("base64") },
  ]);
  await openBob(page);
  const voice = messages(page).getByRole("article").last();
  await button(page, "Write it as text on this device").click();
  await pack(page, "French, German").click();
  await download(page).click();
  await expect(voice).toContainText("Bonjour de cet appareil.");
  await button(page, get("French")).click();
  await download(page).click();
  await expect(voice).toContainText("[fr-en] Bonjour de cet appareil.");
  await button(page, "Show original").click();
  await expect(voice).not.toContainText("[fr-en]");
});

test("the translation needs no connection after the download", async ({ page, hub }) => {
  await receive(hub, french);
  await openBob(page);
  await button(page, get("French")).click();
  await download(page).click();
  await expect(message(page, french)).toContainText("[fr-en]");
  await page.route(/\/(tutti\.v1\..*|device\/.*)$/, (r) => r.abort());
  await page.reload();
  await openBob(page);
  await expect(message(page, french)).toContainText("[fr-en]");
});

test("a hidden chat has no automatic translation", async ({ page, hub }) => {
  await receive(hub, french);
  await openSettings(page, "Privacy and data");
  await setPassphrase(page, "open sesame");
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await button(page, "Chats").click();
  await button(page, "Show hidden chats").click();
  await page.getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await button(page, "Unlock").click();
  await openBob(page);
  await expect(message(page, french)).toBeVisible();
  await expect(messages(page).getByText("In French", { exact: true })).toHaveCount(0);
});

test("a failure on the device sends no message to a server", async ({ page, hub }) => {
  const requests = asked(page);
  await page.route("**/device/model.fren.*", (r) => r.fulfill({ body: "damaged" }));
  await page.route("**/device/model.fren.*", (r) => r.fulfill({ status: 502, body: "no space\n" }), {
    times: 1,
  });
  await receive(hub, french);
  await openBob(page);
  await button(page, get("French")).click();
  await download(page).click();
  // The other files of the pack are here, but the offer stays without the largest one.
  await expect(dialog(page).getByRole("alert")).toHaveText("no space");
  await button(page, "Download 23.2 MB").click();
  await expect(messages(page)).toContainText("No translation: This device cannot translate this message.");
  expect(requests).toEqual([]);
});

test("a device that cannot translate tells so, and no server gets the message", async ({ page, hub }) => {
  const requests = asked(page);
  await page.addInitScript(() => {
    WebAssembly.validate = () => false;
  });
  await page.reload();
  await receive(hub, french);
  await openBob(page);
  await expect(messages(page)).toContainText("No translation: This device is too old to translate");
  expect(requests).toEqual([]);
  await openSettings(page, "Chats and messages");
  await unfold(page);
  await expect(page.getByRole("group", { name: "Where Tutti translates" })).toContainText(
    "This device is too old to translate, or has too little memory. No message goes to a server.",
  );
});

test("the settings select who translates, get the languages, and give the space back", async ({
  page,
  hub,
}) => {
  await change(hub, { translateOnDevice: false });
  await openSettings(page, "Chats and messages");
  await unfold(page);
  const place = page.getByRole("group", { name: "Where Tutti translates" });
  await button(page, "Where Tutti translates: With the assistant").click();
  await button(page, "On this device").click();
  await expect(place).toContainText("Each language needs a download first.");
  await expect(page.getByText(/^This device translates, and your messages stay on it\./)).toBeVisible();
  expect((await hub.call("GetSettings")).settings.translateOnDevice).toBe(true);
  await button(page, "Get languages for translations").click();
  await expect(download(page)).toBeDisabled();
  await dialog(page).getByLabel("Search a language").fill("deut");
  await pack(page, "German").click();
  await download(page).click();
  await expect(place).toContainText("German, English.");

  await openSettings(page, "Privacy and data");
  const space = page.getByRole("group", { name: "Translation on this device" });
  await expect(space).toContainText("German, English");
  await space.getByRole("button").click();
  await expect(space).toHaveCount(0);
});

test.describe("with the free translation", () => {
  test.use({ freeTranslation: true });
  test("the settings name the server", async ({ page, hub }) => {
    await change(hub, { translateOnDevice: false });
    await openSettings(page, "Chats and messages");
    await unfold(page);
    await expect(button(page, "Where Tutti translates: On the server")).toBeVisible();
  });
});
