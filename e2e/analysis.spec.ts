import type { Page } from "@playwright/test";
import { button, dialog, expect, expectTarget, type Hub, messages, openMerged, test } from "./hub.ts";

const [off, draft] = ["ASSISTANT_LEVEL_OFF", "ASSISTANT_LEVEL_DRAFT"];
/** Adds the simulated model, and permits the assistant to read the chats. */
const readAll = async (hub: Hub, options: object = { assistant: { level: draft } }) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...options } });
};
/** The messages of a person, after the last one arrived. */
const messagesOf = async (hub: Hub, title: string, last: string) => {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === title);
  const load = async () => (await hub.call("GetPersonChat", { personId })).messages;
  await expect.poll(async () => (await load()).at(-1).body).toBe(last);
  return load();
};
const analysis = (page: Page) => page.getByRole("button", { name: "Analysis", exact: true }).click();
const field = (page: Page) => page.getByLabel("Message", { exact: true });

test("the analysis opens with a digest of all the chats", async ({ page, hub }) => {
  await analysis(page);
  await expect(page.getByText("To use this, add a model in Settings, Assistant.")).toBeVisible();
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await expect(page.getByText(/^The assistant can read no chat\./)).toBeVisible();
  await readAll(hub);
  const partial = page.getByText("The assistant read only the last messages of the busy chats.");
  // A new visit asks again. The page needs no question from the user.
  await button(page, "Chats").click();
  await analysis(page);
  await expect(page.getByText(/^Fake digest of \d+ messages\.$/)).toBeVisible();
  await expect(page.getByText(/^From \d+ messages in \d+ chats$/)).toBeVisible();
  await expect(
    page.getByText("The assistant reads your chats and writes this. It sends nothing."),
  ).toBeVisible();
  await expect(page.getByText("No promise of yours is open.")).toBeVisible();
  // The questions about one chat are at the chat, so the promises are the last part.
  await expect(page.getByText("Ask about one chat")).toHaveCount(0);
  await expect(page.getByRole("heading").last()).toHaveText("You promised");
  const period = page.getByRole("group", { name: "Period" });
  expect((await period.boundingBox())?.height).toBe(46);
  await expect(button(page, "Today")).toHaveCSS("padding-left", "13px");
  await expect(button(page, "Today")).toHaveAttribute("aria-pressed", "true");
  await button(page, "7 days").click();
  await expect(button(page, "7 days")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByText(/^Fake digest of \d+ messages\.$/)).toBeVisible();

  // A chat with many messages gives only the last ones.
  await expect(partial).toHaveCount(0);
  for (let i = 0; i < 41; i++)
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Number ${i}` });
  await messagesOf(hub, "Bob Chen", "Number 40");
  await button(page, "Today").click();
  await expect(partial).toBeVisible();

  // A problem of the model has a second try.
  await page.route("**/GetDigest", (r) => r.abort());
  await button(page, "30 days").click();
  await expect(page.getByRole("alert")).toBeVisible();
  await page.unroute("**/GetDigest");
  await button(page, "Try again").click();
  await expect(page.getByText(/^Fake digest of \d+ messages\.$/)).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("a question waits for a draft on its network, or for a call", async ({ page, hub }) => {
  await readAll(hub);
  await openMerged(page, "Sam Rivera");
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "Can you call me?" });
  await hub.call("Receive", { network: "whatsapp", fromAddress: "+33600000001", body: "Thank you" });
  // The last message is on WhatsApp, and the question is on SMS.
  await expect(messages(page)).toContainText("Thank you");
  await expectTarget(page, "WhatsApp");
  await analysis(page);
  await button(page, "Draft a reply: Sam Rivera asks: Are you free for a beer on Friday?").click();
  await expect(field(page)).toHaveValue(/^Fake draft from \d+ messages\.$/);
  await expectTarget(page, "SMS");

  // A text of the user stays, and so does its network.
  await field(page).fill("My own words");
  await analysis(page);
  await page.getByRole("button", { name: /^Draft a reply: Sam Rivera asks: The client accepted/ }).click();
  await expect(field(page)).toBeFocused();
  await expect(field(page)).toHaveValue("My own words");
  await expectTarget(page, "SMS");

  await analysis(page);
  await button(page, "Draft a reply: Alice Martin asks: Who comes on Sunday?").click();
  await expect(page.getByRole("heading", { name: "Climbing", exact: true })).toBeVisible();
  await expect(field(page)).toHaveValue(/^Fake draft/);

  await analysis(page);
  await button(page, "Call: Bob Chen asks: Can you call me?").click();
  await expect(dialog(page)).toHaveAttribute("aria-label", "Call Bob");
  expect(await hub.sent()).toEqual([]);
});

test("a call does not change the network of a text that waits", async ({ page, hub }) => {
  await readAll(hub);
  await openMerged(page, "Sam Rivera");
  await expectTarget(page, "WhatsApp");
  await field(page).fill("My own words");
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000001", body: "Can you call me?" });
  await analysis(page);
  await button(page, "Call: Sam Rivera asks: Can you call me?").click();
  await dialog(page).getByRole("button", { name: "Close", exact: true }).click();
  await expect(field(page)).toHaveValue("My own words");
  await expectTarget(page, "WhatsApp");
  expect(await hub.sent()).toEqual([]);
});

test("a draft goes to the network of its question", async ({ page, hub }) => {
  // The next message to Sam goes to WhatsApp, where the assistant does nothing by itself.
  await readAll(hub, { assistant: { level: draft }, networkRules: { whatsapp: { assistant: off } } });
  await openMerged(page, "Sam Rivera");
  await expectTarget(page, "WhatsApp");
  await analysis(page);
  await button(page, "Draft a reply: Sam Rivera asks: Are you free for a beer on Friday?").click();
  await expect(field(page)).toHaveValue(/^Fake draft/);
  await expectTarget(page, "SMS");
  await expect(page.getByRole("group", { name: "Answers" })).toHaveCount(0);

  // A group follows the rule of its network, also without a level for all the chats.
  await readAll(hub, { assistant: {}, networkRules: { whatsapp: { assistant: draft } } });
  await button(page, "Chats").click();
  await analysis(page);
  await button(page, "Draft a reply: Alice Martin asks: Who comes on Sunday?").click();
  await expect(page.getByRole("heading", { name: "Climbing", exact: true })).toBeVisible();
  await expect(field(page)).toHaveValue(/^Fake draft/);
  expect(await hub.sent()).toEqual([]);
});

test("a draft answers its question, and stays in its thread", async ({ page, hub }) => {
  await readAll(hub);
  const carol = { network: "slack", fromAddress: "U0CAROL" };
  const { externalId } = await hub.call("Receive", { ...carol, body: "I moved the review." });
  await hub.call("Receive", { ...carol, body: "Is Thursday good?", replyTo: externalId });
  await hub.call("Receive", { ...carol, body: "Did you eat?" });
  const list = await messagesOf(hub, "Carol Diaz", "Did you eat?");
  const root = list.find((m: { body: string }) => m.body === "I moved the review.").id;
  const { messages: thread } = await hub.call("GetThread", { messageId: root });

  await analysis(page);
  const asked = page.waitForRequest("**/DraftReply");
  await button(page, "Draft a reply: Carol Diaz asks: Is Thursday good?").click();
  expect((await asked).postDataJSON().messageId).toBe(thread[1].id);
  await expect(field(page)).toHaveValue(/^Fake draft/);
  await expect(page.getByRole("group", { name: "Answers" })).toContainText("Is Thursday good?");
  await button(page, "Send by Slack").click();
  await expect
    .poll(async () => (await hub.call("GetThread", { messageId: root })).messages.at(-1).body)
    .toMatch(/^Fake draft/);
  expect((await hub.sent()).length).toBe(1);
});

test("a promise opens its message", async ({ page, hub }) => {
  await readAll(hub);
  const { chats } = await hub.call("ListChats");
  const id = (title: string) => chats.find((c: { title: string }) => c.title === title).personId;
  const [bob, carol] = [id("Bob Chen"), id("Carol Diaz")];
  const dayFromNow = (days: number) => {
    const d = new Date();
    d.setDate(d.getDate() + days);
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  };
  const [today, late] = [dayFromNow(0), dayFromNow(-2)];
  const send = (body: string) => hub.call("SendMessage", { personId: bob, network: "sms", body });
  const { messageId } = await send(`I will bring the tape ${today} 18:00`);
  await send(`I will wash the car ${today}`);
  await send(`I will water the plants ${late}`);
  await send(`I will return the key ${late} 18:00`);
  await send("I will pay 2031-01-02");
  await send("I will think");
  const { messages: list } = await hub.call("GetPersonChat", { personId: carol });
  await hub.call("SendMessage", {
    personId: carol,
    network: "slack",
    body: "I will change the title",
    replyTo: list[0].id,
  });
  // The name of the topic is the place of a question.
  const { topics } = await hub.call("ListTopics");
  const { messages: asked } = await hub.call("GetPersonChat", { personId: id("Dan Okafor") });
  await hub.call("SetMessageTopic", {
    messageId: asked[0].id,
    topicId: topics.find((t: { name: string }) => t.name === "Work").id,
  });
  await hub.call("SetTimeZone", { timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone });

  await analysis(page);
  await expect(button(page, "Open the message: bring the tape")).toContainText(
    /To Bob, today at (18:00|6:00 pm)/,
  );
  await expect(button(page, "Open the message: wash the car")).toContainText(/To Bob, today$/);
  // The name of the day alone looks like the next one, and this promise is late.
  await expect(button(page, "Open the message: water the plants")).toContainText(
    /To Bob, [A-Z]\w+day, [A-Z]\w+ \d+/,
  );
  await expect(button(page, "Open the message: return the key")).toContainText(
    /To Bob, [A-Z]\w+day, [A-Z]\w+ \d+.* at (18:00|6:00 pm)/,
  );
  await expect(button(page, "Open the message: pay")).toContainText(/To Bob, .*2031$/);
  await expect(button(page, "Open the message: think")).toContainText("To Bob, no date");
  await expect(page.getByText(/ in Work$/)).toBeVisible();
  await button(page, "Open the message: bring the tape").click();
  await expect(page.locator(`#message-${messageId}`)).toBeInViewport();
  // The chat shows no reply, so its thread opens.
  await analysis(page);
  await button(page, "Open the message: change the title").click();
  await expect(page.getByRole("region", { name: "Thread" })).toContainText("I will change the title");
});

test("on a phone, a row of the analysis is the button", async ({ page, hub }) => {
  await readAll(hub);
  await page.setViewportSize({ width: 390, height: 844 });
  await analysis(page);
  await expect(page.getByText("Read by the assistant. Nothing is sent.")).toBeVisible();
  await button(page, "30 days").click();
  await expect(button(page, "30 days")).toHaveAttribute("aria-pressed", "true");
  const period = page.getByRole("group", { name: "Period" });
  const top = await period.boundingBox();
  expect(top?.height).toBe(46);
  const head = await page.getByText("Read by the assistant. Nothing is sent.").boundingBox();
  expect((top?.y ?? 0) - (head?.y ?? 0) - (head?.height ?? 0)).toBe(20);
  const parts = await period.getByRole("button").all();
  for (const part of parts) expect((await part.boundingBox())?.width).toBe(116);
  const row = button(page, "Draft a reply: Dan Okafor asks: Chess tonight?");
  await expect(row).toContainText("Dan Okafor asks: Chess tonight?");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await row.click();
  await expect(field(page)).toHaveValue(/^Fake draft/);
  await expectTarget(page, "Telegram");
  expect(await hub.sent()).toEqual([]);
});
