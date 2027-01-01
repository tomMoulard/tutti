import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  messages,
  nextMessage,
  openMerged,
  recording,
  sendWith,
  test,
} from "./hub.ts";

const field = "Message";
const open = (page: Page, name: string) =>
  page
    .getByRole("button", { name: new RegExp(`^${name}`) })
    .first()
    .click();
const sent = async (hub: Hub) =>
  (await hub.call("ListSent")).messages?.map((m: Json) => [m.network, m.body ?? "", m.fileNames ?? []]) ?? [];
const text = (page: Page) => page.getByLabel(field, { exact: true });
const way = (page: Page) => page.getByRole("group", { name: "On its way" });

/** Selects a file with a button of the sheet. */
async function choose(page: Page, how: string, file: { name: string; mimeType: string; buffer: Buffer }) {
  const chooser = page.waitForEvent("filechooser");
  await dialog(page).getByRole("button", { name: how, exact: true }).click();
  await (await chooser).setFiles(file);
}

/** A photo with many details, so a smaller one has fewer bytes. */
async function photo(page: Page, type: string) {
  const data = await page.evaluate((mime) => {
    const canvas = document.createElement("canvas");
    canvas.width = 1800;
    canvas.height = 400;
    const pen = canvas.getContext("2d") as CanvasRenderingContext2D;
    const image = pen.createImageData(canvas.width, canvas.height);
    for (let i = 0; i < image.data.length; i++) image.data[i] = i % 4 === 3 ? 255 : Math.random() * 256;
    pen.putImageData(image, 0, 0);
    return canvas.toDataURL(mime, 1).split(",")[1] ?? "";
  }, type);
  return Buffer.from(data, "base64");
}

/** Makes the connection slow, so that a test sees an upload. */
async function slow(page: Page, bytes: number) {
  const session = await page.context().newCDPSession(page);
  await session.send("Network.enable");
  return (on: boolean) =>
    session.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 0,
      downloadThroughput: -1,
      uploadThroughput: on ? bytes : -1,
    });
}

async function record(page: Page) {
  await expect(page.getByRole("group", { name: "Recording" })).toContainText("0:01");
  await button(page, "Stop the recording").click();
}

test("the sheet sends photos and files, with a message", async ({ page, hub }, info) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await page.keyboard.press("ControlOrMeta+u");
  await expect(dialog(page)).toHaveAccessibleName(/^Send files to /);
  await expect(dialog(page).getByRole("button", { name: "Camera" })).toHaveCount(0);
  await expect(dialog(page).getByRole("button", { name: "Send by WhatsApp", exact: true })).toBeDisabled();
  // Without a file and a text, this button is not black.
  const ink = await dialog(page)
    .getByText("Message", { exact: true })
    .evaluate((e) => getComputedStyle(e).color);
  await expect(dialog(page).getByRole("button", { name: "Send by WhatsApp", exact: true })).not.toHaveCSS(
    "background-color",
    ink,
  );
  await choose(page, "File", {
    name: "plan.pdf",
    mimeType: "application/pdf",
    buffer: Buffer.alloc(1_500_000),
  });
  await expect(dialog(page)).toHaveAccessibleName(/^Send 1 file to /);
  const files = dialog(page).getByRole("list", { name: "Files" });
  await expect(files).toContainText("PDF, 1.5 MB");
  // Only a photo has a quality.
  await expect(page.getByRole("switch", { name: "Full quality" })).toHaveCount(0);
  await choose(page, "Photo", {
    name: "kitchen.png",
    mimeType: "image/png",
    buffer: await photo(page, "image/png"),
  });
  const size = files.getByText(/^Photo, /);
  const large = await size.textContent();
  await dialog(page).getByLabel(field, { exact: true }).fill("I marked the wall we could move.");
  await expect(dialog(page).getByRole("button", { name: "Location" })).toBeVisible();
  // The field of the chat does not show the message a second time.
  await expect(page.getByText("plan.pdf")).toHaveCount(1);
  await expect(page.locator("[data-composer] textarea")).toHaveValue("");
  await page.screenshot({ path: info.outputPath("sheet.png") });

  // The network can change in the sheet.
  await sendWith(page, "SMS");
  await expect(dialog(page)).toContainText("SMS cannot carry files");
  await expect(button(page, "Send 2 files by SMS")).toBeDisabled();
  await sendWith(page, "WhatsApp");

  const quality = page.getByRole("switch", { name: "Full quality" });
  await expect(quality).toHaveAttribute("aria-checked", "true");
  await quality.click();
  await expect(files).toContainText("kitchen.jpg");
  await expect(size).not.toHaveText(large ?? "");
  await quality.click();
  await expect(files).toContainText("kitchen.png");
  await expect(size).toHaveText(large ?? "");
  await quality.click();
  await expect(files).toContainText("kitchen.jpg");
  // A picture that the browser cannot read stays as it is.
  await choose(page, "Photo", { name: "bad.png", mimeType: "image/png", buffer: Buffer.from("no picture") });
  await expect(files).toContainText("bad.png");
  await expect(files).toContainText("Photo, 10 B");
  await dialog(page).getByRole("button", { name: "Remove bad.png" }).click();

  await button(page, "Send 2 files by WhatsApp").click();
  await expect(dialog(page)).toHaveCount(0);
  await expect
    .poll(() => sent(hub))
    .toEqual([["whatsapp", "I marked the wall we could move.", ["plan.pdf", "kitchen.jpg"]]]);
  await expect(text(page)).toHaveValue("");
});

test("a closed sheet keeps the files, and an answer in a thread has its own sheet", async ({ page, hub }) => {
  await open(page, "Carol Diaz");
  await messages(page)
    .getByRole("button", { name: /^2 replies/ })
    .click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByRole("button", { name: "Attach" }).click();
  await choose(page, "File", { name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") });
  await button(page, "Close").click();
  await expect(thread.getByRole("list", { name: "Files" })).toContainText("a.txt");
  await thread.getByRole("button", { name: "Attach" }).click();
  await button(page, "Reply with 1 file by Slack").click();
  await expect.poll(() => sent(hub)).toEqual([["slack", "", ["a.txt"]]]);
});

test("an upload shows its progress, and the message leaves after it", async ({ page, hub }, info) => {
  await open(page, "Dan Okafor");
  const setSlow = await slow(page, 400_000);
  await setSlow(true);
  const plan = { name: "plan.pdf", mimeType: "application/pdf", buffer: Buffer.alloc(2_000_000) };
  await button(page, "Attach").click();
  await choose(page, "File", plan);
  await expect(dialog(page)).toContainText(/Uploading, [1-9]\d?%/);
  await dialog(page).getByLabel(field, { exact: true }).fill("The plan");
  await button(page, "Send 1 file by Telegram").click();
  await expect(way(page)).toContainText("The plan");
  await expect(way(page)).toContainText(/Sending, [1-9]\d?%/);
  await expect(text(page)).toBeHidden();
  await page.screenshot({ path: info.outputPath("progress.png") });

  // Stop keeps the message here.
  await way(page).getByRole("button", { name: "Stop" }).click();
  await expect(way(page)).toHaveCount(0);
  const files = page.getByRole("list", { name: "Files" });
  await expect(files).toContainText("Stopped.");
  await expect(text(page)).toHaveValue("The plan");
  await expect(button(page, "Send by Telegram")).toBeDisabled();
  expect(await sent(hub)).toEqual([]);

  // The upload goes on while the user looks at a different chat.
  await button(page, "Upload plan.pdf again").click();
  await expect(files).toContainText(/Uploading, [1-9]\d?%/);
  await open(page, "Bob Chen");
  await expect(files).toHaveCount(0);
  await open(page, "Dan Okafor");
  await expect(files).toContainText(/Uploading, [1-9]\d?%/);
  await setSlow(false);
  await expect(files).toContainText("PDF, 2.0 MB");
  await button(page, "Send by Telegram").click();
  await expect.poll(() => sent(hub)).toEqual([["telegram", "The plan", ["plan.pdf"]]]);
});

test("a message that waits for its file leaves alone, and stays after a problem", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  let answer = Promise.withResolvers<"ok" | "bad">();
  await page.route("**/files?*", async (r) => {
    if ((await answer.promise) === "ok") await r.continue().catch(() => undefined);
    else await r.fulfill({ status: 413, body: "the file is too large" });
  });
  const start = async (name: string) => {
    await button(page, "Attach").click();
    await choose(page, "File", { name, mimeType: "text/plain", buffer: Buffer.from("a") });
    await button(page, "Send 1 file by WhatsApp").click();
    await expect(way(page)).toContainText(name);
  };
  await start("one.txt");
  answer.resolve("bad");
  await expect(way(page)).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Files" })).toContainText("the file is too large");
  await button(page, "Remove one.txt").click();

  // A new filter changes the place of the message, so it waits for the user.
  answer = Promise.withResolvers();
  await start("two.txt");
  await button(page, "Show only SMS").click();
  await expect(way(page)).toHaveCount(0);
  answer.resolve("ok");
  await expect(page.getByRole("list", { name: "Files" })).toContainText("TXT, 1 B");
  expect(await sent(hub)).toEqual([]);
  await button(page, "Show only SMS").click();
  await button(page, "Remove two.txt").click();

  answer = Promise.withResolvers();
  await sendWith(page, "WhatsApp");
  await start("three.txt");
  answer.resolve("ok");
  await expect.poll(() => sent(hub)).toEqual([["whatsapp", "", ["three.txt"]]]);
  await expect(text(page)).toBeFocused();
});

test("a message leaves after its upload while the user is in a different chat", async ({ page, hub }) => {
  await open(page, "Dan Okafor");
  let answer = Promise.withResolvers<void>();
  await page.route("**/files?*", async (r) => {
    await answer.promise;
    await r.continue();
  });
  const start = async (name: string) => {
    await text(page).fill(`Here is ${name}`);
    await button(page, "Attach").click();
    await choose(page, "File", { name, mimeType: "text/plain", buffer: Buffer.from("a") });
    await button(page, "Send 1 file by Telegram").click();
    await expect(way(page)).toContainText(name);
  };
  await start("one.txt");
  await open(page, "Bob Chen");
  await expect(way(page)).toHaveCount(0);
  answer.resolve();
  await expect.poll(() => sent(hub)).toEqual([["telegram", "Here is one.txt", ["one.txt"]]]);
  await open(page, "Dan Okafor");
  await expect(messages(page)).toContainText("Here is one.txt");
  await expect(text(page)).toHaveValue("");
  await expect(page.getByRole("list", { name: "Files" })).toHaveCount(0);

  // The message is still on its way when the user comes back.
  answer = Promise.withResolvers();
  await start("two.txt");
  await open(page, "Bob Chen");
  await open(page, "Dan Okafor");
  await expect(way(page)).toContainText("Here is two.txt");
  answer.resolve();
  await expect.poll(async () => (await sent(hub)).length).toBe(2);
  await expect(way(page)).toHaveCount(0);
  await expect(text(page)).toHaveValue("");

  // A problem keeps the message, and the chat tells it.
  answer = Promise.withResolvers();
  await page.route("**/SendMessage", (r) =>
    r.fulfill({ status: 400, json: { code: "failed_precondition", message: "Telegram said no" } }),
  );
  await start("three.txt");
  await open(page, "Bob Chen");
  const tried = page.waitForEvent("response", (r) => r.url().endsWith("/SendMessage"));
  answer.resolve();
  await tried;
  await open(page, "Dan Okafor");
  await expect(page.getByText("Telegram said no")).toBeVisible();
  await expect(text(page)).toHaveValue("Here is three.txt");
  // The same is true while the chat is open.
  answer = Promise.withResolvers();
  await button(page, "Remove three.txt").click();
  await start("four.txt");
  await expect(page.getByText("Telegram said no")).toHaveCount(0);
  answer.resolve();
  await expect(way(page)).toHaveCount(0);
  await expect(page.getByText("Telegram said no")).toBeVisible();
  await page.unroute("**/SendMessage");
  await button(page, "Send by Telegram").click();
  await expect.poll(async () => (await sent(hub)).length).toBe(3);
  expect(await sent(hub)).toContainEqual(["telegram", "Here is four.txt", ["four.txt"]]);
});

test("the quality of the photos stays with the draft", async ({ page }) => {
  await open(page, "Dan Okafor");
  await button(page, "Attach").click();
  await choose(page, "Photo", {
    name: "kitchen.png",
    mimeType: "image/png",
    buffer: await photo(page, "image/png"),
  });
  const quality = page.getByRole("switch", { name: "Full quality" });
  await quality.click();
  await expect(dialog(page)).toContainText("kitchen.jpg");
  await button(page, "Close").click();
  await open(page, "Bob Chen");
  await open(page, "Dan Okafor");
  await button(page, "Attach").click();
  await expect(dialog(page)).toContainText("kitchen.jpg");
  await expect(quality).toHaveAttribute("aria-checked", "false");
});

test("a network can start with smaller photos, and the user decides for each message", async ({
  page,
  hub,
}) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, networkRules: { whatsapp: { smallPhotos: true } } },
  });
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await button(page, "Attach").click();
  const kitchen = { name: "kitchen.png", mimeType: "image/png", buffer: await photo(page, "image/png") };
  await choose(page, "Photo", kitchen);
  const quality = page.getByRole("switch", { name: "Full quality" });
  await expect(quality).toHaveAttribute("aria-checked", "false");
  await expect(dialog(page)).toContainText("kitchen.jpg");
  // The photo follows the network, until the user decides.
  await sendWith(page, "SMS");
  await expect(quality).toHaveAttribute("aria-checked", "true");
  await expect(dialog(page)).toContainText("kitchen.png");
  await sendWith(page, "WhatsApp");
  await expect(dialog(page)).toContainText("kitchen.jpg");
  await quality.click();
  await expect(dialog(page)).toContainText("kitchen.png");
  await button(page, "Send 1 file by WhatsApp").click();
  await expect.poll(() => sent(hub)).toEqual([["whatsapp", "", ["kitchen.png"]]]);
  // The next message starts again with the choice of the network.
  await button(page, "Attach").click();
  await choose(page, "Photo", kitchen);
  await expect(quality).toHaveAttribute("aria-checked", "false");
  await expect(dialog(page)).toContainText("kitchen.jpg");
});

test("an upload without a connection fails, and works later", async ({ page }) => {
  await open(page, "Dan Okafor");
  await page.route("**/files?*", (r) => r.abort());
  await button(page, "Attach").click();
  await choose(page, "File", { name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") });
  await expect(dialog(page)).toContainText("Tutti cannot reach the hub.");
  await page.unroute("**/files?*");
  await dialog(page).getByRole("button", { name: "Upload a.txt again" }).click();
  await expect(dialog(page)).toContainText("TXT, 1 B");
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("the sheet has the camera", async ({ page }, info) => {
    await open(page, "Dan Okafor");
    await button(page, "Add").click();
    const chooser = page.waitForEvent("filechooser");
    await button(page, "Camera").click();
    const input = (await chooser).element();
    expect(await input.getAttribute("capture")).toBe("environment");
    expect(await input.getAttribute("accept")).toBe("image/*");
    await (await chooser).setFiles({
      name: "p.jpg",
      mimeType: "image/jpeg",
      buffer: await photo(page, "image/jpeg"),
    });
    await expect(dialog(page)).toContainText("Photo, ");
    const drawing = (name: string) => dialog(page).getByRole("button", { name, exact: true }).locator("path");
    await expect(drawing("Camera")).toHaveAttribute("d", "M12.5 9L17 6.5v7L12.5 11");
    await expect(drawing("GIF")).toHaveAttribute("d", "M4 5h12v10H4zM8.5 8.5l3.5 1.5-3.5 1.5z");
    await page.screenshot({ path: info.outputPath("sheet.png") });
  });
});

test("a voice message tells its length also when the network does not", async ({ page, hub }) => {
  const files = [
    { name: "hello.wav", mediaType: "audio/x-wav", data: recording(0).toString("base64") },
    { name: "broken.wav", mediaType: "audio/x-wav", data: "YQ==" },
  ];
  await hub.call("Receive", { network: "telegram", fromAddress: "@dan", fromName: "Dan Okafor", files });
  // The files that the page holds in memory now.
  const held = await page.evaluateHandle(() => {
    const held = new Set<string>();
    const { createObjectURL, revokeObjectURL } = URL;
    URL.createObjectURL = (file) => {
      const url = createObjectURL(file);
      held.add(url);
      return url;
    };
    URL.revokeObjectURL = (url) => {
      held.delete(url);
      revokeObjectURL(url);
    };
    return held;
  });
  await open(page, "Dan Okafor");
  const hello = page.getByRole("group", { name: "hello.wav" });
  await expect(hello).toContainText(/0:0[1-9]/);
  await expect(page.getByRole("group", { name: "broken.wav" })).toHaveText("");
  // A recording that nobody plays leaves the memory, and it can still play.
  await expect.poll(() => held.evaluate((h) => h.size), { timeout: 10_000 }).toBe(0);
  await hello.getByRole("button", { name: "Play" }).click();
  await expect.poll(() => held.evaluate((h) => h.size)).toBe(1);
});

test("without the programs for text, a recording leaves with a text of the user", async ({ page, hub }) => {
  await open(page, "Dan Okafor");
  await button(page, "Record a voice message").click();
  await record(page);
  await expect(page.getByRole("group", { name: "Your recording" })).toBeVisible();
  await expect(page.getByRole("group", { name: "Send as" })).toHaveCount(0);
  await text(page).fill("Listen to this");
  await button(page, "Send by Telegram").click();
  await expect
    .poll(() => sent(hub))
    .toEqual([["telegram", "Listen to this", [expect.stringMatching(/^voice\./)]]]);
  // SMS carries no sound, and there is no text to send in its place.
  await open(page, "Bob Chen");
  await expect(button(page, "Attach")).toBeVisible();
  await expect(button(page, "Record a voice message")).toHaveCount(0);
});

test.describe("with the programs for text", () => {
  test.use({ voiceText: true });
  const heard = "I am at the door, which floor is it?";
  const label = "Text by the assistant. You can change it.";

  test("a recording leaves as voice, voice and text, or text", async ({ page, hub }, info) => {
    await open(page, "Dan Okafor");
    const mine = page.getByRole("group", { name: "Your recording" });
    await button(page, "Record a voice message").click();
    await record(page);
    await expect(page.getByText(label)).toBeVisible();
    await expect(text(page)).toHaveValue(heard);
    await expect(button(page, "Voice and text")).toHaveAttribute("aria-pressed", "true");
    await page.screenshot({ path: info.outputPath("voice.png") });
    await mine.getByRole("button", { name: "Play your recording" }).click();
    await mine.getByRole("button", { name: "Pause your recording" }).click();

    // A new recording takes the place of the old one, and a cancel keeps it.
    await text(page).fill("other words");
    await button(page, "Record again").click();
    await expect(mine).toHaveCount(0);
    await button(page, "Cancel the recording").click();
    await expect(text(page)).toHaveValue("other words");
    await button(page, "Record again").click();
    await record(page);
    await expect(mine).toHaveCount(1);
    await expect(text(page)).toHaveValue(heard);

    // The draft stays on the device with its choice.
    await text(page).fill("I am at the door.");
    await button(page, "Text").click();
    await page.reload();
    await open(page, "Dan Okafor");
    await expect(button(page, "Text")).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByText(label)).toBeVisible();
    await mine.getByRole("button", { name: "Play your recording" }).click();
    await button(page, "Send by Telegram").click();
    await expect.poll(() => sent(hub)).toEqual([["telegram", "I am at the door.", []]]);
    await expect(mine).toHaveCount(0);

    await button(page, "Record a voice message").click();
    await record(page);
    await expect(text(page)).toHaveValue(heard);
    await button(page, "Send voice and text by Telegram").click();
    const voice = expect.stringMatching(/^voice\./);
    await expect.poll(async () => (await sent(hub)).length).toBe(2);
    expect(await sent(hub)).toContainEqual(["telegram", heard, [voice]]);
    // The words show one time only.
    await expect(messages(page).getByText(heard)).toHaveCount(1);
    await expect(messages(page).getByRole("button", { name: "Hide text" })).toHaveCount(0);

    // A text from before the recording does not leave with the voice alone.
    await text(page).fill("not yet");
    await button(page, "Record a voice message").click();
    await record(page);
    await expect(page.getByText("Your text")).toBeVisible();
    await button(page, "Voice").click();
    await expect(text(page)).toBeHidden();
    // The sheet shows what leaves.
    await nextMessage(page, "Telegram").click();
    await page.getByRole("button", { name: "Send later" }).click();
    await expect(dialog(page)).toContainText("Voice message");
    await expect(dialog(page)).not.toContainText("not yet");
    await page.keyboard.press("Escape");
    await button(page, "Send voice by Telegram").click();
    await expect.poll(async () => (await sent(hub)).length).toBe(3);
    expect(await sent(hub)).toContainEqual(["telegram", "", [voice]]);
    await expect(text(page)).toHaveValue("not yet");
    await text(page).fill("");

    await button(page, "Record a voice message").click();
    await record(page);
    await expect(text(page)).toHaveValue(heard);
    await button(page, "Delete the recording").click();
    await expect(mine).toHaveCount(0);
    await expect(text(page)).toHaveValue("");
    expect(await sent(hub)).toHaveLength(3);
  });

  test("WhatsApp gets the voice first, then its text", async ({ page, hub }, info) => {
    await hub.call("Receive", {
      network: "whatsapp",
      fromAddress: "+33600000931",
      fromName: "Lou",
      body: "Where are you?",
    });
    await open(page, "Lou");
    await button(page, "Record a voice message").click();
    await record(page);
    await expect(text(page)).toHaveValue(heard);
    await button(page, "Send voice and text by WhatsApp").click();
    await expect
      .poll(() => sent(hub))
      .toEqual([
        ["whatsapp", "", [expect.stringMatching(/^voice\./)]],
        ["whatsapp", heard, []],
      ]);
    // The words show one time only, also when they are a second message.
    await expect(messages(page).getByText(heard)).toHaveCount(1);
    await expect(messages(page).getByRole("group", { name: "Voice message" })).toHaveCount(1);
    await expect(messages(page).getByRole("button", { name: "Hide text" })).toHaveCount(0);
    await page.screenshot({ path: info.outputPath("voice-whatsapp.png") });
  });

  test("a voice leaves alone from a closed chat, and the other text stays", async ({ page, hub }) => {
    await open(page, "Dan Okafor");
    const answer = Promise.withResolvers<void>();
    await page.route("**/files?*", async (r) => {
      await answer.promise;
      await r.continue();
    });
    await text(page).fill("not yet");
    await button(page, "Record a voice message").click();
    await record(page);
    await button(page, "Voice").click();
    await button(page, "Send voice by Telegram").click();
    await expect(way(page)).toBeVisible();
    await expect(way(page)).not.toContainText("not yet");
    await open(page, "Bob Chen");
    answer.resolve();
    await expect.poll(() => sent(hub)).toEqual([["telegram", "", [expect.stringMatching(/^voice\./)]]]);
    await open(page, "Dan Okafor");
    await expect(text(page)).toHaveValue("not yet");
    await expect(page.getByRole("group", { name: "Your recording" })).toHaveCount(0);
  });

  test("a text of the user does not hide the words of a recording", async ({ page }) => {
    await open(page, "Dan Okafor");
    await text(page).fill("Listen to this");
    await button(page, "Record a voice message").click();
    await record(page);
    await button(page, "Send voice and text by Telegram").click();
    const mine = messages(page).getByRole("article").filter({ hasText: "Listen to this" });
    await expect(mine).toContainText(heard);
    await expect(mine.getByRole("button", { name: "Hide text" })).toBeVisible();
  });

  test("a network without files gets the words, and a problem has a second try", async ({ page, hub }) => {
    await open(page, "Bob Chen");
    await page.route("**/files?*", (r) => r.abort());
    await button(page, "Record a voice message").click();
    await record(page);
    await expect(page.getByText("Tutti cannot reach the hub.")).toBeVisible();
    await page.unroute("**/files?*");
    let words = 0;
    await page.route("**/TranscribeFile", (r) =>
      words++ === 0 ? r.fulfill({ json: { text: "" } }) : r.fulfill({ status: 500, body: "{}" }),
    );
    await button(page, "Upload the recording again").click();
    await expect(page.getByText("No words in this recording")).toBeVisible();
    await expect(button(page, "Text")).toHaveAttribute("aria-pressed", "true");
    await expect(button(page, "Send by SMS")).toBeDisabled();
    await button(page, "Voice and text").click();
    await expect(page.getByText("SMS cannot carry files")).toBeVisible();
    await button(page, "Text").click();
    await button(page, "Record again").click();
    await record(page);
    await expect(page.getByRole("alert")).toBeVisible();
    await page.unroute("**/TranscribeFile");
    await button(page, "Record again").click();
    await record(page);
    await expect(text(page)).toHaveValue(heard);
    await button(page, "Send by SMS").click();
    await expect.poll(() => sent(hub)).toEqual([["sms", heard, []]]);
  });

  test("the user hides the text of one voice message", async ({ page, hub }) => {
    for (const [name, words] of [
      ["one.wav", "words:the first"],
      ["two.wav", "words:the second"],
    ]) {
      await hub.call("Receive", {
        network: "sms",
        fromAddress: "+33600000003",
        files: [{ name, mediaType: "audio/x-wav", data: Buffer.from(words ?? "").toString("base64") }],
      });
    }
    await open(page, "Bob Chen");
    const first = messages(page)
      .getByRole("article")
      .filter({ has: page.getByRole("group", { name: "one.wav" }) });
    const second = messages(page)
      .getByRole("article")
      .filter({ has: page.getByRole("group", { name: "two.wav" }) });
    await expect(first).toContainText("the first");
    await expect(second).toContainText(/ [ap]m, text by the assistant/i);
    await second.getByRole("button", { name: "Hide text" }).click();
    await expect(second).not.toContainText("the second");
    await expect(second).not.toContainText("text by the assistant");
    await expect(first).toContainText("the first");
    await page.reload();
    await open(page, "Bob Chen");
    await expect(first).toContainText("the first");
    await second.getByRole("button", { name: "Show text" }).click();
    await expect(second).toContainText("the second");
  });
});
