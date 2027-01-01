import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, test } from "./hub.ts";

const studio = [
  { address: "U0THEO", name: "Theo Okafor" },
  { address: "U0JONAS", name: "Jonas Weber" },
  { address: "U0PRIYA", name: "Priya Raman" },
];

/** A message in a group of Slack: three people put 🎉, and one of them also put 👀. */
async function van(page: Page, hub: Hub): Promise<Json> {
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "Studio move",
    members: studio,
  });
  const message = await hub.call("Receive", {
    network: "slack",
    groupId,
    fromAddress: "U0THEO",
    body: "The van is booked for Friday at 8.",
  });
  for (const from of studio) await react(hub, message, { fromAddress: from.address, emoji: "🎉" });
  await react(hub, message, { fromAddress: "U0PRIYA", emoji: "👀" });
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Studio move/ })
    .click();
  await expect(button(page, party)).toBeVisible();
  return message;
}

const react = (hub: Hub, { conversationId, externalId }: Json, reaction: Json) =>
  hub.call("ReactReceived", { network: "slack", conversationId, externalId, ...reaction });

const party = "🎉, Theo Okafor, Jonas Weber and Priya Raman. See who reacted";
const card = (page: Page) => page.getByRole("dialog", { name: "Who reacted" });
const edge = (page: Page, name: string) =>
  button(page, name).evaluate((e) => getComputedStyle(e).borderTopColor);
const ink = "rgb(24, 25, 27)";

test("the pointer shows the names at once", async ({ page, hub }) => {
  await van(page, hub);
  const label = page.getByText("Theo Okafor, Jonas Weber and Priya Raman", { exact: true });
  await expect(label).toHaveCount(0);
  await button(page, party).hover();
  await expect(label).toBeVisible();
  await page.mouse.move(0, 0);
  await expect(label).toHaveCount(0);
});

test("a click shows everybody, and the card changes the one reaction of the user", async ({ page, hub }) => {
  await van(page, hub);
  await button(page, "👀, Priya Raman. See who reacted").click();
  // The emoji of the click comes first.
  await expect(card(page)).toHaveText(
    "Who reactedPRPriya Raman👀TOTheo Okafor🎉JWJonas Weber🎉PRPriya Raman🎉Add your 👀",
  );
  await button(page, "Add your 👀").click();
  await expect(card(page)).toHaveCount(0);
  const eyes = "👀, Priya Raman and you. See who reacted";
  await expect(button(page, eyes)).toBeVisible();
  expect(await edge(page, eyes)).toBe(ink);
  expect(await edge(page, party)).not.toBe(ink);

  // A new reaction replaces the one of the user, and not the one of Priya.
  await button(page, party).click();
  await button(page, "Add your 🎉").click();
  await expect(button(page, "👀, Priya Raman. See who reacted")).toBeVisible();
  const all = "🎉, Theo Okafor, Jonas Weber, Priya Raman and you. See who reacted";
  await button(page, all).click();
  await expect(card(page)).toContainText("You🎉");
  await button(page, "Remove your 🎉").click();
  await expect(button(page, party)).toBeVisible();
});

test("the card opens below the reaction when it has the space there, and else above", async ({
  page,
  hub,
}) => {
  await van(page, hub);
  const placeOf = async (of: Locator) => (await of.boundingBox()) ?? { y: 0, height: 0 };
  /** Opens the card of a reaction that is in the lower half of a window with this height. */
  const openIn = async (height: number) => {
    await page.setViewportSize({ width: 1280, height });
    const reaction = button(page, party);
    const list = messages(page);
    await list.evaluate((e) => e.style.removeProperty("transform"));
    const { y } = await placeOf(reaction);
    await list.evaluate((e, move) => e.style.setProperty("transform", `translateY(${move}px)`), 600 - y);
    await reaction.click();
    await expect(card(page)).toHaveCSS("opacity", "1");
    return { reaction: await placeOf(reaction), card: await placeOf(card(page)) };
  };
  const below = await openIn(1100);
  expect(below.card.y).toBeCloseTo(below.reaction.y + below.reaction.height + 6, 0);
  await page.keyboard.press("Escape");
  const above = await openIn(760);
  expect(above.card.y + above.card.height).toBeCloseTo(above.reaction.y - 6, 0);
});

test("Escape, a click outside, and a scroll close the card", async ({ page, hub }) => {
  await van(page, hub);
  const open = async () => {
    await button(page, party).click();
    await expect(card(page)).toBeVisible();
  };
  await open();
  await page.keyboard.press("Escape");
  await expect(card(page)).toHaveCount(0);
  await expect(button(page, party)).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(card(page)).toBeVisible();
  await card(page).getByRole("button", { name: "Close" }).click();
  await expect(card(page)).toHaveCount(0);
  await expect(button(page, party)).toBeFocused();
  await open();
  await page.mouse.click(5, 5);
  await expect(card(page)).toHaveCount(0);
  await open();
  await card(page).getByText("Jonas Weber").hover();
  await page.mouse.wheel(0, 40);
  await page.waitForTimeout(200);
  await expect(card(page)).toBeVisible();
  await messages(page).hover({ position: { x: 5, y: 5 }, force: true });
  await page.mouse.wheel(0, -40);
  await expect(card(page)).toHaveCount(0);
});

test("a network that does not name the people gives their number", async ({ page, hub }) => {
  const message = await van(page, hub);
  await react(hub, message, { emoji: "👍", count: 4 });
  await button(page, "👍, 4 people. See who reacted").click();
  await expect(card(page)).toContainText("44 people👍");
  await expect(card(page)).toContainText("Slack does not say who reacted.");
  await page.keyboard.press("Escape");
  await react(hub, message, { emoji: "🎉", count: 4 });
  await expect(
    button(page, "🎉, Theo Okafor, Jonas Weber, Priya Raman and 1 other person. See who reacted"),
  ).toBeVisible();
});

test("a reaction without people and without a number does not show", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  const json = await hub.call("GetPersonChat", { personId });
  json.messages.at(-1).reactions = [
    { emoji: "👍" },
    { emoji: "🎉", people: [{ personId, name: "Bob Chen" }] },
  ];
  await page.route("**/GetPersonChat", (r) => r.fulfill({ json }));
  await page.reload();
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Bob Chen/ })
    .click();
  await expect(button(page, "🎉, Bob Chen. See who reacted")).toBeVisible();
  await expect(messages(page).getByText("👍")).toHaveCount(0);
});

test.describe("on a phone", () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

  test("a tap shows the same list from the bottom", async ({ page, hub }) => {
    await van(page, hub);
    await button(page, party).tap();
    await expect(card(page)).toContainText("Theo Okafor🎉");
    await expect(button(page, "Add your 🎉")).toBeInViewport();
    const bottom = async () => {
      const box = await card(page).boundingBox();
      return box && [box.x, box.width, box.y + box.height];
    };
    await expect.poll(bottom).toEqual([0, 390, 844]);
    // The title is small and near the edge, and the faces start close below it.
    const from = async (at: Locator) => {
      const [all, part] = [await card(page).boundingBox(), await at.boundingBox()];
      return all && part && [part.x - all.x, part.y - all.y];
    };
    const title = card(page).getByRole("heading", { name: "Who reacted" });
    await expect(title).toHaveCSS("font-size", "15px");
    expect((await from(title))?.[0]).toBe(18);
    expect(await from(button(page, "Close"))).toEqual([338, 8]);
    expect((await from(card(page).getByText("TO", { exact: true })))?.[1]).toBeGreaterThan(58);
    await button(page, "Add your 🎉").tap();
    await expect(card(page)).toHaveCount(0);
    await expect(
      button(page, "🎉, Theo Okafor, Jonas Weber, Priya Raman and you. See who reacted"),
    ).toBeVisible();
  });
});
