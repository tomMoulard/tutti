import type { Page } from "@playwright/test";
import { calendarFile, type Suggestion, suggestionsOf } from "../apps/client/src/suggest.ts";
import { button, expect, messages, test } from "./hub.ts";

const row = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });

// A Tuesday, in the time zone of the test.
const sent = new Date(2026, 11, 29, 9, 38);
const read = (text: string, now = sent) =>
  suggestionsOf(text, sent, now).map((x: Suggestion) =>
    x.kind === "place"
      ? x.address
      : `${x.kind} ${x.at.getFullYear() > 2027 ? `${x.at.getFullYear()}/` : ""}${x.at.getMonth() + 1}/${x.at.getDate()} ${x.kind === "event" && x.allDay ? "all day" : `${x.at.getHours()}:${x.at.getMinutes()}`}`,
  );

test("the device finds the dates and the addresses of a message", () => {
  for (const [text, want] of [
    ["Good! The agent can show us the place at 18:00 today.", ["event 12/29 18:0"]],
    ["On se voit demain à 18h ?", ["event 12/30 18:0"]],
    ["Rendez-vous jeudi à 9h30", ["event 12/31 9:30"]],
    ["Dinner on Friday at 7:30 pm?", ["event 1/1 19:30"]],
    ["12 am tomorrow", ["event 12/30 0:0"]],
    // The message is from a Tuesday.
    ["Tuesday at 18:00, next to the station", ["event 12/29 18:0"]],
    ["Next Tuesday at 18:00", ["event 1/5 18:0"]],
    ["Mardi prochain à 18h", ["event 1/5 18:0"]],
    ["Next Friday at 18:00", ["event 1/1 18:0"]],
    ["My birthday is 5 March, 2028", ["event 2028/3/5 all day"]],
    ["March 5, 2028 at 18:00", ["event 2028/3/5 18:0"]],
    ["Le 3 août 2028", ["event 2028/8/3 all day"]],
    ["The party is on 12 January", ["event 1/12 all day"]],
    ["Le 3 août à 14:00", ["event 8/3 14:0"]],
    ["I will call you in 10 min", ["alarm 12/29 9:48"]],
    ["Je pars dans une heure", ["alarm 12/29 10:38"]],
    ["Come to 14 rue Oberkampf, 75011 Paris please", ["14 rue Oberkampf, 75011 Paris"]],
    ["It is at 221 Baker Street. Bring a coat.", ["221 Baker Street"]],
    ["Meet me at 18:00, 3 place de la République", ["event 12/29 18:0", "3 place de la République"]],
    // Nothing to do.
    ["See you tomorrow", []],
    ["The train left at 08:15", []],
    ["We met last Monday at 18:00", []],
    ["It takes 2h by car", []],
    ["Version 25:99 of the page", []],
    ["31 June does not exist", []],
    ["31 June at 18:00", []],
    ["It was 5 March 2020 at 18:00", []],
    ["Tuesday next week at 18:00", []],
    ["Mardi de la semaine prochaine à 18h", []],
    ["In 90 hours it is over", []],
    ["13 pm", []],
    [`${"long ".repeat(120)} at 18:00`, []],
  ] as const)
    expect(read(text), text).toEqual(want);
  const later = (hours: number) => new Date(sent.getTime() + hours * 3600_000);
  expect(read("Lunch at 12:00", later(3))).toEqual([]);
  expect(read("It is at 221 Baker Street.", later(24 * 8))).toEqual([]);
});

test("the calendar file has the event and the text of the message", () => {
  const file = calendarFile(
    "m1",
    "Visit; bring a pen, please\nSee you",
    new Date(Date.UTC(2026, 0, 2, 17)),
    false,
  );
  const text = file.replaceAll("\r\n ", "");
  expect(text).toContain("DTSTART:20260102T170000Z\r\nDTEND:20260102T180000Z");
  expect(text).toContain("SUMMARY:Visit\\; bring a pen\\, please\r\n");
  expect(text).toContain("DESCRIPTION:Visit\\; bring a pen\\, please\\nSee you\r\n");
  for (const line of file.split("\r\n")) expect(Buffer.byteLength(line)).toBeLessThanOrEqual(75);
  const day = calendarFile("m2", "x".repeat(90), new Date(2026, 9, 25), true).replaceAll("\r\n ", "");
  expect(day).toContain("DTSTART;VALUE=DATE:20261025\r\nDTEND;VALUE=DATE:20261026");
  expect(day).toContain(`SUMMARY:${"x".repeat(79)}…\r\n`);
});

test("a reaction stays with its message, above the suggestion", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000001",
    fromName: "Sam Rivera",
    body: "Dinner tomorrow at 18:00?",
  });
  await row(page, "Sam Rivera").first().click();
  const dinner = messages(page).getByRole("article").filter({ hasText: "Dinner" });
  await dinner.hover();
  await dinner.getByRole("button", { name: "React with 👌" }).click();
  const reaction = await dinner.getByRole("button", { name: /^👌, / }).boundingBox();
  const offer = await dinner.getByRole("button", { name: /^Add to calendar, / }).boundingBox();
  expect(reaction?.y).toBeLessThan(offer?.y ?? 0);
});

test("a message offers what its text asks for", async ({ page, hub }, info) => {
  const receive = (body: string) =>
    hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  await receive("Dinner tomorrow at 18:00 at 14 rue Oberkampf?");
  await receive("Call me in 30 min");
  await row(page, "Bob Chen").click();
  const dinner = messages(page).getByRole("article").filter({ hasText: "Dinner" });
  const call = messages(page).getByRole("article").filter({ hasText: "Call me in" });
  await page.screenshot({ path: info.outputPath("suggestions.png") });

  const file = page.waitForEvent("download");
  await dinner.getByRole("button", { name: /^Add to calendar, / }).click();
  expect((await file).suggestedFilename()).toBe("event.ics");
  await expect(dinner.getByRole("status")).toContainText("Calendar file saved, ");
  await button(page, "Show the calendar button again").click();
  const again = page.waitForEvent("download");
  await dinner.getByRole("button", { name: /^Add to calendar, / }).click();
  await again;
  await expect(dinner.getByRole("status")).toContainText("Calendar file saved, ");

  await call.getByRole("button", { name: /^Set alarm for / }).click();
  await expect(call.getByRole("status")).toContainText("Alarm set for ");
  // The line below does not tell the same time again.
  await expect(call).not.toContainText("reminder");
  await page.screenshot({ path: info.outputPath("done.png") });
  await button(page, "Undo the alarm").click();
  await expect(call.getByRole("button", { name: /^Set alarm for / })).toBeVisible();
  await call.getByRole("button", { name: "Hide this suggestion" }).click();
  await expect(call.getByRole("button", { name: /^Set alarm for / })).toHaveCount(0);

  await page.evaluate(() => {
    window.open = (url) => {
      document.title = String(url);
      return null;
    };
  });
  await dinner.getByRole("button", { name: "Show 14 rue Oberkampf on the map" }).click();
  await expect(page).toHaveTitle(/14%20rue%20Oberkampf$/);

  // The answers stay on the device.
  await page.reload();
  await row(page, "Bob Chen").click();
  await expect(dinner.getByRole("status")).toContainText("Calendar file saved, ");
  await expect(call).toBeVisible();
  await expect(call.getByRole("button", { name: /^Set alarm for / })).toHaveCount(0);
});

test("a line stands above the new messages until the user answers", async ({ page, hub }, info) => {
  const say = (body: string) => hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body });
  const line = messages(page).getByRole("separator", { name: /^New messages start here/ });
  await row(page, "Bob Chen").click();
  // The day has its own line above it, also when the first new message starts the day.
  await expect(line).toHaveText("1 new");
  const day = messages(page).getByText("Today", { exact: true });
  const [above, below] = [await day.boundingBox(), await line.boundingBox()];
  expect(above?.y).toBeLessThan(below?.y ?? 0);
  await page.getByLabel("Message", { exact: true }).fill("Hello");
  await button(page, "Send by SMS").click();
  await expect(line).toHaveCount(0);

  await row(page, "Carol Diaz").click();
  await say("One");
  await say("Two");
  await expect(row(page, "Bob Chen")).toHaveAccessibleName(/, 2 unread$/);
  await row(page, "Bob Chen").click();
  await expect(line).toHaveText("2 new");
  await page.screenshot({ path: info.outputPath("line.png") });
  await page.getByLabel("Message", { exact: true }).fill("Three");
  await button(page, "Send by SMS").click();
  await expect(line).toHaveCount(0);
});

test("a bar leads to the first new message above the view", async ({ page, hub }, info) => {
  for (let i = 1; i <= 60; i++)
    await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: `Line ${i}.` });
  await page.getByLabel("Find a chat").fill("Line 50.");
  await page.getByLabel("Find a chat").press("Enter");
  await page.getByRole("button", { name: /Line 50\./ }).click();
  const bar = page.getByRole("status").filter({ hasText: "new since" });
  await expect(bar).toContainText(/^61 new since \d?\d:\d\d/);
  await page.screenshot({ path: info.outputPath("bar.png") });
  await button(page, "Go to the first new message").click();
  await expect(messages(page).getByText("in the train")).toBeInViewport();
  await expect(bar).toHaveCount(0);
  await button(page, /^Go to the last message/).click();
  await expect(messages(page).getByText("Line 60.", { exact: true })).toBeInViewport();
  await expect(bar).toHaveCount(0);
});
