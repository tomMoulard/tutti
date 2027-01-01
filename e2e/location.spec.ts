import type { BrowserContext, Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  messages,
  nextMessage,
  openActions,
  openMerged,
  openSettings,
  sendWith,
  test,
  user,
} from "./hub.ts";

const home = { latitude: 48.8645, longitude: 2.3672, accuracy: 10 };
const agency = { name: "Agence Roy", address: "3 rue Oberkampf", latitude: 48.8647, longitude: 2.366 };
const dan = { network: "telegram", fromAddress: "@dan", fromName: "Dan Okafor" };

async function permit(context: BrowserContext, at = home) {
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation(at);
}
const open = (page: Page, name: string) =>
  page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: new RegExp(`^${name}, `) })
    .click();
/** Opens the sheet of the location in a chat, when its networks are there. */
async function locate(page: Page, name: string) {
  await open(page, name);
  await expect(nextMessage(page)).toBeVisible();
  await page.keyboard.press("Alt+Shift+g");
}
const card = (page: Page, title: string) => messages(page).getByRole("group", { name: title, exact: true });
const bar = (page: Page) => page.getByRole("region", { name: "Your live location" });
const places = async (hub: Hub) =>
  ((await hub.call("ListSent")).messages ?? []).filter((m: Json) => m.place || m.body?.includes("location"));
/** The positions and the ends that Telegram got after the first message. */
const signals = async (hub: Hub) => JSON.stringify((await hub.call("ListSignals")).signals ?? []);

test("sends the place where the user is", async ({ page, hub, context }) => {
  await permit(context);
  await open(page, "Bob Chen");
  await page.getByLabel("Message", { exact: true }).fill("The text stays");
  await button(page, "Attach").click();
  await button(page, "Location").click();
  const sheet = dialog(page);
  await expect(sheet).toHaveAccessibleName("Send a location to Bob");
  const here = sheet.getByRole("button", { name: "Where I am now" });
  await expect(here).toContainText("14 rue Oberkampf, Paris, within 10 m");
  await expect(here).toHaveAttribute("aria-pressed", "true");
  await expect(sheet.getByRole("group", { name: "Map. Select a point to move the pin" })).toContainText(
    "© OpenStreetMap contributors",
  );
  await expect(sheet.getByRole("group", { name: /^Map/ }).locator("img").first()).toBeVisible();
  await expect(sheet).toContainText("To Bob by SMS, as a map link");
  await button(page, "Send the place by SMS").click();
  await expect(sheet).toHaveCount(0);
  const place = card(page, "14 rue Oberkampf, Paris");
  await expect(place).toContainText(/Within 10 m, at \d/);
  await expect(place.getByRole("button", { name: "Directions" })).toHaveCount(0);
  await expect(page.getByLabel("Message", { exact: true })).toHaveValue("The text stays");
  await expect
    .poll(hub.sent)
    .toEqual(["sms:14 rue Oberkampf, Paris\nhttps://www.openstreetmap.org/?mlat=48.864500&mlon=2.367200"]);
  await openActions(messages(page).getByRole("article").last());
  await expect(dialog(page).getByRole("button", { name: "Edit" })).toHaveCount(0);
});

test("on a computer, the sheet is a pane beside the chat", async ({ page, context }) => {
  await permit(context);
  await page.setViewportSize({ width: 1360, height: 960 });
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  const map = sheet.getByRole("group", { name: /^Map/ });
  const here = sheet.getByRole("button", { name: "Where I am now" });
  await expect(here).toBeVisible();
  expect(await sheet.boundingBox()).toEqual({ x: 920, y: 0, width: 440, height: 960 });
  // The line around the map makes it 250 high.
  expect((await map.boundingBox())?.height).toBe(248);
  expect((await here.boundingBox())?.height).toBe(56);
  await expect(here.locator("circle")).toHaveAttribute("r", "4");
  await expect(here.getByText(/within 10 m/)).toHaveCSS("font-size", "14px");
  // The spaces of the mockup. The footer is in line with the list.
  const top = async (what: Locator) => (await what.boundingBox())?.y;
  expect(await top(sheet.getByRole("tab", { name: "A place" }))).toBe(91);
  expect(await top(map)).toBe(149);
  expect(await top(sheet.getByRole("group", { name: "Places" }))).toBe(476);
  const left = async (text: string) => (await sheet.getByText(text, { exact: true }).last().boundingBox())?.x;
  expect(await left("To Dan by Telegram")).toBe(await left("Square Gardette"));
  // The map is light in the dark theme too, so its pin stays dark.
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(map.locator("[data-pin] path")).toHaveAttribute("fill", "#18191B");
  // The chat leaves its place to the pane, and only the pane tells where the message goes.
  const field = page.getByLabel("Message", { exact: true });
  const edge = (await field.boundingBox()) ?? { x: 0, width: 0 };
  expect(edge.x + edge.width).toBeLessThan(920);
  await expect(page.getByRole("button", { name: "Send the place by Telegram" })).toHaveCount(1);
  // Dan has one network, so its icon is no button.
  await expect(page.getByRole("button", { name: /^Goes by/ })).toHaveCount(0);
});

test("on a phone, the sheet comes from the bottom", async ({ page, context }) => {
  await permit(context);
  await page.setViewportSize({ width: 390, height: 844 });
  await locate(page, "Dan Okafor");
  const map = dialog(page).getByRole("group", { name: /^Map/ });
  await expect(map).toHaveCSS("height", "218px");
  await expect(dialog(page)).toHaveCSS("width", "390px");
  const here = dialog(page).getByRole("button", { name: "Where I am now" });
  await expect(here).toHaveCSS("min-height", "56px");
  // The spaces of the mockup: 14 between the parts, and 30 below the footer.
  const box = async (what: Locator) => (await what.boundingBox()) ?? { y: 0, height: 0 };
  const send = button(page, "Send the place by Telegram");
  // The sheet comes up first, and then its parts keep their places.
  await expect.poll(async () => 844 - (await box(send)).y - (await box(send)).height).toBe(30);
  const tabs = await box(dialog(page).getByRole("tablist"));
  const streets = await box(map);
  expect(streets.y - 1 - tabs.y - tabs.height).toBe(14);
  const list = await box(dialog(page).getByRole("group", { name: "Places" }));
  expect(list.y - streets.y - streets.height - 1).toBe(14 + 46 + 14);
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await expect(dialog(page)).not.toContainText("keep Tutti open");
  // The message field does not take the focus after the start.
  await button(page, "Share your live location by Telegram").click();
  await expect(card(page, "Your live location")).toBeVisible();
  await expect(page.getByLabel("Message", { exact: true })).not.toBeFocused();
});

test("selects a place by its name, near the user, and on the map", async ({ page, hub, context }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  await expect(sheet.getByRole("button", { name: "Square Gardette" })).toContainText(/Park, \d+ m/);
  const search = sheet.getByLabel("Search a place or an address");
  // The list gets shorter with each letter, before the search of the map service.
  const here = sheet.getByRole("button", { name: "Where I am now" });
  await search.fill("gardette");
  await expect(here).toHaveCount(0);
  await expect(sheet.getByRole("group", { name: "Places" }).getByRole("button")).toHaveCount(1);
  await search.fill("nothing like this");
  await expect(sheet).toContainText("No place near you has this name. Press Enter to search everywhere.");
  await search.press("Enter");
  await expect(sheet).toContainText("No place has this name. Select a point on the map.");
  await search.fill("");
  await expect(here).toHaveAttribute("aria-pressed", "true");

  // The pin goes to the point, and the map and the list stay.
  const map = sheet.getByRole("group", { name: /^Map/ });
  const streets = map.locator("img").first();
  const before = await streets.boundingBox();
  await map.click({ position: { x: 100, y: 60 } });
  await expect(sheet.getByText("Point on the map", { exact: true })).toBeVisible();
  await expect(here).toHaveAttribute("aria-pressed", "false");
  await expect(sheet.getByRole("button", { name: "Point on the map" })).toHaveCount(0);
  expect(await streets.boundingBox()).toEqual(before);
  const pin = await map.locator("[data-pin]").boundingBox();
  const edge = (await map.boundingBox()) ?? { x: 0, y: 0 };
  expect((pin?.x ?? 0) + 17 - edge.x).toBeCloseTo(100, 0);
  expect((pin?.y ?? 0) + 34 - edge.y).toBeCloseTo(60, 0);
  await search.fill("agence");
  await search.press("Enter");
  await sheet.getByRole("button", { name: "Agence Roy" }).click();
  await expect(sheet).toContainText("To Dan by Telegram");
  await expect(sheet).not.toContainText("as a map link");
  await button(page, "Send the place by Telegram").click();
  await expect(card(page, "Agence Roy")).toContainText("3 rue Oberkampf");
  await expect
    .poll(async () => (await places(hub))[0]?.place)
    .toMatchObject({ ...agency, address: "3 rue Oberkampf, Paris" });
});

test("the map stays for a place that it shows, and moves to one that it does not", async ({
  page,
  context,
}) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  const map = sheet.getByRole("group", { name: /^Map/ });
  const streets = map.locator("img").first();
  const pin = async () => {
    const [at, edge] = [await map.locator("[data-pin]").boundingBox(), await map.boundingBox()];
    return { x: (at?.x ?? 0) + 17 - (edge?.x ?? 0), y: (at?.y ?? 0) + 34 - (edge?.y ?? 0) };
  };
  const search = sheet.getByLabel("Search a place or an address");
  await expect(streets).toBeVisible();
  const middle = await pin();
  const before = await streets.boundingBox();
  await search.fill("agence");
  await search.press("Enter");
  await sheet.getByRole("button", { name: "Agence Roy" }).click();
  // The agency is to the left of the user, and a little higher.
  await expect.poll(async () => (await pin()).x).toBeLessThan(middle.x - 40);
  expect((await pin()).y).toBeLessThan(middle.y - 5);
  expect(await streets.boundingBox()).toEqual(before);
  await search.fill("");
  await sheet.getByRole("button", { name: "Square Gardette" }).click();
  await expect.poll(async () => Math.round((await pin()).x - middle.x)).toBe(0);
  expect((await pin()).y).toBeCloseTo(middle.y, 0);
});

test("a late position does not take the place that the user selected", async ({ page, hub }) => {
  await page.addInitScript((coords) => {
    navigator.geolocation.getCurrentPosition = (done) =>
      addEventListener("found-me", () => done({ coords } as GeolocationPosition));
  }, home);
  await page.reload();
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  const search = sheet.getByLabel("Search a place or an address");
  await search.fill("agence");
  await search.press("Enter");
  await sheet.getByRole("button", { name: "Agence Roy" }).click();
  await page.evaluate(() => dispatchEvent(new Event("found-me")));
  await search.fill("");
  const here = sheet.getByRole("button", { name: "Where I am now" });
  await expect(here).toContainText("14 rue Oberkampf");
  await expect(here).toHaveAttribute("aria-pressed", "false");
  await expect(sheet.getByRole("button", { name: "Square Gardette" })).toBeVisible();
  await button(page, "Send the place by Telegram").click();
  await expect(card(page, "Agence Roy")).toBeVisible();
  await expect.poll(async () => (await places(hub))[0]?.place).toMatchObject({ latitude: agency.latitude });
});

test.describe("on a touch screen", () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  test("two fingers change the scale of the map, and select no point", async ({ page, context }) => {
    await permit(context);
    await locate(page, "Dan Okafor");
    const map = dialog(page).getByRole("group", { name: /^Map/ });
    await expect(map.locator("img").first()).toBeVisible();
    const { x, y } = (await map.boundingBox()) ?? { x: 0, y: 0 };
    const tile = () => map.locator("img").first().getAttribute("src");
    const near = await tile();
    const cdp = await context.newCDPSession(page);
    const fingers = (gap: number) =>
      [180 - gap / 2, 180 + gap / 2].map((at, id) => ({ x: x + at, y: y + 100, id }));
    await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: fingers(240) });
    for (const gap of [180, 120])
      await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: fingers(gap) });
    await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    await expect.poll(tile).not.toBe(near);
    await expect(dialog(page).getByText("Point on the map", { exact: true })).toHaveCount(0);
  });
});

test("the user moves the map and changes its scale", async ({ page, context, hub }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  const map = dialog(page).getByRole("group", { name: /^Map/ });
  await expect(map.locator("img").first()).toBeVisible();
  const box = (await map.boundingBox()) ?? { x: 0, y: 0 };
  await expect(map.getByRole("button")).toHaveCount(0);
  const tile = () => map.locator("img").first().getAttribute("src");
  const near = await tile();
  await page.mouse.move(box.x + 100, box.y + 100);
  await page.mouse.wheel(0, 100);
  await expect.poll(tile).not.toBe(near);
  await page.mouse.wheel(0, -100);
  await expect.poll(tile).toBe(near);
  await page.mouse.move(box.x + 100, box.y + 100);
  await page.mouse.down();
  await page.mouse.move(box.x + 180, box.y + 130, { steps: 4 });
  await page.mouse.up();
  // A move of the map selects nothing.
  await expect(dialog(page).getByText("Point on the map", { exact: true })).toHaveCount(0);
  await map.click({ position: { x: 60, y: 60 } });
  await button(page, "Send the place by Telegram").click();
  await expect.poll(async () => (await places(hub)).length).toBe(1);
  const [{ place }] = await places(hub);
  // The pixel (60, 60) after the move, at the scale of the streets.
  expect(Math.abs(place.latitude - home.latitude)).toBeLessThan(0.003);
  expect(place.longitude).toBeLessThan(home.longitude - 0.002);
});

test("without the permission, the user selects a point", async ({ page }) => {
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  await expect(sheet.getByRole("status")).toContainText("Tutti cannot see where you are");
  await expect(sheet.getByRole("status")).toContainText(
    "Allow it in the browser settings, or choose a place on the map.",
  );
  await expect(button(page, "Send the place by Telegram")).toBeDisabled();
  await sheet.getByRole("tab", { name: "Live" }).click();
  await expect(button(page, "Share your live location by Telegram")).toBeDisabled();
  await sheet.getByRole("tab", { name: "A place" }).click();
  await sheet.getByRole("group", { name: /^Map/ }).click({ position: { x: 150, y: 90 } });
  await expect(button(page, "Send the place by Telegram")).toBeEnabled();
});

test("shares the live location until the user stops it", async ({ page, hub, context }) => {
  await page.clock.install();
  await permit(context);
  await expect(bar(page)).toHaveCount(0);
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  await sheet.getByRole("tab", { name: "Live" }).click();
  await expect(sheet).toContainText(
    /Dan sees you move on a map in Telegram, until .+\. You can stop before\./,
  );
  await expect(sheet).toContainText("This device sends the position, so keep Tutti open.");
  await expect(sheet).toContainText("Live for 1 hour");
  await button(page, "15 min").click();
  await button(page, "Share your live location by Telegram").click();
  await expect(card(page, "Your live location")).toContainText("15 min left");
  await expect(page.getByRole("list", { name: "Chats" })).toContainText("You: Live location");
  await expect(bar(page)).toContainText("Dan sees where you are");
  // It is below the header of the chat, and the chat list has a line for it.
  const header = await button(page, "Chat options").boundingBox();
  expect((await bar(page).boundingBox())?.y).toBeGreaterThan((header?.y ?? 0) + 40);
  expect((await bar(page).boundingBox())?.height).toBe(56);
  await expect(bar(page).getByRole("button", { name: "Stop sharing" })).toHaveCSS(
    "border-color",
    "rgb(168, 35, 27)",
  );
  const line = button(page, "You share your location");
  await expect(line.getByText("You share your location")).toHaveCSS("font-family", /semibold/);
  await expect(line).toHaveAccessibleDescription("1 chat");
  await line.click();
  await expect(dialog(page)).toHaveAccessibleName("You share your location");
  await dialog(page).getByRole("button", { name: "Close" }).click();
  // The bar is on each screen, and it opens the chat.
  await openSettings(page, "Networks");
  await bar(page).getByRole("button", { name: "Dan sees where you are" }).click();
  await expectTarget(page, "Telegram");

  await context.setGeolocation({ ...home, latitude: 48.87 });
  await page.clock.runFor(16_000);
  await expect.poll(() => signals(hub)).toContain("move 48.8700,2.3672");
  // The device continues after a new load of the page.
  await page.reload();
  await expect(bar(page)).toBeVisible();
  await open(page, "Dan Okafor");
  await context.setGeolocation({ ...home, latitude: 48.88 });
  await expect(async () => {
    await page.clock.runFor(16_000);
    expect(await signals(hub)).toContain("move 48.8800,2.3672");
  }).toPass();

  await bar(page).getByRole("button", { name: "Stop sharing" }).click();
  await expect(bar(page)).toHaveCount(0);
  await expect.poll(() => signals(hub)).toContain("stop");
  const ended = card(page, "Live location ended");
  await expect(ended).toBeVisible();
  await expect(ended).toContainText("Dan no longer sees where you are.");
  await expect(ended).toHaveCSS("background-color", "rgb(239, 239, 237)");
  await expect(ended.getByRole("button")).toHaveCount(0);
  await expect(ended.locator("img")).toHaveCount(0);
});

test("on Telegram, the live location can run until the user stops it", async ({ page, context }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  await sheet.getByRole("tab", { name: "Live" }).click();
  await button(page, "Until I stop").click();
  await expect(sheet).toContainText("Dan sees you move on a map in Telegram, until you stop.");
  await expect(sheet).toContainText("Live until you stop");
  await button(page, "Share your live location by Telegram").click();
  await expect(card(page, "Your live location")).toContainText("Until you stop");
  await expect(bar(page)).toContainText("Until you stop");
  await bar(page).getByRole("button", { name: "Stop sharing" }).click();
  await expect(card(page, "Live location ended")).toBeVisible();
});

test("the bar tells the time left, also when Tutti is open for hours", async ({ page, context }) => {
  await page.clock.install({ time: Date.now() - 3 * 3600_000 });
  await permit(context);
  await page.reload();
  await locate(page, "Dan Okafor");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await page.clock.setSystemTime(Date.now());
  await button(page, "Share your live location by Telegram").click();
  await expect(bar(page)).toContainText("1 hour left");
});

test("the undo of a live location opens the live location again", async ({ page, hub, context }) => {
  await permit(context);
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, undoSendSeconds: 30 } });
  await locate(page, "Dan Okafor");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await button(page, "Share your live location by Telegram").click();
  await button(page, "Undo the message").click();
  await expect(dialog(page).getByRole("tab", { name: "Live" })).toHaveAttribute("aria-selected", "true");
  expect(await places(hub)).toEqual([]);
});

test("the locked screen shows the live location without a name, and stops it", async ({
  page,
  hub,
  context,
}) => {
  await permit(context);
  await open(page, "Dan Okafor"); // Without a touch before it, the lock starts at once.
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, lockMinutes: 1 } });
  await hub.call("SetPassphrase", { new: "open sesame" });
  await page.clock.install();
  await page.reload();
  await locate(page, "Dan Okafor");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await button(page, "Share your live location by Telegram").click();
  await expect(bar(page)).toContainText("Dan sees where you are");
  await page.clock.runFor(70_000);
  await expect(page.getByRole("region", { name: "Lock", exact: true })).toBeVisible();
  await expect(bar(page)).toContainText("A chat sees where you are");
  await expect(page.getByText("Dan Okafor")).toHaveCount(0);
  await expect(bar(page).getByRole("button")).toHaveCount(1);
  // The device still gives its position.
  await context.setGeolocation({ ...home, latitude: 48.89 });
  await expect(async () => {
    await page.clock.runFor(16_000);
    expect(await signals(hub)).toContain("move 48.8900,2.3672");
  }).toPass();
  await bar(page).getByRole("button", { name: "Stop sharing" }).click();
  await expect(bar(page)).toHaveCount(0);
  await expect.poll(() => signals(hub)).toContain("stop");
});

test("tells when the device loses its position", async ({ page, context }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await button(page, "Share your live location by Telegram").click();
  await expect(bar(page)).toContainText("Until");
  await context.clearPermissions();
  await page.reload();
  await expect(bar(page)).toContainText("Tutti cannot see where you are");
  await expect(bar(page).getByRole("button", { name: "Stop sharing" })).toBeEnabled();
});

test("many chats see the user, and each one stops alone", async ({ page, hub, context }) => {
  await permit(context);
  await shareWithTwo(hub);
  await expect(bar(page)).toContainText("2 chats see where you are");
  await bar(page).getByRole("button", { name: "2 chats see where you are" }).click();
  const sheet = dialog(page);
  await sheet.getByRole("button", { name: "Stop sharing with Climbing gear" }).click();
  await sheet.getByRole("button", { name: "Dan Okafor", exact: true }).click();
  await expect(sheet).toHaveCount(0);
  await expectTarget(page, "Telegram");
  await expect(bar(page)).toContainText("Dan sees where you are");
  await messages(page).getByRole("button", { name: "Stop sharing" }).click();
  await expect(bar(page)).toHaveCount(0);
});

test("the list of the live locations stays closed after the last one ended", async ({ page, context }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  const share = async () => {
    await dialog(page).getByRole("tab", { name: "Live" }).click();
    await button(page, "Share your live location by Telegram").click();
    await expect(bar(page)).toContainText("Dan sees where you are");
  };
  await share();
  await button(page, "You share your location").click();
  await dialog(page).getByRole("button", { name: "Stop sharing with Dan Okafor" }).click();
  await expect(dialog(page)).toHaveCount(0);
  await page.keyboard.press("Alt+Shift+g");
  await share();
  await expect(dialog(page)).toHaveCount(0);
});

/** Starts a live location for Dan and for a team from a different device. */
async function shareWithTwo(hub: Hub) {
  const { chats } = await hub.call("ListChats");
  const chat = (title: string) => chats.find((c: Json) => c.title === title);
  const live = { place: { latitude: 48.8, longitude: 2.3 }, liveMinutes: 60 };
  await hub.call("SendMessage", { personId: chat("Dan Okafor").personId, network: "telegram", ...live });
  await hub.call("SendTeamMessage", { teamId: chat("Climbing gear").teamId, ...live });
}

test("a received place opens on a large map", async ({ page, hub, context }) => {
  await hub.call("Receive", { ...dan, place: agency });
  const row = page.getByRole("list", { name: "Chats" }).getByRole("button", { name: /^Dan Okafor, / });
  await expect(row).toContainText("Location");
  await open(page, "Dan Okafor");
  const place = card(page, "Agence Roy");
  await expect(place).toContainText("3 rue Oberkampf");
  await context.route("https://**", (r) => r.fulfill({ body: "the map app" }));
  const popup = page.waitForEvent("popup");
  await place.getByRole("button", { name: "Directions" }).click();
  expect((await popup).url()).toContain("48.8647,2.366");
  await place.getByRole("button", { name: "Open the map" }).click();
  await expect(dialog(page)).toHaveAccessibleName("Agence Roy");
  await expect(dialog(page).locator("img").first()).toBeVisible();
});

test("the live location of the other person moves, gets old, and ends", async ({ page, hub, context }) => {
  await permit(context);
  const { externalId, conversationId } = await hub.call("Receive", { ...dan, place: home, liveMinutes: 60 });
  await open(page, "Dan Okafor");
  const live = card(page, "Dan, live");
  await expect(live).toContainText(/Until .+\. Seen \d+ seconds? ago/);
  await expect(live.getByRole("button", { name: "Directions" })).toBeVisible();
  // The photo of the person moves on the map.
  const photo = await page.evaluate(() => document.createElement("canvas").toDataURL().split(",")[1]);
  await hub.call("SetProfilePhoto", { network: "telegram", address: "@dan", data: photo });
  await expect
    .poll(() => live.locator("img").evaluateAll((all) => all.filter((x) => x.clientWidth === 38).length))
    .toBe(1);
  await live.getByRole("button", { name: "Share mine too" }).click();
  await button(page, "Share your live location by Telegram").click();
  await expect(card(page, "You and Dan, live")).toContainText("0 m apart");
  const move = { network: "telegram", conversationId, externalId };
  await hub.call("MoveReceived", { ...move, place: { latitude: 48.8699, longitude: 2.3672 } });
  const both = card(page, "You and Dan, live");
  await expect(both).toContainText("600 m apart");
  await hub.call("MoveReceived", { ...move, place: { latitude: 48.9, longitude: 2.3672 } });
  await expect(both).toContainText("3.9 km apart");
  await expect(both.getByRole("button", { name: "Directions" })).toHaveCount(0);
  await both.getByRole("button", { name: "Stop mine" }).click();
  await expect(live).toBeVisible();
  await hub.sql("UPDATE live_location SET seen_at = now() - interval '14 minutes'");
  await page.reload();
  await open(page, "Dan Okafor");
  await expect(live).toContainText("Seen 14 minutes ago");
  await live.getByRole("button", { name: "Open the map" }).click();
  await page.keyboard.press("Escape");
  await hub.call("MoveReceived", { ...move, ended: true });
  await expect(live).toHaveCount(0);
  await expect(card(page, "Live location ended")).toHaveCount(2);
  await expect(messages(page)).toContainText("You no longer see where Dan is.");
});

test("a network without live locations needs a public hub", async ({ page, context }) => {
  await permit(context);
  await locate(page, "Bob Chen");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await expect(dialog(page)).toContainText(
    "SMS has no live location, and your Tutti server has no public address for a link.",
  );
  await expect(button(page, "Share your live location by SMS")).toBeDisabled();
});

test("the user selects a different network in the sheet", async ({ page, hub, context }) => {
  await permit(context);
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "SMS");
  await page.keyboard.press("Alt+Shift+g");
  // Each press takes the next network.
  await button(page, "Goes by SMS. Change").click();
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(dialog(page)).toContainText("To Sam by WhatsApp");
  await button(page, "Send the place by WhatsApp").click();
  await expect.poll(async () => (await places(hub)).map((m: Json) => m.network)).toEqual(["whatsapp"]);
  // The next message goes where the place went.
  await expectTarget(page, "WhatsApp");
});

test("the sheet names the account that the place leaves from", async ({ page, hub, context }) => {
  await permit(context);
  for (const address of ["me@home.example", "me@work.example"]) {
    await hub.call("AddAccount", { network: "slack", address });
    await hub.call("Receive", {
      network: `slack:${address}`,
      fromAddress: "U0THEO",
      fromName: "Theo Okafor",
      body: "Where are you?",
    });
  }
  await locate(page, "Theo Okafor");
  const from = async () =>
    /from (me@\w+\.example|your first account)/.exec(await dialog(page).innerText())?.[1];
  await expect.poll(from).toBeTruthy();
  const first = await from();
  await button(page, "Goes by Slack. Change").click();
  await expect.poll(from).not.toBe(first);
  const second = await from();
  await button(page, "Send the place by Slack").click();
  await expect.poll(async () => (await hub.sent()).length).toBe(1);
  await expect(nextMessage(page)).toContainText(new RegExp(`^${second}`, "i"));
});

test("the sheet names the discussion of an email", async ({ page, hub, context }) => {
  await permit(context);
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
  for (const subject of ["Floor plans", "Moving day"])
    await hub.call("Receive", {
      network: "email:me@northlight.example",
      fromAddress: "ines@northlight.example",
      fromName: "Inès Carrel",
      subject,
      body: "Where is it?",
    });
  await locate(page, "Inès Carrel");
  const next = button(page, "Goes by Email. Change");
  for (const place of ["in Moving day", "in Floor plans", "as a new email"]) {
    await expect(dialog(page)).toContainText(`To Inès by Email, from me@northlight.example, ${place}`);
    await next.click();
  }
});

test("the map goes back to the point after the live location", async ({ page, context }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  const sheet = dialog(page);
  const map = sheet.getByRole("group", { name: /^Map/ });
  await expect(map.locator("[data-pin]")).toBeVisible();
  await map.click({ position: { x: 100, y: 60 } });
  await sheet.getByRole("tab", { name: "Live" }).click();
  await expect(map.locator("[data-pin]")).toHaveCount(0);
  const edge = (await map.boundingBox()) ?? { x: 0, y: 0, width: 0 };
  await page.mouse.move(edge.x + 300, edge.y + 200);
  await page.mouse.down();
  await page.mouse.move(edge.x + 20, edge.y + 20, { steps: 4 });
  await page.mouse.up();
  await sheet.getByRole("tab", { name: "A place" }).click();
  const pin = await map.locator("[data-pin]").boundingBox();
  expect((pin?.x ?? 0) + 17 - edge.x).toBeAbout(edge.width / 2);
});

test("a live location without an end stays on its network after a failure", async ({
  page,
  hub,
  context,
}) => {
  await permit(context);
  for (const from of [
    { network: "telegram", fromAddress: "@gina" },
    { network: "sms", fromAddress: "+33600000123" },
  ])
    await hub.call("Receive", { ...from, fromName: "Gina Park", body: "Where are you?" });
  const people = async () =>
    (await hub.call("ListChats")).chats
      .filter((c: Json) => c.title === "Gina Park")
      .map((c: Json) => c.personId);
  await expect.poll(people).toHaveLength(2);
  const [keepPersonId, mergePersonId] = await people();
  await hub.call("MergePersons", { keepPersonId, mergePersonId });
  await expect.poll(people).toHaveLength(1);
  await open(page, "Gina Park");
  await sendWith(page, "Telegram");
  await hub.call("SetBehavior", { network: "telegram", sendError: "no network" });
  const share = async (time: string) => {
    await page.keyboard.press("Alt+Shift+g");
    await dialog(page).getByRole("tab", { name: "Live" }).click();
    await button(page, time).click();
    await button(page, "Share your live location by Telegram").click();
  };
  await share("Until I stop");
  await expect(button(page, "Retry by Telegram")).toBeVisible();
  await expect(button(page, "Send by SMS instead")).toHaveCount(0);
  await share("15 min");
  await expect(button(page, "Send by SMS instead")).toHaveCount(1);
});

test("a thread names the person who saw the live location", async ({ page, hub, context }) => {
  await permit(context);
  await locate(page, "Dan Okafor");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await button(page, "Share your live location by Telegram").click();
  await bar(page).getByRole("button", { name: "Stop sharing" }).click();
  await expect(card(page, "Live location ended")).toBeVisible();
  const [sent] = (await hub.call("ListSent")).messages;
  await hub.call("Receive", { ...dan, body: "I see you", replyTo: sent.externalId });
  await messages(page)
    .getByRole("button", { name: /^1 reply/ })
    .click();
  await expect(page.getByRole("log", { name: "Thread" })).toContainText("Dan no longer sees where you are.");
});

test("asks before the first place on a network", async ({ page, hub, context }) => {
  await permit(context);
  await hub.call("UpdateSettings", {
    settings: { ...(await hub.call("GetSettings")).settings, askFirst: true },
  });
  await page.reload();
  await locate(page, "Dan Okafor");
  await button(page, "Send the place by Telegram").click();
  await expect(dialog(page)).toHaveAccessibleName("Your first message by Telegram");
  expect(await places(hub)).toEqual([]);
  await button(page, "Send the first message").click();
  await expect.poll(async () => (await places(hub)).length).toBe(1);
});

test("everyone in a group sees the live location", async ({ page, context }) => {
  await permit(context);
  await locate(page, "Climbing");
  await dialog(page).getByRole("tab", { name: "Live" }).click();
  await expect(dialog(page)).toContainText("Send a location to the group");
  // The name of the group stands there one time.
  await expect(dialog(page).getByText(/^To .* by /)).toHaveText("To Climbing by WhatsApp");
});

test.describe("on the internet", () => {
  test.use({ split: true, signedIn: false });

  async function signUp(page: Page, hub: Hub) {
    await page.getByLabel("Name", { exact: true }).fill(user.name);
    await page.getByLabel("Password", { exact: true }).fill(user.password);
    await page.getByLabel("Password again").fill(user.password);
    await button(page, "Create account").click();
    await expect(page.getByRole("button", { name: /^Climbing gear, / }).first()).toBeVisible();
    await hub.call("LogIn", user);
  }

  test("a live location that leaves by a different network still moves", async ({ page, hub, context }) => {
    await page.clock.install();
    await permit(context);
    await signUp(page, hub);
    await openMerged(page, "Sam Rivera");
    await sendWith(page, "WhatsApp");
    await hub.call("SetBehavior", { network: "whatsapp", sendError: "phone offline" });
    await page.keyboard.press("Alt+Shift+g");
    await dialog(page).getByRole("tab", { name: "Live" }).click();
    // WhatsApp has live locations, but a linked device cannot move one.
    await expect(dialog(page)).toContainText("Sam sees you move on a map on your Tutti server, until ");
    await expect(dialog(page)).toContainText("To Sam by WhatsApp, as a link");
    await expect(button(page, "Until I stop")).toHaveCount(0);
    await button(page, "Share your live location by WhatsApp").click();
    await button(page, "Send by SMS instead").click();
    await expect(bar(page)).toContainText("Sam sees where you are");
    await context.setGeolocation({ ...home, latitude: 48.87 });
    await expect(async () => {
      await page.clock.runFor(16_000);
      expect(await hub.sql("SELECT place ->> 'Latitude' FROM live_location")).toEqual(["48.87"]);
    }).toPass();
  });

  test("a link shows the position to a person without an account", async ({
    page,
    hub,
    context,
    browser,
  }) => {
    await permit(context);
    await context.grantPermissions(["geolocation", "clipboard-read", "clipboard-write"]);
    await signUp(page, hub);
    await locate(page, "Bob Chen");
    await dialog(page).getByRole("tab", { name: "Live" }).click();
    await expect(dialog(page)).toContainText(
      /SMS has no live location\. Bob gets a link to a map on your Tutti server\. It stops working at /,
    );
    await expect(dialog(page)).toContainText("To Bob by SMS, as a link");
    await button(page, "Share your live location by SMS").click();
    const own = card(page, "Your live location, as a link");
    await expect(own).toContainText(/By SMS\. Until \d/);
    await own.getByRole("button", { name: "Copy the link" }).click();
    await expect(own.getByRole("button", { name: "Copied" })).toBeVisible();
    const link = await page.evaluate(() => navigator.clipboard.readText());
    await expect.poll(async () => (await hub.sent())[0]).toContain(link);

    const visitor = await (await browser.newContext()).newPage();
    await visitor.goto(link);
    await expect(visitor.getByRole("status")).toContainText(/Until .+\. Seen just now\./);
    await expect(visitor.locator("img").first()).toBeVisible();
    await expect(visitor.locator("body")).not.toContainText("Tom");
    // The map also fills a large window.
    await visitor.setViewportSize({ width: 2560, height: 1300 });
    const sides = () =>
      visitor.locator("img").evaluateAll((all) => {
        const boxes = all.map((x) => x.getBoundingClientRect());
        return Math.min(...boxes.map((b) => b.left)) <= 0 && Math.max(...boxes.map((b) => b.right)) >= 2560;
      });
    await expect.poll(sides).toBe(true);
    await expect
      .poll(() =>
        visitor
          .locator("img")
          .evaluateAll((all) => all.every((x) => (x as HTMLImageElement).naturalWidth > 0)),
      )
      .toBe(true);
    await own.getByRole("button", { name: "Stop sharing" }).click();
    await expect(card(page, "Live location ended")).toBeVisible();
    expect((await visitor.reload())?.status()).toBe(404);
    await visitor.context().close();
  });
});
