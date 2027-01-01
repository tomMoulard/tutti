import type { Locator, Page } from "@playwright/test";
import { button, expect, type Json, test } from "./hub.ts";

const bar = (page: Page) => page.getByRole("navigation", { name: "Main" });
const link = (page: Page, name: string) => bar(page).getByRole("button", { name, exact: true });

/** Expects a link that a finger can touch, in the page and with nothing over it. */
async function expectLink(to: Locator) {
  await expect(to).toBeInViewport({ ratio: 1 });
  await to.click({ trial: true });
  const box = await to.boundingBox();
  expect(box?.width).toBeGreaterThanOrEqual(44);
  expect(box?.height).toBeGreaterThanOrEqual(44);
}

for (const [size, width, height] of [
  ["a tablet", 820, 1180],
  ["a computer", 1280, 800],
] as const) {
  test(`the bar of ${size} always has the activity`, async ({ page, hub }) => {
    const { settings } = await hub.call("GetSettings");
    await hub.call("UpdateSettings", { settings: { ...settings, textPx: 22 } });
    await page.setViewportSize({ width, height });
    await page.reload();
    const dot = link(page, "Activity").locator('[data-dot="activity"]');
    await expectLink(link(page, "Activity"));
    await expect(dot).toBeVisible();
    await button(page, "Fold the chat list").click();
    await expectLink(link(page, "Activity"));
    await expect(dot).toBeVisible();
    await button(page, "Open the chat list").click();
    for (const place of ["Workflows", "Analysis", "Settings", "Chats"]) {
      await link(page, place).click();
      await expect(link(page, place)).toHaveAttribute("aria-current", "page");
      await expectLink(link(page, "Activity"));
      await expect(dot).toBeVisible();
    }
    await link(page, "Activity").click();
    await expect(page.getByRole("list", { name: "Activity" })).toBeVisible();
    await expectLink(link(page, "Activity"));
    await expect(dot).toHaveCount(0);
  });
}

for (const [size, width, height] of [
  ["a small phone", 320, 568],
  ["a phone", 390, 844],
] as const) {
  test(`${size} has the activity above the chats`, async ({ page, hub }) => {
    const { settings } = await hub.call("GetSettings");
    await hub.call("UpdateSettings", { settings: { ...settings, textPx: 22 } });
    await page.setViewportSize({ width, height });
    await page.reload();
    for (const place of ["Workflows", "Analysis", "Settings", "Chats"]) {
      await expectLink(link(page, place));
      await link(page, place).click();
      await expect(link(page, place)).toHaveAttribute("aria-current", "page");
    }
    await expect(link(page, "Activity")).toHaveCount(0);
    const activity = button(page, "Activity");
    await expectLink(activity);
    await expect(activity).toHaveAccessibleDescription(/^\d+ new$/);
    await activity.click();
    await expect(page.getByRole("list", { name: "Activity" })).toBeVisible();
    await expect(link(page, "Chats")).toHaveAttribute("aria-current", "page");
    await link(page, "Chats").click();
    // A visit alone does not read the lines.
    await expect(activity).toHaveAccessibleDescription(/^\d+ new$/);
    await activity.click();
    await button(page, "Mark all as read").click();
    await button(page, "Back").click();
    await expect(activity).toHaveAccessibleDescription("");
  });
}

test("the settings open again on the page that the user left", async ({ page }) => {
  await page.setViewportSize({ width: 1000, height: 800 });
  await link(page, "Settings").click();
  await button(page, "Privacy and data").click();
  const privacy = page.getByRole("heading", { name: "Privacy and data", exact: true });
  await expect(privacy).toBeVisible();
  await link(page, "Chats").click();
  await expect(privacy).toHaveCount(0);
  await link(page, "Settings").click();
  await expect(privacy).toBeVisible();

  // The page of one network too. The menu starts with the list of the networks.
  await button(page, "Networks").click();
  await button(page, /^Slack\. /).click();
  const slack = page.getByRole("heading", { name: "Slack", exact: true });
  await expect(slack).toBeVisible();
  await link(page, "Activity").click();
  await link(page, "Settings").click();
  await expect(slack).toBeVisible();
  await button(page, "Networks").click();
  await expect(button(page, /^Slack\. /)).toBeVisible();
  await expect(slack).toHaveCount(0);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("a page of the settings stays open while a keyboard shortcut opens the chats", async ({ page }) => {
    await link(page, "Settings").click();
    await button(page, "Privacy and data").click();
    const privacy = page.getByRole("heading", { name: "Privacy and data", exact: true });
    await expect(privacy).toBeVisible();
    await page.keyboard.press("Alt+g");
    await expect(privacy).toHaveCount(0);
    await link(page, "Settings").click();
    await expect(privacy).toBeVisible();
    // The way back shows the list, and the list is then the last page.
    await button(page, "Back").click();
    await link(page, "Chats").click();
    await link(page, "Settings").click();
    await expect(button(page, "Privacy and data")).toBeVisible();
    await expect(privacy).toHaveCount(0);
  });
});

test("the folded list has the places above the chats, and a mark on each avatar", async ({ page, hub }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const { chats } = await hub.call("ListChats");
  const id = chats.find((c: Json) => c.title === "Carol Diaz").personId;
  await hub.call("SetBehavior", { network: "slack", sendError: "offline" });
  await hub.call("SendMessage", { personId: id, network: "slack", body: "Hello" });
  await button(page, "Fold the chat list").click();
  const rows = page.getByRole("list", { name: "Chats" });
  const boxOf = async (name: string | RegExp) => {
    const box = await page.getByRole("button", { name }).first().boundingBox();
    if (!box) throw new Error(`${name} is not on the page`);
    return box;
  };
  const assistant = await boxOf(/^Assistant/);
  const threads = await boxOf(/^Threads/);
  const activity = await boxOf(/^Activity, \d+ new$/);
  const calls = await boxOf("Calls");
  expect([threads.width, threads.height, activity.height, calls.height]).toEqual([52, 44, 44, 44]);
  expect(assistant.y).toBeLessThan(threads.y);
  expect(threads.y).toBeLessThan(activity.y);
  expect(activity.y).toBeLessThan(calls.y);
  expect(calls.y).toBeLessThan((await rows.boundingBox())?.y ?? 0);
  // The mark is inside the box of the chat, and red after a problem.
  const mark = rows
    .getByRole("button", { name: "Bob Chen, 1 new", exact: true })
    .getByText("1", { exact: true });
  const bob = await boxOf(/^Bob Chen/);
  const badge = await mark.locator("..").boundingBox();
  expect(badge?.height).toBe(18);
  expect((badge?.x ?? 0) + (badge?.width ?? 0)).toBe(bob.x + bob.width - 2);
  await expect(
    rows.getByRole("button", { name: "Carol Diaz, not sent", exact: true }).getByText("!"),
  ).toBeVisible();

  await page.getByRole("button", { name: /^Threads/ }).click();
  await expect(page.getByRole("heading", { name: "Threads" })).toBeVisible();
  await page.getByRole("button", { name: /^Activity, / }).click();
  await expect(page.getByRole("list", { name: "Activity" })).toBeVisible();
  await button(page, "Calls").click();
  await expect(page.getByRole("heading", { name: "Calls" })).toBeVisible();
  await button(page, "Assistant").click();
  await expect(page.getByRole("heading", { name: "Assistant" })).toBeVisible();
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, hideFoldedChats: true } });
  await expect(rows.getByRole("listitem")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /^Threads/ })).toBeVisible();
});
