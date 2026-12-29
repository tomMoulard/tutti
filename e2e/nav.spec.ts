import type { Page } from "@playwright/test";
import { button, expect, test } from "./hub.ts";

const bar = (page: Page) => page.getByRole("navigation", { name: "Main" });
const link = (page: Page, name: string) => bar(page).getByRole("button", { name, exact: true });

/** Expects a link that a finger can touch, in the page and with nothing over it. */
async function expectLink(page: Page) {
  const activity = link(page, "Activity");
  await expect(activity).toBeInViewport({ ratio: 1 });
  await activity.click({ trial: true });
  const box = await activity.boundingBox();
  expect(box?.width).toBeGreaterThanOrEqual(44);
  expect(box?.height).toBeGreaterThanOrEqual(44);
}

for (const [size, width, height] of [
  ["a small phone", 320, 568],
  ["a phone", 390, 844],
  ["a tablet", 820, 1180],
  ["a computer", 1280, 800],
] as const) {
  test(`the bar of ${size} always has the activity`, async ({ page, hub }) => {
    const { settings } = await hub.call("GetSettings");
    await hub.call("UpdateSettings", { settings: { ...settings, textPx: 22 } });
    await page.setViewportSize({ width, height });
    await page.reload();
    const dot = link(page, "Activity").locator('[data-dot="activity"]');
    await expectLink(page);
    await expect(dot).toBeVisible();
    if (width > 800) {
      await button(page, "Fold the chat list").click();
      await expectLink(page);
      await expect(dot).toBeVisible();
      await button(page, "Open the chat list").click();
    }
    for (const place of ["Workflows", "Analysis", "Settings", "Chats"]) {
      await link(page, place).click();
      await expect(link(page, place)).toHaveAttribute("aria-current", "page");
      await expectLink(page);
      await expect(dot).toBeVisible();
    }
    await link(page, "Activity").click();
    await expect(page.getByRole("list", { name: "Activity" })).toBeVisible();
    await expectLink(page);
    await expect(dot).toHaveCount(0);
  });
}
