import type { Page } from "@playwright/test";
import { button, dialog, expect, expectTarget, type Hub, messages, openMerged, test } from "./hub.ts";

/** Adds the simulated model, and permits the assistant to read the chats. */
const readAll = async (hub: Hub) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
};
const analysis = (page: Page) => page.getByRole("button", { name: "Analysis", exact: true }).click();
const field = (page: Page) => page.getByLabel("Message", { exact: true });

test("the analysis opens with a digest of all the chats", async ({ page, hub }) => {
  await analysis(page);
  await expect(page.getByText("To use this, add a model in Settings, Assistant.")).toBeVisible();
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await expect(page.getByText(/^The assistant can read no chat\./)).toBeVisible();
  await readAll(hub);
  // A new visit asks again. The page needs no question from the user.
  await button(page, "Chats").click();
  await analysis(page);
  await expect(page.getByText(/^Fake digest of \d+ messages\.$/)).toBeVisible();
  await expect(page.getByText(/^From \d+ messages in \d+ chats$/)).toBeVisible();
  await expect(
    page.getByText("The assistant reads your chats and writes this. It sends nothing."),
  ).toBeVisible();
  await expect(page.getByText("No promise of yours is open.")).toBeVisible();
  await expect(button(page, "Today")).toHaveAttribute("aria-pressed", "true");
  await button(page, "7 days").click();
  await expect(button(page, "7 days")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByText(/^Fake digest of \d+ messages\.$/)).toBeVisible();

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
  await expect(dialog(page)).toHaveAttribute("aria-label", "Call Bob Chen");
  expect(await hub.sent()).toEqual([]);
});

test("a promise opens its message", async ({ page, hub }) => {
  await readAll(hub);
  const { chats } = await hub.call("ListChats");
  const id = (title: string) => chats.find((c: { title: string }) => c.title === title).personId;
  const [bob, carol] = [id("Bob Chen"), id("Carol Diaz")];
  const now = new Date();
  const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
  const send = (body: string) => hub.call("SendMessage", { personId: bob, network: "sms", body });
  const { messageId } = await send(`I will bring the tape ${today} 18:00`);
  await send(`I will wash the car ${today}`);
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
    /To Bob Chen, today at (18:00|06:00 PM)/,
  );
  await expect(button(page, "Open the message: wash the car")).toContainText(/To Bob Chen, today$/);
  await expect(button(page, "Open the message: pay")).toContainText(/To Bob Chen, Thursday/);
  await expect(button(page, "Open the message: think")).toContainText("To Bob Chen, no date");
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
  const row = button(page, "Draft a reply: Dan Okafor asks: Chess tonight?");
  await expect(row).toContainText("Dan Okafor asks: Chess tonight?");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await row.click();
  await expect(field(page)).toHaveValue(/^Fake draft/);
  await expectTarget(page, "Telegram");
  expect(await hub.sent()).toEqual([]);
});
