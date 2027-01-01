import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, type Json, test } from "./hub.ts";

// The steps that send a file, start a call, run an agent, and run code, the picture
// for the assistant, and the editor and the run log on the complete window.
const phone = { width: 390, height: 844 };
const desktop = { width: 1360, height: 900 };
const png = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
  "base64",
);
const map = { name: "map.png", mimeType: "image/png", buffer: png };
const people = {
  "Sam Rivera": { network: "whatsapp", fromAddress: "+33600000001" },
  "Bob Chen": { network: "sms", fromAddress: "+33600000003" },
  "Carol Diaz": { network: "slack", fromAddress: "U0CAROL" },
};
type Name = keyof typeof people;

/** A workflow that answers one person, and a model for it. */
async function addWorkflow(hub: Hub, name: Name, steps: object[] = []) {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: Json) => c.title === name);
  await hub.call("SaveWorkflow", {
    workflow: {
      name: "Visits",
      personId,
      network: people[name].network,
      instructions: "Say yes",
      minInterval: "3600s",
      maxInterval: "3600s",
      windowEndMinute: 1440,
      timeZone: "UTC",
      enabled: true,
      plan: { trigger: "TRIGGER_KIND_MESSAGE", steps },
    },
  });
}

const write = async (hub: Hub, name: Name, body = "How do I find it?") => {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: Json) => c.title === name);
  const { person } = await hub.call("GetPersonChat", { personId });
  const { network } = people[name];
  const { address } = person.identities.find((i: Json) => i.network === network);
  await hub.call("Receive", { network, fromAddress: address, body });
};

const stepsOf = async (hub: Hub) => (await hub.call("ListWorkflows")).workflows[0].plan.steps ?? [];

async function openEditor(page: Page) {
  await button(page, "Workflows").click();
  await button(page, "Details of Visits").click();
  await button(page, "Edit").click();
}

async function openRun(page: Page) {
  await button(page, "Workflows").click();
  await button(page, "Run log").click();
  await page.getByRole("button", { name: /^Visits, / }).click();
  return page.getByRole("region", { name: "Run of Visits" });
}

async function choose(page: Page, how: string, file: typeof map) {
  const chooser = page.waitForEvent("filechooser");
  await button(page, how).click();
  await (await chooser).setFiles(file);
}

test("the editor and the run log use the complete window", async ({ page, hub }) => {
  await addWorkflow(hub, "Bob Chen");
  for (const size of [desktop, phone]) {
    await page.setViewportSize(size);
    await button(page, "Workflows").click();
    await button(page, "Run log").click();
    await expect(page.getByRole("heading", { name: "Run log" })).toBeVisible();
    await expect(button(page, "Settings")).toHaveCount(0);
    await button(page, "Back").click();
    await expect(button(page, "Settings")).toBeVisible();
    await openEditor(page);
    await expect(page.getByRole("heading", { name: "Visits" })).toBeVisible();
    await expect(button(page, "Settings")).toHaveCount(0);
    await button(page, "Back").click();
    await expect(button(page, "Settings")).toBeVisible();
  }
});

test("a step sends the same picture each time, after a yes", async ({ page, hub }) => {
  await addWorkflow(hub, "Sam Rivera");
  await page.setViewportSize(desktop);
  await openEditor(page);
  await button(page, "Send a picture").click();
  await button(page, "Save").click();
  await expect(page.getByText("Select the file.")).toBeVisible();
  await choose(page, "Select a picture", map);
  await expect(button(page, "Select a different picture")).toBeVisible();
  await page.getByLabel("Text with the picture").fill("The blue door");
  await button(page, "Remove map.png").click();
  await expect(button(page, "Select a picture")).toBeVisible();
  await choose(page, "Select a picture", map);
  await expect(button(page, "Select a different picture")).toBeVisible();
  await button(page, "Save").click();
  await expect.poll(() => stepsOf(hub)).toMatchObject([{ fileName: "map.png", text: "The blue door" }]);
  await button(page, "Back").click();
  await page.setViewportSize(phone);
  await openEditor(page);
  await expect(button(page, "Send a picture")).toContainText("map.png, with the text: The blue door");
  await button(page, "Back").click();
  await page.setViewportSize(desktop);
  await openEditor(page);
  await button(page, "Send: Send a picture").click();
  await expect(page.getByRole("region", { name: "Step" })).toContainText("map.png");
  await button(page, "Back").click();

  await write(hub, "Sam Rivera");
  const waits = page.getByRole("region", { name: "Visits waits" });
  await expect(waits).toContainText("map.png");
  await expect(waits).toContainText("The blue door");
  expect(await hub.sent()).toEqual([]);
  await waits.getByRole("button", { name: "Send by WhatsApp" }).click();
  await expect.poll(async () => (await hub.call("ListSent")).messages?.[0]?.fileNames).toEqual(["map.png"]);
  await expect(waits).toContainText("Hello from the fake LLM");
});

test("the old picture never leaves in place of the new one", async ({ page, hub }) => {
  await addWorkflow(hub, "Sam Rivera");
  await page.setViewportSize(desktop);
  await openEditor(page);
  await button(page, "Send a picture").click();
  await choose(page, "Select a picture", map);
  await expect(button(page, "Select a different picture")).toBeVisible();
  await button(page, "Save").click();
  await expect.poll(() => stepsOf(hub)).toMatchObject([{ fileName: "map.png" }]);

  let release = () => {};
  const slow = new Promise<void>((done) => {
    release = done;
  });
  await page.route("**/files?*", async (r) => {
    await slow;
    await r.continue();
  });
  await choose(page, "Select a different picture", { ...map, name: "new.png" });
  await button(page, "Save").click();
  await expect(page.getByText("Select the file.")).toBeVisible();
  release();
  await expect(button(page, "Select a different picture")).toBeVisible();
  await button(page, "Save").click();
  await expect.poll(() => stepsOf(hub)).toMatchObject([{ fileName: "new.png" }]);
});

test("a save without a change does not stop a run that waits", async ({ page, hub }) => {
  await addWorkflow(hub, "Bob Chen", [{ kind: "STEP_KIND_WAIT", wait: "86400s" }]);
  await write(hub, "Bob Chen");
  const status = async () => (await hub.call("ListRuns")).runs?.[0]?.status;
  await expect.poll(status).toBe("RUN_STATUS_PAUSED");
  await page.setViewportSize(desktop);
  await openEditor(page);
  const saves: string[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/SaveWorkflow")) saves.push(r.url());
  });
  await button(page, "Save").click();
  await button(page, "AI: Write an answer").click();
  expect(saves).toEqual([]);
  expect(await status()).toBe("RUN_STATUS_PAUSED");
  await page.getByLabel("What it should do").fill("Say no");
  await button(page, "Save").click();
  await expect.poll(status).toBe("RUN_STATUS_STOPPED");
});

test("the clock of the user changes only the times that the hub wrote", async ({ page, hub }) => {
  const code = `"Tuesday, 10:30 AM, 13:45:10, ratio 16:10"`;
  await addWorkflow(hub, "Bob Chen", [{ kind: "STEP_KIND_CODE", text: code }]);
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, clock: "CLOCK_12" } });
  await write(hub, "Bob Chen");
  const run = await openRun(page);
  await expect(run).toContainText(/\d?\d:\d\d\s[ap]m by SMS/);
  await expect(run.getByText("Tuesday, 10:30 AM, 13:45:10, ratio 16:10", { exact: true })).toBeVisible();
  await button(page, "Back").click();
  await button(page, "Assistant").click();
  await expect(
    page.getByText(/^Bob Chen wrote at \d?\d:\d\d\s[ap]m and I have an answer ready/),
  ).toBeVisible();
});

test("the user records a voice message for a step on a phone", async ({ page, hub }) => {
  await addWorkflow(hub, "Sam Rivera");
  await page.setViewportSize(phone);
  await openEditor(page);
  await button(page, "Add a step").click();
  await expect(dialog(page)).toContainText("Message, draft, picture, video or voice");
  await dialog(page).getByRole("button", { name: "Send", exact: true }).click();
  await dialog(page).getByRole("button", { name: "Voice message" }).click();
  await button(page, "Record").click();
  await button(page, "Cancel the recording").click();
  await button(page, "Record").click();
  await expect(page.getByRole("group", { name: "Recording" })).toContainText("0:01");
  await button(page, "Stop the recording").click();
  await expect(button(page, "Record again")).toBeVisible();
  await button(page, "Close").click();
  await expect(button(page, "Voice message")).toContainText("voice.webm");
  await button(page, "Save").click();
  await expect.poll(() => stepsOf(hub)).toMatchObject([{ kind: "STEP_KIND_VOICE", fileName: "voice.webm" }]);
  await button(page, "Back").click();
  await write(hub, "Sam Rivera");
  const waits = page.getByRole("region", { name: "Visits waits" });
  await expect(waits).toContainText("Voice message");
  await expect(waits.getByRole("button", { name: "Edit" })).toHaveCount(0);
  await waits.getByRole("button", { name: "Do not send" }).click();
  await expect(waits).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

const call = { kind: "STEP_KIND_CALL", text: "The keys of the flat" };

test("a call starts only when the user presses its button", async ({ page, hub }) => {
  await addWorkflow(hub, "Bob Chen", [call]);
  await write(hub, "Bob Chen");
  await button(page, "Workflows").click();
  const waits = page.getByRole("region", { name: "Visits waits" });
  await expect(waits).toContainText("Visits wants to call Bob Chen");
  await expect(waits).toContainText("The keys of the flat");
  const calls = async () => (await hub.call("ListActiveCalls")).calls ?? [];
  expect(await calls()).toEqual([]);
  await waits.getByRole("button", { name: "Call by phone" }).click();
  await expect.poll(async () => (await calls()).length).toBe(1);
  await expect(waits).toContainText("Visits wants to answer Bob Chen");
  await button(page, "End call").click();
  await waits.getByRole("button", { name: "Do not send" }).click();

  await write(hub, "Bob Chen", "Hello?");
  await waits.getByRole("button", { name: "Do not call" }).click();
  await expect(waits).toHaveCount(0);
  expect(await calls()).toEqual([]);
  await button(page, "Run log").click();
  await expect(page.getByRole("button", { name: "Visits, You did not call" })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("a call by a different app opens this app", async ({ page, context, hub }) => {
  // Nothing goes to the internet.
  await context.route("https://slack.com/**", (r) => r.fulfill({ body: "Slack" }));
  await addWorkflow(hub, "Carol Diaz", [call]);
  await write(hub, "Carol Diaz");
  await button(page, "Workflows").click();
  const popup = context.waitForEvent("page");
  await page.getByRole("button", { name: /^Call by / }).click();
  expect((await popup).url()).toContain("https://slack.com/");
  await expect(page.getByRole("region", { name: "Visits waits" })).toContainText(
    "Visits wants to answer Carol Diaz",
  );
});

test("an agent and code work before the answer, and the log tells it in plain words", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub, "Bob Chen");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, clock: "CLOCK_12" } });
  await page.setViewportSize(desktop);
  await openEditor(page);
  await button(page, "Run code").click();
  await expect(page.getByText(/It has no web and no files, and it stops after 2 seconds/)).toBeVisible();
  await page.getByLabel("Code", { exact: true }).fill("message.length * 2");
  await button(page, "Run an agent").click();
  await page.getByLabel("The task").fill("Find a good time");
  await button(page, "Save").click();
  await expect.poll(async () => (await stepsOf(hub)).length).toBe(2);
  await button(page, "Back").click();
  await write(hub, "Bob Chen", "12345");
  await expect(page.getByRole("region", { name: "Visits waits" })).toBeVisible();
  const run = await openRun(page);
  await expect(run).toContainText("Ran the code");
  await expect(run).toContainText("10");
  await expect(run).toContainText("The agent did its task");
  // The user selected the clock with 12 hours, and each time in the log has it.
  const times = (await run.innerText()).match(/\d{1,2}:\d\d(\s?[ap]m)?/gi) ?? [];
  expect(times.length).toBeGreaterThan(1);
  for (const at of times) expect(at).toMatch(/[ap]m$/i);
  expect(await hub.sent()).toEqual([]);
});

test("the user asks the assistant about a picture", async ({ page, hub }) => {
  await addWorkflow(hub, "Bob Chen");
  await page.setViewportSize(phone);
  await button(page, "Assistant").click();
  await choose(page, "Add a picture", { ...map, name: "first.png" });
  await expect(page.getByRole("list", { name: "Files" })).toContainText("first.png");
  await button(page, "Remove first.png").click();
  await expect(page.getByRole("list", { name: "Files" })).toHaveCount(0);
  await choose(page, "Add a picture", map);
  await button(page, "Send to the assistant").click();
  const talk = page.getByRole("log", { name: "Conversation with the assistant" });
  await expect(talk.getByRole("article")).toHaveCount(2);
  await expect(talk.getByRole("article", { name: "You: Picture" }).locator("img").last()).toBeVisible();
  await expect(page.getByRole("list", { name: "Files" })).toHaveCount(0);
});
