import type { Page } from "@playwright/test";
import { button, expect, type Hub, messages, test } from "./hub.ts";

const bob = { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen" };

const press = async (page: Page, name: string) => {
  await button(page, name).click();
  await expect(button(page, name)).toHaveAttribute("aria-pressed", "true");
};

async function useAssistant(hub: Hub) {
  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
}

async function newWorkflow(page: Page, name: string, chat: string) {
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await button(page, "Build it myself").click();
  await page.getByLabel("Name", { exact: true }).fill(name);
  await button(page, "Chat: Select a chat").click();
  await page.getByRole("menu").getByRole("button", { name: chat, exact: true }).click();
}

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

test.describe("workflows between 08:00 and 20:00", () => {
  // In this time zone it is about noon, so the test also works in the evening.
  const hours = 12 - new Date().getUTCHours();
  test.use({ timezoneId: `Etc/GMT${hours > 0 ? "-" : "+"}${Math.abs(hours)}` });

  test("a kind of person starts a workflow, which asks again until there is an answer", async ({
    page,
    hub,
  }) => {
    await useAssistant(hub);
    await newWorkflow(page, "Agents", "Many chats");
    // A workflow for many chats writes only to the user.
    await expect(button(page, "Send a message")).toBeDisabled();
    await expect(button(page, "Send: Write only to me")).toBeVisible();
    await button(page, "Message arrives").click();
    await button(page, "Save").click();
    await expect(page.getByText("Select a network.")).toBeVisible();
    await press(page, "Start by SMS");
    await expect(page.getByText("Tell who writes, or what the message is about.")).toBeVisible();
    await page.getByLabel("What kind of person").fill("an estate agent");

    await button(page, "If, else").click();
    await page.getByLabel("Question", { exact: true }).fill("Is it impossible?");
    await button(page, "Add a step to Then").click();
    await button(page, "Read and find").click();
    await page.getByLabel("What to find").fill("The address");
    await button(page, "Add a step to Else").click();
    await button(page, "Repeat").click();
    await page.getByLabel("Repeat until").fill("Is this impossible date there?");
    await press(page, "Go on");
    await expect(page.getByText("At most", { exact: true })).toBeVisible();
    await button(page, "Fewer times").click();
    await button(page, "Fewer times").click();
    await expect(button(page, "Fewer times")).toBeDisabled();
    await button(page, "More times").click();
    await button(page, "Fewer times").click();
    await button(page, "Add a step to Repeat").click();
    await page.getByRole("group", { name: "Steps" }).getByRole("button", { name: "Write a message" }).click();
    await page.getByLabel("What to write").fill("Ask for a date");
    await expect(
      page.getByText("A repeat that writes a message must also wait for the answer."),
    ).toBeVisible();
    await button(page, "Wait for an answer").click();
    await page.getByLabel("Hours to wait").fill("0");
    await expect(page.getByText("Enter the time to wait.")).toBeVisible();
    await page.getByLabel("Hours to wait").fill("24");
    await expect(button(page, "Logic: Wait for their answer, 1 day")).toBeVisible();
    await button(page, "AI: Write an answer").click();
    await page.getByLabel("What it should do").fill("Say when I am free");
    await expect(button(page, "Send: On the network they used")).toBeVisible();
    await button(page, "Save").click();
    await expect(card(page, "Agents")).toContainText(
      "When an estate agent writes, say when I am free. Asks you first.",
    );
    await button(page, "Details of Agents").click();
    await expect(card(page, "Agents").getByRole("button", { name: "Run now" })).toHaveCount(0);

    await hub.call("Receive", { ...bob, body: "The flat is free." });
    const waits = page.getByRole("region", { name: "Agents waits" });
    await expect(waits).toContainText("Agents wants to answer Bob Chen");
    await waits.getByRole("button", { name: "Edit" }).click();
    await waits.getByLabel("Proposed message").fill("Which day?");
    await waits.getByRole("button", { name: "Send by SMS" }).click();
    await expect.poll(hub.sent).toEqual(["sms:Which day?"]);
    await expect(card(page, "Agents")).toContainText("Waits for an answer");
    await hub.call("Receive", { ...bob, body: "On Tuesday." });
    await expect(waits).toContainText("Agents wants to answer Bob Chen");
    await waits.getByRole("button", { name: "Edit" }).click();
    await waits.getByLabel("Proposed message").fill("I am free");
    await waits.getByRole("button", { name: "Send by SMS" }).click();
    await expect.poll(hub.sent).toEqual(["sms:Which day?", "sms:I am free"]);
    await expect(card(page, "Agents")).toContainText("Done, sent 2 by SMS");
    await button(page, "Run log").click();
    const run = page.getByRole("region", { name: "Run of Agents" });
    await expect(run).toContainText("They answered");
    await expect(run).toContainText("Done, sent 2 by SMS");

    // A run that ends without its last message still tells what it sent.
    await hub.call("Receive", { ...bob, body: "The second flat is free." });
    await expect(run).toContainText("waiting for you");
    await run.getByRole("button", { name: "Send by SMS" }).click();
    await expect(run).toContainText("Waits for an answer");
    await hub.call("Receive", { ...bob, body: "On Friday." });
    await expect(run).toContainText("waiting for you");
    await run.getByRole("button", { name: "Do not send" }).click();
    await expect(run).toContainText("You refused the last message, sent 1 by SMS");
  });
});

test("a workflow at a set time writes only to the user", async ({ page, hub }) => {
  await useAssistant(hub);
  await newWorkflow(page, "Morning", "Many chats");
  await button(page, "At a set time").click();
  await page.getByLabel("Time", { exact: true }).fill("25:00");
  await button(page, "AI: Write a message").click();
  await page.getByLabel("What it should do").fill("Tell me who waits");
  await button(page, "Save").click();
  await expect(page.getByText("Enter the time and the day.")).toBeVisible();
  await page.getByLabel("Time", { exact: true }).fill("08:00");
  await expect(button(page, "When: Every weekday at 08:00")).toBeVisible();
  await button(page, "Monday").click();
  await expect(button(page, "When: Every Tuesday, Wednesday, Thursday, Friday at 08:00")).toBeVisible();
  await press(page, "Monday");
  await press(page, "Each year");
  await page.getByLabel("Day", { exact: true }).fill("31");
  await button(page, "Month: January").click();
  await page
    .getByRole("menu", { name: "Month" })
    .getByRole("button", { name: "February", exact: true })
    .click();
  await expect(page.getByText("Enter the time and the day.")).toBeVisible();
  await page.getByLabel("Day", { exact: true }).fill("28");
  await expect(button(page, "When: Each year on 28 February at 08:00")).toBeVisible();
  await button(page, "Save").click();
  const morning = card(page, "Morning");
  await expect(morning).toContainText(
    "Each year on 28 February at 08:00, tell me who waits. Writes only to you.",
  );

  await button(page, "Details of Morning").click();
  await expect(morning).toContainText("Next run:");
  await morning.getByRole("button", { name: "Edit" }).click();
  await expect(page.getByLabel("Day", { exact: true })).toHaveValue("28");
  await button(page, "Back").click();
  await button(page, "Details of Morning").click();
  await morning.getByRole("button", { name: "Run now" }).click();
  await expect(morning).toContainText("Done, wrote to you");
  await button(page, "Assistant").click();
  await expect(page.getByText(/Hello from the fake LLM, I read \d+ messages/)).toBeVisible();
  await expect(page.getByText(/by the workflow Morning/)).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("a workflow puts a draft in the message field", async ({ page, hub }) => {
  await useAssistant(hub);
  await newWorkflow(page, "Drafts", "Bob Chen");
  await button(page, "Save a draft").click();
  await expect(page.getByText(/It leaves only when you send it/)).toBeVisible();
  await expect(button(page, "Ask me")).toBeDisabled();
  await button(page, "AI: Write a message").click();
  await page.getByLabel("What it should do").fill("Say hello");
  await button(page, "Save").click();
  await expect(card(page, "Drafts")).toContainText("Drafts only.");
  await button(page, "Details of Drafts").click();
  await card(page, "Drafts").getByRole("button", { name: "Run now" }).click();
  await expect(card(page, "Drafts")).toContainText("Done, wrote 1 draft");
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  const field = page.getByLabel("Message", { exact: true });
  await expect(field).toHaveValue(/Hello from the fake LLM/);
  expect(await hub.sent()).toEqual([]);
  // The hub gives the draft one time.
  expect((await hub.call("ListWorkflows")).drafts ?? []).toEqual([]);
  await field.press("Enter");
  await expect.poll(async () => (await hub.sent()).length).toBe(1);
  await expect(messages(page)).toContainText("Hello from the fake LLM");
  await expect(field).toHaveValue("");
});

/** A workflow writes a draft for Bob, and no message field has it yet. */
async function writeDraft(page: Page, hub: Hub) {
  await useAssistant(hub);
  await newWorkflow(page, "Drafts", "Bob Chen");
  await button(page, "Save a draft").click();
  await button(page, "AI: Write a message").click();
  await page.getByLabel("What it should do").fill("Say hello");
  await button(page, "Save").click();
  await button(page, "Details of Drafts").click();
  await card(page, "Drafts").getByRole("button", { name: "Run now" }).click();
  await expect(card(page, "Drafts")).toContainText("Done, wrote 1 draft");
}

test("a draft of a workflow waits while the user writes a different text", async ({ page, hub }) => {
  await writeDraft(page, hub);
  // The answer of the hub is slow, so the user is faster.
  let answer = () => {};
  const slow = new Promise<void>((done) => {
    answer = done;
  });
  let asked = false;
  await page.route("**/TakeDraft", async (route) => {
    const response = await route.fetch();
    asked = true;
    await slow;
    await route.fulfill({ response });
  });
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  const field = page.getByLabel("Message", { exact: true });
  await expect.poll(() => asked).toBe(true);
  await field.fill("H");
  const arrives = page.waitForResponse("**/TakeDraft");
  answer();
  await arrives;
  await expect(field).toHaveValue("H");
  await field.fill("");
  await expect(field).toHaveValue(/^Hello from the fake LLM/);
  await field.press("Enter");
  await expect.poll(async () => (await hub.sent()).length).toBe(1);
  await expect(field).toHaveValue("");
});

test("a draft of a workflow waits until the one of the assistant leaves the field", async ({ page, hub }) => {
  await writeDraft(page, hub);
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_ASK" } },
  });
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  await expect(button(page, "Assistant")).toContainText("message waits for your approval");
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  const field = page.getByLabel("Message", { exact: true });
  const one = /^Hello from the fake LLM[^\n]*$/;
  await expect(field).toHaveValue(one);
  expect((await hub.call("ListWorkflows")).drafts).toHaveLength(1);
  await button(page, "Remove the draft").click();
  await expect(field).toHaveValue(one);
  expect((await hub.call("ListWorkflows")).drafts ?? []).toEqual([]);
  expect(await hub.sent()).toEqual([]);
});

test("steps move between the branches", async ({ page, hub }) => {
  await useAssistant(hub);
  await newWorkflow(page, "Moves", "Bob Chen");
  await button(page, "If, else").click();
  await page.getByLabel("Question", { exact: true }).fill("Is it far?");
  await expect(page.getByLabel("If no, what to write")).toBeVisible();
  await press(page, "Go on");
  await expect(page.getByText("Go on", { exact: true })).toHaveCount(2);
  await button(page, "Add a step to Then").click();
  await button(page, "Calendar").click();
  const then = page.getByRole("group", { name: "Then: Is it far?" });
  await expect(then.getByRole("button", { name: "Tool: Look at the calendar" })).toBeVisible();
  await expect(button(page, "Move the step up")).toBeDisabled();
  await button(page, "Read and find").click();
  await page.getByLabel("What to find").fill("The road");
  await button(page, "Move the step up").click();
  await expect(then.getByRole("button").first()).toHaveAccessibleName("AI: The road");
  await button(page, "Add a step to Else").click();
  await button(page, "If, else").click();
  await page.getByLabel("Question", { exact: true }).fill("Is it late?");
  await button(page, "Remove the step").click();
  await button(page, "Question: Is it far?").click();
  await button(page, "Remove the step").click();
  await expect(button(page, "AI: The road")).toHaveCount(0);
});
