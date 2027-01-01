import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, messages, plainKeyboard, test } from "./hub.ts";

// The pages of a workflow: a new one with the assistant, the list on a phone, what
// the LLM can read, a test with an old message, and a run that stops or continues.
const phone = { width: 390, height: 844 };
// A test gives an answer in place of the hub, and the service worker would go around it.
test.use({ serviceWorkers: "block" });
const bob = { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen" };

async function addModel(hub: Hub, url = "/fake/llm/v1") {
  const { models = [] } = await hub.call("ListModels");
  const { model } = await hub.call("SaveModel", {
    model: { id: models[0]?.id, name: "Fake", baseUrl: hub.url + url, model: "fake" },
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
  return model.id;
}

async function addWorkflow(hub: Hub, plan = {}) {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  const { workflow } = await hub.call("SaveWorkflow", {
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
      plan: { trigger: "TRIGGER_KIND_MESSAGE", ...plan },
    },
  });
  return workflow;
}

/** The large screen starts with the editor, and the assistant is one press away. */
async function askAssistant(page: Page) {
  await button(page, "New workflow").click();
  await button(page, "Tell the assistant").click();
}

const planOf = async (hub: Hub) => (await hub.call("ListWorkflows")).workflows[0].plan;

async function openEditor(page: Page) {
  await button(page, "Workflows").click();
  await button(page, "Details of Meetings").click();
  await button(page, "Edit").click();
}

test("the assistant writes a new workflow, asks what is missing, and saves nothing alone", async ({
  page,
  hub,
}) => {
  await addModel(hub);
  await page.setViewportSize(phone);
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await expect(page.getByText("The assistant helps you build it")).toBeVisible();
  const field = page.getByLabel("Ask the assistant", { exact: true });
  await field.fill("Say thank you");
  await field.press("Enter");
  await expect(page.getByText("Who is this workflow for?")).toBeVisible();
  await expect(page.getByText("Or start from an idea")).toHaveCount(0);
  await field.fill("When a courier writes, say to leave it at the door");
  await button(page, "Send to the assistant").click();

  const draft = page.getByRole("region", { name: "Workflow Answer couriers" });
  await expect(draft).toContainText("When a courier writes");
  await expect(draft).toContainText("By SMS");
  await expect(draft).toContainText("Ask you before it goes");
  await expect(draft).toContainText("Send on the network they used");
  await expect(page.getByText("Draft. Off until you turn it on.")).toBeVisible();
  await button(page, "Send on its own").click();
  await expect(draft).toContainText("It does not ask you");
  await button(page, "Ask me").click();
  await expect(draft).toContainText("You approve each message");
  expect((await hub.call("ListWorkflows")).workflows ?? []).toEqual([]);

  await draft.getByRole("button", { name: "Turn it on" }).click();
  await expect(page.getByRole("switch", { name: "Answer couriers is on" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
});

test("an idea starts a workflow, and its steps open in the editor", async ({ page, hub }) => {
  await addModel(hub);
  await button(page, "Workflows").click();
  await askAssistant(page);
  await button(page, "Answer couriers").click();
  await button(page, "Edit steps").click();
  await expect(button(page, "When: A courier writes")).toBeVisible();
  await expect(button(page, "Send: On the network they used")).toBeVisible();
  await expect(page.getByText("Off. Asks you first.")).toBeVisible();
  await button(page, "Turn it on").click();
  await expect(page.getByRole("switch", { name: "Answer couriers is on" })).toBeVisible();
});

test("a workflow from the page of a chat is a draft too, and the card tells where a no goes on", async ({
  page,
  hub,
}) => {
  await plainKeyboard(page);
  await addModel(hub);
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  const { workflow } = await hub.call("DraftWorkflow", {
    talk: [{ fromMe: true, body: "make a workflow for Bob Chen" }],
  });
  const asked: { enabled?: boolean }[] = [];
  await page.route("**/DraftWorkflow", async (route) => {
    asked.push(route.request().postDataJSON().workflow);
    const steps = [{ kind: "STEP_KIND_CONDITION", text: "Is there a date?", goOn: true }];
    await route.fulfill({
      json: { answer: "Done.", workflow: { ...workflow, network: "email", plan: { steps } } },
    });
  });
  await button(page, /^Bob Chen/).click();
  await expect(messages(page).getByRole("article").first()).toBeVisible();
  await page.keyboard.press("Alt+w");
  await askAssistant(page);
  await page.getByLabel("Ask the assistant", { exact: true }).fill("Say hello");
  await button(page, "Send to the assistant").click();
  const draft = page.getByRole("region", { name: "Workflow Fake workflow" });
  await expect(draft).toContainText("If no: go on");
  await expect(draft).toContainText("Send by email");
  expect(asked[0]?.enabled ?? false).toBe(false);
});

test("a text for the assistant comes back when the assistant does not answer", async ({ page, hub }) => {
  await addModel(hub, "/fake/nothing");
  await button(page, "Workflows").click();
  await askAssistant(page);
  const field = page.getByLabel("Ask the assistant", { exact: true });
  await field.fill("Answer the couriers");
  await button(page, "Send to the assistant").click();
  await expect(field).toHaveValue("Answer the couriers");
  await expect(page.getByText("Or start from an idea")).toBeVisible();
  await button(page, "Back").click();
  await expect(page.getByRole("region", { name: "Step", exact: true })).toBeVisible();
  await button(page, "Back").click();
  await expect(button(page, "New workflow")).toBeVisible();
});

test("a phone shows the steps as a list, and a sheet changes each one", async ({ page, hub }) => {
  await addModel(hub);
  await addWorkflow(hub, {
    steps: [
      { kind: "STEP_KIND_FIND", text: "Date and address" },
      {
        kind: "STEP_KIND_CONDITION",
        text: "Is there a date?",
        noSteps: [
          {
            kind: "STEP_KIND_REPEAT",
            text: "Is there a date?",
            times: 3,
            steps: [
              { kind: "STEP_KIND_MESSAGE", text: "Ask them for a date" },
              { kind: "STEP_KIND_WAIT", wait: "86400s" },
            ],
          },
        ],
      },
    ],
  });
  await page.setViewportSize(phone);
  await openEditor(page);
  await expect(button(page, "When Bob Chen writes")).toContainText("By SMS");
  await expect(button(page, "Wait for their answer")).toContainText("1 day");
  await expect(button(page, "Date and address")).toContainText("AI, Fake");
  await expect(page.getByRole("group", { name: "Then: Is there a date?" })).toContainText("Go on to step 4");
  await expect(button(page, "Save")).toHaveCount(0);

  await button(page, "Fewer times").click();
  await expect(page.getByText("2 times")).toBeVisible();
  await button(page, "Add a step to Then").click();
  await expect(dialog(page)).toContainText("Tools and people");
  await dialog(page).getByRole("button", { name: "Calendar" }).click();
  await expect(dialog(page)).toContainText("never the name of an event");
  await button(page, "Close").click();
  await expect(button(page, "Look at the calendar")).toContainText("Free and busy times");

  await button(page, "Add a step").click();
  await dialog(page).getByRole("button", { name: "Read and find" }).click();
  await button(page, "Close").click();
  await button(page, "Save").click();
  await expect(dialog(page)).toContainText("Complete this step.");
  await button(page, "Remove the step").click();
  await expect(dialog(page)).toHaveCount(0);

  await button(page, "Add a step").click();
  await dialog(page).getByRole("button", { name: "Send", exact: true }).click();
  await dialog(page).getByRole("button", { name: "Send a message" }).click();
  await expect(dialog(page)).toContainText("Where the text goes");
  await button(page, "Close").click();
  await button(page, "Save").click();
  await expect(button(page, "Save")).toHaveCount(0);
  const { steps } = await planOf(hub);
  expect(steps).toHaveLength(2);
  expect(steps[1].yesSteps).toEqual([{ kind: "STEP_KIND_CALENDAR" }]);
  expect(steps[1].noSteps[0].times).toBe(2);
});

test("the assistant changes a workflow from the editor of a phone", async ({ page, hub }) => {
  await addModel(hub);
  await addWorkflow(hub);
  await page.setViewportSize(phone);
  await openEditor(page);
  await button(page, "Tell the assistant").click();
  await expect(page.getByText("Your changes are not saved yet")).toBeVisible();
  await button(page, "Back").click();
  await button(page, "Tell the assistant").click();
  await page.getByLabel("Ask the assistant", { exact: true }).fill("make a workflow for Bob Chen");
  await button(page, "Send to the assistant").click();
  const draft = page.getByRole("region", { name: "Workflow Fake workflow" });
  await expect(draft).toContainText("The plan");
  await button(page, "Edit steps").click();
  await expect(button(page, "The plan")).toBeVisible();
  await button(page, "Tell the assistant").click();
  await draft.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("switch", { name: "Fake workflow is on" })).toBeVisible();
  expect((await hub.call("ListWorkflows")).workflows).toHaveLength(1);
});

test("the user selects what the LLM reads, and what happens after a failure", async ({ page, hub }) => {
  await addModel(hub);
  await addWorkflow(hub);
  await openEditor(page);
  await button(page, "AI: Write an answer").click();
  const flip = (name: string) => page.getByRole("switch", { name }).click();
  await flip("This message");
  await flip("Earlier messages");
  await button(page, "When: Bob Chen writes").click();
  await page.getByLabel("Only when the message is about").fill("a meeting");
  await button(page, "Save").click();
  await expect(page.getByText(/^Turn on "This message"/)).toBeVisible();
  await button(page, "When: Bob Chen writes about a meeting").click();
  await page.getByLabel("Only when the message is about").fill("");
  await button(page, "AI: Write an answer").click();
  await flip("Free and busy times");
  await flip("Other chats");
  await expect(page.getByText(/it always asks you before a message leaves/)).toBeVisible();
  await button(page, "Stop").click();
  await expect(page.getByText(/^After a failure, the run ends\./)).toBeVisible();
  await button(page, "Try again").click();
  await expect(page.getByText(/^After a failure, it tries 3 times/)).toBeVisible();
  await button(page, "Save").click();
  await expect
    .poll(() => planOf(hub))
    .toMatchObject({
      hideNewMessage: true,
      onlyNewMessage: true,
      readCalendar: true,
      readOtherChats: true,
      onFailure: "ON_FAILURE_TRY_AGAIN",
    });
  await button(page, "Back").click();
  await openEditor(page);
  await button(page, "AI: Write an answer").click();
  await expect(page.getByRole("switch", { name: "Other chats" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByRole("switch", { name: "This message" })).toHaveAttribute("aria-checked", "false");
});

test("a test with an old message shows each step, and sends nothing", async ({ page, hub }) => {
  await addModel(hub);
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  await addWorkflow(hub, { steps: [{ kind: "STEP_KIND_FIND", text: "The date" }] });
  await openEditor(page);
  await button(page, "Test with an old message").click();
  await button(page, "Test with: Can we meet?").click();
  const sheet = dialog(page);
  await expect(sheet).toContainText("From +33 6 00 00 00 03");
  await expect(sheet).toContainText("Found the date");
  await expect(sheet).toContainText("Goes to +33 6 00 00 00 03");
  await expect(sheet).toContainText("Hello from the fake LLM");
  await expect(sheet).toContainText("Not sent to +33 6 00 00 00 03");
  await button(page, "Select a different message").click();
  await expect(button(page, "Test with: Can we meet?")).toBeVisible();
  expect(await hub.sent()).toEqual([]);
  expect((await hub.call("ListRuns")).runs ?? []).toEqual([]);
});

test("a message that waits shows its address, and the run stops from the log", async ({ page, hub }) => {
  await addModel(hub);
  await addWorkflow(hub);
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  await page.setViewportSize(phone);
  await button(page, "Workflows").click();
  const waits = page.getByRole("region", { name: "Meetings waits" });
  await expect(waits).toContainText("Meetings wants to answer Bob Chen");
  await expect(waits).toContainText("To +33 6 00 00 00 03, waiting for you");
  await button(page, "Run log").click();
  const run = page.getByRole("region", { name: "Run of Meetings" });
  await expect(run).toContainText("Goes to +33 6 00 00 00 03");
  await expect(run).toContainText(/Since \d+:\d\d/);
  await button(page, "Stop this run").click();
  await expect(run).toContainText("You stopped it");
  await expect(button(page, "Stop this run")).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

test("a run that waits for an answer stops, and a failed one continues", async ({ page, hub }) => {
  await addModel(hub);
  const workflow = await addWorkflow(hub, { steps: [{ kind: "STEP_KIND_WAIT", wait: "86400s" }] });
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  await button(page, "Workflows").click();
  await button(page, "Run log").click();
  await button(page, "Meetings, Waits for an answer").click();
  const run = page.getByRole("region", { name: "Run of Meetings" });
  await run.getByRole("button", { name: "Stop this run" }).click();
  await expect(run).toContainText("You stopped it");

  await addModel(hub, "/fake/nothing");
  await hub.call("SaveWorkflow", { workflow: { ...workflow, plan: { trigger: "TRIGGER_KIND_MESSAGE" } } });
  await hub.call("Receive", { ...bob, body: "Are you there?" });
  await button(page, "Meetings, Failed").click();
  await addModel(hub);
  await run.getByRole("button", { name: "Try again" }).click();
  await expect(run).toContainText("Meetings wants to answer Bob Chen");
  expect(await hub.sent()).toEqual([]);
});
