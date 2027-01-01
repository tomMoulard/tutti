import { readFileSync } from "node:fs";
import type { Locator, Page } from "@playwright/test";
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

/** A video of two seconds. */
const clip = () => readFileSync(new URL("files/clip.webm", import.meta.url)).toString("base64");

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
/** The first PDF also loads the reader of PDF files, which takes a slow computer some seconds. */
const drawn = (page: Page, name: string) => expect(page1(page, name)).toBeVisible({ timeout: 15_000 });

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
  await drawn(page, "Plan B.pdf");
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
  await expect(open).toContainText(/Sam, today at \d?\d:\d\d/);
  await page.screenshot({ path: info.outputPath("viewer.png") });
  await open.getByRole("img", { name: "Plan B.pdf, page 2" }).scrollIntoViewIfNeeded();
  await expect(open.getByRole("img", { name: "Plan B.pdf, page 2" })).toBeVisible();

  const download = page.waitForEvent("download");
  await open.getByRole("button", { name: "Download" }).click();
  expect((await download).suggestedFilename()).toBe("Plan B.pdf");

  await open.getByRole("button", { name: "Open Plan A.pdf" }).click();
  await drawn(page, "Plan A.pdf");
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
    await drawn(page, "Plan A.pdf");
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
  const top = async (part: Locator) => (await part.boundingBox())?.y ?? 0;
  const title = panel.getByRole("heading", { name: "Ask about this file" });
  const note = panel.getByText("Only you see this.");
  expect((await top(note)) - (await top(title))).toBeCloseTo(24.7, 0);
  const target = panel.getByText("Ask the assistant", { exact: true });
  const second = panel.getByText(/^Not sent to/);
  expect((await top(second)) - (await top(target))).toBeCloseTo(18, 0);
  await expect(panel).toContainText("No questions about this file yet.");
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
  await panel.getByRole("button", { name: "Ask the assistant" }).click();
  await expect(panel.getByRole("alert")).toContainText("you stopped the assistant");
  await expect(field).toHaveValue("How many rooms?");

  // It does nothing by itself, and its buttons work.
  await hub.call("UpdateSettings", { settings: { ...settings, assistant: {} } });
  await field.press("Enter");
  // The two pages of this file, and nothing else.
  await expect(panel).toContainText("Fake answer from 1 files and 2 pictures, after 0 questions.");
  await field.fill("What is different from Plan A?");
  await field.press("ArrowLeft"); // It moves the cursor, and not the file.
  await panel.getByRole("button", { name: "Ask the assistant" }).click();
  await expect(panel).toContainText("Fake answer from 2 files and 3 pictures, after 1 questions.");
  await field.fill("Is it larger than the kitchen, or than the notes?");
  await panel.getByRole("button", { name: "Ask the assistant" }).click();
  await expect(panel).toContainText("Fake answer from 4 files and 4 pictures, after 2 questions.");
  await expect(panel.getByRole("button", { name: /^Draft a question/ })).toHaveCount(0);

  await field.fill("Does a 2 m sofa fit?");
  await panel.getByRole("button", { name: "Ask the assistant" }).click();
  await expect(panel.getByRole("button", { name: "Draft a question to Sam" })).toBeVisible();
  await expect(panel).not.toContainText("No questions about this file yet.");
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
  await page.keyboard.press("ControlOrMeta+i");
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

/** The middle of a part of the page. */
async function middleOf(part: Locator) {
  const box = await part.boundingBox();
  return { x: (box?.x ?? 0) + (box?.width ?? 0) / 2, y: (box?.y ?? 0) + (box?.height ?? 0) / 2 };
}

test("a PDF has the same gestures as a picture", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "Here are the plans", planA, planB);
  await openMerged(page, "Sam Rivera");
  await button(page, "Open Plan A.pdf").click();
  // The small picture has the color of the page up to its edge.
  const small = button(page, "Open Plan A.pdf").last();
  const cover = small.locator("img").locator("../..");
  await expect(cover).toHaveCSS("background-color", "rgb(255, 255, 255)");
  expect(await cover.boundingBox()).toMatchObject({ width: 80, height: 60 });
  const plan = page1(page, "Plan A.pdf");
  const reply = viewer(page, "Plan A.pdf").getByRole("button", { name: "Reply with this" });
  const width = async () => Math.round((await plan.boundingBox())?.width ?? 0);
  await drawn(page, "Plan A.pdf");
  await expect.poll(width).toBe(900);
  expect(await middleOf(plan)).toEqual({ x: 680, y: 480 });

  // One press hides the buttons, and the plan stays in the middle.
  await page.mouse.click(600, 480);
  await expect(reply).toBeHidden();
  await expect.poll(width).toBe(1360);
  expect(await middleOf(plan)).toEqual({ x: 680, y: 480 });
  await page.screenshot({ path: info.outputPath("bare.png") });
  await page.keyboard.press("h");
  await expect(reply).toBeVisible();
  await expect.poll(width).toBe(900);

  await page.mouse.dblclick(680, 480);
  await expect.poll(width).toBe(2250);
  await page.mouse.dblclick(680, 480);
  await expect.poll(width).toBe(900);

  await page.mouse.move(600, 480);
  await page.mouse.down();
  const actions = page.getByRole("dialog", { name: "All actions" });
  await expect(actions.getByRole("button")).toHaveText([
    "Forward",
    "Reply with this",
    "Download",
    "Show in the chat",
  ]);
  await page.mouse.up();
  await expect.poll(async () => (await actions.boundingBox())?.width).toBe(300);
  await page.screenshot({ path: info.outputPath("actions.png") });
  // A press beside the menu closes it, and the keys belong to the same file.
  await page.mouse.click(100, 300);
  await expect(actions).toHaveCount(0);
  await expect(viewer(page, "Plan A.pdf").getByRole("group", { name: /^Plan A/ })).toBeFocused();
  await page.mouse.click(600, 480, { button: "right" });
  await actions.getByRole("button", { name: "Show in the chat" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("on a phone, a long press opens a menu as wide as the screen", async ({ page, hub }, info) => {
  await receive(hub, "The plan", planA);
  await openMerged(page, "Sam Rivera");
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Open Plan A.pdf").click();
  await drawn(page, "Plan A.pdf");
  await page.mouse.move(195, 420);
  await page.mouse.down();
  const actions = page.getByRole("dialog", { name: "All actions" });
  await expect.poll(async () => (await actions.boundingBox())?.width).toBe(390);
  await page.mouse.up();
  await page.screenshot({ path: info.outputPath("actions.png") });
  await actions.getByRole("button", { name: "Show in the chat" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a long PDF scrolls, also when it is large", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "The contract", { ...planA, data: pdf("One", "Two", "Three") });
  await openMerged(page, "Sam Rivera");
  await button(page, "Open Plan A.pdf").click();
  const last = viewer(page, "Plan A.pdf").getByRole("img", { name: "Plan A.pdf, page 3" });
  await drawn(page, "Plan A.pdf");
  const top = async () => (await page1(page, "Plan A.pdf").boundingBox())?.y ?? 0;
  const before = await top();
  await page.mouse.move(680, 480);
  await page.mouse.wheel(0, 300);
  await expect.poll(top).toBe(before - 300);
  await page.mouse.dblclick(680, 480);
  await expect.poll(top).toBeLessThan(before - 600);
  for (let i = 0; i < 12; i++) await page.mouse.wheel(0, 800);
  await expect(last).toBeInViewport();
  // A move down with the mouse is for the pages, and does not close the file.
  await page.mouse.dblclick(680, 480);
  await page.mouse.down();
  await page.mouse.move(680, 700, { steps: 4 });
  await page.mouse.up();
  await expect(viewer(page, "Plan A.pdf")).toBeVisible();
});

test("the keys scroll a long PDF after a press on it", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "The contract", { ...planA, data: pdf("One", "Two", "Three") }, planB);
  await openMerged(page, "Sam Rivera");
  await button(page, "Open Plan A.pdf").click();
  const first = page1(page, "Plan A.pdf");
  const top = async () => (await first.boundingBox())?.y ?? 0;
  await drawn(page, "Plan A.pdf");
  const start = await top();
  const reply = viewer(page, "Plan A.pdf").getByRole("button", { name: "Reply with this" });
  await page.mouse.click(680, 480);
  await expect(reply).toBeHidden();
  await page.keyboard.press("h");
  await expect(reply).toBeVisible();
  await expect.poll(top).toBe(start);
  for (const [down, up] of [
    ["ArrowDown", "ArrowUp"],
    ["PageDown", "PageUp"],
    ["Space", "PageUp"],
  ] as const) {
    await page.keyboard.press(down);
    await expect.poll(top).toBeLessThan(start - 50);
    await page.keyboard.press(up);
    await expect.poll(top).toBe(start);
  }
  await expect(reply).toBeVisible();
});

test("Escape in a question keeps the file and the question", async ({ page, hub }) => {
  await turnOn(hub);
  await receive(hub, "The plan", planA);
  await openMerged(page, "Sam Rivera");
  await button(page, "Open Plan A.pdf").click();
  await button(page, "Ask about this file").click();
  const question = page.getByLabel("Question about Plan A.pdf");
  await question.fill("How many rooms?");
  await question.press("Escape");
  await expect(question).toHaveValue("How many rooms?");
  // Outside the question, each Escape closes only what is newest.
  const file = viewer(page, "Plan A.pdf").getByRole("group", { name: /^Plan A/ });
  await file.press("Escape");
  await expect(question).toHaveCount(0);
  await expect(file).toBeVisible();
  await file.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("the user asks about a video, and the model gets moments of it", async ({ page, hub }, info) => {
  await turnOn(hub);
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, "Look", { name: "walk.webm", mediaType: "video/webm", data: clip() });
  await openMerged(page, "Sam Rivera");
  await button(page, "Open walk.webm").click();
  const ask = button(page, "Ask about this file");
  await expect(ask).toHaveAttribute("aria-expanded", "false");
  await ask.click();
  await expect(ask).toHaveAttribute("aria-expanded", "true");
  await page.getByLabel("Question about walk.webm").fill("What is in the kitchen?");
  await button(page, "Ask the assistant").click();
  const panel = page.getByRole("region", { name: "Ask about this file" });
  await expect(panel).toContainText("Fake answer from 1 files and 8 pictures, after 0 questions.");
  await page.screenshot({ path: info.outputPath("video.png") });
});

test("a video that gives no picture tells it, and the question comes back", async ({ page, hub }) => {
  await turnOn(hub);
  await receive(hub, "Look", { name: "walk.webm", mediaType: "video/webm", data: clip() });
  await openMerged(page, "Sam Rivera");
  await button(page, "Open walk.webm").click();
  await button(page, "Ask about this file").click();
  // As on a phone that does not load the video: no picture comes, and no error.
  await page.evaluate(() =>
    Object.defineProperty(HTMLMediaElement.prototype, "src", { set: () => undefined }),
  );
  const question = page.getByLabel("Question about walk.webm");
  await question.fill("What is in the kitchen?");
  await button(page, "Ask the assistant").click();
  const panel = page.getByRole("region", { name: "Ask about this file" });
  await expect(panel.getByRole("alert")).toContainText("The browser cannot play this video.", {
    timeout: 15_000,
  });
  await expect(question).toHaveValue("What is in the kitchen?");
  await expect(button(page, "Ask the assistant")).toBeEnabled();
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
  await field.fill("What is in this picture.jpeg? Is the picture in the file or in the letter?");
  await field.press("Enter");
  await expect(panel).toContainText("Fake answer from 1 files and 1 pictures, after 0 questions.");
  // The complete name tells which one.
  await field.fill("Is it the same as picture.png?");
  await field.press("Enter");
  await expect(panel).toContainText("Fake answer from 2 files and 2 pictures, after 1 questions.");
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
  await button(page, "Ask the assistant").click();
  await expect(panel).toContainText("Fake answer from 1 files and 8 pictures, after 0 questions.");
  await expect(panel).toContainText("The assistant got only the first 8 of 10 pages of contract.pdf.");
  // A complete file has no such line.
  await button(page, "Open Plan A.pdf").last().click();
  await page.getByLabel("Question about Plan A.pdf").fill("How many rooms?");
  await button(page, "Ask the assistant").click();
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
  await button(page, "Ask the assistant").click();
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
  // The card of a link has its title and its site only.
  await expect(messages(page)).toContainText("Two rooms, 14 rue Oberkampf");
  await expect(messages(page)).not.toContainText("Third floor");
  await page.keyboard.press("ControlOrMeta+i");
  await expect(page.getByText(/^Last message at \d?\d:\d\d/)).toBeVisible();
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
  await drawn(page, "Plan A.pdf");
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
  await page.keyboard.press("ControlOrMeta+i");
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
});

test("a person without a file", async ({ page }) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await page.keyboard.press("ControlOrMeta+i");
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
    await drawn(page, "Plan B.pdf");
    await expect(button(page, "Forward")).toBeVisible();
    expect(await page1(page, "Plan B.pdf").boundingBox()).toMatchObject({ x: 0, width: 390 });
    await page.screenshot({ path: info.outputPath("viewer.png") });
    await button(page, "Ask about this file").tap();
    await expect(page1(page, "Plan B.pdf")).toBeHidden();
    await page.getByLabel("Question about Plan B.pdf").fill("Does a sofa fit?");
    await button(page, "Ask the assistant").tap();
    await expect(button(page, "Draft a question to Dan")).toBeVisible();
    await page.screenshot({ path: info.outputPath("ask.png") });
    await button(page, "Close").tap();
    await drawn(page, "Plan B.pdf");

    // The back button of the phone and the Escape key close only the questions.
    const panel = page.getByRole("region", { name: "Ask about this file" });
    const back = () =>
      page.evaluate(() => (globalThis as unknown as { tuttiBack: () => boolean }).tuttiBack());
    for (const close of [back, () => page.keyboard.press("Escape")]) {
      await button(page, "Ask about this file").tap();
      await expect(panel).toBeVisible();
      await close();
      await expect(panel).toHaveCount(0);
      await drawn(page, "Plan B.pdf");
    }
    await viewer(page, "Plan B.pdf").getByRole("button", { name: "Back" }).tap();
    await expect(page.getByRole("dialog")).toHaveCount(0);
  });
});
