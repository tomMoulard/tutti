import type { Locator, Page } from "@playwright/test";
import { button, dialog, expect, type Hub, type Json, test } from "./hub.ts";

// A test gives an answer in place of the hub, and the service worker would go around it.
test.use({ serviceWorkers: "block" });
// The places and the sizes come from the mockups.
const phone = { width: 390, height: 844 };
const desktop = { width: 1440, height: 900 };
const bob = { network: "sms", fromAddress: "+33600000003", fromName: "Bob Chen" };

const find = { kind: "STEP_KIND_FIND", text: "Date and address" };
const ask = { kind: "STEP_KIND_MESSAGE", text: "Ask them for a date" };
const wait = { kind: "STEP_KIND_WAIT", wait: "86400s" };
const calendar = { kind: "STEP_KIND_CALENDAR" };
const repeat = { kind: "STEP_KIND_REPEAT", text: "Is there a date?", times: 3, steps: [ask, wait] };
const question = (more: Json = {}) => ({ kind: "STEP_KIND_CONDITION", text: "Is there a date?", ...more });

async function addWorkflow(hub: Hub, steps: Json[] = []) {
  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
  const { chats } = await hub.call("ListChats");
  await hub.call("SaveWorkflow", {
    workflow: {
      name: "Meetings",
      personId: chats.find((c: Json) => c.title === "Bob Chen").personId,
      network: "sms",
      instructions: "Say yes",
      minInterval: "3600s",
      maxInterval: "3600s",
      windowStartMinute: 0,
      windowEndMinute: 1440,
      timeZone: "UTC",
      enabled: true,
      plan: { trigger: "TRIGGER_KIND_MESSAGE", steps },
    },
  });
}

async function openEditor(page: Page) {
  await button(page, "Workflows").click();
  await button(page, "Details of Meetings").click();
  await button(page, "Edit").click();
}

const box = async (at: Locator) => {
  const b = await at.boundingBox();
  if (!b) throw new Error("it is not on the screen");
  return { ...b, right: b.x + b.width, bottom: b.y + b.height };
};
type Box = Awaited<ReturnType<typeof box>>;
/** The page is ready when the button of the run log is an icon. */
async function turnToPhone(page: Page) {
  await page.setViewportSize(phone);
  await expect(page.getByText("Run log", { exact: true })).toHaveCount(0);
}
/** From the top of one thing to the top of the next one. */
const down = async (from: Locator, to: Locator) => (await box(to)).y - (await box(from)).y;
const color = (at: Locator) => at.evaluate((e) => getComputedStyle(e).backgroundColor);

test("a large screen starts a workflow in the editor, and a phone with the ideas", async ({ page, hub }) => {
  await addWorkflow(hub);
  await page.setViewportSize(desktop);
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await expect(page.getByRole("region", { name: "Step", exact: true })).toBeVisible();
  await expect(page.getByText("Off. Asks you first.")).toBeVisible();
  await button(page, "Back").click();

  await turnToPhone(page);
  await button(page, "New workflow").click();
  const ideas = page.getByText("Or start from an idea");
  const said = page.getByRole("log", { name: "Conversation about the workflow" });
  expect((await box(ideas)).y - (await box(said)).bottom).toBeCloseTo(20, 0);
  const idea = button(page, "Answer couriers");
  await idea.hover();
  await expect.poll(() => color(idea)).toBe("rgb(237, 237, 234)");
  await idea.click();
  const draft = page.getByRole("region", { name: "Workflow Answer couriers" });
  await expect(draft.getByText("1", { exact: true })).toHaveCSS("color", "rgb(85, 87, 91)");
  await expect(draft.getByText("1", { exact: true })).toHaveCSS("font-family", /_medium/);
  // The way back goes to the ideas, and then to the workflows.
  await button(page, "Back").click();
  await expect(draft).toHaveCount(0);
  await expect(ideas).toBeVisible();
  await button(page, "Back").click();
  await expect(page.getByRole("heading", { name: "Workflows", exact: true })).toBeVisible();
});

test("the send bar of a new workflow has a menu with the models", async ({ page, hub }) => {
  await addWorkflow(hub);
  await hub.call("SaveModel", {
    model: { name: "Second", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  await page.setViewportSize(phone);
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  const assistant = button(page, "Ask the assistant. Change the model");
  await expect(assistant).toHaveAttribute("aria-haspopup", "menu");
  expect((await box(assistant)).height).toBeGreaterThanOrEqual(44);
  const models = async () => (await hub.call("ListModels")).models as Json[];
  const other = (await models()).find((m) => !m.inUse);
  await assistant.click();
  const menu = page.getByRole("menu", { name: "Model" });
  await expect(menu).toContainText("The model for this conversation");
  await menu.getByRole("button", { name: other?.name, exact: true }).click();
  await expect(menu).toHaveCount(0);
  // The draft goes to this model, also after the way back to the ideas. All the rest of Tutti keeps its own.
  for (const _ of ["first", "again"]) {
    const asked = page.waitForRequest("**/DraftWorkflow");
    await button(page, "Answer couriers").click();
    expect((await asked).postDataJSON().modelId).toBe(other?.id);
    await expect(page.getByRole("region", { name: "Workflow Answer couriers" })).toBeVisible();
    await button(page, "Back").click();
  }
  expect((await models()).find((m) => m.inUse)?.id).not.toBe(other?.id);
});

test("a phone opens the newest run, with the other ones below it", async ({ page, hub }) => {
  await addWorkflow(hub);
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  const waiting = async () =>
    ((await hub.call("ListRuns")).runs ?? []).filter((r: Json) => r.status === "RUN_STATUS_WAITING").length;
  await expect.poll(waiting).toBe(1);
  await hub.call("Receive", { ...bob, body: "Are you there?" });
  await expect.poll(async () => (await hub.call("ListRuns")).runs.length).toBe(2);
  await page.setViewportSize(phone);
  await button(page, "Workflows").click();
  await button(page, "Run log").click();
  await expect(page.getByRole("heading", { name: "Meetings", exact: true })).toBeVisible();
  const run = page.getByRole("region", { name: "Run of Meetings" });
  await expect(run).toContainText("Are you there?");
  const runs = page.getByRole("list", { name: "Runs" }).getByRole("button");
  await expect(runs).toHaveCount(2);
  await runs.last().click();
  await expect(run).toContainText("Can we meet?");
  await button(page, "Stop all workflows").click();
  await button(page, "Back").click();
  await expect(page.getByRole("switch", { name: "Meetings is on" })).toHaveAttribute("aria-checked", "false");
});

test("a phone adds the usual steps from one sheet, and the rare ones from a second one", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub, [find]);
  await page.setViewportSize(phone);
  await openEditor(page);
  const add = button(page, "Add a step");
  expect((await box(add)).width).toBeCloseTo(137, 0);
  await add.click();
  const rows = dialog(page).getByRole("button").filter({ hasText: /\w/ });
  await expect(rows).toHaveText([
    /^If, else/,
    /^Repeat/,
    /^Read and find/,
    /^Write a message/,
    /^Run an agent/,
    /^Calendar/,
    /^Ask me/,
    /^Send/,
  ]);
  // The sheet moves when it opens.
  await expect.poll(async () => (await box(rows.nth(1))).y - (await box(rows.nth(0))).y).toBeCloseTo(60, 0);
  await button(page, "More steps").click();
  await expect(rows).toHaveText([/^Wait for an answer/, /^Web request/, /^Run code/, /^Start a call/]);
  await button(page, "Wait for an answer").click();
  await button(page, "Close").click();
  await expect(button(page, "Wait for their answer")).toBeVisible();
});

test("a repeat on a phone has the places of the mockup, and its options add a step to it", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub, [find, question({ noSteps: [repeat] })]);
  await page.setViewportSize(phone);
  await openEditor(page);
  await expect(button(page, "Add a step to Repeat")).toHaveCount(0);
  const addHere = button(page, "Add a step to Then");
  expect((await box(addHere.locator("svg"))).x).toBeCloseTo(66, 0);
  expect((await box(addHere.getByText("Add here"))).x).toBeCloseTo(92, 0);
  const [then, other] = ["Then", "Else"].map((name) => page.getByText(name, { exact: true })) as [
    Locator,
    Locator,
  ];
  expect((await box(other)).y - (await box(then)).y).toBeCloseTo(135, 0);
  const title = button(page, "Repeat until there is a date");
  expect((await box(title.locator("svg"))).x).toBeCloseTo(71, 0);
  expect((await box(title.getByText(/^Repeat until/))).x).toBeCloseTo(99, 0);
  expect((await box(page.getByText("At most", { exact: true }))).x).toBeCloseTo(71, 0);
  const card = button(page, "Ask them for a date").locator("../..");
  expect((await box(card)).height).toBeCloseTo(111, 0);
  const [asks, waits] = ["Ask them for a date", "Wait for their answer"].map((text) =>
    page.getByText(text, { exact: true }),
  ) as [Locator, Locator];
  expect(await down(asks, waits)).toBeCloseTo(55, 0);
  expect((await box(title.locator(".."))).height).toBeCloseTo(225, 0);
  const more = await box(button(page, "More times"));
  const list = await box(button(page, "When Bob Chen writes").locator("../.."));
  expect((await box(button(page, "Add a step"))).y - list.bottom).toBeCloseTo(16, 0);
  await button(page, "Fewer times").click();
  await button(page, "Fewer times").click();
  await expect(page.getByText("1 time", { exact: true })).toBeVisible();
  expect(await box(button(page, "More times"))).toEqual(more);

  await title.click();
  await button(page, "Add a step to Repeat").click();
  await dialog(page).getByRole("button", { name: "Calendar" }).click();
  await button(page, "Close").click();
  await button(page, "Save").click();
  await expect
    .poll(async () => (await hub.call("ListWorkflows")).workflows[0].plan.steps[1].noSteps[0].steps.length)
    .toBe(3);
});

test("the drawing of a question has the lines and the boxes of the mockup", async ({ page, hub }) => {
  await addWorkflow(hub, [find, question({ otherwise: "Ask for a date" })]);
  await page.setViewportSize(desktop);
  await openEditor(page);
  const diamond = await box(button(page, "Question: Is there a date?"));
  const next = await box(button(page, "AI: Write an answer"));
  expect(next.y - diamond.bottom).toBeCloseTo(54, 0);
  const no = await box(page.getByRole("group", { name: "Else: Is there a date?" }).locator("> :first-child"));
  expect(no.x - diamond.right).toBeCloseTo(40, 0);
  expect(no.width).toBe(240);
  expect((await box(button(page, "AI: Date and address"))).width).toBe(260);

  const palette = page.getByRole("group", { name: "Steps" }).getByRole("button");
  await expect(palette).toHaveCount(18);
  // The lines on the way to the question are longer than the ones after it.
  const found = button(page, "AI: Date and address");
  expect(await down(button(page, /^When: /), found)).toBe(66 + 48);
  expect(diamond.y - (await box(found)).bottom).toBe(48);
  expect(await down(button(page, "AI: Write an answer"), button(page, /^You: /))).toBe(66 + 46);
});

test("the options of a large screen have the sizes and the colors of the mockup", async ({ page, hub }) => {
  await addWorkflow(hub);
  await page.setViewportSize(desktop);
  await openEditor(page);
  const arrow = await box(button(page, "Back").locator("svg"));
  expect(arrow.x).toBeCloseTo(28, 0);
  expect((await box(page.getByRole("heading", { name: "Meetings", exact: true }))).x).toBeCloseTo(70, 0);
  await button(page, "AI: Write an answer").click();
  const instructions = page.getByLabel("What it should do");
  await expect(instructions).toHaveCSS("resize", "vertical");
  const stop = button(page, "Stop");
  const rows = ["This message", "Earlier messages", "Free and busy times", "Other chats"].map((name) =>
    page.getByRole("group", { name, exact: true }),
  ) as [Locator, Locator, Locator, Locator];
  const heights = await Promise.all(rows.map(async (row) => (await box(row)).height));
  expect(heights).toEqual([60, 61, 61, 61]);
  // The page has one model, so its choice is a list and not the buttons of the mockup.
  const failure = page.getByText("If it fails", { exact: true });
  expect((await box(failure)).y - (await box(rows[3])).bottom).toBeCloseTo(1 + 18, 0);
  expect((await box(stop.locator(".."))).y - (await box(failure)).bottom).toBeCloseTo(10, 0);
  expect((await box(stop)).height).toBe(40);
  expect((await box(stop.locator(".."))).height).toBe(46);
  const off = page.getByRole("switch", { name: "Free and busy times" });
  await expect.poll(() => color(off)).toBe("rgb(133, 135, 139)");

  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, theme: "THEME_DARK" } });
  // The color of the page in the dark theme.
  const surface = "rgb(28, 29, 32)";
  await expect.poll(() => color(button(page, "Ask me").last())).toBe(surface);
  await expect.poll(() => color(off.locator("> *"))).toBe(surface);
  expect(await color(instructions.locator(".."))).toBe("rgb(59, 59, 59)");
});

test("a change of a workflow is lost only after a question", async ({ page, hub }) => {
  await addWorkflow(hub);
  await page.setViewportSize(desktop);
  await openEditor(page);
  await page.getByLabel("Name", { exact: true }).fill("Visits");
  await button(page, "Back").click();
  await expect(dialog(page)).toContainText("The changes in this workflow are not saved.");
  await button(page, "Stay").click();
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue("Visits");
  await button(page, "Back").click();
  await button(page, "Leave").click();
  await expect(page.getByRole("switch", { name: "Meetings is on" })).toBeVisible();
  // Without a change, the editor closes at once.
  await openEditor(page);
  await button(page, "Back").click();
  await expect(page.getByRole("switch", { name: "Meetings is on" })).toBeVisible();
});

test("the changes of the assistant are lost only after a question", async ({ page, hub }) => {
  await addWorkflow(hub);
  const { workflows } = await hub.call("ListWorkflows");
  await page.route("**/DraftWorkflow", (route) =>
    route.fulfill({ json: { answer: "Done.", workflow: { ...workflows[0], name: "Visits" } } }),
  );
  await page.setViewportSize(phone);
  await openEditor(page);
  // Without a change, the way back asks nothing.
  await button(page, "Tell the assistant").click();
  await button(page, "Back").click();
  await button(page, "Tell the assistant").click();
  await page.getByLabel("Ask the assistant", { exact: true }).fill("Call it Visits");
  await button(page, "Send to the assistant").click();
  const draft = page.getByRole("region", { name: "Workflow Visits" });
  await expect(draft).toBeVisible();
  await button(page, "Back").click();
  await expect(dialog(page)).toContainText("The changes in this workflow are not saved.");
  await button(page, "Stay").click();
  await expect(draft).toBeVisible();
  await button(page, "Back").click();
  await button(page, "Leave").click();
  await expect(draft).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "Meetings", exact: true })).toBeVisible();
});

test("a large screen offers the wait only where a workflow can need it", async ({ page, hub }) => {
  await addWorkflow(hub, [find, ask, question({ otherwise: "No date" })]);
  await page.setViewportSize(desktop);
  await openEditor(page);
  const offer = button(page, "Wait for an answer");
  for (const [part, offers] of [
    ["AI: Write an answer", false],
    ["AI: Date and address", false],
    ["Question: Is there a date?", true],
    [/^When: /, false],
    ["AI: Ask them for a date", true],
  ] as const) {
    await button(page, part).click();
    await expect(offer).toHaveCount(offers ? 1 : 0);
  }
  await offer.click();
  await expect(button(page, "Logic: Wait for their answer, 1 day")).toBeVisible();
});

test("the line of a workflow tells its steps, and its row has no color under the pointer", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub, [{ ...find, text: "The date" }, calendar]);
  await button(page, "Workflows").click();
  await expect(
    page.getByText("When Bob Chen writes by SMS, find the date and answer. Asks you first."),
  ).toBeVisible();
  const row = button(page, "Details of Meetings");
  const look = () => row.evaluate((e) => [getComputedStyle(e).backgroundColor, getComputedStyle(e).opacity]);
  await row.hover();
  expect(await look()).toEqual(["rgba(0, 0, 0, 0)", "1"]);
  await page.mouse.down();
  expect(await look()).toEqual(["rgba(0, 0, 0, 0)", "1"]);
});

test("the rows of the workflows and the header have the heights of the mockup", async ({ page, hub }) => {
  await addWorkflow(hub);
  const { workflows } = await hub.call("ListWorkflows");
  for (const name of ["Second", "Third"])
    await hub.call("SaveWorkflow", { workflow: { ...workflows[0], id: "", name } });
  await page.setViewportSize(desktop);
  await button(page, "Workflows").click();
  const rows = page.getByRole("region", { name: /^(Meetings|Second|Third)$/ });
  await expect(rows).toHaveCount(3);
  const heights = await rows.evaluateAll((all) => all.map((e) => e.getBoundingClientRect().height));
  expect(heights).toEqual([60, 61, 61]);
  // The letters of the second line start at a part of a pixel, and the browser moves them up.
  const second = await box(page.getByText("3 on, 0 off"));
  expect([second.y, second.height].map((n) => n.toFixed(1))).toEqual(["36.4", "18.8"]);
});

test("a message that waits puts a number on the assistant and no dot on the workflows", async ({
  page,
  hub,
}) => {
  await addWorkflow(hub);
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  await button(page, "Workflows").click();
  await expect(page.getByRole("region", { name: "Meetings waits" })).toBeVisible();
  await expect(button(page, "Assistant")).toContainText("1");
  await expect(page.locator('[data-dot="workflows"]')).toHaveCount(0);
});

test("the user leaves the change of a message that waits, and the message stays", async ({ page, hub }) => {
  await addWorkflow(hub);
  await hub.call("Receive", { ...bob, body: "Can we meet?" });
  await button(page, "Workflows").click();
  const waits = page.getByRole("region", { name: "Meetings waits" });
  const text = waits.getByLabel("Proposed message");
  for (const leave of [
    () => text.press("Escape"),
    () => waits.getByRole("button", { name: "Cancel" }).click(),
  ]) {
    await waits.getByRole("button", { name: "Edit" }).click();
    await text.fill("No");
    await leave();
    await expect(text).toHaveCount(0);
    await expect(waits).toContainText("Hello from the fake LLM");
  }
  expect(await hub.sent()).toEqual([]);
});

test("a draft tells what happens after a no, and counts one time as one", async ({ page, hub }) => {
  await addWorkflow(hub);
  const { workflow } = await hub.call("DraftWorkflow", {
    talk: [{ fromMe: true, body: "make a workflow for Bob Chen" }],
  });
  await page.route("**/DraftWorkflow", (route) =>
    route.fulfill({
      json: {
        answer: "Done.",
        workflow: { ...workflow, plan: { steps: [question(), { ...repeat, times: 1, steps: [ask] }] } },
      },
    }),
  );
  await page.setViewportSize(phone);
  await button(page, "Workflows").click();
  await button(page, "New workflow").click();
  await page.getByLabel("Ask the assistant", { exact: true }).fill("Say hello");
  await button(page, "Send to the assistant").click();
  const draft = page.getByRole("region", { name: "Workflow Fake workflow" });
  await expect(draft).toContainText("If no: stop");
  await expect(draft).toContainText("At most 1 time: ");
  await expect(draft).not.toContainText("1 times");
});

test("the headers, the run, and the list of the runs have the sizes of the mockup", async ({ page, hub }) => {
  await addWorkflow(hub, [find]);
  await hub.call("Receive", { ...bob, body: "Can we meet on Tuesday at nine in the small room? ".repeat(4) });
  await page.setViewportSize(desktop);
  await button(page, "Workflows").click();
  await button(page, "Run log").click();
  const title = page.getByRole("heading", { name: "Run log", exact: true });
  const second = page.getByText("Every step, and every message a workflow wrote");
  expect((await box(second)).y - (await box(title)).bottom).toBeCloseTo(0, 0);
  const run = page.getByRole("region", { name: "Run of Meetings" });
  // The list starts where the header ends.
  const list = page.getByRole("list", { name: "Runs" });
  expect((await box(list)).y).toBeCloseTo(68 + 14, 0);
  const row = list.getByRole("button").first();
  const names = [row.getByText("Meetings", { exact: true }), row.getByText("Waits for you", { exact: true })];
  const [name, state] = (await Promise.all(names.map(box))) as [Box, Box];
  expect(state.y - name.y).toBeCloseTo(19, 0);
  const bubble = run.getByText(/^Can we meet on Tuesday/).locator("..");
  expect((await box(bubble)).width).toBeCloseTo(531, 0);
  const steps = ["Message arrived", "Found date and address"].map((text) =>
    run.getByText(text, { exact: true }),
  );
  const [first, next] = (await Promise.all(steps.map(box))) as [Box, Box];
  expect(next.y - first.y).toBeCloseTo(59, 0);
  await button(page, "Back").click();

  await turnToPhone(page);
  const large = page.getByRole("heading", { name: "Workflows", exact: true });
  await expect.poll(async () => (await box(large)).y).toBeCloseTo(4, 0);
  expect((await box(page.getByText("1 on, 0 off"))).y).toBeCloseTo(38, 0);
  expect((await box(page.getByText("Waiting for you", { exact: true }))).y).toBeCloseTo(77, 0);
  const icons = [button(page, "Run log").locator("svg"), button(page, "New workflow").locator("svg")];
  const [clock, plus] = (await Promise.all(icons.map(box))) as [Box, Box];
  expect([clock.x, plus.x].map(Math.round)).toEqual([302, 350]);
  const edit = button(page, "Edit");
  expect((await box(edit.getByText("Edit"))).x - (await box(edit)).x).toBeCloseTo(17, 0);
});
