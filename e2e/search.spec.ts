import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, messages, test } from "./hub.ts";

const field = (page: Page) => page.getByLabel("Search everything");
const results = (page: Page, name: string) => page.getByRole("list", { name, exact: true });
const tabs = (page: Page) => page.getByRole("group", { name: "What to show" });
const bob = { network: "sms", fromAddress: "+33600000003" };
const ines = { network: "email", fromAddress: "ines@example.com", fromName: "Inès Carrel" };
const plans = { name: "Floor plans.pdf", mediaType: "application/pdf", data: "eA==" };
const notes = { name: "Notes.txt", mediaType: "text/plain", data: "aGVsbG8=" };

/** Presses the keys of the search. Before the page has its chats, no screen gets a key. */
async function openSearch(page: Page) {
  await expect(page.getByRole("list", { name: "Chats", exact: true })).toBeVisible();
  await page.keyboard.press("Alt+Shift+f");
}

/** Inès sends a message with two files. */
const writes = (hub: Hub) =>
  hub.call("Receive", { ...ines, body: "Here are the floor plans.", files: [plans, notes] });

test("the search shows people, messages and files, with their numbers", async ({ page, hub }, info) => {
  await writes(hub);
  await page.getByLabel("Find a chat").fill("floor");
  // The field of the list filters the chats, and the row opens the page.
  await expect(page.getByText("No chat matches this search.")).toBeVisible();
  await button(page, "Search messages and files").click();
  await expect(field(page)).toHaveValue("floor");
  await expect(field(page)).toBeFocused();
  // The list shows all its chats again.
  await expect(page.getByLabel("Find a chat")).toHaveValue("");
  await expect(page.getByRole("button", { name: /^Bob Chen/ })).toBeVisible();
  // The focus is always there, so the field does not show it.
  await expect(field(page).locator("..")).toHaveCSS("border-color", "rgb(196, 197, 194)");
  await expect(field(page).locator("..")).toHaveCSS("box-shadow", "none");
  await expect(tabs(page)).toHaveText("All 2People 0Messages 1Files 1");
  await expect(results(page, "People")).toHaveCount(0);
  const mark = results(page, "Messages").locator('[role="mark"]');
  await expect(mark).toHaveText("floor");
  await expect(mark).toHaveCSS("text-decoration-line", "underline");
  await expect(results(page, "Files")).toContainText("Inès Carrel, 1 B");
  await expect(results(page, "Files").locator('[role="mark"]')).toHaveText("Floor");
  await page.screenshot({ path: info.outputPath("search.png") });

  await button(page, "Files 1").click();
  await expect(button(page, "Files 1")).toHaveAttribute("aria-pressed", "true");
  await expect(results(page, "Messages")).toHaveCount(0);
  await button(page, "All 2").click();
  await expect(results(page, "Messages")).toBeVisible();

  // The name of a person finds her messages and her files too. The accents do not count.
  await field(page).fill("INES");
  await expect(tabs(page)).toHaveText("All 4People 1Messages 1Files 2");
  await expect(results(page, "People").locator('[role="mark"]')).toHaveText("Inès");
  await expect(results(page, "Messages").locator('[role="mark"]')).toHaveText("Inès");
  await expect(results(page, "Files").locator('[role="mark"]')).toHaveText(["Inès", "Inès"]);
  await page.screenshot({ path: info.outputPath("name.png") });
  // A filter finds no people.
  await field(page).fill("from:ines since:yesterday");
  await expect(tabs(page)).toHaveText("All 3People 0Messages 1Files 2");
  await field(page).fill("notes");
  await results(page, "Files").getByRole("button", { name: "Notes.txt, Inès Carrel, 5 B" }).click();
  await expect(page.getByRole("dialog").getByText("Notes.txt").first()).toBeVisible();
  await button(page, "Back").click();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  await field(page).fill("floor");
  await results(page, "Messages").getByRole("button").click();
  await expect(page.getByRole("heading", { name: "Inès Carrel" })).toBeVisible();
  await expect(messages(page)).toContainText("floor plans");
});

test("a search explains its filters, and helps when it finds nothing", async ({ page, hub }, info) => {
  await hub.sql("UPDATE message SET sent_at = now() - interval '1500 days' WHERE body LIKE '%in the train%'");
  const asked: string[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/AskAssistant")) asked.push(r.url());
  });
  await openSearch(page);
  await expect(field(page)).toBeFocused();
  await expect(page.getByText("You can also write")).toBeVisible();
  await expect(page.getByText("since:monday")).toBeVisible();
  // On a computer, quick access is only in the chat list, when the keys have a place there.
  await expect(button(page, "Command palette")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("help.png") });

  await field(page).fill("zebra");
  const year = new Date(Date.now() - 1500 * 24 * 3600 * 1000).getFullYear();
  const nothing = page.getByText(`Tutti searched the messages on your server, back to ${year}.`);
  await expect(page.getByText("Nothing has “zebra”")).toBeVisible();
  await expect(nothing).toHaveText(/\d\.$/);
  for (const name of ["Clear the search", "Ask the assistant"])
    await expect(button(page, name)).toHaveCSS("padding-left", "14px");
  await button(page, "Clear the search").click();
  await expect(field(page)).toHaveValue("");
  await expect(field(page)).toBeFocused();

  // The old messages of these networks arrive for a minute or more.
  const { settings } = await hub.call("GetSettings");
  const networkRules = { sms: { importDays: 36500 }, slack: { importDays: 36500 } };
  await hub.call("UpdateSettings", { settings: { ...settings, networkRules } });
  await field(page).fill("zebra lion");
  await expect(nothing).toHaveText(/ (Slack and SMS|SMS and Slack) are still coming in\.$/);
  await hub.call("UpdateSettings", {
    settings: { ...settings, networkRules: { sms: { importDays: 36500 } } },
  });
  await field(page).fill("zebra lions");
  await expect(nothing).toHaveText(/ SMS is still coming in\.$/);
  await page.screenshot({ path: info.outputPath("nothing.png") });

  await button(page, "Ask the assistant").click();
  await expect(page.getByLabel("Ask the assistant")).toHaveValue("zebra lions");
  await page.waitForTimeout(300);
  expect(asked).toEqual([]);
  // The words are there only one time.
  await button(page, "Chats").click();
  await page.keyboard.press("Alt+x");
  await expect(page.getByLabel("Ask the assistant")).toHaveValue("");

  await openSearch(page);
  await field(page).fill("train");
  await button(page, "Clear").click();
  await expect(tabs(page)).toHaveText("All 0People 0Messages 0Files 0");
  await expect(button(page, "Clear")).toBeVisible();
  await field(page).press("Escape");
  await expect(field(page)).toHaveCount(0);
  await openSearch(page);
  await button(page, "Close the search").click();
  await expect(field(page)).toHaveCount(0);
});

test("a long search shows more, and a long message shows its match", async ({ page, hub }) => {
  const long = "word ".repeat(60);
  const all = Array.from({ length: 55 }, (_, i) =>
    hub.call("Receive", { ...bob, body: i === 0 ? `${long}giraffe` : `giraffe ${i}` }),
  );
  await Promise.all(all);
  await openSearch(page);
  await field(page).fill("giraffe");
  const rows = results(page, "Messages").getByRole("listitem");
  await expect(rows).toHaveCount(10);
  await button(page, "Show all 55 messages").click();
  await expect(rows).toHaveCount(50);
  await button(page, "Show more").click();
  await expect(rows).toHaveCount(55);
  await expect(button(page, "Show more")).toHaveCount(0);
  await expect(page.getByText("These are the 1000 newest results.")).toHaveCount(0);
  await field(page).fill("giraffe word");
  await expect(rows).toHaveCount(1);
  await field(page).fill("giraffe from:bob has:file");
  await expect(tabs(page)).toHaveText("All 0People 0Messages 0Files 0");
  // A new message is in the results at once.
  await field(page).fill("zebra");
  await expect(page.getByText("Nothing has “zebra”")).toBeVisible();
  await hub.call("Receive", { ...bob, body: `${long}zebra` });
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText("...");
  await expect(rows.locator('[role="mark"]')).toBeInViewport();
});

test("a search with too many results tells how to find the others", async ({ page, hub }) => {
  await hub.sql(`
    INSERT INTO message (id, owner_id, conversation_id, sender_identity_id, body, sent_at)
    SELECT 'old-' || n, m.owner_id, m.conversation_id, m.sender_identity_id, 'giraffe ' || n,
      m.sent_at - make_interval(mins => n)
    FROM (SELECT * FROM message WHERE body LIKE 'I am in the train%' ORDER BY id LIMIT 1) m,
      generate_series(1, 1001) n`);
  await openSearch(page);
  await field(page).fill("giraffe");
  await button(page, "Messages 1001").click();
  const rows = results(page, "Messages").getByRole("listitem");
  for (const count of [50, 250, 450, 650, 850]) {
    await expect(rows).toHaveCount(count);
    await button(page, "Show more").click();
  }
  await expect(rows).toHaveCount(1000);
  await expect(button(page, "Show more")).toHaveCount(0);
  const advice = "These are the 1000 newest results. Add a word or a filter to find an older one.";
  await expect(page.getByText(advice)).toBeVisible();
});

test("the viewer goes past the files that the first tab shows", async ({ page, hub }) => {
  for (let i = 1; i <= 12; i++)
    await hub.call("Receive", { ...ines, body: "", files: [{ ...notes, name: `Plan ${i}.txt` }] });
  await openSearch(page);
  await field(page).fill("plan");
  await expect(button(page, "Files 12")).toBeVisible();
  const rows = results(page, "Files").getByRole("listitem");
  await expect(rows).toHaveCount(10);
  await rows.last().getByRole("button").click();
  await expect(page.getByRole("dialog", { name: "Plan 3.txt" })).toBeVisible();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("dialog", { name: "Plan 2.txt" })).toContainText("Inès, today at");
  await button(page, "Open Plan 1.txt").click();
  await expect(page.getByRole("dialog", { name: "Plan 1.txt" })).toBeVisible();
  await button(page, "Back").click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("the results tell the team, the subject, and what the user wrote", async ({ page, hub }) => {
  const { groupId } = await hub.call("CreateGroup", {
    network: "slack",
    title: "Studio move",
    members: [
      { address: "U0CAROL", name: "Carol Diaz" },
      { address: "U0DAN", name: "Dan Okafor" },
    ],
  });
  const sound = { name: "van.mp3", mediaType: "audio/mpeg", data: "eA==" };
  const carol = { network: "slack", fromAddress: "U0CAROL", fromName: "Carol Diaz", groupId };
  await hub.call("Receive", { ...carol, body: "The van is booked." });
  await hub.call("Receive", { ...carol, body: "", files: [sound] });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SendMessage", { personId, network: "sms", body: "I drive the van" });
  await openSearch(page);
  await field(page).fill("van");
  const found = results(page, "Messages");
  await expect(found).toContainText("Carol Diaz in Studio move");
  await expect(found).toContainText("You: I drive the van");
  await expect(results(page, "Files")).toContainText("Carol Diaz in Studio move, 1 B");
  await field(page).fill("has:file");
  await expect(found).toContainText("van.mp3");
  await field(page).fill("studio");
  await expect(results(page, "People")).toContainText("2 people");
  await results(page, "People").getByRole("button").click();
  await expect(page.getByRole("heading", { name: "Studio move" })).toBeVisible();
  // A sound plays in its chat, because the viewer has no sounds.
  await openSearch(page);
  await field(page).fill("van.mp3");
  await results(page, "Files").getByRole("button").click();
  await expect(page.getByRole("heading", { name: "Studio move" })).toBeVisible();

  await openSearch(page);
  await field(page).fill("+33 6 00 00 09 99");
  await button(page, "Write to +33 6 00 00 09 99").click();
  await expect(page.getByLabel("Name, phone number, or email address")).toHaveValue("+33 6 00 00 09 99");

  // Without the list, the key of its field opens the page.
  await button(page, "Fold the chat list").click();
  await page.getByRole("heading").first().click();
  await page.keyboard.press("/");
  await expect(field(page)).toBeFocused();
});

test("an email has its subject only in the title of the result", async ({ page, hub }) => {
  await hub.call("Receive", { ...ines, subject: "Floor plans", body: "Until Monday." });
  await openSearch(page);
  await field(page).fill("floor");
  const email = results(page, "Messages").getByRole("listitem");
  await expect(email.getByText("Inès Carrel, Floor plans", { exact: true })).toBeVisible();
  await expect(email.getByText("Until Monday.", { exact: true })).toBeVisible();
  await expect(email.locator('[role="mark"]')).toHaveText("Floor");
  expect((await email.boundingBox())?.height).toBe(60);
});

test("a hidden chat leaves the results when it closes", async ({ page, hub }) => {
  await hub.call("SetPassphrase", { new: "open sesame" });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await openSearch(page);
  await field(page).fill("train");
  await expect(page.getByText("Nothing has “train”")).toBeVisible();
  await field(page).fill("bob");
  await expect(page.getByText("Nothing has “bob”")).toBeVisible();
  await button(page, "Show hidden chats").click();
  await page.getByRole("dialog").getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await page.keyboard.press("Enter");
  await expect(results(page, "People")).toContainText("Bob Chen");
  await expect(results(page, "Messages")).toContainText("Bob Chen");
  await field(page).fill("train");
  await expect(results(page, "Messages")).toContainText("Bob Chen");
  await button(page, "Lock now").click();
  await expect(page.getByText("Nothing has “train”")).toBeVisible();
  await expect(tabs(page)).toHaveText("All 0People 0Messages 0Files 0");
});

test("a hidden chat leaves the results when it closes without an answer of the hub", async ({
  page,
  hub,
}) => {
  await hub.call("SetPassphrase", { new: "open sesame" });
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await openSearch(page);
  await field(page).fill("train");
  await button(page, "Show hidden chats").click();
  await page.getByRole("dialog").getByLabel("Passphrase", { exact: true }).fill("open sesame");
  await page.keyboard.press("Enter");
  await expect(results(page, "Messages")).toContainText("Bob Chen");
  await page.route("**/SearchMessages", (r) => r.abort());
  await button(page, "Lock now").click();
  await expect(tabs(page)).toHaveText("All 0People 0Messages 0Files 0");
  await expect(results(page, "Messages")).toHaveCount(0);
  // The next answers fail too, and bring nothing back.
  await page.waitForTimeout(2000);
  await expect(results(page, "Messages")).toHaveCount(0);
  await page.unroute("**/SearchMessages");
  await field(page).fill("trains");
  await expect(page.getByText("Nothing has “trains”")).toBeVisible();
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("a button opens the search, and a chat goes back to its results", async ({ page, hub }, info) => {
    await writes(hub);
    await expect(page.getByLabel("Find a chat")).toHaveCount(0);
    await expect(page.getByRole("button", { name: /^Bob Chen/ })).toBeVisible();
    await page.screenshot({ path: info.outputPath("list.png") });
    await button(page, "Search").click();
    await expect(field(page)).toBeFocused();
    await expect(button(page, "Command palette")).toHaveCount(0);
    await field(page).fill("command");
    await button(page, "Command palette").click();
    await expect(page.getByLabel("Find a person or an action")).toBeVisible();
    await page.keyboard.press("Escape");
    await field(page).fill("starred");
    await button(page, "Starred messages").click();
    await expect(page.getByRole("dialog", { name: "Starred messages" })).toBeVisible();
    await page.getByRole("dialog").getByRole("button", { name: "Close", exact: true }).click();
    // A command needs the start of a word, and it is below the people and only on the first tab.
    await field(page).fill("ma");
    await expect(results(page, "People").getByRole("listitem").first()).toBeVisible();
    await expect(button(page, "Command palette")).toHaveCount(0);
    await field(page).fill("c");
    const person = results(page, "People").getByRole("listitem").last();
    const top = async (l: Locator) => (await l.boundingBox())?.y ?? 0;
    expect(await top(button(page, "Command palette"))).toBeGreaterThan(await top(person));
    await tabs(page).filter({ hasText: "Files" }).click();
    await expect(button(page, "Command palette")).toHaveCount(0);
    await field(page).fill("floor");
    await tabs(page).filter({ hasText: "All" }).click();
    await expect(tabs(page)).toHaveText("All 2People 0Messages 1Files 1");
    // The search key closes the keyboard, which hides the results.
    await field(page).press("Enter");
    await expect(field(page)).not.toBeFocused();
    await page.screenshot({ path: info.outputPath("search.png") });
    await results(page, "Messages").getByRole("button").click();
    await expect(messages(page)).toContainText("floor plans");
    await button(page, "Back").click();
    await expect(results(page, "Messages")).toBeVisible();
    await expect(field(page)).toHaveValue("floor");
    await button(page, "Back").click();
    await expect(button(page, "Search")).toBeVisible();
    // A chat of the list goes back to the list.
    await page.getByRole("button", { name: /^Bob Chen/ }).click();
    await button(page, "Back").click();
    await expect(button(page, "Search")).toBeVisible();
  });
});
