import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  leaveFirstScreen,
  messages,
  nextMessage,
  openNetwork,
  openSettings,
  select,
  startMailServer,
  test,
} from "./hub.ts";

const onNetworks = async (hub: Hub, ...networks: string[]): Promise<string[]> =>
  (await hub.call("ListAccounts")).accounts
    .filter((a: Json) => a.id && networks.includes(a.network))
    .map((a: Json) => a.id);

/** Makes the spaces Work and Private, and opens Private. */
async function twoSpaces(hub: Hub) {
  const save = async (name: string, ...networks: string[]) =>
    (await hub.call("SaveSpace", { space: { name, accountIds: await onNetworks(hub, ...networks) } })).space;
  const work = await save("Work", "slack", "email");
  const home = await save("Private", "whatsapp", "sms", "telegram");
  await hub.call("OpenSpace", { spaceId: home.id });
  return { work, home };
}

const chat = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const title = (page: Page, name: string) => button(page, `Space: ${name}. Change`);

/** Opens a space from the menu on top of the chat list. */
async function change(page: Page, from: string, to: string) {
  await title(page, from).click();
  await button(page, to).click();
  await expect(title(page, to)).toBeVisible();
}

const large = { width: 1360, height: 900 };
const small = { width: 390, height: 844 };

test.use({ viewport: large });

test("the user makes the spaces, and gives them the accounts", async ({ page, hub }, info) => {
  // Without a space, nothing on top of the list opens a menu.
  await expect(page.getByRole("heading", { name: "Tutti", exact: true })).toBeVisible();
  await page.keyboard.press("ControlOrMeta+Shift+S");
  await expect(page.getByRole("menu")).toHaveCount(0);

  await openSettings(page, "Spaces");
  // A new space has a name at once, and its row changes it.
  await button(page, "Add a space").dblclick();
  await expect(button(page, "Work").first()).toBeVisible();
  await expect(button(page, "Private").first()).toBeVisible();
  await expect(dialog(page)).toHaveCount(0);
  await expect(button(page, "Work").first()).toContainText("No accounts");
  const slack = page.getByRole("group", { name: "Space of Slack, First account" });
  await slack.getByRole("button", { name: "Work" }).click();
  await slack.getByRole("button", { name: "Private" }).click();
  await expect(slack.getByRole("button", { name: "Private" })).toHaveAttribute("aria-pressed", "true");
  await expect(slack.getByRole("button", { name: "Work" })).toHaveAttribute("aria-pressed", "true");
  await slack.getByRole("button", { name: "Private" }).click();
  await expect(slack.getByRole("button", { name: "Private" })).toHaveAttribute("aria-pressed", "false");
  await expect(button(page, "Work").first()).toContainText("1 account");

  await page.getByRole("group", { name: "Outside its hours" }).getByText("A number").click();
  await page.getByRole("switch", { name: "Show “Everything” in the menu" }).click();
  const saved = async () => (await hub.call("GetSettings")).settings;
  await expect.poll(saved).toMatchObject({ closedSpace: "CLOSED_SPACE_NUMBER", hideEverything: true });
  await page.screenshot({ path: info.outputPath("page.png"), animations: "disabled" });
  await page.setViewportSize(small);
  await page.screenshot({ path: info.outputPath("page-phone.png"), animations: "disabled" });
  await page.setViewportSize(large);
  await button(page, "Reset this page").click();
  await expect.poll(async () => (await saved()).closedSpace).toBeUndefined();

  // The page of the network has the same choice.
  await button(page, "Networks").click();
  await button(page, /^Telegram\. /).click();
  await page.getByRole("group", { name: "Space of First account" }).getByText("Private").click();
  await button(page, "Spaces").click();
  await expect(button(page, "Private").first()).toContainText("1 account");

  await button(page, "Private").first().click();
  await dialog(page).getByLabel("Name").fill("Home");
  await dialog(page).getByLabel("Name").press("Enter");
  await expect(button(page, "Home").first()).toContainText("1 account");
  await button(page, "Home").first().click();
  await button(page, "Delete the space").click();
  await expect(button(page, "Home")).toHaveCount(0);
});

test("a space shows only its accounts, and the menu changes it", async ({ page, hub }, info) => {
  await twoSpaces(hub);
  await expect(title(page, "Private")).toBeVisible();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await expect(chat(page, "Carol Diaz")).toHaveCount(0);
  await title(page, "Private").click();
  await expect(page.getByRole("menu", { name: "Spaces" })).toContainText("Both together");
  await page.mouse.move(900, 600);
  await expect(title(page, "Private")).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  await page.screenshot({ path: info.outputPath("menu.png"), animations: "disabled" });
  const menu = page.getByRole("menu", { name: "Spaces" });
  expect(await menu.boundingBox()).toEqual({ x: 12, y: 58, width: 312, height: 243 });
  await expect(menu.getByText("Work", { exact: true })).toHaveCSS("font-family", /_semibold/);
  await button(page, "Work").click();
  await expect(chat(page, "Carol Diaz")).toBeVisible();
  await expect(chat(page, "Bob Chen")).toHaveCount(0);
  await page.keyboard.press("ControlOrMeta+Shift+S");
  await button(page, "Everything").click();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await expect(chat(page, "Carol Diaz")).toBeVisible();

  // The sheet of a phone has no cross. A press beside it closes it.
  await page.setViewportSize(small);
  await title(page, "Everything").click();
  const sheet = page.getByRole("dialog", { name: "Spaces", exact: true });
  await expect(sheet.getByRole("button", { name: "Close" })).toHaveCount(0);
  const work = await sheet.getByRole("button", { name: "Work" }).boundingBox();
  expect(work).toMatchObject({ x: 10, width: 370, height: 64 });
  await page.screenshot({ path: info.outputPath("sheet.png"), animations: "disabled" });
  await page.mouse.click(200, 100);
  await expect(sheet).toHaveCount(0);
  await page.setViewportSize(large);

  // A folded list opens with the menu, one time.
  await button(page, "Fold the chat list").click();
  await title(page, "Everything").click();
  await expect.poll(() => menu.boundingBox()).toEqual({ x: 12, y: 58, width: 312, height: 243 });
  await button(page, "Private").click();
  await expect(chat(page, "Bob Chen")).toBeVisible();
  await expect(chat(page, "Carol Diaz")).toHaveCount(0);
  await openSettings(page, "Spaces");
  await button(page, "Chats").click();
  await expect(title(page, "Private")).toBeVisible();
  await expect(menu).toHaveCount(0);
  await button(page, "Fold the chat list").click();
  await page.keyboard.press("ControlOrMeta+Shift+S");
  await expect(menu).toBeVisible();
  await page.keyboard.press("Escape");

  await page.setViewportSize(small);
  await title(page, "Private").click();
  await expect(dialog(page)).toContainText("Everything");
  await page.screenshot({ path: info.outputPath("menu-phone.png"), animations: "disabled" });
  await button(page, "Accounts and hours").click();
  await expect(page.getByText("Your spaces", { exact: true })).toBeVisible();
});

test("a person in two spaces shows one half at a time", async ({ page, hub }, info) => {
  const { chats } = await hub.call("ListChats");
  const [first, second] = ["WhatsApp", "Slack"].map(
    (n) => chats.find((c: Json) => c.title === "Alice Martin" && c.lastNetwork === n.toLowerCase()).personId,
  );
  await hub.call("MergePersons", { keepPersonId: first, mergePersonId: second });
  await twoSpaces(hub);
  await chat(page, "Alice Martin").first().click();
  const elsewhere = page.getByText("Slack with Alice is in Work.", { exact: true });
  await expect(elsewhere).toBeVisible();
  const words = await elsewhere.boundingBox();
  const way = await button(page, "Open in Work").getByText("Open in Work").boundingBox();
  expect(Math.round((way?.x ?? 0) - (words?.x ?? 0) - (words?.width ?? 0))).toBe(14);
  await expectTarget(page, "WhatsApp");
  await expect(messages(page)).not.toContainText("The demo is at 15:00.");
  await nextMessage(page).click();
  await expect(button(page, "Send with Slack")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.screenshot({ path: info.outputPath("person.png"), animations: "disabled" });
  await page.setViewportSize(small);
  await expect(elsewhere).toBeVisible();
  await page.screenshot({ path: info.outputPath("person-phone.png"), animations: "disabled" });
  await page.setViewportSize(large);
  await button(page, "Open in Work").click();
  await expect(messages(page)).toContainText("The demo is at 15:00.");
  await expect(messages(page)).not.toContainText("Did you see the photos");
  await expectTarget(page, "Slack");
});

test("the chats without a section are everything only without an open space", async ({ page, hub }) => {
  // Each space has its own pinned chats.
  const pinBob = async () => {
    const { personId } = (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bob Chen");
    await hub.call("SetChatFlags", { personId, flags: { pinned: true } });
  };
  await pinBob();
  await expect(button(page, "Everything else chats")).toBeVisible();
  await twoSpaces(hub);
  await pinBob();
  await expect(button(page, "Chats").and(page.locator("[aria-expanded]"))).toBeVisible();
  await expect(button(page, "Everything else chats")).toHaveCount(0);
  await chat(page, "Dan Okafor").click();
  await button(page, "Chat options").click();
  await button(page, "Section: Chats").click();
  await expect(
    page.getByRole("menu", { name: "Section" }).getByRole("button", { name: "Chats" }),
  ).toBeVisible();
});

test("only the places with news are strong", async ({ page, hub }) => {
  const weight = (name: string) => button(page, name).first().getByText(name, { exact: true });
  await expect(weight("Activity")).toHaveCSS("font-family", /_semibold/);
  await hub.call("MarkActivityRead");
  await expect(weight("Activity")).toHaveCSS("font-family", /_regular/);
  await expect(weight("Assistant")).toHaveCSS("font-family", /_regular/);
});

test("a team of a different space leaves the screen", async ({ page, hub }) => {
  const { work } = await twoSpaces(hub);
  await chat(page, "Climbing gear").click();
  await expect(messages(page)).toContainText("I have a spare rope.");
  await hub.call("OpenSpace", { spaceId: work.id });
  await expect(messages(page)).toHaveCount(0);
  await expect(title(page, "Work")).toBeVisible();
});

test("the search page looks in the open space, in the other one, or in both", async ({ page, hub }, info) => {
  await twoSpaces(hub);
  await expect(title(page, "Private")).toBeVisible();
  await hub.call("Receive", {
    network: "slack",
    fromAddress: "U0CAROL",
    body: "The plan",
    files: [{ name: "Office plan.txt", mediaType: "text/plain", data: "aGVsbG8=" }],
  });
  const list = page.getByLabel("Find a chat");
  const search = page.getByLabel("Search everything");
  await list.fill("mockups");
  await list.press("Enter");
  await expect(page.getByText("Nothing has “mockups”")).toBeVisible();
  const where = page.getByRole("group", { name: "Where to search" });
  await expect(where.getByRole("button")).toHaveText(["Work", "Private", "Both"]);
  await expect(where.getByRole("button", { name: "Private" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByText("1 more in Work")).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByText("1 more in Work")).toBeVisible();
  await page.screenshot({ path: info.outputPath("search-phone.png") });
  await page.setViewportSize({ width: 1360, height: 860 });
  await expect(page.getByText("1 more in Work")).toBeVisible();
  await page.screenshot({ path: info.outputPath("search.png") });
  await expect(button(page, "Show both")).toHaveCSS("padding-left", "9px");
  await button(page, "Show both").click();
  await expect(where.getByRole("button", { name: "Both" })).toHaveAttribute("aria-pressed", "true");
  await expect(button(page, "Show both")).toBeHidden();
  await button(page, "Carol Diaz: I pushed the new mockups.").click();
  await expect(title(page, "Work")).toBeVisible();
  await expect(messages(page)).toContainText("I pushed the new mockups.");

  // A chat opens too, in its own space.
  await list.fill("bob");
  await list.press("Enter");
  await where.getByRole("button", { name: "Private" }).click();
  await page.getByRole("list", { name: "People" }).getByRole("button", { name: "Bob Chen" }).click();
  await expect(title(page, "Private")).toBeVisible();
  await expect(messages(page)).toContainText("I am in the train");

  // The viewer cannot show a file of a closed space, so its chat opens.
  await list.fill("office");
  await list.press("Enter");
  await expect(search).toHaveValue("office");
  await button(page, "Show both").click();
  await page
    .getByRole("list", { name: "Files" })
    .getByRole("button", { name: /^Office plan.txt/ })
    .click();
  await expect(title(page, "Work")).toBeVisible();
  await expect(messages(page)).toContainText("The plan");
});

test("the search tells the results of an account without a space", async ({ page, hub }) => {
  const { home } = await twoSpaces(hub);
  const [telegram] = await onNetworks(hub, "telegram");
  const accountIds = home.accountIds.filter((id: string) => id !== telegram);
  await hub.call("SaveSpace", { space: { ...home, accountIds } });
  await hub.call("Receive", {
    network: "telegram",
    fromAddress: "@dan",
    fromName: "Dan Okafor",
    body: "The marmalade is ready.",
  });
  await page.getByLabel("Find a chat").fill("marmalade");
  await page.getByLabel("Find a chat").press("Enter");
  await expect(page.getByText("1 more elsewhere")).toBeVisible();
});

test("a closed space shows nothing, a dot, or a number", async ({ page, hub }, info) => {
  await twoSpaces(hub);
  await title(page, "Private").click();
  await expect(button(page, "Work")).toHaveText("Work2 accounts");
  await page.keyboard.press("Escape");
  const show = async (closedSpace: string) => {
    const { settings } = await hub.call("GetSettings");
    await hub.call("UpdateSettings", { settings: { ...settings, closedSpace } });
  };
  await show("CLOSED_SPACE_DOT");
  await expect(title(page, "Private").locator('[data-dot="space"]')).toBeVisible();
  await show("CLOSED_SPACE_NUMBER");
  await expect(title(page, "Private")).toHaveText(/^Private\d$/);
  await title(page, "Private").click();
  await expect(button(page, "Work")).toHaveText(/^Work2 accounts\d$/);
  await page.screenshot({ path: info.outputPath("number.png"), animations: "disabled" });
});

test("a message that was not sent shows in each space", async ({ page, hub }, info) => {
  const { chats } = await hub.call("ListChats");
  const carol = chats.find((c: Json) => c.title === "Carol Diaz");
  await hub.call("SetBehavior", { network: "slack", sendError: "no connection" });
  const [accountId] = await onNetworks(hub, "slack");
  await hub.call("SendMessage", { personId: carol.personId, network: "slack", accountId, body: "late" });
  await twoSpaces(hub);
  const notice = page.getByRole("region", { name: "Not sent in Work" });
  await expect(notice).toContainText("1 message was not sent in Work");
  await expect(notice.locator("> *")).toHaveCSS("border-color", "rgb(196, 197, 194)");
  await page.screenshot({ path: info.outputPath("not-sent.png"), animations: "disabled" });
  await notice.getByRole("button", { name: "Open in Work" }).click();
  await expect(title(page, "Work")).toBeVisible();
  await expect(notice).toHaveCount(0);
  await expect(chat(page, "Carol Diaz")).toBeVisible();
});

test("a space can ask for the passkey", async ({ page, hub }) => {
  await twoSpaces(hub);
  await openSettings(page, "Spaces");
  const asks = page.getByRole("switch", { name: "Ask for my passkey to open Work" });
  await asks.click();
  await expect(page.getByText("set a passphrase before a space asks for your passkey")).toBeVisible();
  await hub.call("SetPassphrase", { new: "correct horse" });
  await asks.click();
  await expect(asks).toHaveAttribute("aria-checked", "true");
  await page.reload();

  await title(page, "Private").click();
  await button(page, "Work").click();
  const door = page.getByRole("dialog", { name: "Open Work" });
  await door.getByLabel("Passphrase").fill("correct horse");
  await door.getByRole("button", { name: "Unlock" }).click();
  await expect(title(page, "Work")).toBeVisible();
  await expect(chat(page, "Carol Diaz")).toBeVisible();

  await button(page, "Lock hidden chats").click();
  await expect(page.getByText("Work asks for your passkey.")).toBeVisible();
  await expect(chat(page, "Carol Diaz")).toHaveCount(0);
  await button(page, "Open Work").click();
  await door.getByLabel("Passphrase").fill("correct horse");
  await door.getByRole("button", { name: "Unlock" }).click();
  await expect(chat(page, "Carol Diaz")).toBeVisible();
});

test("a draft stays while its space is closed", async ({ page, hub }) => {
  await twoSpaces(hub);
  await chat(page, "Bob Chen").click();
  await page.getByRole("textbox", { name: /^Message/ }).fill("I call you at six");
  await change(page, "Private", "Work");
  await expect(chat(page, "Carol Diaz")).toBeVisible();
  await page.reload();
  await change(page, "Work", "Private");
  await chat(page, "Bob Chen").click();
  await expect(page.getByRole("textbox", { name: /^Message/ })).toHaveValue("I call you at six");
});

test("the draft of a chat that hides in its space leaves the disk", async ({ page, hub }) => {
  const { work, home } = await twoSpaces(hub);
  const disk = () => page.evaluate(() => localStorage.getItem("tutti-drafts") ?? "");
  await change(page, "Private", "Everything");
  await chat(page, "Bob Chen").click();
  const { personId } = (await hub.call("ListChats")).chats.find((c: Json) => c.title === "Bob Chen");
  await page.getByRole("textbox", { name: /^Message/ }).fill("I call you at six");
  await expect.poll(disk).toContain("I call you at six");
  await change(page, "Everything", "Private");
  await expect.poll(disk).toContain(home.id);
  await hub.call("SetPassphrase", { new: "correct horse" });
  // A different device hides the chat while this one is closed.
  await page.goto("about:blank");
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await page.goto(hub.url);
  await expect(title(page, "Private")).toBeVisible();
  await expect.poll(disk).not.toContain("I call you at six");
  await hub.call("OpenSpace", { spaceId: work.id });
  await expect(chat(page, "Carol Diaz")).toBeVisible();
  expect(await disk()).not.toContain("I call you at six");
});

test("a space without an account is not the first screen", async ({ page, hub }) => {
  const { space } = await hub.call("SaveSpace", { space: { name: "Later" } });
  await hub.call("OpenSpace", { spaceId: space.id });
  await expect(title(page, "Later")).toBeVisible();
  await expect(page.getByText("No chats yet.")).toBeVisible();
  await expect(page.getByText("Connect your first network")).toHaveCount(0);
});

test.describe("with real accounts", () => {
  test.use({ simulated: false });

  test("Tutti asks where a new account goes", async ({ page, hub }, info) => {
    const server = await startMailServer();
    try {
      await twoSpaces(hub);
      await leaveFirstScreen(page);
      await openSettings(page, "Networks");
      await button(page, "Add an account").first().click();
      await dialog(page).getByRole("button", { name: /^IRC/ }).click();
      await button(page, "Sign in to IRC").click();
      await page.getByLabel("Server", { exact: true }).fill(server.irc);
      await page.getByLabel("Nickname", { exact: true }).fill("sam");
      await page.getByLabel("Password of the nickname").fill(server.password);
      await button(page, "Connect IRC").last().click();
      const question = page.getByRole("region", { name: "Where does this account go?" });
      await expect(button(page, /^IRC\. Connected/)).toBeVisible();
      await button(page, "Chats").click();
      await expect(question).toContainText("IRC, sam");
      // The question waits also when the user looks at one more account.
      await openSettings(page, "Networks");
      await button(page, "Add an account").first().click();
      await dialog(page).getByRole("button", { name: "Close" }).click();
      await button(page, "Chats").click();
      await expect(question).toContainText("IRC, sam");
      await page.screenshot({ path: info.outputPath("question.png"), animations: "disabled" });
      await question.getByRole("button", { name: "Both" }).click();
      await expect(question).toHaveCount(0);
      await openNetwork(page, "IRC");
      const spaces = page.getByRole("group", { name: /^Space of / });
      await expect(spaces.getByRole("button", { name: "Work" })).toHaveAttribute("aria-pressed", "true");
      await expect(spaces.getByRole("button", { name: "Private" })).toHaveAttribute("aria-pressed", "true");
      await page.screenshot({ path: info.outputPath("network.png"), animations: "disabled" });
    } finally {
      server.stop();
    }
  });
});

/** The time of the hub some minutes from now, as the clock of the page shows it. */
const inMinutes = (minutes: number) => new Date(Date.now() + minutes * 60_000);
const text = (d: Date) => d.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" }).toLowerCase();
const minuteOf = (d: Date) => d.getHours() * 60 + d.getMinutes();
const everyDay = [0, 1, 2, 3, 4, 5, 6];

test("the Enter key leaves the field, so a second one makes no second space", async ({ page }) => {
  await openSettings(page, "Spaces");
  await button(page, "Add a space").click();
  await button(page, "Work").first().click();
  let requests = 0;
  const answer = Promise.withResolvers<void>();
  await page.route("**/SaveSpace", async (r) => {
    requests++;
    await answer.promise;
    await r.continue();
  });
  const name = dialog(page).getByLabel("Name");
  await name.fill("Office");
  await page.keyboard.press("Enter");
  await expect(name).not.toBeFocused();
  await page.keyboard.press("Enter");
  answer.resolve();
  await expect(dialog(page)).toHaveCount(0);
  expect(requests).toBe(1);
});

test("the user gives a space its hours", async ({ page, hub }, info) => {
  const { work } = await twoSpaces(hub);
  await openSettings(page, "Notifications");
  await expect(button(page, "Hours of Work")).toContainText("No hours yet");
  await button(page, "Hours of Work").click();
  const days = page.getByRole("group", { name: "Days of Work" });
  await expect(page.getByRole("switch", { name: "Switch by itself" })).toHaveCount(0);
  for (const day of ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday"])
    await days.getByRole("button", { name: day }).click();
  await expect(button(page, "Work").first()).toContainText("2 accounts, weekdays 09:00 to 18:00");
  await expect(button(page, "Private").first()).toContainText("3 accounts, the rest of the time");
  await select(page, "To, Work", "17:30");
  await page.getByRole("switch", { name: "Switch by itself" }).click();
  const saved = async () => (await hub.call("ListSpaces")).spaces[0].hours;
  await expect
    .poll(saved)
    .toEqual({ weekdays: [1, 2, 3, 4, 5], startMinute: 540, endMinute: 1050, switches: true });
  await page.screenshot({ path: info.outputPath("hours.png"), animations: "disabled" });
  await page.setViewportSize(small);
  await page.screenshot({ path: info.outputPath("hours-phone.png"), animations: "disabled", fullPage: true });
  await page.setViewportSize(large);

  // Each space can have hours. The form of a space has them too.
  await button(page, "Private").first().click();
  await dialog(page).getByRole("button", { name: "Saturday" }).click();
  await select(page, "From, Private", "10:00");
  await button(page, "Save").click();
  await expect(button(page, "Private").first()).toContainText("3 accounts, Sat 10:00 to 18:00");
  await expect(page.getByText("Hours of Private", { exact: true })).toBeVisible();

  // The times stay when the last day goes, until the user selects a different one.
  const privateDays = page.getByRole("group", { name: "Days of Private" });
  await privateDays.getByRole("button", { name: "Saturday" }).click();
  await expect(button(page, "Private").first()).toContainText("3 accounts, the rest of the time");
  await privateDays.getByRole("button", { name: "Sunday" }).click();
  await expect(button(page, "Private").first()).toContainText("3 accounts, Sun 10:00 to 18:00");
  await button(page, "Add a space").click();
  await button(page, "Side project").first().click();
  await dialog(page).getByLabel("Name").fill("Club");
  await dialog(page).getByLabel("Name").press("Enter");
  await expect(button(page, "Club").first()).toContainText("No accounts, the rest of the time");
  await button(page, "Add a space").click();
  await expect(button(page, "Side project").first()).toContainText("No accounts, no hours yet");

  await button(page, "Chats").click();
  await title(page, "Private").click();
  await expect(button(page, "Work")).toHaveText("Work2 accounts. Weekdays, 09:00 to 17:30");
  expect(work.hours?.weekdays ?? []).toEqual([]);
});

/** Work ended some minutes ago. Private is open now. */
async function workEnded(hub: Hub) {
  const { work, home } = await twoSpaces(hub);
  const [start, end] = [inMinutes(-120), inMinutes(-5)];
  const hours = {
    weekdays: everyDay,
    startMinute: minuteOf(start),
    endMinute: minuteOf(end),
    switches: true,
  };
  await hub.call("SaveSpace", { space: { ...work, hours } });
  await hub.call("OpenSpace", { spaceId: work.id });
  await hub.sql("UPDATE settings SET space_since = now() - interval '1 hour'");
  await hub.call("SetTimeZone", { timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone });
  return { work, home, start, end };
}

test("at the end of its hours a space closes, and the user can stay", async ({ page, hub }, info) => {
  const { start, end } = await workEnded(hub);
  // Some minutes after midnight, the last start was yesterday.
  const nextStart = minuteOf(start) > minuteOf(new Date()) ? "today" : "tomorrow";
  const bar = page.getByRole("status").filter({ hasText: "You are in" });
  await expect(title(page, "Private")).toBeVisible();
  await expect(bar).toContainText(`${text(end)}. You are in Private now.`);
  await expect(bar).toContainText(`Work is quiet until ${nextStart}, ${text(start)}.`);
  await page.screenshot({ path: info.outputPath("bar.png"), animations: "disabled" });
  await page.setViewportSize(small);
  await page.screenshot({ path: info.outputPath("bar-phone.png"), animations: "disabled" });
  // The bar is above the navigation, and the list continues behind it. Its end comes above the bar.
  const nav = await page.getByRole("navigation", { name: "Main" }).boundingBox();
  const place = await bar.boundingBox();
  expect(Math.round((nav?.y ?? 0) - (place?.y ?? 0) - (place?.height ?? 0))).toBe(16);
  const list = page.getByRole("list", { name: "Chats" });
  await chat(page, "Bob Chen").hover();
  await page.mouse.wheel(0, 2000);
  const bottom = async () => {
    const box = await list.boundingBox();
    return (box?.y ?? 0) + (box?.height ?? 0);
  };
  await expect.poll(bottom).toBeLessThanOrEqual(place?.y ?? 0);
  await chat(page, "Bob Chen").click();
  await expect(bar).toHaveCount(0); // It does not cover the text field of a chat.
  await page.setViewportSize(large);
  await bar.getByRole("button", { name: "Stay in Work" }).click();
  await expect(title(page, "Work")).toBeVisible();
  await expect(bar).toHaveCount(0);

  await workEnded(hub);
  await button(page, "Fold the chat list").click();
  await bar.getByRole("button", { name: "OK" }).click();
  await expect(bar).toHaveCount(0);
  await expect(button(page, "Space: Private. Change")).toBeVisible();
});

test("a space opens at the start of its hours", async ({ page, hub }) => {
  const { work } = await twoSpaces(hub);
  const [start, end] = [inMinutes(-5), inMinutes(120)];
  const hours = {
    weekdays: everyDay,
    startMinute: minuteOf(start),
    endMinute: minuteOf(end),
    switches: true,
  };
  await hub.call("SaveSpace", { space: { ...work, hours } });
  await hub.sql("UPDATE settings SET space_since = now() - interval '1 hour'");
  await hub.call("SetTimeZone", { timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone });
  const bar = page.getByRole("status").filter({ hasText: "You are in" });
  await expect(bar).toContainText(`${text(start)}. You are in Work now.`);
  await expect(bar).toContainText(`Work ends at ${text(end)}.`);
  await expect(bar.getByRole("button", { name: "Stay in Private" })).toBeVisible();
});

test("a forward to the other space asks each time", async ({ page, hub }, info) => {
  await twoSpaces(hub);
  await change(page, "Private", "Work");
  await chat(page, "Carol Diaz").click();
  const message = messages(page).getByRole("article").filter({ hasText: "mockups" }).first();
  await message.hover();
  await message.getByRole("button", { name: "Forward" }).click();
  const sheet = dialog(page);
  await expect(sheet.getByRole("checkbox", { name: /^Bob Chen/ })).toHaveCount(0);
  await sheet.getByRole("button", { name: "Send to Private" }).click();
  await sheet.getByLabel("Find a person or a team").fill("bob");
  await sheet.getByRole("checkbox", { name: /^Bob Chen/ }).click();
  const send = sheet.getByRole("button", { name: "Forward the message" });
  await send.click();
  const question = sheet.getByRole("alert", { name: "Send this from Private?" });
  await expect(question).toContainText(/The message is from Work\. Bob gets it by \w+\./);
  await page.screenshot({ path: info.outputPath("forward.png"), animations: "disabled" });
  const before = (await hub.call("ListSent")).messages?.length ?? 0;
  await question.getByRole("button", { name: "Cancel" }).click();
  await send.click();
  // Different receivers need a new question.
  await sheet.getByLabel("Find a person or a team").fill("alice");
  await sheet.getByRole("checkbox", { name: "Alice Martin, WhatsApp" }).click();
  await expect(question).toHaveCount(0);
  await sheet.getByRole("checkbox", { name: "Alice Martin, WhatsApp" }).click();
  await send.click();
  await question.getByRole("button", { name: "Send" }).click();
  await expect(sheet).toHaveCount(0);
  await expect.poll(async () => (await hub.call("ListSent")).messages?.length ?? 0).toBe(before + 1);
});

test("the user selects a team of a closed space that can always reach the user", async ({ page, hub }) => {
  const { chats } = await hub.call("ListChats");
  const member = (title: string) => ({ personId: chats.find((c: Json) => c.title === title).personId });
  await hub.call("CreateTeam", {
    name: "Climbers",
    acceptRelay: true,
    members: [member("Bob Chen"), member("Carol Diaz")],
  });
  await twoSpaces(hub);
  await openSettings(page, "Spaces");
  const row = button(page, /^Who can still reach you/);
  await row.click();
  const team = dialog(page).getByRole("button", { name: "Climbers", exact: true });
  await team.click();
  await expect(row).toContainText("Climbers");
  await team.click();
  await expect(row).toContainText("Nobody");
});

test("a person who can always reach the user tells in each space", async ({ page, hub }) => {
  const { work } = await twoSpaces(hub);
  await page.addInitScript(() => {
    const shown: unknown[] = [];
    Object.assign(window, { shown });
    document.hasFocus = () => false;
    // This browser never permits a notification.
    Object.defineProperty(Notification, "permission", { get: () => "granted" });
    ServiceWorkerRegistration.prototype.showNotification = async (title, options) => {
      shown.push({ title, ...options });
    };
  });
  const { settings } = await hub.call("GetSettings");
  const notifications = { buttons: ["BANNER_BUTTON_REPLY", "BANNER_BUTTON_ARCHIVE"] };
  await hub.call("UpdateSettings", { settings: { ...settings, notifications } });
  await page.reload();
  await openSettings(page, "Spaces");
  await button(page, /^Who can still reach you/).click();
  // Carol is in Work, and Private is open.
  await dialog(page).getByRole("button", { name: "Carol Diaz", exact: true }).click();
  await dialog(page).getByRole("button", { name: "Close" }).click();
  await expect(button(page, /^Who can still reach you/)).toContainText("Carol Diaz");

  await button(page, "Chats").click();
  await hub.call("Receive", { network: "slack", fromAddress: "U0CAROL", body: "It is urgent." });
  // biome-ignore lint/suspicious/noExplicitAny: The test adds this list to the page.
  const shown = (): Promise<Json[]> => page.evaluate(() => (window as any).shown);
  await expect.poll(async () => (await shown()).length).toBe(1);
  const [banner] = await shown();
  expect(banner).toMatchObject({
    title: "Carol Diaz",
    body: "It is urgent.",
    actions: [{ action: "reply" }],
  });
  expect(banner.data.target).toMatch(new RegExp(`^personId/[^/]+/${work.id}$`));
  await expect(title(page, "Private")).toBeVisible();
  await page.evaluate(
    (target) =>
      navigator.serviceWorker.dispatchEvent(
        new MessageEvent("message", { data: { target, button: "reply" } }),
      ),
    banner.data.target,
  );
  await expect(title(page, "Work")).toBeVisible();
  await expect(messages(page)).toContainText("It is urgent.");
  await expect(page.getByLabel("Message", { exact: true })).toBeFocused();
});
