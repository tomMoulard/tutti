import type { Locator, Page } from "@playwright/test";
import { button, expect, openSettings, test } from "./hub.ts";

// The three providers of a model, and the two steps of the sheet.

const sheet = (page: Page, name: string) => page.getByRole("dialog", { name, exact: true });
const row = (page: Page, name: string) => page.getByRole("group", { name, exact: true });
const openAIModels = ["gpt-6.1-terra", "gpt-6-luna", "gpt-6-astra", "text-old", "gpt-6.1-sol", "gpt-6-terra"];

const box = async (at: Locator) => {
  const b = await at.boundingBox();
  if (!b) throw new Error("it is not on the screen");
  return b;
};

/** The answer of the endpoint, because a test asks no company. */
const answerWith = (page: Page, answer: () => { status: number; json: object }) =>
  page.route("**/ListEndpointModels", (r) => r.fulfill(answer()));

test("a key opens the list of the models, and the sheet saves only at the end", async ({
  page,
  hub,
}, info) => {
  let good = false;
  await answerWith(page, () =>
    good
      ? { status: 200, json: { models: openAIModels } }
      : { status: 400, json: { code: "failed_precondition", message: "refused" } },
  );
  await openSettings(page, "Assistant");
  await expect(row(page, "Claude")).toContainText("No key yet");
  await expect(row(page, "Local model")).toContainText("On your own computer or server");
  await expect(button(page, "Local model: Set up")).toHaveText("Set up");
  await button(page, "OpenAI: Add a key").click();
  const first = sheet(page, "Connect OpenAI");
  await expect(first).toContainText("1 of 2");
  await expect(first).toContainText("Create it in your OpenAI account. It stays on your Tutti server.");
  const next = first.getByRole("button", { name: "Next" });
  await expect(next).toBeDisabled();
  // The sizes of the mockup.
  const sizeOf = async () => (await box(first)).height;
  expect(await sizeOf()).toBeCloseTo(254.6, 0);
  expect((await box(first.getByText("API key"))).y - (await box(first)).y).toBeCloseTo(68, 0);
  await expect(first).toHaveCSS("border-radius", "22px");
  await first.getByLabel("API key").fill("sk-0123456789-7Q2A");
  await next.click();
  await expect(first.getByRole("alert")).toHaveText(
    "OpenAI does not accept this key. Copy the whole key and paste it again.",
  );
  await expect(first.getByRole("alert").locator("div")).toHaveCSS("font-size", "14px");
  expect(await sizeOf()).toBeCloseTo(311, 0);
  good = true;
  await first.getByLabel("API key").press("Enter");

  const second = sheet(page, "Choose the model");
  await expect(second).toContainText("2 of 2");
  const list = second.getByRole("group", { name: "Models" });
  await expect(list.getByRole("button").first()).toContainText("GPT-6 Astra");
  await expect(list.getByRole("button")).toHaveText([
    "GPT-6 AstraMost capable, highest price",
    "GPT-6.1 SolFor harder work, high price",
    "GPT-6.1 TerraGood for messages, medium price",
    "GPT-6 LunaShort answers, lowest price",
    "text-oldFrom OpenAI",
    "GPT-6 TerraFrom OpenAI",
  ]);
  await expect(list.getByRole("button", { name: "GPT-6.1 Terra" })).toHaveAttribute("aria-pressed", "true");
  await expect(list.getByRole("button", { name: "GPT-6.1 Terra" })).toHaveCSS(
    "background-color",
    "rgb(239, 239, 237)",
  );
  const search = second.getByLabel("Search models");
  await expect(search).toHaveCSS("padding-left", "2px");
  const pale = await search.evaluate((e) => getComputedStyle(e, "::placeholder").color);
  expect(pale).toBe("rgb(117, 117, 117)");
  await expect(search.locator("..").locator("svg")).toHaveAttribute("stroke", "#5F6165");
  // The sizes of the mockup, from the top of the sheet.
  const top = (await box(second)).y;
  const at = async (place: Locator) => {
    const { y, height } = await box(place);
    return [y - top, height];
  };
  expect(await at(search.locator(".."))).toEqual([66, 44]);
  expect(await at(list)).toEqual([122, 314]);
  expect(await at(list.getByRole("button").nth(0))).toEqual([125, 60]);
  expect(await at(list.getByRole("button").nth(1))).toEqual([187, 60]);
  const [draft, line] = await at(second.getByText("Write a draft when a message arrives"));
  expect(draft).toBe(450);
  expect(line).toBeCloseTo(22, 0);
  await page.screenshot({ path: info.outputPath("models.png") });
  await search.fill("zebra");
  await expect(second.getByRole("status")).toHaveText("No model looks like “zebra”.");
  await search.fill("luna");
  await list.getByRole("button", { name: "GPT-6 Luna" }).click();
  await expect(second).toContainText("Each new message then goes to OpenAI, and you pay for it.");
  await second.getByRole("switch", { name: "Write a draft when a message arrives" }).click();
  expect((await hub.call("ListModels")).models ?? []).toEqual([]);
  await second.getByRole("button", { name: "Use GPT-6 Luna" }).click();
  await expect(second).toHaveCount(0);
  await expect(row(page, "OpenAI")).toContainText("GPT-6 Luna. Key ends in 7Q2A");
  await expect(row(page, "OpenAI")).toContainText("In use");
  await expect(button(page, "Assistant everywhere: Write a draft")).toHaveAttribute("aria-pressed", "true");

  // A saved provider opens at its models. The arrow goes to its key.
  await button(page, "OpenAI: Change").click();
  await second.getByRole("button", { name: "Back" }).click();
  await expect(first.getByPlaceholder("Keep the key that ends in 7Q2A")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(first).toHaveCount(0);
  await expect(button(page, "OpenAI: Change")).toBeFocused();
});

test("a local model needs an address, and an old model stays until the user changes it", async ({
  page,
  hub,
}) => {
  await hub.call("SaveModel", {
    model: { name: "Claude", baseUrl: "https://api.anthropic.com/v1", model: "claude-sonnet-5-6" },
    apiKey: "sk-0123456789-7Q2A",
  });
  await openSettings(page, "Assistant");
  await expect(row(page, "Claude")).toContainText("Claude Sonnet 5.6. Key ends in 7Q2A");
  await button(page, "Local model: Set up").click();
  const first = sheet(page, "Connect a local model");
  const next = first.getByRole("button", { name: "Next" });
  await expect(first.getByLabel("API address")).toHaveValue("http://localhost:11434/v1");
  await first.getByLabel("API address").fill("");
  await expect(next).toBeDisabled();
  await first.getByLabel("API address").fill("http://127.0.0.1:1/v1");
  await next.click();
  await expect(first.getByRole("alert")).toHaveText(
    "This address does not answer. Check it, and that the model server is on.",
  );
  await first.getByLabel("API address").fill(`${hub.url}/fake/llm/v1`);
  await next.click();
  await expect(first.getByRole("alert")).toHaveText("This server needs a key.");
  await first.getByLabel("API key").fill("sk-test");
  await next.click();
  const second = sheet(page, "Choose the model");
  const host = new URL(hub.url).host;
  await expect(second.getByRole("button", { name: "named-large" })).toContainText(`At ${host}`);
  await expect(second).toContainText("The model then reads each new message.");
  await second.getByRole("button", { name: "Use fake" }).click();
  await expect(row(page, "Local model")).toContainText(`fake, at ${host}`);
  await expect(row(page, "Local model")).toContainText("In use");
  await expect(button(page, "Claude: Use")).toBeVisible();
  // Nothing wrote by itself, and nothing changed that.
  await expect(button(page, "Assistant everywhere: Do nothing")).toHaveAttribute("aria-pressed", "true");

  // A server without a list takes the name of a model.
  await page.route("**/ListEndpointModels", (r) =>
    r.fulfill({ status: 501, json: { code: "unimplemented", message: "no list" } }),
  );
  await button(page, "Local model: Change").click();
  await second.getByLabel("Model", { exact: true }).fill("other");
  await second.getByRole("button", { name: "Use other" }).click();
  await expect(row(page, "Local model")).toContainText(`other, at ${host}`);

  await button(page, "Local model: Change").click();
  await second.getByRole("button", { name: "Back" }).click();
  await first.getByRole("button", { name: "Remove Local model" }).click();
  await expect(button(page, "Local model: Set up")).toBeVisible();
});

test("the page of the assistant ends with its exceptions and its stop", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 1360, height: 900 });
  await openSettings(page, "Assistant");
  await expect(page.getByRole("switch", { name: "Sends more than 20 messages a day" })).toBeVisible();
  await expect(button(page, "Local model: Set up")).toBeVisible();
  const stop = await box(button(page, "Stop the assistant"));
  expect(stop.y).toBeGreaterThan((await box(button(page, "Local model: Set up"))).y);
  for (const moved of ["Sort messages by topic", "Calendar", "Clear the conversation"]) {
    await expect(page.getByText(moved, { exact: true })).toHaveCount(0);
  }
  const choices = button(page, "Assistant everywhere: Do nothing").locator("..");
  expect((await choices.boundingBox())?.height).toBe(46);
  expect((await box(button(page, "Assistant everywhere: Do nothing"))).height).toBe(40);
  // Each row is 67 pixels high with its line, and Slack is the third network.
  const levels = ["everywhere", "for WhatsApp", "for SMS", "for Slack", "for Telegram"];
  const first = (await box(button(page, "Assistant everywhere: Do nothing"))).y;
  for (const [i, name] of levels.entries())
    expect((await box(button(page, `Assistant ${name}: Do nothing`))).y - first).toBe(67 * i);
  expect(stop.y).toBeCloseTo(685, 0);
  await page.getByRole("switch", { name: "Writes to someone new" }).click();
  expect((await box(button(page, "Reset this page"))).width).toBeAbout(143.6);
  const saved = page.waitForResponse((r) => r.url().endsWith("/UpdateSettings") && r.ok());
  await button(page, "Reset this page").click();
  await saved;
  // An own order of the networks stays as it is.
  const { settings } = await hub.call("GetSettings");
  const networkOrder = ["telegram", "slack", "whatsapp"];
  await hub.call("UpdateSettings", { settings: { ...settings, networkOrder } });
  await expect
    .poll(async () => {
      const at = async (name: string) => (await box(button(page, `Assistant for ${name}: Do nothing`))).y;
      return (await at("Telegram")) < (await at("Slack")) && (await at("Slack")) < (await at("WhatsApp"));
    })
    .toBe(true);

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(hub.url);
  await openSettings(page, "Assistant");
  expect((await choices.boundingBox())?.width).toBeAbout(304.7);
  const section = (name: string) => box(page.getByRole("heading", { name, exact: true }).locator("../../.."));
  const people = await section("Exceptions for people");
  const limits = await section("It always asks you before it");
  const model = await section("Model");
  expect(limits.y - people.y - people.height).toBeCloseTo(20, 0);
  expect(model.y - limits.y - limits.height).toBeCloseTo(20, 0);
  await expect(page.getByText("Model, permissions and limits")).toHaveCount(0);
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("phone.png") });
});
