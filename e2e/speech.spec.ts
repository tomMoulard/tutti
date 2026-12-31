import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, messages, openSettings, setPassphrase, test } from "./hub.ts";

// This device writes voice messages as text. The programs of e2e/speech take
// the place of the real ones, and nothing comes from the internet.

test.use({ deviceSpeech: true });

const english = 0;
const unclear = 0.4;
const french = 0.75;
const silent = -0.75;

/** A recording of half a second. Its first sound tells the simulated program the language. */
function recording(level: number): Buffer {
  const rate = 16000;
  const wav = Buffer.alloc(44 + rate);
  wav.write("RIFF", 0);
  wav.writeUInt32LE(36 + rate, 4);
  wav.write("WAVEfmt ", 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(rate, 24);
  wav.writeUInt32LE(2 * rate, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write("data", 36);
  wav.writeUInt32LE(rate, 40);
  for (let at = 44; at < wav.length; at += 2) wav.writeInt16LE(Math.round(level * 32767), at);
  return wav;
}

const receive = (hub: Hub, name: string, data: Buffer) =>
  hub.call("Receive", {
    network: "sms",
    fromAddress: "+33600000003",
    files: [{ name, mediaType: "audio/x-wav", data: data.toString("base64") }],
  });
const openBob = (page: Page) =>
  page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Bob Chen/ })
    .click();
const message = (page: Page, name: string) =>
  messages(page)
    .getByRole("article")
    .filter({ has: page.getByRole("group", { name }) });
const download = (page: Page) => dialog(page).getByRole("button", { name: /^Download / });
const offer = "Write it as text on this device";
const said = "Hello from this device.";

/** The option "On this device", from before the test. */
async function selectDevice(hub: Hub) {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, voiceTextOnDevice: true } });
}

/** Downloads the first language with the button of a voice message. */
async function start(page: Page, hub: Hub) {
  await receive(hub, "first.wav", recording(english));
  await openBob(page);
  await message(page, "first.wav").getByRole("button", { name: offer }).click();
  await download(page).click();
  await expect(message(page, "first.wav")).toContainText(said);
}

test("a hub without the programs offers this device, which asks before each download", async ({
  page,
  hub,
}) => {
  const asked: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/speech/")) asked.push(r.url().split("/speech/")[1] ?? "");
  });
  await receive(hub, "first.wav", recording(english));
  await openBob(page);
  await message(page, "first.wav").getByRole("button", { name: offer }).click();
  const pack = (name: string) => dialog(page).getByRole("button", { name, exact: true });
  const spanish = pack("English, Spanish, Italian, Portuguese");
  await expect(spanish).toHaveAttribute("aria-pressed", "true");
  await expect(spanish).toContainText("32.2 MB");
  await expect(button(page, "Download 38.9 MB")).toBeVisible();
  await spanish.click();
  await expect(download(page)).toBeDisabled();
  await dialog(page).getByLabel("Search a language").fill("nothing");
  await expect(dialog(page).getByRole("status")).toHaveText("No language has this name.");
  await dialog(page).getByLabel("Search a language").fill("span");
  await spanish.click();
  await button(page, "Cancel").click();
  await expect(dialog(page)).toHaveCount(0);
  expect(asked).toEqual([]);

  await message(page, "first.wav").getByRole("button", { name: offer }).click();
  await download(page).click();
  await expect(message(page, "first.wav")).toContainText(said);
  expect(asked.at(-1)).toBe("en-es-it-pt.tzf.gz");
  expect(asked).toHaveLength(5);

  // A guess asks for no download. A clear language without a pack does.
  await receive(hub, "unclear.wav", recording(unclear));
  await expect(message(page, "unclear.wav")).toContainText(said);
  await receive(hub, "silent.wav", recording(silent));
  await expect(message(page, "silent.wav")).toContainText("No words in this recording");
  await receive(hub, "french.wav", recording(french));
  await expect(message(page, "french.wav")).toContainText("This recording is in French.");
  await message(page, "french.wav").getByRole("button", { name: "Get French for this device" }).click();
  await expect(pack("French, German")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Download 32.3 MB").click();
  await expect(message(page, "french.wav")).toContainText("Bonjour de cet appareil.");
  expect(asked).toHaveLength(6);
});

test("the text stays on this device, and comes also without a connection", async ({ page, hub }) => {
  await start(page, hub);
  const stored = () => hub.sql("SELECT count(*) FROM attachment WHERE transcript IS NOT NULL");
  expect(await stored()).toEqual(["0"]);

  // The device has the next recording, but not its text yet.
  await receive(hub, "second.wav", recording(english));
  await message(page, "second.wav").getByRole("button", { name: "Play" }).click();
  await expect(message(page, "second.wav")).toContainText(said);
  await page.evaluate(
    () =>
      new Promise<void>((done) => {
        const r = indexedDB.open("tutti-saved");
        r.onsuccess = () => {
          const files = r.result.transaction("files", "readwrite").objectStore("files");
          files.getAllKeys().onsuccess = (e) => {
            const keys = (e.target as IDBRequest<IDBValidKey[]>).result;
            for (const key of keys) if (String(key).startsWith("words-")) files.delete(key);
          };
          files.transaction.oncomplete = () => done();
        };
      }),
  );
  await page.route(/\/(tutti\.v1\..*|files\/.*|speech\/.*)$/, (r) => r.abort());
  // The first time the program writes the texts again, then the device has them.
  for (let visit = 0; visit < 2; visit++) {
    await page.reload();
    await openBob(page);
    await expect(message(page, "second.wav")).toContainText(said);
    await expect(message(page, "first.wav")).toContainText(said);
  }
});

test("the device keeps no text of a hidden chat", async ({ page, hub }) => {
  await start(page, hub);
  const words = () =>
    page.evaluate(
      () =>
        new Promise<string[]>((done) => {
          const r = indexedDB.open("tutti-saved");
          r.onsuccess = () => {
            r.result.transaction("files").objectStore("files").getAllKeys().onsuccess = (e) =>
              done((e.target as IDBRequest<string[]>).result.filter((k) => k.startsWith("words-")));
          };
        }),
    );
  await expect.poll(words).toHaveLength(1);
  await openSettings(page, "Privacy and data");
  await setPassphrase(page, "open sesame");
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await expect.poll(words).toHaveLength(0);
});

test("the settings select who writes the text, and the storage gives the space back", async ({
  page,
  hub,
}) => {
  await openSettings(page, "Chats and messages");
  const place = page.getByRole("group", { name: "Voice messages become text" });
  await expect(place).toContainText("needs the programs whisper-cpp and ffmpeg first");
  const select = async (from: string, to: string) => {
    await button(page, `Voice messages become text: ${from}`).click();
    await button(page, to).click();
  };
  await select("On the server", "On this device");
  await page.route("**/speech/tinylid.bin.gz", (r) => r.fulfill({ status: 502, body: "no space\n" }));
  await download(page).click();
  await expect(dialog(page).getByRole("alert")).toHaveText("no space");
  await page.unroute("**/speech/tinylid.bin.gz");
  await download(page).click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(place).toContainText("The text stays on this device. English, Spanish, Italian, Portuguese.");
  await expect.poll(async () => (await hub.call("GetSettings")).settings.voiceTextOnDevice).toBe(true);
  await select("On this device", "On the server");
  await select("On the server", "On this device");
  await expect(dialog(page)).toHaveCount(0);

  await openSettings(page, "Privacy and data");
  const space = page.getByRole("group", { name: "Voice messages on this device" });
  await expect(space).toContainText("English, Spanish, Italian, Portuguese");
  await space.getByRole("button").click();
  await expect(space).toHaveCount(0);
  await receive(hub, "later.wav", recording(english));
  await button(page, "Chats").click();
  await openBob(page);
  await expect(message(page, "later.wav").getByRole("button", { name: offer })).toBeVisible();
});

test.describe("with the programs of the hub", () => {
  test.use({ voiceText: true });
  const heard = "I am at the door, which floor is it?";

  test("a device that cannot do it tells so, and the hub writes the text", async ({ page, hub }) => {
    await selectDevice(hub);
    await page.addInitScript(() => {
      WebAssembly.validate = () => false;
    });
    await page.reload();
    await receive(hub, "one.wav", recording(english));
    await openBob(page);
    await expect(message(page, "one.wav")).toContainText(heard);
    await openSettings(page, "Chats and messages");
    await expect(page.getByRole("group", { name: "Voice messages become text" })).toContainText(
      "This device is too old for it, or has too little memory. The computer of Tutti writes them.",
    );
  });

  test("the hub writes a recording that this device cannot read", async ({ page, hub }) => {
    await selectDevice(hub);
    await receive(hub, "first.wav", recording(english));
    await openBob(page);
    await message(page, "first.wav").getByRole("button", { name: offer }).click();
    await download(page).click();
    await expect(message(page, "first.wav")).toContainText(said);
    await receive(hub, "unknown.amr", Buffer.from("words:from the hub"));
    await expect(message(page, "unknown.amr")).toContainText("from the hub");
    await receive(hub, "damaged.amr", Buffer.from("damaged"));
    await expect(message(page, "damaged.amr")).toContainText("This browser cannot read this recording.");
    await receive(hub, "long.wav", Buffer.concat([Buffer.from("words:long"), Buffer.alloc(20_000_000)]));
    await expect(message(page, "long.wav")).toContainText("long");
  });
});

test("a damaged pack tells a problem", async ({ page, hub }) => {
  await page.route("**/speech/en-es-it-pt.tzf.gz", (r) => r.fulfill({ body: "damaged" }));
  await receive(hub, "first.wav", recording(english));
  await openBob(page);
  await message(page, "first.wav").getByRole("button", { name: offer }).click();
  await download(page).click();
  await expect(message(page, "first.wav")).toContainText("This device cannot write this recording as text.");
});

test("a recording of the user gets its words on this device, and leaves as text", async ({ page, hub }) => {
  await start(page, hub);
  await page.route("**/TranscribeFile", (r) => r.abort());
  await button(page, "Record a voice message").click();
  await expect(page.getByRole("group", { name: "Recording" })).toContainText("0:01");
  await button(page, "Stop the recording").click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue(said);
  await button(page, "Text").click();
  await button(page, "Send by SMS").click();
  await expect.poll(() => hub.sent()).toEqual([`sms:${said}`]);
});
