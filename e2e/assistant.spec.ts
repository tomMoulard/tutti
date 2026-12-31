import type { Locator, Page } from "@playwright/test";
import { button, expect, expectTarget, type Hub, openMerged, openSettings, sendWith, test } from "./hub.ts";

// The look of the assistant, the workflows, and the people of an email. Their
// behavior is in design.spec.ts, details.spec.ts, and mail.spec.ts.

/** A model, the permission to write, and a workflow that answers Bob. */
async function addWorkflow(hub: Hub) {
  const { model } = await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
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
      plan: { trigger: "TRIGGER_KIND_MESSAGE", modelId: model.id },
    },
  });
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Can we meet?" });
}

const box = async (at: Locator) => {
  const b = await at.boundingBox();
  if (!b) throw new Error("it is not on the screen");
  return { ...b, right: b.x + b.width, bottom: b.y + b.height };
};
/** True when the page shows all the letters. */
const whole = (at: Locator) => at.evaluate((e) => e.scrollWidth <= e.clientWidth);
const phone = { width: 390, height: 844 };
const desktop = { width: 1440, height: 900 };

test("a message that waits is a bubble at the right, and it grows with its text", async ({ page, hub }) => {
  await page.setViewportSize(desktop);
  await addWorkflow(hub);
  await button(page, "Workflows").click();
  await expect(page.getByText("When Bob Chen writes, say yes. Asks you first.")).toBeVisible();
  const card = page.getByRole("region", { name: "Meetings waits" });
  await expect(card).toContainText("To +33 6 00 00 00 03, waiting for you");
  await card.getByRole("button", { name: "Edit" }).click();
  const text = card.getByLabel("Proposed message");
  const bubble = text.locator("..");
  await expect(bubble).toHaveCSS("border-radius", "16px");
  await text.fill("Yes");
  const low = await box(bubble);
  // The icon of the network is between the bubble and the edge of the card.
  expect((await box(card)).right - low.right).toBeCloseTo(16 + 21 + 8, 0);
  await text.fill("Yes, on Tuesday at nine in the small room. ".repeat(6));
  const high = await box(bubble);
  expect(high.height).toBeGreaterThan(low.height * 2);
  expect(high.width).toBeLessThanOrEqual(560);
  expect(high.right).toBeCloseTo(low.right, 0);
  // A browser without "field-sizing" shows all the text too.
  await page.addStyleTag({ content: "textarea { field-sizing: fixed !important; }" });
  expect(await box(bubble)).toEqual(high);
  expect(await text.evaluate((e) => e.scrollHeight - e.clientHeight)).toBe(0);
  // The option of the corners changes this bubble too.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, corners: 4 } });
  await expect(bubble).toHaveCSS("border-radius", "4px");
});

test("the activity shows a message that waits with the name of its workflow, in the order of time", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub);
  const lines = page.getByRole("list", { name: "Activity" }).getByRole("listitem");
  await button(page, "Activity").first().click();
  const waits = lines.filter({ hasText: "An answer to Bob Chen waits for you" });
  await expect(waits).toContainText(/^AiAssistant.*Meetings/);
  await expect(waits.getByRole("button")).toHaveAccessibleName(
    "Assistant, Meetings, An answer to Bob Chen waits for you",
  );
  await expect(lines.first()).toContainText("waits for you");
  await hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000002", body: "Are you there?" });
  await expect(lines.filter({ hasText: "Are you there?" })).toBeVisible();
  await expect(lines.nth(1)).toContainText("An answer to Bob Chen waits for you");
  await waits.getByRole("button").click();
  await expect(page.getByRole("heading", { name: "Assistant", exact: true })).toBeVisible();
});

test("a phone shows the complete titles of the workflows and of a run", async ({ page, hub }) => {
  await page.setViewportSize(phone);
  await addWorkflow(hub);
  await button(page, "Workflows").click();
  expect(await whole(page.getByRole("heading", { name: "Workflows", exact: true }))).toBe(true);
  for (const name of ["Run log", "New workflow"]) {
    expect(await box(button(page, name))).toMatchObject({ width: 44, height: 44 });
  }
  await expect(page.getByRole("region", { name: "Meetings waits" })).toBeVisible();
  await button(page, "Run log").click();
  expect(await whole(page.getByText("Every step, and every message"))).toBe(true);
  expect(await box(button(page, "Stop all workflows"))).toMatchObject({ width: 44, height: 44 });
  await button(page, "Meetings, Waits for you").click();
  await expect(page.getByRole("heading", { name: "Meetings", exact: true })).toBeVisible();
  // The header tells it, and the step.
  await expect(page.getByText("Waits for you", { exact: true })).toHaveCount(2);
  // The message that started the run comes one time, before the steps.
  const run = page.getByRole("region", { name: "Run of Meetings" });
  await expect(run.getByText("Can we meet?")).toHaveCount(1);
  await expect(run).toContainText("From +33 6 00 00 00 03, ");
});

test("a run that failed tells its problem one time", async ({ page, hub }) => {
  await addWorkflow(hub);
  await button(page, "Workflows").click();
  await expect(page.getByRole("region", { name: "Meetings waits" })).toBeVisible();
  const { models } = await hub.call("ListModels");
  await hub.call("SaveModel", { model: { ...models[0], baseUrl: `${hub.url}/fake/nothing` } });
  await button(page, "Details of Meetings").click();
  await button(page, "Run now").click();
  await button(page, "Run log").click();
  const failed = page.getByRole("button", { name: "Meetings, Failed" });
  await failed.click();
  const problem = ((await failed.textContent()) ?? "").match(/Failed\. (.{12})/)?.[1] ?? "";
  expect(problem).not.toBe("");
  await expect(page.getByRole("region", { name: "Run of Meetings" }).getByText(problem)).toHaveCount(1);
});

test("the line down from a question says yes, and the selected question has an outline", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub);
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await button(page, "Build it myself").click();
  await button(page, "If, else").click();
  const question = button(page, "Question: If, else");
  const yes = page.getByText("yes", { exact: true });
  await expect(yes).toHaveCount(1);
  await expect(question.locator("> *")).toHaveCount(3);
  await button(page, "Read and find").click();
  await expect(question.locator("> *")).toHaveCount(2);
  await expect(yes).toHaveCount(1);
  const at = await box(yes);
  expect(at.y).toBeGreaterThan((await box(question)).bottom);
  expect(at.bottom).toBeLessThan((await box(button(page, "AI: Read and find"))).y);
});

test("the bar of the assistant is where the bar of a chat is", async ({ page, hub }) => {
  await addWorkflow(hub);
  for (const size of [phone, desktop]) {
    await page.setViewportSize(size);
    const place = async (label: string) => {
      const text = page.getByLabel(label, { exact: true });
      await expect(text).toBeVisible();
      const { x, bottom, width } = await box(text.locator(".."));
      return { x, bottom, width };
    };
    await page.getByRole("button", { name: /^Bob Chen/ }).click();
    const chat = await place("Message");
    if (size === phone) await button(page, "Back").click();
    await button(page, "Assistant").click();
    expect(await place("Ask the assistant")).toEqual(chat);
  }
});

test("all the levels of the assistant are on a phone, and none is cut", async ({ page, hub }) => {
  await addWorkflow(hub);
  await page.setViewportSize(phone);
  await openSettings(page, "Assistant");
  const email = page.getByRole("group", { name: "Assistant for Email" });
  await expect(email.getByRole("button")).toHaveText(["Do nothing", "Write a draft", "Send a reply"]);
  for (const part of await email.getByRole("button").locator("> *").all()) {
    expect(await whole(part)).toBe(true);
  }
  // They are in one row.
  await expect(async () => {
    const rows = await Promise.all(
      (await email.getByRole("button").all()).map(async (b) => (await box(b)).y),
    );
    expect(new Set(rows).size).toBe(1);
  }).toPass({ timeout: 5000 });
  // A large screen has two columns, and the levels come first.
  await page.setViewportSize(desktop);
  await expect(async () => {
    const levels = await box(page.getByRole("heading", { name: "When a message arrives" }));
    const asks = await box(page.getByRole("heading", { name: "It always asks you before it" }));
    expect(levels.y).toBe(asks.y);
    expect(levels.x).toBeLessThan(asks.x);
  }).toPass();
});

test("the question of an email is complete on a phone, and the panel stands above the bar", async ({
  page,
  hub,
}) => {
  const lines = (at: Page) => at.getByRole("button", { name: /Change people$/ });
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  await hub.call("Receive", {
    network: "email:me@northlight.example",
    fromAddress: "priya@northlight.example",
    fromName: "Priya Raman",
    subject: "Moving day",
    body: "The van comes at 8.",
    copy: [{ address: "camille@agence.example", name: "Camille Roy" }],
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, mailReply: "MAIL_REPLY_ASK" } });
  await page.setViewportSize(phone);
  await page.getByRole("button", { name: /Moving day/ }).click();
  await expect(button(page, "Reply to only Priya")).toBeVisible();
  expect(await whole(page.getByText("Who gets this?"))).toBe(true);
  await page.setViewportSize(desktop);
  await lines(page).click();
  const panel = await box(page.getByRole("dialog", { name: "Who gets this reply" }));
  const bar = await box(page.getByLabel("Message", { exact: true }).locator(".."));
  expect(panel.width).toBe(500);
  expect(panel.x).toBeCloseTo(bar.x, 0);
  expect(bar.y - panel.bottom).toBeCloseTo(8, 0);
});

test.describe("a draft that the assistant writes when a message arrives", () => {
  const text = (page: Page) => page.getByLabel("Message", { exact: true });
  const bob = (page: Page) => page.getByRole("button", { name: /^Bob Chen/ });
  const write = (hub: Hub, body: string) =>
    hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  const waits = async (hub: Hub) => ((await hub.call("ListWorkflows")).waiting ?? []).length;

  test.beforeEach(async ({ page, hub }) => {
    await hub.call("SaveModel", {
      model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    });
    await openSettings(page, "Chats and messages");
    await page.getByRole("switch", { name: "Write a draft when a message arrives" }).click();
    await expect
      .poll(async () => (await hub.call("GetSettings")).settings.assistant?.level)
      .toBe("ASSISTANT_LEVEL_ASK");
    await button(page, "Chats").click();
  });

  test("it waits in the chat, and the user sends it or removes it", async ({ page, hub }) => {
    await bob(page).click();
    await expect(text(page)).toHaveValue("");
    await write(hub, "Can we meet?");
    await expect(text(page)).toHaveValue(/^Hello from the fake LLM/);
    expect(await hub.sent()).toEqual([]);
    await button(page, "Clear the draft").click();
    await expect(text(page)).toHaveValue("");
    await expect.poll(() => waits(hub)).toBe(0);

    await write(hub, "At noon?");
    await expect(text(page)).toHaveValue(/^Hello from the fake LLM/);
    await text(page).press("Enter");
    await expect.poll(hub.sent).toHaveLength(1);
    await expect(text(page)).toHaveValue("");
    await expect.poll(() => waits(hub)).toBe(0);
  });

  test("it never replaces the text of the user, and leaves when it is not current", async ({ page, hub }) => {
    await bob(page).click();
    await text(page).fill("I write this myself");
    await write(hub, "Can we meet?");
    await expect.poll(() => waits(hub)).toBe(1);
    await expect(text(page)).toHaveValue("I write this myself");
    await text(page).fill("");

    // It is there when the user opens the chat again.
    await page.getByRole("button", { name: /^Emma Rossi/ }).click();
    await bob(page).click();
    await expect(text(page)).toHaveValue(/^Hello from the fake LLM/);
    const { waiting } = await hub.call("ListWorkflows");
    await hub.call("DismissRun", { runId: waiting[0].id });
    await expect(text(page)).toHaveValue("");
    expect(await hub.sent()).toEqual([]);
  });

  const askSam = (hub: Hub) =>
    hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000001", body: "Lunch?" });
  /** The page knows the draft when the chat list counts it. */
  const isKnown = (page: Page) => expect(button(page, "Assistant")).toHaveAccessibleDescription("1 new");

  test("it does not change the network that the user selected", async ({ page, hub }) => {
    await openMerged(page, "Sam Rivera");
    await sendWith(page, "SMS");
    await askSam(hub);
    await isKnown(page);
    await expect(text(page)).toHaveValue("");
    await expectTarget(page, "SMS");
  });

  test("it stays out of a field that has a file", async ({ page, hub }) => {
    const drop = async (type: string, at: Locator) => {
      const dataTransfer = await page.evaluateHandle(() => {
        const data = new DataTransfer();
        data.items.add(new File(["x"], "plan.txt", { type: "text/plain" }));
        return data;
      });
      const { x, y } = await box(at);
      await at.dispatchEvent(type, { dataTransfer, clientX: x + 20, clientY: y + 20 });
    };
    await bob(page).click();
    await drop("drop", text(page));
    await expect(page.getByText("plan.txt")).toBeVisible();
    await write(hub, "Can we meet?");
    await isKnown(page);
    await expect(text(page)).toHaveValue("");
    await button(page, "Remove plan.txt").click();

    // The page knows the chat and its draft before the file opens it.
    await page.getByRole("button", { name: /^Emma Rossi/ }).click();
    await bob(page).click();
    await expect(text(page)).toHaveValue(/^Hello from the fake LLM/);
    await page.getByRole("button", { name: /^Emma Rossi/ }).click();
    await expect(text(page)).toHaveValue("");
    await drop("dragover", bob(page));
    await drop("drop", bob(page));
    await expect(page.getByText("plan.txt")).toBeVisible();
    await expect(text(page)).toHaveValue("");
  });

  test("it ends when the user sends it on a different network", async ({ page, hub }) => {
    await openMerged(page, "Sam Rivera");
    await askSam(hub);
    await expect(text(page)).toHaveValue(/^Hello from the fake LLM/);
    await expectTarget(page, "WhatsApp");
    await sendWith(page, "SMS");
    await text(page).press("Enter");
    await expect.poll(hub.sent).toEqual([expect.stringMatching(/^sms:Hello from the fake LLM/)]);
    await expect.poll(() => waits(hub)).toBe(0);
    await page.getByRole("button", { name: /^Emma Rossi/ }).click();
    await page.getByRole("button", { name: /^Sam Rivera/ }).click();
    await expect(page.getByText("Lunch?").last()).toBeVisible();
    await expect(text(page)).toHaveValue("");
  });

  test("the user can remove it after a stop of the assistant", async ({ page, hub }) => {
    await write(hub, "Can we meet?");
    await expect.poll(() => waits(hub)).toBe(1);
    await openSettings(page, "Assistant");
    await button(page, "Stop the assistant").click();
    await button(page, "Chats").click();
    await bob(page).click();
    await expect(text(page)).toHaveValue(/^Hello from the fake LLM/);
    await expect(button(page, "Another draft")).toHaveCount(0);
    await button(page, "Clear the draft").click();
    await expect(text(page)).toHaveValue("");
    await expect.poll(() => waits(hub)).toBe(0);
  });
});

test("the buttons of the assistant work in each chat until the user stops it", async ({ page, hub }) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await button(page, "Draft a reply").click();
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue(/^Fake draft/);
  await button(page, "Assistant").click();
  await expect(page.getByText(/^The assistant answers from the chats/)).toBeVisible();

  await openSettings(page, "Assistant");
  await button(page, "Stop the assistant").click();
  await expect(page.getByText("You stopped the assistant")).toBeVisible();
  await button(page, "Chats and messages").click();
  await expect(page.getByRole("group", { name: "Archive quiet chats" })).toBeVisible();
  await expect(page.getByRole("switch", { name: "Write a draft when a message arrives" })).toHaveCount(0);
  await button(page, "Chats").click();
  await expect(button(page, "Attach")).toBeVisible();
  await expect(button(page, "Draft a reply")).toHaveCount(0);
  await button(page, "Chat options").click();
  await expect(page.getByRole("dialog", { name: "Chat options" })).toContainText(
    "You stopped the assistant.",
  );
});

test("an old level that only reads tells it", async ({ page, hub }) => {
  const { settings } = await hub.call("GetSettings");
  const networkRules = {
    whatsapp: { assistant: "ASSISTANT_LEVEL_DRAFT" },
    slack: { assistant: "ASSISTANT_LEVEL_OFF" },
  };
  await hub.call("UpdateSettings", { settings: { ...settings, networkRules } });
  await openSettings(page, "Assistant");
  const reads = "It still reads for your questions";
  const whatsapp = page.getByRole("group", { name: "Assistant for WhatsApp" });
  await expect(whatsapp).toContainText(reads);
  await expect(page.getByText(reads)).toHaveCount(1);
  await whatsapp.getByRole("button", { name: /Do nothing$/ }).click();
  await expect(page.getByText(reads)).toHaveCount(0);
});

test("a team has one choice: the assistant can read it by itself", async ({ page, hub }) => {
  await openSettings(page, "Assistant");
  await button(page, "Add a person or a team: Add a person or a team").click();
  await page.getByRole("menu").getByRole("button", { name: "Climbing", exact: true }).click();
  const reads = page.getByRole("switch", { name: "Assistant for Climbing: read it by itself" });
  await expect(reads).toHaveAttribute("aria-checked", "false");
  await reads.click();
  await expect(reads).toHaveAttribute("aria-checked", "true");
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Climbing(?! gear)/ }).click();
  await button(page, "Chat options").click();
  const same = page.getByRole("switch", { name: "The assistant can read it by itself" });
  await expect(same).toHaveAttribute("aria-checked", "true");
  await same.click();
  const level = async () => {
    const { chats } = await hub.call("ListChats");
    return chats.find((c: { title: string }) => c.title === "Climbing").options.assistant;
  };
  await expect.poll(level).toBe("ASSISTANT_LEVEL_OFF");
});
