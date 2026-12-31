import type { Page } from "@playwright/test";
import { button, expect, type Hub, messages, startMailServer, test } from "./hub.ts";

const region = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const group = (page: Page, name: string) => page.getByRole("group", { name, exact: true });
const phone = { width: 390, height: 844 };
const incoming = "Your old messages are coming in";

/** Saves a longer period for some networks. The import starts after a minute, so it does not end in a test. */
const importYear = async (hub: Hub, ...networks: string[]) => {
  const { settings } = await hub.call("GetSettings");
  const networkRules = Object.fromEntries(networks.map((n) => [n, { importDays: 365 }]));
  await hub.call("UpdateSettings", { settings: { ...settings, networkRules } });
};

test.describe("a new user", () => {
  test.use({ simulated: false });

  test("connects each network in its row, and gives it a space", async ({ page, hub }, info) => {
    const server = await startMailServer();
    try {
      const zulip = region(page, "Zulip");
      const irc = region(page, "IRC");
      await expect(page.getByRole("heading", { name: "Connect your first network" })).toBeVisible();
      await expect(button(page, "Open Tutti")).toHaveCount(0);
      await button(page, "Connect Zulip").click();
      await page.getByLabel("Address of your Zulip").fill(server.zulip);
      await page.getByLabel("Your email address in Zulip").fill(server.address);
      await page.getByLabel("API key", { exact: true }).fill(server.password);
      await button(page, "Connect Zulip").last().click();
      await expect(page.getByRole("dialog")).toHaveCount(0);
      await expect(zulip).toContainText("Connected. Which space?");
      await expect(page.getByRole("heading", { name: "Add another, or start" })).toBeVisible();
      await expect(page.getByText("1 network", { exact: true })).toBeVisible();
      // Zulip is for work, until the user says something different.
      const space = (name: string) => group(page, "Space of Zulip").getByRole("button", { name });
      await expect(space("Work")).toHaveAttribute("aria-pressed", "true");
      await space("Private").click();
      await expect(space("Private")).toHaveAttribute("aria-pressed", "true");

      await button(page, "Connect IRC").click();
      await page.getByLabel("Server", { exact: true }).fill(server.irc);
      await page.getByLabel("Nickname", { exact: true }).fill("sam");
      await page.getByLabel("Password of the nickname").fill(server.password);
      await page.getByLabel("Channels").fill("#tutti");
      await button(page, "Connect IRC").last().click();
      await expect(irc).toContainText("Connected. Which space?");
      await expect(page.getByText("2 networks", { exact: true })).toBeVisible();
      await page.screenshot({ path: info.outputPath("first.png") });
      await page.setViewportSize(phone);
      await page.screenshot({ path: info.outputPath("first-phone.png") });
      await page.setViewportSize({ width: 1360, height: 860 });

      await button(page, "Open Tutti").click();
      await expect(page.getByRole("heading", { name: incoming })).toBeVisible();
      await expect(zulip).toContainText("Coming in");
      await expect.poll(async () => (await hub.call("ListSpaces")).spaces[1].accountIds?.length).toBe(2);
      const { spaces } = await hub.call("ListSpaces");
      expect(
        spaces.map((s: { name: string; accountIds?: string[] }) => [s.name, s.accountIds?.length]),
      ).toEqual([
        ["Work", undefined],
        ["Private", 2],
      ]);
      await page.getByRole("button", { name: /^Alice Martin/ }).click();
      await expect(messages(page)).toContainText("Did you see the new release?");
    } finally {
      server.stop();
    }
  });
});

test("the old messages have a page with the progress, the period, and a pause", async ({
  page,
  hub,
}, info) => {
  await expect(button(page, "Old messages are coming in")).toHaveCount(0);
  await importYear(hub, "sms", "whatsapp", "slack");
  await button(page, "Old messages are coming in").click();
  await expect(page.getByRole("heading", { name: incoming })).toBeVisible();
  // The page tells the same as the card.
  await expect(button(page, "Old messages are coming in")).toHaveCount(0);
  await expect(page.getByText("More chats are coming in")).toBeVisible();
  await expect(region(page, "Email")).toContainText("All here");
  await expect(region(page, "Email")).toContainText(/\d+ messages?, back to \d{4}/);
  await expect(region(page, "SMS")).toContainText(/\d+ of \d+ chats/);
  await expect(region(page, "WhatsApp")).toContainText("Your phone sends them. Keep it online.");
  await expect(region(page, "Slack")).toContainText("Slack allows a few messages a minute.");
  await page.screenshot({ path: info.outputPath("import.png") });

  await button(page, "Pause").click();
  await expect(page.getByRole("heading", { name: "Your old messages are paused" })).toBeVisible();
  await expect(region(page, "SMS")).toContainText("Paused");
  await expect(page.getByText("More chats are coming in")).toHaveCount(0);
  await button(page, "Go on").click();
  await expect(page.getByRole("heading", { name: incoming })).toBeVisible();

  const period = (name: string) => group(page, "How far back").getByRole("button", { name });
  await period("Everything").click();
  await expect(period("Everything")).toHaveAttribute("aria-pressed", "true");
  await expect(region(page, "Email")).toContainText(/\d+ of \d+ chats/);
  await period("1 month").click();
  await expect(page.getByRole("heading", { name: "Your old messages are here" })).toBeVisible();
  await expect(button(page, "Pause")).toHaveCount(0);
  await expect.poll(async () => (await hub.call("GetSettings")).settings.networkRules ?? {}).toEqual({});
});

test("a network without a connection waits", async ({ page, hub }) => {
  await importYear(hub, "sms", "telegram");
  await hub.call("SetBehavior", { network: "sms", linkError: "off" });
  await button(page, "Old messages are coming in").click();
  await expect(region(page, "SMS")).toContainText("Starts when SMS is connected.");
});

test("on a phone, a card on top of the chats opens the page", async ({ page, hub }, info) => {
  await page.setViewportSize(phone);
  await importYear(hub, "sms", "telegram");
  const card = button(page, "Old messages are coming in");
  await expect(card).toContainText(/\d+ of \d+ networks are done\. You can write now\./);
  await expect(card.getByRole("progressbar")).toBeVisible();
  await page.screenshot({ path: info.outputPath("chats.png") });
  await page.getByText("More chats are coming in").scrollIntoViewIfNeeded();
  await page.screenshot({ path: info.outputPath("gray-rows.png") });
  await card.click();
  await expect(page.getByRole("heading", { name: "Old messages", exact: true })).toBeVisible();
  await page.screenshot({ path: info.outputPath("import-phone.png") });
  await button(page, "Pause").click();
  await button(page, "Back").click();
  await expect(button(page, "Old messages are paused")).toBeVisible();
});
