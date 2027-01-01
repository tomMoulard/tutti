import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, test } from "./hub.ts";

// The conversation with the assistant: its ideas, the chats that it reads, the
// summary, and the messages to many chats.

const phone = { width: 390, height: 844 };

async function useAssistant(hub: Hub) {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
}

const open = (page: Page) => button(page, "Assistant").click();
const ask = async (page: Page, text: string) => {
  await page.getByLabel("Ask the assistant").fill(text);
  await page.getByLabel("Ask the assistant").press("Enter");
};
const talk = (page: Page) => page.getByRole("log", { name: "Conversation with the assistant" });
const batch = (page: Page) => page.getByRole("region", { name: "Messages to check" });
const press = (at: Locator, name: string | RegExp) =>
  at.getByRole("button", { name, exact: typeof name === "string" }).click();
const box = async (at: Locator) => {
  const b = await at.boundingBox();
  if (!b) throw new Error("it is not on the screen");
  return b;
};

test.beforeEach(async ({ hub }) => useAssistant(hub));

test("the summary has the unread chats, opens one, and drafts the answers", async ({ page, hub }, info) => {
  await open(page);
  const ideas = page.getByRole("group", { name: "Ideas" });
  await expect(ideas.getByRole("button")).toHaveText([
    "What did I miss?",
    "Draft replies to all unread messages",
    /^Tell \S+, \S+ and \S+ I am 15 minutes late$/,
  ]);
  await press(ideas, "What did I miss?");
  const summary = page.getByRole("region", { name: "Summary" });
  await expect(summary).toContainText(/\d+ chats have new messages/);
  await expect(summary).toContainText("Unread messages only. Hidden chats are not in here.");
  await expect(summary.getByRole("heading")).toHaveText([/new messages$/, "Waits for you", "Good to know"]);
  await page.screenshot({ path: info.outputPath("summary.png") });
  await summary.getByRole("link", { name: "Open the chat: Carol Diaz" }).click();
  await expect(page.getByRole("heading", { name: "Carol Diaz", exact: true })).toBeVisible();
  await open(page);
  await press(summary, /^Draft \d+ replies$/);
  await expect(batch(page).getByRole("status")).toHaveText(/^\d+ messages to check$/);
  await expect(batch(page).getByLabel("Message to Carol Diaz")).toHaveValue("Fake reply to Carol Diaz.");
  expect(await hub.sent()).toEqual([]);
});

test("the messages leave one by one, and a failed one waits for a retry", async ({ page, hub }, info) => {
  await hub.call("SetBehavior", { network: "sms", sendError: "your phone has no signal", notSent: true });
  await open(page);
  await ask(page, "Tell Bob, Emma and Carol I am late");
  await expect(batch(page)).toContainText("3 messages to check");
  await expect(batch(page)).toContainText("Separate messages. Each one goes to its own chat only.");
  const emma = batch(page).getByRole("checkbox", { name: "Send to Emma Rossi" });
  await emma.click();
  await expect(emma).not.toBeChecked();
  const text = batch(page).getByLabel("Message to Carol Diaz");
  await text.fill(" ");
  await expect(button(page, "Send 2 messages")).toBeDisabled();
  await text.fill("Ten minutes.");
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send 2 messages").click();
  await expect(batch(page).getByRole("status")).toHaveText("1 sent, 1 not sent");
  await expect(batch(page)).toContainText("Not sent, you said no");
  await expect(batch(page)).toContainText("Your phone has no signal.");
  expect(await hub.sent()).toEqual(["slack:Ten minutes."]);
  await page.screenshot({ path: info.outputPath("failed.png") });
  await hub.call("SetBehavior", { network: "sms" });
  await button(page, "Retry the message to Bob Chen").click();
  await expect(batch(page).getByRole("status")).toHaveText("2 sent");
  expect(await hub.sent()).toHaveLength(2);
});

test("a message shows the account that sends it, when a network has many", async ({ page, hub }) => {
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  const receive = (network: string, fromName: string) =>
    hub.call("Receive", {
      network,
      fromAddress: `${fromName.toLowerCase()}@garden.example`,
      fromName,
      body: "When do you arrive?",
    });
  await receive("email:me@northlight.example", "Priya");
  await receive("sms", "Jonas");
  await open(page);
  await ask(page, "Tell Priya and Jonas I am late");
  await expect(batch(page)).toContainText("Email, me@northlight.example");
  await expect(batch(page).getByText("SMS", { exact: true })).toBeVisible();
  await button(page, "Send 2 messages").click();
  await expect(batch(page)).toContainText("Sent, me@northlight.example");
});

test("the messages stay as drafts, or nothing leaves", async ({ page, hub }) => {
  await open(page);
  await ask(page, "Tell Bob and Carol I am late");
  const widths = { "Do not send": 116.2, "Keep as drafts": 133.4, "Send 2 messages": 156.4 };
  for (const [name, width] of Object.entries(widths))
    expect(Math.abs((await box(button(page, name))).width - width)).toBeLessThan(0.2);
  await button(page, "Keep as drafts").click();
  await expect(batch(page)).toContainText("2 drafts kept");
  await expect(batch(page)).toContainText("Each one waits in its chat. Nothing left Tutti.");
  await ask(page, "Tell Bob I am late");
  await button(page, "Do not send").click();
  await expect(batch(page).last()).toContainText("Nothing left Tutti.");
  await expect(batch(page).last()).toContainText("Not sent, you said no");
  expect(await hub.sent()).toEqual([]);
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue(/I am late/);
});

test("the user selects the chats that the assistant reads", async ({ page }, info) => {
  await open(page);
  await button(page, "All chats").click();
  const panel = page.getByRole("dialog", { name: "Chats the assistant reads" });
  const done = panel.getByRole("button", { name: "Done", exact: true });
  expect((await box(done)).width).toBeCloseTo(58.2, 1);
  // The letters of a small photo stay easy to read.
  await expect(panel.getByText("BC", { exact: true }).first()).toHaveCSS("font-size", "12px");
  await press(panel, "Choose none");
  await done.click();
  await expect(panel).toHaveCount(0);
  await ask(page, "Hello");
  await expect(talk(page)).toContainText("Choose at least one chat first.");
  await button(page, "0 chats").click();
  await panel.getByRole("checkbox", { name: "Bob Chen" }).click();
  await expect(button(page, "1 chat")).toHaveAttribute("aria-expanded", "true");
  await page.screenshot({ path: info.outputPath("chats.png") });
  await ask(page, "What did I miss?");
  await expect(page.getByRole("region", { name: "Summary" })).toContainText("1 chat has new messages");
  // Without a name, the panel opens, and the text comes back.
  await ask(page, "Tell them hello");
  await expect(talk(page)).toContainText("Who should get it? Choose the chats below, then ask me again.");
  await expect(panel).toBeVisible();
  await expect(page.getByLabel("Ask the assistant")).toHaveValue("Tell them hello");
  await press(panel, "Choose all");
  await expect(button(page, "All chats")).toBeVisible();
});

test("the bar has the sizes of the mockups, and its button waits for a text", async ({ page }) => {
  await page.setViewportSize(phone);
  await open(page);
  const text = page.getByPlaceholder("Ask, draft replies, or write to several people");
  const bar = await box(text.locator(".."));
  expect(bar.y + bar.height).toBeCloseTo(phone.height - 24, 0);
  expect(Math.abs(bar.height - 113.5)).toBeLessThan(1);
  const ideas = await box(page.getByRole("group", { name: "Ideas" }));
  expect(bar.y - ideas.y - ideas.height).toBeCloseTo(8, 0);
  const send = button(page, "Send to the assistant");
  await expect(send).toBeDisabled();
  await expect(send).toHaveCSS("background-color", "rgb(138, 140, 144)");
  await text.fill("Hello");
  await expect(send).toHaveCSS("background-color", "rgb(24, 25, 27)");
  await expect(button(page, "Add a picture")).toHaveAttribute("title", "Add a picture");
  // The header is as high as the one of a chat.
  const title = await box(page.getByRole("heading", { name: "Assistant", exact: true }));
  const second = await box(page.getByText("Reads your chats. Asks before it sends."));
  expect(second.y).toBeCloseTo(title.y + title.height, 0);
  expect(title.height).toBeCloseTo(24.65, 1);
  expect(second.height).toBeCloseTo(18.85, 1);
});

test("a message that waits is in the order of time, and the notice names its author", async ({
  page,
  hub,
}) => {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  const { models } = await hub.call("ListModels");
  await hub.call("SaveWorkflow", {
    workflow: {
      name: "Meetings",
      personId,
      network: "sms",
      instructions: "Say yes",
      minInterval: "3600s",
      maxInterval: "3600s",
      windowStartMinute: 0,
      windowEndMinute: 1440,
      timeZone: "UTC",
      enabled: true,
      plan: { trigger: "TRIGGER_KIND_MESSAGE", modelId: models[0].id },
    },
  });
  await open(page);
  await ask(page, "Before");
  await expect(talk(page).getByRole("article")).toHaveCount(2);
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Can we meet?" });
  const waits = page.getByRole("region", { name: "Meetings waits" });
  await expect(waits).toBeVisible();
  await expect(talk(page)).toContainText(/Bob Chen wrote at /);
  await expect(talk(page)).not.toContainText("by the workflow Meetings");
  const notice = talk(page).getByRole("article", { name: /^Assistant: Bob Chen wrote at/ });
  expect((await box(notice)).y).toBeLessThan((await box(waits)).y);
  await ask(page, "After");
  const after = talk(page).getByRole("article", { name: "You: After" });
  await expect(after).toBeVisible();
  expect((await box(waits)).y).toBeLessThan((await box(after)).y);
  expect((await box(waits)).y).toBeGreaterThan(
    (await box(talk(page).getByRole("article", { name: "You: Before" }))).y,
  );
});
