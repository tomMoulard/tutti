import type { Page } from "@playwright/test";
import { button, expect, type Hub, messages, openMerged, test } from "./hub.ts";

const say = (hub: Hub, network: string, body: string, ...files: object[]) =>
  hub.call("Receive", { network, fromAddress: "+33600000001", fromName: "Sam Rivera", body, files });

/** Turns the assistant on, or only its sort off. */
async function useAssistant(hub: Hub, more = {}) {
  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
  });
  const { settings } = await hub.call("GetSettings");
  const assistant = { level: "ASSISTANT_LEVEL_DRAFT", ...more };
  await hub.call("UpdateSettings", { settings: { ...settings, assistant } });
}

async function openTopics(page: Page) {
  await button(page, "Chat options").click();
  await button(page, "Person and topics").click();
  await expect(page.getByRole("heading", { name: "About this chat" }).first()).toBeVisible();
}

const sorts = "The assistant sorts messages by topic. You can rename or merge them.";
const other = (page: Page) => page.getByRole("button", { name: /^Open Everything else/ });

/** Merges the open topic into a different one, and closes the sheet of the topics after that. */
const mergeInto = async (page: Page, name: string) => {
  await button(page, `Merge into ${name}`).click();
  await page
    .getByRole("dialog", { name: "Change the topics" })
    .getByRole("button", { name: "Close" })
    .click();
};

test("the assistant sorts the messages of a person by topic", async ({ page, hub }) => {
  const plan = { name: "plan.txt", mediaType: "text/plain", data: Buffer.from("x").toString("base64") };
  await openMerged(page, "Sam Rivera");
  await say(hub, "whatsapp", "The flat is free on Monday");
  await say(hub, "sms", "Here is the plan of the flat", plan);
  await say(hub, "sms", "We take the train to Lille");
  await say(hub, "whatsapp", "Lille has good waffles");
  await expect(messages(page)).toContainText("waffles");
  // The assistant is off, so it sorts nothing.
  await openTopics(page);
  await expect(page.getByText("The assistant does not sort this chat.")).toBeVisible();
  await expect(other(page)).toBeVisible();
  await expect(page.getByRole("button", { name: /^Open the topic/ })).toHaveCount(0);

  await button(page, "Back").click();
  await useAssistant(hub);
  await openTopics(page);
  await expect(page.getByText(sorts)).toBeVisible();
  await expect(button(page, "Open the topic Flat visit, 2 messages, 1 file")).toBeVisible();
  await expect(button(page, "Open the topic Weekend in Lille, 2 messages")).toBeVisible();

  // A topic opens its messages, from all the networks.
  await button(page, "Open the topic Flat visit, 2 messages, 1 file").click();
  await expect(messages(page)).toContainText("free on Monday");
  await expect(messages(page)).toContainText("Here is the plan");
  await expect(messages(page)).not.toContainText("waffles");
  await expect(page.getByText("Only Flat visit", { exact: true })).toBeVisible();
  await button(page, "Chat options").click();
  await expect(page.getByRole("dialog", { name: "Chat options" })).toContainText("2 networks, 2 topics");
  await button(page, "Person and topics").click();

  // The other messages have their own row.
  await other(page).click();
  await expect(messages(page)).toContainText("beer on Friday");
  await expect(messages(page)).not.toContainText("free on Monday");
  await expect(page.getByText("Only Everything else", { exact: true })).toBeVisible();
  await button(page, "Show all").click();
  await expect(messages(page)).toContainText("free on Monday");
  await expect(button(page, "Show all")).toHaveCount(0);

  // The topics are only in this chat.
  await page
    .getByRole("button", { name: /^Bob Chen/ })
    .first()
    .click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await expect(messages(page)).toContainText("in the train");
  await expect(button(page, "Show all")).toHaveCount(0);
});

test("the user renames a topic, and merges two topics", async ({ page, hub }) => {
  await useAssistant(hub);
  await openMerged(page, "Sam Rivera");
  await say(hub, "whatsapp", "The flat is free on Monday");
  await say(hub, "sms", "The flat has two rooms");
  await say(hub, "sms", "We take the train to Lille");
  await say(hub, "whatsapp", "Lille has good waffles");
  await expect(messages(page)).toContainText("waffles");
  await openTopics(page);
  await page.getByRole("link", { name: "rename or merge" }).click();
  await button(page, "Rename or merge Flat visit").click();
  const sheet = page.getByRole("dialog", { name: "Flat visit" });
  await expect(button(page, "Rename")).toBeDisabled();
  await sheet.getByLabel("Name of the topic").fill("weekend in lille");
  await button(page, "Rename").click();
  await expect(sheet).toContainText("a topic has this name already: merge the two topics");
  await sheet.getByLabel("Name of the topic").fill("New home");
  await button(page, "Rename").click();
  await button(page, "Rename or merge Weekend in Lille").click();
  await mergeInto(page, "New home");
  await expect(button(page, "Open the topic New home, 4 messages")).toBeVisible();
  await expect(page.getByRole("button", { name: /Weekend in Lille/ })).toHaveCount(0);

  // Without the topic, the messages are in "Everything else".
  await page.getByRole("link", { name: "rename or merge" }).click();
  await button(page, "Rename or merge New home").click();
  await mergeInto(page, "Everything else");
  await expect(page.getByRole("button", { name: /New home/ })).toHaveCount(0);
  await other(page).click();
  await expect(messages(page)).toContainText("waffles");
});

test("the assistant does not sort when the user turned that off", async ({ page, hub }) => {
  await useAssistant(hub, { noTopicSort: true });
  await openMerged(page, "Sam Rivera");
  await say(hub, "whatsapp", "The flat is free on Monday");
  await say(hub, "sms", "The flat has two rooms");
  await expect(messages(page)).toContainText("two rooms");
  await openTopics(page);
  await expect(page.getByText("The assistant does not sort this chat.")).toBeVisible();
  await expect(other(page)).toBeVisible();
  await expect(page.getByRole("button", { name: /^Open the topic/ })).toHaveCount(0);
});

test("a chat forgets the filter of a topic that a merge deleted", async ({ page, hub }) => {
  await useAssistant(hub);
  await hub.call("CreateTopic", { name: "Work" });
  await openMerged(page, "Sam Rivera");
  await say(hub, "whatsapp", "The flat is free on Monday");
  await say(hub, "sms", "The flat has two rooms");
  await expect(messages(page)).toContainText("two rooms");
  await openTopics(page);
  await button(page, "Open the topic Flat visit, 2 messages").click();
  await expect(messages(page)).not.toContainText("beer on Friday");

  // The topic can also go into one that this chat did not use.
  await openTopics(page);
  await page.getByRole("link", { name: "rename or merge" }).click();
  await button(page, "Rename or merge Flat visit").click();
  await mergeInto(page, "Work");
  await expect(button(page, "Open the topic Work, 2 messages")).toBeVisible();
  await button(page, "Back").click();
  await expect(messages(page)).toContainText("beer on Friday");
  await expect(messages(page)).toContainText("two rooms");
  await page.getByLabel("Message", { exact: true }).fill("I take it");
  await button(page, /^Send by [^.]*$/).click();
  await expect(messages(page)).toContainText("I take it");
  await expect(page.getByText("topic not found")).toHaveCount(0);
});
