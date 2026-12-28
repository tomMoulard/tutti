import type { Page } from "@playwright/test";
import { button, expect, test } from "./hub.ts";

const list = (page: Page) => page.getByRole("list", { name: "Activity" });
const lines = (page: Page) => list(page).getByRole("listitem");

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1360, height: 960 });
  await page.getByRole("navigation").getByRole("button", { name: "Activity" }).click();
  await expect(list(page)).toContainText("in the train");
});

test("the user finds and selects lines of the activity", async ({ page }, info) => {
  const all = await lines(page).count();
  await page.screenshot({ path: info.outputPath("activity.png") });
  await button(page, "Search activity").click();
  await page.getByLabel("Search the activity").fill("TRAIN");
  await expect(lines(page)).toHaveCount(1);
  await page.getByLabel("Search the activity").fill("zzz");
  await expect(page.getByText("Nothing here.")).toBeVisible();
  await button(page, "Close the search").click();
  await expect(lines(page)).toHaveCount(all);

  await button(page, "Networks").click();
  await button(page, "SMS").click();
  await button(page, "WhatsApp").click();
  await page.keyboard.press("Escape");
  await expect(
    button(page, "Networks: WhatsApp, SMS").or(button(page, "Networks: SMS, WhatsApp")),
  ).toBeVisible();
  await expect(list(page)).toContainText("in the train");
  await expect(list(page)).not.toContainText("The demo is at 15:00");
  await button(page, /^Networks: /).click();
  await button(page, "All networks").click();
  await expect(lines(page)).toHaveCount(all);

  const train = list(page).getByRole("button", { name: /in the train/ });
  const box = page.getByRole("checkbox", { name: /^Select Bob Chen/ });
  await expect(train).toHaveAccessibleName(/, new$/);
  await box.click();
  await expect(page.getByText("1 selected")).toBeVisible();
  await button(page, "Mark as read").click();
  await expect(train).not.toHaveAccessibleName(/, new$/);
  await box.click();
  await button(page, "Mark as unread").click();
  await expect(train).toHaveAccessibleName(/, new$/);
  await page.getByRole("checkbox", { name: "Select all" }).click();
  await expect(page.getByText(`${all} selected`)).toBeVisible();
  // A click on a line now changes the selection, and does not open the chat.
  await train.click();
  await expect(page.getByText(`${all - 1} selected`)).toBeVisible();
  await button(page, "Select nothing").click();
  await expect(button(page, "Unread")).toBeVisible();
});

test("the user adds a tab to the activity, changes it, and removes it", async ({ page, hub }) => {
  await button(page, "Add a tab").click();
  await expect(button(page, "Add the tab")).toBeDisabled();
  await page.getByLabel("Name of the tab").fill("Bob");
  await button(page, "Show Messages").click();
  await button(page, "Show SMS").click();
  await button(page, "Add the tab").click();
  await expect(button(page, "Bob")).toHaveAttribute("aria-pressed", "true");
  await expect(list(page)).toContainText("in the train");
  await expect(list(page)).not.toContainText("The demo is at 15:00");
  await button(page, "Change the tab Bob").click();
  await page.getByLabel("Name of the tab").fill("Old");
  await page.getByRole("switch", { name: "Only what is new" }).click();
  await button(page, "Save the tab").click();
  await expect(button(page, "Old")).toBeVisible();
  expect((await hub.call("GetSettings")).settings.activityTabs).toEqual([
    { name: "Old", kinds: ["ACTIVITY_KIND_MESSAGE"], networks: ["sms"], onlyUnread: true },
  ]);
  await button(page, "Mark all as read").click();
  await expect(page.getByText("Nothing here.")).toBeVisible();
  await button(page, "Change the tab Old").click();
  await button(page, "Remove the tab").click();
  await expect(button(page, "Old")).toHaveCount(0);
  await button(page, "Activity settings").click();
  await expect(page.getByRole("heading", { name: "Notifications" })).toBeVisible();
});
