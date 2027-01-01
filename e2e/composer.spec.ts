import type { Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  type Json,
  messages,
  nextMessage,
  openMerged,
  recording,
  sendWith,
  test,
} from "./hub.ts";

const text = (page: Page) => page.getByLabel("Message", { exact: true });
/** On a phone, the files have a tile of the sheet, and the sheet of the files opens after the choice. */
async function openFiles(page: Page) {
  await button(page, "Add").click();
  const chooser = page.waitForEvent("filechooser");
  await dialog(page).getByRole("button", { name: "File" }).click();
  await (await chooser).setFiles({ name: "plan.txt", mimeType: "text/plain", buffer: Buffer.from("a") });
  await expect(dialog(page)).toHaveAccessibleName(/^Send /);
}
const place = (page: Page) => nextMessage(page);
const box = async (page: Page, name: string) => {
  const at = await button(page, name).boundingBox();
  if (!at) throw new Error(`${name} is not on the screen`);
  return at;
};
/** The bar around the field, with its border. */
const bar = (page: Page) =>
  // The sheet of the files has a field with the same name.
  text(page)
    .first()
    .evaluate((el) => {
      const { x, y, width, height } = (el.parentElement as HTMLElement).getBoundingClientRect();
      return { x, width, height, below: innerHeight - y - height };
    });

async function useAssistant(hub: Hub) {
  await hub.call("SaveModel", {
    model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" },
    apiKey: "sk-test",
  });
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", {
    settings: { ...settings, assistant: { level: "ASSISTANT_LEVEL_DRAFT" } },
  });
}

test("with one account, the icon alone tells the discussion of an email", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "email",
    fromAddress: "ines@carrel.example",
    fromName: "Inès Carrel",
    body: "Hello",
  });
  await page.getByRole("button", { name: /^Inès Carrel, / }).click();
  await expect(messages(page)).toContainText("Hello");
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: Json) => c.title === "Inès Carrel");
  for (const subject of ["Floor plans", "Moving day"])
    await hub.call("SendMessage", { personId, network: "email", newEmail: true, subject, body: "Hello" });
  await expect(place(page)).toHaveAttribute("title", "Email. In Moving day, to Inès");
  await expect(place(page)).toHaveText("");
  const [icon, send] = [await place(page).boundingBox(), await box(page, "Send by Email")];
  expect(icon?.y).toBe(send.y);

  await place(page).click();
  await page.getByRole("button", { name: /^In Floor plans, to Inès/ }).click();
  await expect(place(page)).toHaveAccessibleName("Send by Email. In Floor plans, to Inès. Change");
  await text(page).fill("I prefer the second plan.");
  await text(page).press("Enter");
  await expect
    .poll(async () => (await hub.call("ListSent")).messages?.at(-1))
    .toMatchObject({ body: "I prefer the second plan.", subject: "Floor plans" });
});

test("the bar keeps its edge while the user writes", async ({ page }) => {
  await openMerged(page, "Sam Rivera");
  const edge = () =>
    text(page).evaluate((el) => {
      const { borderColor, boxShadow } = getComputedStyle(el.parentElement as HTMLElement);
      return { borderColor, boxShadow };
    });
  const rest = await edge();
  await text(page).click();
  await expect(text(page)).toBeFocused();
  expect(await edge()).toEqual(rest);
});

test("the icon says where the message goes, and words come only when it is not enough", async ({
  page,
  hub,
}) => {
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await expect(place(page)).toHaveText("");
  await expect(place(page)).toHaveAttribute("title", "WhatsApp. +33 6 00 00 00 01");
  expect(await place(page).boundingBox()).toMatchObject({ width: 44, height: 44 });
  await expect(text(page)).toHaveAttribute("placeholder", "Message to Sam");

  // The first message to a person is a surprise for them, so the bar says it.
  await button(page, "New").click();
  await button(page, "New contact").click();
  await page.getByLabel("First name", { exact: true }).fill("Inès");
  await page.getByLabel("Phone number or email address 1", { exact: true }).fill("ines@carrel.example");
  await button(page, "Save").click();
  await button(page, "Write with Email").click();
  await expect(nextMessage(page, "Email")).toHaveText(
    "First email to InèsYou never sent Inès an email from Tutti",
  );

  // The people of a team, when each has their own network.
  const { chats } = await hub.call("ListChats");
  const id = (name: string) => chats.find((c: Json) => c.title === name).personId;
  await hub.call("CreateTeam", {
    name: "Climbers",
    acceptRelay: true,
    members: [
      { personId: id("Bob Chen"), network: "sms" },
      { personId: id("Carol Diaz"), network: "slack" },
    ],
  });
  await page.getByRole("button", { name: /^Climbers/ }).click();
  await expect(place(page)).toHaveText("2To 2 peopleEach on their own network");
  await expect(text(page)).toHaveAttribute("placeholder", "Message to the team");
  const hint = () => text(page).evaluate((e) => getComputedStyle(e, "::placeholder").color);
  expect(await hint()).toBe("rgb(117, 117, 117)");
});

test("the focus is strong and moves nothing, and the buttons have an order", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await text(page).blur();
  const rest = await bar(page);
  expect(rest).toEqual({ x: 372, width: 1040, height: 114, below: 20 });
  const names = ["Attach", "Emoji", "Record a voice message", "Send by WhatsApp"];
  const places = async () => Promise.all(names.map((n) => box(page, n)));
  const before = await places();
  expect(before.map((b) => b.width)).toEqual([38, 38, 38, 44]);
  expect(before.map((b) => b.x)).toEqual(before.map((b) => b.x).toSorted((a, b) => a - b));
  await text(page).focus();
  expect(await places()).toEqual(before);
  expect(await bar(page)).toEqual(rest);
  // Tab follows the order of the screen.
  await text(page).fill("Hello");
  await place(page).focus();
  for (const name of names) {
    await page.keyboard.press("Tab");
    await expect(button(page, name)).toBeFocused();
  }
});

test("the files are beside the chat, and the chat leaves its place to them", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await openMerged(page, "Sam Rivera");
  await sendWith(page, "WhatsApp");
  await text(page).fill("I marked the wall.");
  await button(page, "Attach").click();
  expect(await dialog(page).boundingBox()).toEqual({ x: 1000, y: 0, width: 440, height: 900 });
  await expect(place(page)).toHaveCount(1);
  await expect(button(page, "Send by WhatsApp")).toHaveCount(1);
  await expect.poll(async () => (await bar(page)).width).toBe(600);
  await page.keyboard.press("Escape");
  await expect(dialog(page)).toHaveCount(0);
  await expect.poll(async () => (await bar(page)).width).toBe(1040);
  await expect(text(page)).toHaveValue("I marked the wall.");
  await expect(button(page, "Send by WhatsApp")).toBeEnabled();
});

test("the files are beside a thread that is in the place of the chat", async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.getByRole("button", { name: /^Carol Diaz/ }).click();
  await messages(page)
    .getByRole("button", { name: /^2 replies/ })
    .click();
  await expect(messages(page)).toHaveCount(0);
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await thread.getByRole("button", { name: "Attach" }).click();
  const files = await dialog(page).boundingBox();
  await expect
    .poll(async () => {
      const at = await thread.boundingBox();
      return at && at.x + at.width;
    })
    .toBe(files?.x);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("all the buttons share one row, and a draft changes in a small panel", async ({ page, hub }) => {
    await useAssistant(hub);
    await page.reload();
    await page.getByRole("button", { name: /^Dan Okafor/ }).click();
    await expect(button(page, "Draft a reply")).toBeVisible();
    expect(await bar(page)).toEqual({ x: 12, width: 366, height: 114, below: 28 });
    await button(page, "Draft a reply").click();
    await expect(button(page, "Clear the draft")).toBeVisible();
    await expect(button(page, "Record a voice message")).toHaveCount(0);
    expect((await bar(page)).height).toBe(114);
    for (const name of ["Another draft", "Change the draft", "Clear the draft"])
      expect((await box(page, name)).width).toBe(40);
    await button(page, "Change the draft").click();
    const panel = page.getByRole("region", { name: "Change the draft" });
    expect((await panel.boundingBox())?.height).toBe(174);
    // Three choices, and each one is complete.
    const choices = ["Shorter", "Warmer", "More formal"];
    await expect(panel.getByRole("button")).toHaveText(["", "Rewrite", ...choices]);
    for (const name of choices) await expect(button(page, name)).toBeInViewport({ ratio: 1 });
    expect((await box(page, "Rewrite")).width).toBeCloseTo(87.7, 1);
    await panel.getByRole("button", { name: "Warmer" }).click();
    await expect(panel).toHaveCount(0);

    // On a very small screen the row wraps, and each button stays in the bar.
    await page.setViewportSize({ width: 320, height: 568 });
    for (const name of ["Another draft", "Add", "Send by Telegram"]) {
      const at = await box(page, name);
      expect(at.x).toBeGreaterThan(12);
      expect(at.x + at.width).toBeLessThan(308);
    }
  });

  test("the button Add has all that a message can have", async ({ page, hub }, info) => {
    await useAssistant(hub);
    await page.reload();
    await page.getByRole("button", { name: /^Dan Okafor/ }).click();
    await button(page, "Add").click();
    const sheet = dialog(page);
    const tiles = ["Photo", "Camera", "File", "Emoji", "GIF", "Poll", "Event", "Location", "Later", "Draft"];
    const boxes = await Promise.all(tiles.map((name) => sheet.getByRole("button", { name }).boundingBox()));
    expect(boxes.map((b) => b?.height)).toEqual(tiles.map(() => 76));
    expect(new Set(boxes.map((b) => Math.round(b?.width ?? 0))).size).toBe(1);
    await page.screenshot({ path: info.outputPath("add.png") });

    const chooser = page.waitForEvent("filechooser");
    await sheet.getByRole("button", { name: "File" }).click();
    await (await chooser).setFiles({ name: "plan.txt", mimeType: "text/plain", buffer: Buffer.from("a") });
    // The files show before they leave.
    await expect(dialog(page)).toHaveAccessibleName("Send 1 file to Dan");
    await dialog(page).getByRole("button", { name: "Remove plan.txt" }).click();
    await dialog(page).getByRole("button", { name: "Close" }).click();

    await button(page, "Add").click();
    await sheet.getByRole("button", { name: "Emoji" }).click();
    await expect(dialog(page)).toHaveAccessibleName("Emoji");
    await dialog(page).getByRole("button", { name: "🎉" }).click();
    await expect(text(page)).toHaveValue("🎉");
    await button(page, "Add").click();
    await sheet.getByRole("button", { name: "Later" }).click();
    await expect(dialog(page)).toHaveAccessibleName("Send later");
    await dialog(page).getByRole("button", { name: "Close" }).click();
    await button(page, "Add").click();
    await sheet.getByRole("button", { name: "Location" }).click();
    await expect(dialog(page)).toHaveAccessibleName("Send a location to Dan");
    await dialog(page).getByRole("button", { name: "Close" }).click();
    await text(page).fill("");
    await button(page, "Add").click();
    await sheet.getByRole("button", { name: "Draft" }).click();
    await expect(button(page, "Clear the draft")).toBeVisible();
    expect(await hub.sent()).toEqual([]);
  });

  test("two accounts that start with the same letters show their complete address", async ({ page, hub }) => {
    const accounts = ["thomas.moulard@home.example", "thomas.moulard@work.example"];
    for (const address of accounts) {
      await hub.call("AddAccount", { network: "email", address });
      await hub.call("Receive", {
        network: `email:${address}`,
        fromAddress: "eve@example.com",
        fromName: "Eve Stone",
        body: `To ${address}`,
      });
    }
    await page.getByRole("button", { name: /^Eve Stone/ }).click();
    // Nothing of the words is cut, to the side or below.
    const complete = (button = place(page)) =>
      button
        .getByText("thomas.moulard@work.example", { exact: true })
        .evaluate((el) => el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight);
    for (const width of [390, 360, 320]) {
      await page.setViewportSize({ width, height: 640 });
      expect(await complete()).toBe(true);
      await openFiles(page);
      expect(await complete(dialog(page).getByRole("button", { name: /Change$/ }))).toBe(true);
      // The sheet listens to the keyboard when it has the focus, some milliseconds after it shows.
      await expect(page.locator("[aria-modal] :focus")).toHaveCount(1);
      await page.keyboard.press("Escape");
      await expect(dialog(page)).toHaveCount(0);
    }
  });

  test("the people of an email are beside the button that sends the files", async ({ page, hub }) => {
    await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
    await hub.call("Receive", {
      network: "email:me@northlight.example",
      fromAddress: "ines@northlight.example",
      fromName: "Inès Carrel",
      subject: "Lease",
      body: "Here is the lease.",
      copy: [{ address: "camille@agence.example", name: "Camille Roy" }],
    });
    await page.getByRole("button", { name: /^Inès Carrel, Camille Roy/ }).click();
    await openFiles(page);
    const middle = async (name: string | RegExp) => {
      const at = await dialog(page).getByRole("button", { name }).boundingBox();
      return at ? at.y + at.height / 2 : Number.NaN;
    };
    // The sheet moves while it opens, so each number waits for its end.
    const below = (name: string | RegExp) =>
      expect.poll(async () =>
        Math.round((await middle("Send by email to Inès and Camille")) - (await middle(name))),
      );
    await below(/Change people$/).toBe(0);
    await below("Reply to only Inès").toBe(0);
    // Without room for both, the people have their own row above the button.
    await page.setViewportSize({ width: 320, height: 640 });
    await below(/Change people$/).toBeGreaterThan(48);
  });

  test("a voice message stays on a very small screen", async ({ page, hub, context }) => {
    await context.grantPermissions(["microphone"]);
    await page.getByRole("button", { name: /^Dan Okafor/ }).click();
    await button(page, "Record a voice message").click();
    await expect(page.getByRole("group", { name: "Recording" })).toContainText("0:01");
    await button(page, "Stop the recording").click();
    await button(page, "Send by Telegram").click();
    await hub.call("Receive", {
      network: "telegram",
      fromAddress: "@dan",
      fromName: "Dan Okafor",
      files: [{ name: "answer.wav", mediaType: "audio/wav", data: recording(0).toString("base64") }],
    });
    const sounds = messages(page).getByRole("group", { name: /^(Voice message|answer\.wav)$/ });
    await expect(sounds).toHaveCount(2);
    for (const width of [390, 360, 320]) {
      await page.setViewportSize({ width, height: 640 });
      for (const sound of await sounds.all()) {
        for (const part of [sound.getByRole("button", { name: "Play" }), sound.getByText(/^\d+:\d\d$/)]) {
          await expect(part).toBeInViewport({ ratio: 1 });
        }
      }
    }
    // The speed shows while the message plays.
    await sounds.first().getByRole("button", { name: "Play" }).click();
    await expect(sounds.first().getByRole("button", { name: /^Speed/ })).toBeInViewport({ ratio: 1 });
  });
});

test("the send menu names the person, and shows no code of a network", async ({ page, hub }, info) => {
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000951",
    fromName: "Lou",
    body: "hi",
  });
  await hub.call("Receive", {
    network: "linkedin",
    fromAddress: "ACoAAAA2ogkB3H",
    fromName: "Lou Martin",
    body: "hello",
  });
  await expect(page.getByRole("button", { name: /^Lou, WhatsApp/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Lou Martin, LinkedIn/ })).toBeVisible();
  const { chats } = await hub.call("ListChats");
  const [keep, merge] = ["Lou", "Lou Martin"].map(
    (title) => chats.find((c: Json) => c.title === title).personId,
  );
  await hub.call("MergePersons", { keepPersonId: keep, mergePersonId: merge });
  await page.getByRole("button", { name: /^Lou, WhatsApp and LinkedIn/ }).click();
  await nextMessage(page).click();
  const menu = page.getByRole("menu", { name: "Send with" });
  await expect(menu).toContainText("+33 6 00 00 09 51");
  await expect(menu).toContainText("Lou Martin");
  await expect(page.getByText("ACoAAAA2ogkB3H")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("menu.png") });
  await page.keyboard.press("Escape");
});

test("a later message asks again when the user wrote in the chat after it", async ({ page, hub }, info) => {
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expectTarget(page, "SMS");
  await text(page).fill("Are we still on for today?");
  await page.keyboard.press("ControlOrMeta+Shift+Enter");
  const sheet = dialog(page);
  await expect(sheet).toContainText("If you write to Bob before then, Tutti asks again.");
  await sheet.getByRole("button", { name: "Pick a date and time" }).click();
  await page.screenshot({ path: info.outputPath("later.png") });
  await page.keyboard.press("Escape");
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Bob Chen");
  await hub.call("SendMessage", {
    personId,
    network: "sms",
    body: "Are we still on for today?",
    sendAt: new Date(Date.now() + 4000).toISOString(),
  });
  await text(page).fill("I am there at six");
  await text(page).press("Enter");
  await expect(messages(page)).toContainText("You wrote in this chat after you planned this message.", {
    timeout: 20_000,
  });
  expect(await hub.sent()).toEqual(["sms:I am there at six"]);
  await page.screenshot({ path: info.outputPath("again.png") });
  await messages(page).getByRole("button", { name: "Send it now" }).click();
  await expect.poll(hub.sent).toEqual(["sms:I am there at six", "sms:Are we still on for today?"]);
});

test("a forward says which account sends the copy", async ({ page, hub }, info) => {
  await hub.call("AddAccount", { network: "slack", address: "me@studio.example" });
  await hub.call("Receive", {
    network: "slack:me@studio.example",
    fromAddress: "U0THEO",
    fromName: "Theo Okafor",
    body: "Hi",
  });
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  const message = messages(page).getByRole("article").first();
  await message.hover();
  await message.getByRole("button", { name: "Forward" }).click();
  await dialog(page)
    .getByRole("checkbox", { name: /^Theo Okafor/ })
    .click();
  await expect(dialog(page)).toContainText("from me@studio.example");
  await page.screenshot({ path: info.outputPath("forward.png") });
  await dialog(page).getByRole("button", { name: "Forward the message" }).click();
  await expect.poll(hub.sent).toHaveLength(1);
  await expect(dialog(page)).toHaveCount(0);
});

test("the menu of the networks has only the networks and a later time, above the composer", async ({
  page,
}, info) => {
  await openMerged(page, "Sam Rivera");
  await place(page).click();
  const menu = page.getByRole("menu", { name: "Send with" });
  await expect(menu.getByRole("button").last()).toHaveText("Send later");
  await expect(menu.getByRole("button", { name: /^Send with/ })).not.toHaveCount(0);
  await expect(menu.getByRole("switch")).toHaveCount(0);
  await page.screenshot({ path: info.outputPath("networks.png") });
  const [list, field] = [await menu.boundingBox(), await text(page).boundingBox()];
  if (!list || !field) throw new Error("no menu or no field");
  // The composer has a line of 1 around its field.
  expect(list.x).toBeCloseTo(field.x - 1, 0);
  expect(field.y - 1 - list.y - list.height).toBeCloseTo(8, 0);
});

test("the emojis end above the composer, and their search takes no key before a click", async ({ page }) => {
  await openMerged(page, "Sam Rivera");
  await button(page, "Emoji").click();
  const menu = page.getByRole("menu", { name: "Emoji" });
  await expect(menu.getByLabel("Search emojis")).not.toBeFocused();
  const [list, field] = [await menu.boundingBox(), await text(page).boundingBox()];
  if (!list || !field) throw new Error("no emojis or no field");
  expect(list.x + list.width).toBeCloseTo(field.x + field.width + 1, 0);
  expect(field.y - 1 - list.y - list.height).toBeCloseTo(8, 0);
});
