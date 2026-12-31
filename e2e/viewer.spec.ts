import type { Page } from "@playwright/test";
import {
  button,
  expect,
  expectTarget,
  type Hub,
  type Json,
  messages,
  openMerged,
  quotesInChat,
  test,
} from "./hub.ts";

/** A PDF with one line of text and a square on each page. */
function pdf(...pages: string[]): string {
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    `<< /Type /Pages /Count ${pages.length} /Kids [${pages.map((_, i) => `${4 + 2 * i} 0 R`).join(" ")}] >>`,
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  for (const text of pages) {
    const draw = `4 w 40 40 220 120 re S BT /F1 24 Tf 60 90 Td (${text}) Tj ET`;
    objects.push(
      `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents ${objects.length + 2} 0 R /Resources << /Font << /F1 3 0 R >> >> >>`,
      `<< /Length ${draw.length} >>\nstream\n${draw}\nendstream`,
    );
  }
  let out = "%PDF-1.4\n";
  const places = objects.map((o, i) => {
    const at = out.length;
    out += `${i + 1} 0 obj\n${o}\nendobj\n`;
    return `${String(at).padStart(10, "0")} 00000 n \n`;
  });
  const start = out.length;
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${places.join("")}`;
  out += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${start}\n%%EOF\n`;
  return Buffer.from(out).toString("base64");
}

const photo =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
const planA = { name: "Plan A.pdf", mediaType: "application/pdf", data: pdf("Plan A") };
const planB = { name: "Plan B.pdf", mediaType: "application/pdf", data: pdf("Plan B", "The second floor") };
const text = {
  name: "notes.txt",
  mediaType: "text/plain",
  data: Buffer.from("Four rooms").toString("base64"),
};

const receive = (hub: Hub, body: string, ...files: Json[]) =>
  hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000001",
    fromName: "Sam Rivera",
    body,
    files,
  });

async function turnOn(hub: Hub) {
  await hub.call("SaveModel", {
    model: { name: "Claude", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
}

const viewer = (page: Page, name: string) => page.getByRole("dialog", { name, exact: true });
const page1 = (page: Page, name: string) =>
  viewer(page, name).getByRole("img", { name: `${name}, page 1`, exact: true });

test("a PDF opens in the viewer, with the other files of the chat", async ({ page, hub }, info) => {
  await quotesInChat(hub);
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "Here are the plans", planA, planB);
  await receive(hub, "", { name: "kitchen.png", mediaType: "image/png", data: photo }, text);
  await receive(hub, "", { name: "broken.pdf", mediaType: "application/pdf", data: "YQ==" });
  await openMerged(page, "Sam Rivera");
  const card = button(page, "Open Plan B.pdf");
  await expect(card).toContainText("PDF, ");
  await expect(card.locator("img")).toBeAttached();
  await page.screenshot({ path: info.outputPath("card.png") });
  await card.click();
  await expect(page1(page, "Plan B.pdf")).toBeVisible();
  // The browser draws the lines of the page, and not an empty picture.
  const dark = await page1(page, "Plan B.pdf").evaluate(async (img: HTMLImageElement) => {
    await img.decode();
    const canvas = document.createElement("canvas");
    [canvas.width, canvas.height] = [img.naturalWidth, img.naturalHeight];
    const pen = canvas.getContext("2d");
    pen?.drawImage(img, 0, 0);
    const dots = pen?.getImageData(0, 0, canvas.width, canvas.height).data ?? [];
    return dots.filter((v, i) => i % 4 === 0 && v < 60).length;
  });
  expect(dark).toBeGreaterThan(1000);
  const open = viewer(page, "Plan B.pdf");
  await expect(open).toContainText(/Sam, today at \d\d:\d\d/);
  await page.screenshot({ path: info.outputPath("viewer.png") });
  await open.getByRole("img", { name: "Plan B.pdf, page 2" }).scrollIntoViewIfNeeded();
  await expect(open.getByRole("img", { name: "Plan B.pdf, page 2" })).toBeVisible();

  const download = page.waitForEvent("download");
  await open.getByRole("button", { name: "Download" }).click();
  expect((await download).suggestedFilename()).toBe("Plan B.pdf");

  await open.getByRole("button", { name: "Open Plan A.pdf" }).click();
  await expect(page1(page, "Plan A.pdf")).toBeVisible();
  await viewer(page, "Plan A.pdf").getByRole("button", { name: "Open notes.txt" }).click();
  await expect(viewer(page, "notes.txt")).toContainText("Tutti has no preview for this file.");
  await page.keyboard.press("ArrowRight");
  await expect(viewer(page, "broken.pdf")).toContainText("Tutti cannot read this PDF.");
  await page.keyboard.press("ArrowLeft");

  await viewer(page, "notes.txt").getByRole("button", { name: "Forward" }).click();
  await expect(page.getByRole("dialog", { name: "Forward" })).toContainText("notes.txt");
  await page.getByRole("dialog", { name: "Forward" }).getByRole("button", { name: "Close" }).click();
  await button(page, "Open Plan A.pdf").click();
  await viewer(page, "Plan A.pdf").getByRole("button", { name: "Reply with this" }).click();
  await expect(viewer(page, "Plan A.pdf")).toHaveCount(0);
  await expect(page.getByRole("group", { name: "Answers" })).toContainText("Here are the plans");
  await expectTarget(page, "WhatsApp");
});

test.describe("without the service worker", () => {
  test.use({ serviceWorkers: "block" });

  test("a page without the reader of PDF files keeps the file", async ({ page, hub }) => {
    await page.route("**/pdf.min.mjs", (r) => r.abort());
    await receive(hub, "Here it is", planA);
    await openMerged(page, "Sam Rivera");
    await button(page, "Open Plan A.pdf").click();
    await expect(viewer(page, "Plan A.pdf")).toContainText("Tutti cannot load the reader of PDF files.");
    await page.unroute("**/pdf.min.mjs");
    await viewer(page, "Plan A.pdf").getByRole("button", { name: "Back" }).click();
    await button(page, "Open Plan A.pdf").click();
    await expect(page1(page, "Plan A.pdf")).toBeVisible();
  });
});

test("the user asks about a file, and only the user sees it", async ({ page, hub }, info) => {
  await quotesInChat(hub);
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "Here are the plans", planA, planB, text);
  await receive(hub, "", { name: "kitchen.png", mediaType: "image/png", data: photo });
  await openMerged(page, "Sam Rivera");
  await button(page, "Open Plan B.pdf").click();
  await button(page, "Ask about this file").click();
  const panel = page.getByRole("region", { name: "Ask about this file" });
  await expect(panel).toContainText("Only you see this.");
  await expect(panel).toContainText("add a model in Settings");
  await hub.call("SaveModel", {
    model: { name: "Claude", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
  });
  await expect(panel).toContainText("Not sent to Sam");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_OFF" } },
  });
  const field = panel.getByLabel("Question about Plan B.pdf");
  await field.fill("How many rooms?");
  await panel.getByRole("button", { name: "Ask Claude" }).click();
  await expect(panel.getByRole("alert")).toContainText("you stopped the assistant");
  await expect(field).toHaveValue("How many rooms?");

  // It does nothing by itself, and its buttons work.
  await hub.call("UpdateSettings", { settings: { ...settings, assistant: {} } });
  await field.press("Enter");
  // The two pages of this file, and nothing else.
  await expect(panel).toContainText("Fake answer from 1 files and 2 pictures, after 0 questions.");
  await field.fill("What is different from Plan A?");
  await expect(panel).toContainText("Claude also gets Plan A.pdf.");
  await field.press("ArrowLeft"); // It moves the cursor, and not the file.
  await panel.getByRole("button", { name: "Ask Claude" }).click();
  await expect(panel).toContainText("Fake answer from 2 files and 3 pictures, after 1 questions.");
  await field.fill("Is it larger than the kitchen, or than the notes?");
  await expect(panel).toContainText("Claude also gets Plan A.pdf, notes.txt, kitchen.png.");
  await panel.getByRole("button", { name: "Ask Claude" }).click();
  await expect(panel).toContainText("Fake answer from 4 files and 4 pictures, after 2 questions.");
  await expect(panel.getByRole("button", { name: /^Draft a question/ })).toHaveCount(0);

  await field.fill("Does a 2 m sofa fit?");
  await panel.getByRole("button", { name: "Ask Claude" }).click();
  await expect(panel.getByRole("button", { name: "Draft a question to Sam" })).toBeVisible();
  await page.screenshot({ path: info.outputPath("ask.png") });

  // Each file has its own questions.
  await button(page, "Open Plan A.pdf").last().click();
  await expect(panel.getByRole("article")).toHaveCount(0);
  await panel.getByRole("button", { name: "Close" }).click();
  await expect(panel).toHaveCount(0);
  await button(page, "Open Plan B.pdf").last().click();
  await button(page, "Ask about this file").click();
  await expect(panel.getByRole("article")).toHaveCount(8);

  await panel.getByRole("button", { name: "Draft a question to Sam" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("How long is the wall?");
  await expect(page.getByRole("group", { name: "Answers" })).toBeVisible();
  await expectTarget(page, "WhatsApp");
  // The page of the person opens and closes, and the text is there one time.
  await page.keyboard.press("Alt+i");
  await button(page, "Back").click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("How long is the wall?");
  expect(await hub.sent()).toEqual([]);
});

test("a press on a picture also hides the questions, and they come back with their text", async ({
  page,
  hub,
}, info) => {
  await turnOn(hub);
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "", { name: "kitchen.png", mediaType: "image/png", data: photo });
  await openMerged(page, "Sam Rivera");
  await button(page, "Open kitchen.png").click();
  await button(page, "Ask about this file").click();
  const question = page.getByLabel("Question about kitchen.png");
  await question.fill("How high is it?");
  const picture = viewer(page, "kitchen.png").getByRole("group", { name: /the buttons$/ });
  await picture.click();
  await expect(question).toBeHidden();
  await expect.poll(async () => (await picture.boundingBox())?.width).toBe(1360);
  await page.screenshot({ path: info.outputPath("bare.png") });
  await picture.click();
  await expect(question).toHaveValue("How high is it?");
});

test("a usual word in a question sends no other file to the model", async ({ page, hub }) => {
  await turnOn(hub);
  const picture = { name: "picture.jpeg", mediaType: "image/png", data: photo };
  await receive(hub, "", picture, { ...picture, name: "picture.png" }, { ...text, name: "file" });
  // Two files have this name, so the name does not tell which one.
  await receive(hub, "", picture, { ...text, name: "Letter.txt" }, { ...text, name: "Letter.txt" }, planA);
  await openMerged(page, "Sam Rivera");
  await button(page, "Open picture.jpeg").first().click();
  await button(page, "Ask about this file").click();
  const panel = page.getByRole("region", { name: "Ask about this file" });
  const field = panel.getByLabel("Question about picture.jpeg");
  await field.fill("What is in this picture.jpeg? Is the picture in the file or in the letter? See Plan A.");
  await expect(panel).toContainText("Claude also gets Plan A.pdf.");
  await field.fill("What is in this picture? Is it in the file or in the letter?");
  await expect(panel).not.toContainText("also gets");
  await field.press("Enter");
  await expect(panel).toContainText("Fake answer from 1 files and 1 pictures, after 0 questions.");
  // The complete name tells which one.
  await field.fill("Is it the same as picture.png?");
  await expect(panel).toContainText("Claude also gets picture.png.");
});

test("an answer tells that the model got only the start of a long PDF", async ({ page, hub }) => {
  await turnOn(hub);
  const pages = Array.from({ length: 10 }, (_, i) => `Page ${i + 1}`);
  // The sender is a telephone number without a name.
  await hub.call("Receive", {
    network: "sms",
    fromAddress: "+33655506420",
    fromName: "+33 6 55 50 64 20",
    body: "The contract",
    files: [{ name: "contract.pdf", mediaType: "application/pdf", data: pdf(...pages) }, planA],
  });
  await page.getByRole("button", { name: /^\+33 6 55 50 64 20/ }).click();
  await button(page, "Open contract.pdf").click();
  await button(page, "Ask about this file").click();
  const panel = page.getByRole("region", { name: "Ask about this file" });
  await expect(panel).toContainText("Not sent to +33 6 55 50 64 20");
  await page.getByLabel("Question about contract.pdf").fill("What is the notice period?");
  await button(page, "Ask Claude").click();
  await expect(panel).toContainText("Fake answer from 1 files and 8 pictures, after 0 questions.");
  await expect(panel).toContainText("Claude got only the first 8 of 10 pages of contract.pdf.");
  // A complete file has no such line.
  await button(page, "Open Plan A.pdf").last().click();
  await page.getByLabel("Question about Plan A.pdf").fill("How many rooms?");
  await button(page, "Ask Claude").click();
  await expect(panel).toContainText("Fake answer from 1 files and 1 pictures, after 0 questions.");
  await expect(panel).not.toContainText("got only");
});

test("a PDF that does not open leaves no worker", async ({ page, hub }) => {
  await receive(hub, "", { name: "broken.pdf", mediaType: "application/pdf", data: "YQ==" });
  await openMerged(page, "Sam Rivera");
  await button(page, "Open broken.pdf").click();
  await expect(viewer(page, "broken.pdf")).toContainText("Tutti cannot read this PDF.");
  await expect.poll(() => page.workers().length).toBe(0);
});

test("a question about a file of Slack goes to its thread", async ({ page, hub }) => {
  await turnOn(hub);
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0CAROL",
    fromName: "Carol Diaz",
    body: "The notes",
    files: [text],
  });
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  await button(page, "Open notes.txt").click();
  await button(page, "Ask about this file").click();
  await page.getByLabel("Question about notes.txt").fill("Is there a sofa?");
  await button(page, "Ask Claude").click();
  await button(page, "Draft a question to Carol").click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await expect(thread.getByRole("textbox")).toHaveValue("How long is the wall?");
  expect(await hub.sent()).toEqual([]);
});

test("a page that the browser cannot draw tells it", async ({ page, hub }) => {
  await receive(hub, "The plan", planA);
  await openMerged(page, "Sam Rivera");
  await page.evaluate(() => {
    HTMLCanvasElement.prototype.toBlob = (done) => done(null);
  });
  await page
    .getByRole("button", { name: /Plan A\.pdf/ })
    .first()
    .click();
  await expect(viewer(page, "Plan A.pdf")).toContainText("The browser cannot draw this file.");
});

test("the page of a person has the files and the links", async ({ page, hub }, info) => {
  await quotesInChat(hub);
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "Here are the plans", planA, planB, text);
  await hub.call("SendMessage", {
    personId: (await hub.call("ListChats")).chats.find(
      (c: Json) => c.title === "Sam Rivera" && c.networks.includes("whatsapp"),
    ).personId,
    network: "whatsapp",
    body: "ok",
  });
  await receive(hub, `Look: ${hub.url}/fake/page.`);
  await openMerged(page, "Sam Rivera");
  await page.keyboard.press("Alt+i");
  await expect(page.getByText(/^Last message at \d\d:\d\d/)).toBeVisible();
  // One address has the mark, and it is the one of the field for a new message.
  await expect(page.getByText("Replies go here")).toHaveCount(1);
  const list = page.getByRole("list", { name: "Files and links" });
  const link = list.getByRole("link", { name: /^Two rooms, 14 rue Oberkampf/ });
  await expect(link).toBeVisible();
  await expect(list.getByRole("listitem")).toHaveCount(4);
  await expect(list.getByRole("button", { name: "Open Plan A.pdf" }).locator("img")).toBeAttached();
  await page.screenshot({ path: info.outputPath("person.png"), fullPage: true });
  const tab = page.waitForEvent("popup");
  await link.click();
  expect((await tab).url()).toBe(`${hub.url}/fake/page`);

  await list.getByRole("button", { name: "Open Plan A.pdf" }).click();
  await expect(page1(page, "Plan A.pdf")).toBeVisible();
  await button(page, "Forward").click();
  await page.getByRole("dialog", { name: "Forward" }).getByRole("button", { name: "Close" }).click();
  await list.getByRole("button", { name: "Open Plan B.pdf" }).click();
  await button(page, "Reply with this").click();
  await expect(messages(page)).toBeVisible();
  await expect(page.getByRole("group", { name: "Answers" })).toContainText("Here are the plans");

  // Without previews, a link has the name of its site.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, hideLinkPreviews: true } });
  await page.reload();
  await page.getByRole("button", { name: /^Sam Rivera/ }).click();
  await page.keyboard.press("Alt+i");
  await expect(list.getByRole("link", { name: /^127\.0\.0\.1/ })).toBeVisible();
  // A bracket at the end can be a part of the address.
  await page.context().route("https://a.example/**", (r) => r.fulfill({ body: "ok" }));
  await receive(hub, "(see https://a.example/Mercury_(planet)).");
  const planet = page.waitForEvent("popup");
  await list.getByRole("link", { name: "a.example" }).click();
  await expect(await planet).toHaveURL("https://a.example/Mercury_(planet)");

  for (let i = 0; i < 12; i++) await receive(hub, "", { ...text, name: `file ${i}.txt` });
  await expect(list.getByRole("listitem")).toHaveCount(12);
  await button(page, "Show more files and links").click();
  await expect(list.getByRole("listitem")).toHaveCount(17);
  await button(page, "Add an address").click();
  await expect(page.getByRole("heading", { name: /contact/i }).first()).toBeVisible();
});

test("a person without a file", async ({ page }) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await page.keyboard.press("Alt+i");
  await expect(page.getByText("No files and no links yet.")).toBeVisible();
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("the questions about a file take the complete screen", async ({ page, hub }, info) => {
    await turnOn(hub);
    await hub.call("Receive", {
      network: "telegram",
      fromAddress: "@dan",
      fromName: "Dan Okafor",
      body: "The plans",
      files: [planA, planB],
    });
    await page
      .getByRole("button", { name: /^Dan Okafor/ })
      .first()
      .tap();
    // The file is where the chat was in the list, and two quick taps on one place are a double tap.
    await page.waitForTimeout(350);
    await button(page, "Open Plan B.pdf").tap();
    await expect(page1(page, "Plan B.pdf")).toBeVisible();
    await expect(button(page, "Forward")).toBeVisible();
    expect(await page1(page, "Plan B.pdf").boundingBox()).toMatchObject({ x: 0, width: 390 });
    await page.screenshot({ path: info.outputPath("viewer.png") });
    await button(page, "Ask about this file").tap();
    await expect(page1(page, "Plan B.pdf")).toBeHidden();
    await page.getByLabel("Question about Plan B.pdf").fill("Does a sofa fit?");
    await button(page, "Ask Claude").tap();
    await expect(button(page, "Draft a question to Dan")).toBeVisible();
    await page.screenshot({ path: info.outputPath("ask.png") });
    await button(page, "Close").tap();
    await expect(page1(page, "Plan B.pdf")).toBeVisible();
    await viewer(page, "Plan B.pdf").getByRole("button", { name: "Back" }).tap();
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });
});
