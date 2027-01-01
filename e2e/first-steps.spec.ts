import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, messages, openSettings, startMailServer, test, unfold } from "./hub.ts";

const region = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const group = (page: Page, name: string) => page.getByRole("group", { name, exact: true });
const phone = { width: 390, height: 844 };
const incoming = "Your old messages are coming in";

/** Saves a longer period for some networks. The import starts after a minute, so it does not end in a test. */
const importEverything = async (hub: Hub, ...networks: string[]) => {
  const { settings } = await hub.call("GetSettings");
  const networkRules = Object.fromEntries(networks.map((n) => [n, { importDays: 36500 }]));
  await hub.call("UpdateSettings", { settings: { ...settings, networkRules } });
};

type Server = Awaited<ReturnType<typeof startMailServer>>;

async function connectZulip(page: Page, server: Server) {
  await button(page, "Connect Zulip").click();
  await page.getByLabel("Address of your Zulip").fill(server.zulip);
  await page.getByLabel("Your email address in Zulip").fill(server.address);
  await page.getByLabel("API key", { exact: true }).fill(server.password);
  await button(page, "Connect Zulip").last().click();
  await expect(region(page, "Zulip")).toContainText("Connected. Which space?");
}

async function connectIrc(page: Page, server: Server) {
  await button(page, "Connect IRC").click();
  await page.getByLabel("Server", { exact: true }).fill(server.irc);
  await page.getByLabel("Nickname", { exact: true }).fill("sam");
  await page.getByLabel("Password of the nickname").fill(server.password);
  await page.getByLabel("Channels").fill("#tutti");
  await button(page, "Connect IRC").last().click();
}

/** Changes what the page gets about the accounts of a network. */
const change = (page: Page, network: string, values: () => object) =>
  page.route("**/ListAccounts", async (r) => {
    const answer = await r.fetch();
    const body = await answer.json();
    for (const a of body.accounts) if (a.network === network && a.id) Object.assign(a, values());
    await r.fulfill({ response: answer, json: body });
  });

/** The number of accounts in Work and in Private. */
const inSpaces = async (hub: Hub) =>
  Object.fromEntries(
    ((await hub.call("ListSpaces")).spaces ?? []).map((s: { name: string; accountIds?: string[] }) => [
      s.name,
      s.accountIds?.length ?? 0,
    ]),
  );

test.describe("a new user", () => {
  test.use({ simulated: false });

  test("connects each network in its row, and gives it a space", async ({ page, hub }, info) => {
    const server = await startMailServer();
    try {
      const zulip = region(page, "Zulip");
      const irc = region(page, "IRC");
      await expect(page.getByRole("heading", { name: "Connect your first network" })).toBeVisible();
      await expect(button(page, "Open Tutti")).toHaveCount(0);
      // Nothing else is on the page, until the user opens Tutti.
      await expect(button(page, "Settings")).toHaveCount(0);
      await expect(page.getByLabel("Find a chat")).toHaveCount(0);
      await expect(button(page, "Log out")).toHaveCount(0);
      await connectZulip(page, server);
      await expect(page.getByRole("dialog")).toHaveCount(0);
      // A new start of the page does not end the first screen.
      await page.reload();
      await expect(page.getByRole("heading", { name: "Add another, or start" })).toBeVisible();
      await expect(button(page, "Settings")).toHaveCount(0);
      await expect(page.getByText("1 network", { exact: true })).toBeVisible();
      // Zulip is for work, until the user says something different.
      const space = (name: string) => group(page, "Space of Zulip").getByRole("button", { name });
      await expect(space("Work")).toHaveAttribute("aria-pressed", "true");
      await space("Private").click();
      await expect(space("Private")).toHaveAttribute("aria-pressed", "true");

      await connectIrc(page, server);
      await expect(irc).toContainText("Connected. Which space?");
      await expect(page.getByText("2 networks", { exact: true })).toBeVisible();
      await page.screenshot({ path: info.outputPath("first.png") });
      await page.setViewportSize(phone);
      await page.screenshot({ path: info.outputPath("first-phone.png") });
      await expect(button(page, "Settings")).toHaveCount(0);
      const width = async (of: Locator) => (await of.boundingBox())?.width;
      expect(await width(button(page, "Connect Bluesky"))).toBeCloseTo(93.2, 0);
      expect(await width(button(page, "Open Tutti"))).toBeCloseTo(107.8, 0);
      expect(await width(group(page, "Space of Zulip"))).toBeCloseTo(124.7, 0);
      await page.setViewportSize({ width: 1360, height: 860 });

      await button(page, "Open Tutti").click();
      await expect(page.getByRole("heading", { name: incoming })).toBeVisible();
      await expect(button(page, "Settings")).toBeVisible();
      // The first messages, or already the rest of a year.
      await expect(zulip).toContainText(/Coming in|of 2 chats/);
      await expect.poll(() => inSpaces(hub)).toEqual({ Work: 0, Private: 2 });
      await page.getByRole("button", { name: /^Alice Martin/ }).click();
      await expect(messages(page)).toContainText("Did you see the new release?");
      await page.reload();
      await expect(button(page, "Settings")).toBeVisible();
      await expect(page.getByRole("heading", { name: "Add another, or start" })).toHaveCount(0);
    } finally {
      server.stop();
    }
  });

  test("keeps the choice of a space that is still on its way", async ({ page, hub }) => {
    const server = await startMailServer();
    try {
      await connectZulip(page, server);
      // A server far away.
      await page.route("**/SaveSpace", async (r) => {
        await new Promise((done) => setTimeout(done, 300));
        await r.continue();
      });
      await group(page, "Space of Zulip").getByRole("button", { name: "Private" }).click();
      const saved = page.waitForResponse(
        (r) => r.url().endsWith("/SaveSpace") && r.request().postData()?.includes("accountIds") === true,
      );
      await button(page, "Open Tutti").click();
      await saved;
      await page.waitForTimeout(1500); // A second save follows only when the choice is lost.
      expect(await inSpaces(hub)).toEqual({ Work: 0, Private: 1 });
    } finally {
      server.stop();
    }
  });

  test("gives a space to a network that still connects", async ({ page, hub }) => {
    const server = await startMailServer();
    try {
      await change(page, "irc", () => ({ state: "ACCOUNT_STATE_CONNECTING" }));
      await connectIrc(page, server);
      await expect(region(page, "IRC").getByRole("status")).toHaveText("Connecting");
      await connectZulip(page, server);
      await button(page, "Open Tutti").click();
      await expect.poll(() => inSpaces(hub)).toEqual({ Work: 1, Private: 1 });
    } finally {
      await page.unrouteAll({ behavior: "ignoreErrors" });
      server.stop();
    }
  });

  test("repairs a network that failed, in its row", async ({ page }, info) => {
    const server = await startMailServer();
    let signedOut = false;
    try {
      await change(page, "zulip", () => (signedOut ? { state: "ACCOUNT_STATE_FAILED", signedOut } : {}));
      await connectZulip(page, server);
      server.stop();
      const zulip = region(page, "Zulip");
      await expect(zulip).toContainText("No answer from Zulip", { timeout: 30_000 });
      await page.setViewportSize(phone);
      await page.screenshot({ path: info.outputPath("failed.png") });
      // The next try tells that the login ended. Before it, the row keeps "Try again".
      page.on("request", (r) => {
        signedOut ||= r.url().endsWith("/RetryAccount");
      });
      await zulip.getByRole("button", { name: "Try again" }).click();
      await expect(zulip).toContainText("Signed out");
      await zulip.getByRole("button", { name: "Sign in again" }).click();
      await expect(page.getByRole("dialog", { name: "Connect Zulip" })).toBeVisible();
    } finally {
      await page.unrouteAll({ behavior: "ignoreErrors" });
      server.stop();
    }
  });
});

test("the page of the networks opens the old messages, also when all of them are here", async ({
  page,
}, info) => {
  await openSettings(page, "Networks");
  await page.screenshot({ path: info.outputPath("networks.png") });
  await button(page, /^WhatsApp\. /).click();
  await unfold(page);
  await button(page, "Old messages").click();
  await expect(page.getByRole("heading", { name: "Your old messages are here" })).toBeVisible();
  // A year is the period of a user who selects nothing.
  const periods = group(page, "How far back").getByRole("button");
  await expect(periods).toHaveText(["3 months", "1 year", "Everything"]);
  await expect(periods.nth(1)).toHaveAttribute("aria-pressed", "true");
  await expect(button(page, "Pause")).toHaveCount(0);
  await button(page, "Back").click();
  await expect(page.getByRole("heading", { name: "Your networks" })).toBeVisible();
});

test("the old messages have a page with the progress, the period, and a pause", async ({
  page,
  hub,
}, info) => {
  await expect(button(page, "Old messages are coming in")).toHaveCount(0);
  await importEverything(hub, "sms", "whatsapp", "slack");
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
  await period("1 year").click();
  await expect(page.getByRole("heading", { name: "Your old messages are here" })).toBeVisible();
  await expect(button(page, "Pause")).toHaveCount(0);
  await expect.poll(async () => (await hub.call("GetSettings")).settings.networkRules ?? {}).toEqual({});
});

test("the old messages tell the time, the number, and the space that are left", async ({ page }, info) => {
  const network = (label: string, values: object) => ({
    network: label.toLowerCase(),
    label,
    state: "IMPORT_STATE_RUNNING",
    messages: 3100,
    oldest: "2025-03-01T10:00:00Z",
    chats: 62,
    chatsDone: 41,
    ...values,
  });
  const email = network("Email", {
    state: "IMPORT_STATE_DONE",
    messages: 18200,
    messagesAbout: 18200,
    chats: 9,
    chatsDone: 9,
  });
  let answer: object = {
    bytesAbout: "1600000000",
    imports: [
      email,
      network("Telegram", { minutesLeft: 8, messagesAbout: 9000 }),
      network("WhatsApp", {}),
      network("Slack", { minutesLeft: 118 }),
      network("SMS", { minutesLeft: 1 }),
      network("Teams", { minutesLeft: 60 }),
      network("LinkedIn", { minutesLeft: 4000 }),
    ],
  };
  await page.route("**/ListImports", (r) => r.fulfill({ json: answer }));
  await page.reload();
  await button(page, "Old messages are coming in").click();
  for (const [name, ...texts] of [
    ["Email", "All here", "18 200 messages, back to 2025"],
    ["Telegram", "8 minutes left", "3 100 of about 9 000"],
    ["WhatsApp", "41 of 62 chats"],
    ["Slack", "About 2 hours"],
    ["SMS", "1 minute left"],
    ["Teams", "About 1 hour"],
    ["LinkedIn", "About 3 days"],
  ] as const)
    for (const text of texts) await expect(region(page, name)).toContainText(text);
  await expect(page.getByText("About 1.6 GB on your server.")).toBeVisible();
  await expect(button(page, "Pause")).toBeVisible();
  expect((await button(page, "Pause").boundingBox())?.width).toBeCloseTo(73, 0);
  await page.screenshot({ path: info.outputPath("time-left.png") });

  // One network alone, in the card of a phone.
  answer = { imports: [network("Telegram", {})] };
  await page.setViewportSize(phone);
  await page.reload();
  const card = button(page, "Old messages are coming in");
  await expect(card).toContainText("0 of 1 network is done. You can write now.");
  await card.click();
  await expect(page.getByText("so old messages need little space on your server")).toBeVisible();
  // All the known chats are here, but the network can still find more of them.
  answer = { imports: [network("Telegram", { chats: 5, chatsDone: 5 })] };
  await page.reload();
  await expect(card).toContainText("0 of 1 network is done.");
  await expect(card.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "95");
  answer = { imports: [email, network("Telegram", {})] };
  await page.reload();
  await expect(card).toContainText("1 of 2 networks is done.");
});

test("a network without a connection waits", async ({ page, hub }) => {
  await importEverything(hub, "sms", "telegram");
  await hub.call("SetBehavior", { network: "sms", linkError: "off" });
  await button(page, "Old messages are coming in").click();
  await expect(region(page, "SMS")).toContainText("Starts when SMS is connected.");
});

test("on a phone, a card on top of the chats opens the page", async ({ page, hub }, info) => {
  await page.setViewportSize(phone);
  await importEverything(hub, "sms", "telegram");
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
