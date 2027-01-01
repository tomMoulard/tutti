import type { Locator, Page } from "@playwright/test";
import { button, expect, type Hub, type Json, test } from "./hub.ts";

const bar = (page: Page) => page.getByRole("region", { name: "Call" });
const today = (page: Page) => page.getByRole("list", { name: "Calls, Today" });
const idOf = async (hub: Hub, title: string): Promise<string> => {
  const { chats } = await hub.call("ListChats");
  return chats.find((c: Json) => c.title === title).personId;
};
const active = async (hub: Hub) => ((await hub.call("ListActiveCalls")).calls ?? []) as Json[];

/** A call that nobody answers. */
async function miss(hub: Hub, fromAddress: string, fromName?: string) {
  const { callId } = await hub.call("ReceiveCall", { network: "whatsapp", fromAddress, fromName });
  await expect.poll(async () => (await active(hub)).length).toBe(1);
  await hub.call("MissCall", { network: "whatsapp", callId });
  await expect.poll(async () => (await active(hub)).length).toBe(0);
}

test("the calls page shows the history, and a call goes back on its network", async ({ page, hub }) => {
  const row = page.getByRole("button", { name: "Calls", exact: true });
  await row.click();
  await expect(page.getByText("No calls yet.")).toBeVisible();
  await button(page, "Activity").first().click();
  await miss(hub, "+33600000002", "Alice Martin");
  await expect(row).toContainText("1");
  await expect(page.getByRole("list", { name: "Activity" })).toContainText("Missed call, 1 second");

  await page.keyboard.press("Alt+Shift+c");
  await expect(row).toHaveAttribute("aria-current", "page");
  const calls = today(page).getByRole("listitem");
  await expect(calls).toHaveCount(1);
  await expect(calls.first()).toContainText("Missed. Rang 1 second");
  // The number stays during the visit.
  await expect(row).toContainText("1");
  const callBack = button(page, "Call Alice Martin by WhatsApp");
  await expect(callBack).toHaveAttribute("title", "Call Alice Martin by WhatsApp");
  await expect(calls.first().locator('[title="WhatsApp"]')).toBeVisible();
  const time = await calls
    .first()
    .getByText(/^\d+:\d\d/)
    .boundingBox();
  const at = await callBack.boundingBox();
  expect((at?.x ?? 0) - (time?.x ?? 0) - (time?.width ?? 0)).toBeCloseTo(12, 0);

  await button(page, "Call Alice Martin by WhatsApp").click();
  await expect(bar(page)).toContainText("WhatsApp, 00:0");
  await bar(page).getByRole("button", { name: "End call" }).click();
  await expect(calls).toHaveCount(2);
  await expect(calls.first()).toContainText(/You called\. \d+ seconds?/);
  // A missed call is stronger than the others.
  const name = (call: Locator) => call.getByText("Alice Martin", { exact: true });
  await expect(name(calls.last())).toHaveCSS("font-family", /_semibold/);
  await expect(name(calls.first())).toHaveCSS("font-family", /_medium/);

  // An unknown number, a call without an answer, and a call that the user declines.
  await miss(hub, "+33155503208");
  await expect(calls.first()).toContainText("+33 1 55 50 32 08");
  await expect(calls.first()).toContainText("Missed. Not in your contacts");
  const { call } = await hub.call("StartCall", { personId: await idOf(hub, "Bob Chen"), network: "sms" });
  await hub.call("EndCall", { callId: call.id });
  await expect(calls.first()).toContainText("You called. No answer");
  await hub.call("ReceiveCall", { network: "telegram", fromAddress: "@dan", fromName: "Dan Okafor" });
  await bar(page).getByRole("button", { name: "Decline" }).click();
  await expect(calls.first()).toContainText("Called you. You declined");
  await hub.call("SetBehavior", { network: "sms", sendError: "phone offline" });
  await button(page, "Call Bob Chen by phone").click();
  await expect(page.getByRole("alert")).toContainText("No call by Phone: phone offline");
  await expect(calls.first()).toContainText("You called. phone offline");

  await button(page, "Missed").click();
  await expect(calls).toHaveCount(2);
  await calls
    .last()
    .getByRole("button", { name: /^Alice Martin, Missed/ })
    .click();
  await expect(page.getByRole("heading", { name: "Alice Martin" })).toBeVisible();
  // The user saw the missed calls, so their number goes away with the page.
  await expect(row).toHaveText("Calls");
});

test("a missed call stays new until the user looks at the page", async ({ page, hub }) => {
  await page.addInitScript(() => {
    Object.assign(window, { looks: true });
    document.hasFocus = () => (window as Json).looks;
  });
  await page.reload();
  const row = page.getByRole("button", { name: "Calls", exact: true });
  await row.click();
  await expect(page.getByText("No calls yet.")).toBeVisible();
  await page.evaluate(() => Object.assign(window, { looks: false }));
  await miss(hub, "+33600000002", "Alice Martin");
  await expect(today(page)).toContainText("Missed. Rang 1 second");
  await expect(row).toContainText("1");
  // A second event loads the page again, and the first call is still new.
  await miss(hub, "+33155503208");
  await expect(row).toContainText("2");
  expect((await hub.call("ListActivity")).unreadCalls).toBe(2);

  // The folded list has the number too.
  await button(page, "Fold the chat list").click();
  await expect(button(page, "Calls, 2 missed")).toHaveAttribute("title", "Calls, 2 missed");
  await page.evaluate(() => {
    Object.assign(window, { looks: true });
    window.dispatchEvent(new Event("focus"));
  });
  await expect(button(page, "Calls, 2 missed")).toBeVisible();
  await button(page, "Chats").click();
  await expect(button(page, "Calls, 2 missed")).toHaveCount(0);
  expect((await hub.call("ListActivity")).unreadCalls ?? 0).toBe(0);
  await button(page, "Calls").click();
  await expect(today(page).getByRole("listitem")).toHaveCount(2);
});

test("a look at the missed calls counts also when the user closes the page", async ({ page, hub }) => {
  await miss(hub, "+33600000002", "Alice Martin");
  const row = page.getByRole("button", { name: "Calls", exact: true });
  await expect(row).toContainText("1");
  await row.click();
  // The hub knows it before the end of the visit, and the number stays on the page.
  await expect.poll(async () => (await hub.call("ListActivity")).unreadCalls ?? 0).toBe(0);
  await expect(row).toContainText("1");
  await page.reload();
  await expect(row).toHaveText("Calls");
});

test("the calls of one day are in one group at each hour", async ({ page, hub }) => {
  await miss(hub, "+33600000002", "Alice Martin");
  await miss(hub, "+33155503208");
  const starts = (await hub.call("ListCalls")).calls.map((c: Json) => Date.parse(c.call.startedAt));
  // Six days after a moment between the two calls.
  await page.clock.setFixedTime((starts[0] + starts[1]) / 2 + 6 * 24 * 3600_000);
  await button(page, "Calls").click();
  const groups = page.getByRole("list", { name: /^Calls, / });
  await expect(groups.first().getByRole("listitem")).toHaveCount(2);
  await expect(groups).toHaveCount(1);
});

test("a phone has the calls on the complete screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await button(page, "Calls").click();
  await expect(page.getByRole("group", { name: "Which calls" })).toBeVisible();
  await button(page, "Missed").click();
  await expect(page.getByText("No missed calls.")).toBeVisible();
  await button(page, "Back").click();
  await expect(button(page, "Calls")).toBeVisible();
});

test("a video call has mute and video, and the sheet shows the last network", async ({ page, hub }) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await button(page, "Call").click();
  // The simulated phone has no video.
  const sheet = page.getByRole("dialog", { name: "Call Bob" });
  await expect(sheet).toContainText("Inside Tutti");
  await expect(sheet.getByText("Call", { exact: true }).first().locator("..")).toHaveCSS(
    "padding-left",
    "14px",
  );
  await expect(button(page, "Video call with Phone")).toHaveCount(0);
  await button(page, "Call with Phone").click();
  await expect(bar(page).getByRole("button", { name: "Mute" })).toBeVisible();
  await expect(bar(page).getByRole("button", { name: "Turn on video" })).toHaveCount(0);
  await bar(page).getByRole("button", { name: "End call" }).click();
  await expect(bar(page)).toHaveCount(0);
  await button(page, "Call").click();
  await expect(page.getByRole("dialog", { name: "Call Bob" })).toContainText("+33 6 00 00 00 03. Used last.");
  await button(page, "Close").click();

  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000007",
    fromName: "Zoe",
    body: "hi",
  });
  await page.getByRole("button", { name: /^Zoe/ }).click();
  await button(page, "Call").click();
  await button(page, "Video call with WhatsApp").click();
  await expect(bar(page)).toContainText("no sound and no picture");
  await bar(page).getByRole("button", { name: "Turn off video" }).click();
  await expect(bar(page)).not.toContainText("no picture");
  await bar(page).getByRole("button", { name: "Mute" }).click();
  await expect(bar(page)).toContainText(", muted");
  expect((await active(hub))[0]).toMatchObject({ muted: true });
  await bar(page).getByRole("button", { name: "Unmute" }).click();
  await expect(bar(page)).not.toContainText(", muted");
  await bar(page).getByRole("button", { name: "End call" }).click();

  await button(page, "Calls").click();
  await expect(today(page).getByRole("listitem").first()).toContainText(/You called\. \d+ seconds?, video/);
  await button(page, "Call Zoe by WhatsApp").click();
  await expect(bar(page).getByRole("button", { name: "Turn off video" })).toBeVisible();
});

test("a call button in a group opens its members, and the user calls one", async ({ page, context, hub }) => {
  // Nothing goes to the internet.
  await context.route("https://slack.com/**", (r) => r.fulfill({ body: "Slack" }));
  await page
    .getByRole("button", { name: /^Climbing/ })
    .first()
    .click();
  await button(page, "Call").click();
  const members = page.getByRole("dialog", { name: "Call Climbing" });
  await expect(members).toContainText("Dan Okafor");
  expect(await active(hub)).toEqual([]);
  await members.getByRole("button", { name: "Call Alice Martin" }).click();
  await expect(page.getByRole("dialog", { name: "Call Alice" })).toContainText("@alice");
  await button(page, "Call with Telegram").click();
  await expect(bar(page)).toContainText("Alice Martin");
  expect((await active(hub)).map((c) => c.personName)).toEqual(["Alice Martin"]);
  await bar(page).getByRole("button", { name: "End call" }).click();
  // The page moves up when the bar goes away, and a click at that time falls beside its button.
  await expect(bar(page)).toHaveCount(0);

  // Slack has its calls in its own app.
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  await button(page, "Call").click();
  const sheet = page.getByRole("dialog", { name: "Call Carol" });
  await expect(sheet).toContainText("Opens another app");
  const popup = context.waitForEvent("page");
  await button(page, "Open Slack").click();
  expect((await popup).url()).toContain("https://slack.com/");
  await expect(sheet).toContainText("The Slack app is open. Come back when you finish.");
  // A message in another chat loads the options again.
  const again = page.waitForResponse((r) => r.url().endsWith("/GetPersonChat"));
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000003", body: "still there?" });
  await again;
  await expect(page.getByRole("button", { name: /^Bob Chen/ })).toContainText("still there?");
  await expect(sheet).toContainText("The Slack app is open. Come back when you finish.");
  expect(await hub.sent()).toEqual([]);
});
