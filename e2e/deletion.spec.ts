import type { Page, TestInfo } from "@playwright/test";
import { button, expect, type Hub, type Json, messages, openMore, openSettings, test } from "./hub.ts";

const picture =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
const ines = { network: "whatsapp", fromAddress: "+33612345678", fromName: "Inès Carrel" };

const bubble = (page: Page, text: string) => messages(page).getByRole("article").filter({ hasText: text });
const open = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) }).click();
const signals = async (hub: Hub) => ((await hub.call("ListSignals")).signals ?? []) as string[];
const deletions = async (hub: Hub) => (await signals(hub)).filter((s) => s.includes(" delete "));
const ask = (page: Page) => page.getByRole("dialog", { name: "Delete this message?" });

async function personOf(hub: Hub, name: string) {
  const { chats } = await hub.call("ListChats");
  return chats.find((c: Json) => c.title === name).personId as string;
}

/** Sends a message to Inès, and shows it. */
async function toInes(page: Page, hub: Hub, body: string) {
  await hub.call("Receive", { ...ines, body: "When do you come?" });
  await expect(page.getByRole("button", { name: /^Inès Carrel/ })).toBeVisible();
  await hub.call("SendMessage", { personId: await personOf(hub, "Inès Carrel"), network: "whatsapp", body });
  await open(page, "Inès Carrel");
  await expect(bubble(page, body).getByRole("button", { name: /Show when$/ })).toBeVisible();
}

async function startDelete(page: Page, text: string) {
  await (await openMore(bubble(page, text))).getByRole("button", { name: "Delete" }).click();
}

async function shot(page: Page, info: TestInfo, name: string) {
  await page.mouse.move(0, 0);
  await page.screenshot({ path: info.outputPath(`${name}.png`), animations: "disabled" });
}

/** Receives a message of Inès, and deletes it as she does after Tutti has it. */
async function takeBack(hub: Hub, message: object, arrived?: () => Promise<void>) {
  const at = await hub.call("Receive", { ...ines, ...message });
  await expect
    .poll(() => hub.sql(`SELECT count(*) FROM message WHERE external_id = '${at.externalId}'`))
    .toEqual(["1"]);
  await arrived?.();
  await hub.call("DeleteReceived", { network: "whatsapp", ...at });
}

for (const width of [390, 1360]) {
  test(`you delete a message for everyone, with a way back, at ${width}`, async ({ page, hub }, info) => {
    await page.setViewportSize({ width, height: 844 });
    await toInes(page, hub, "18:00 works.");
    await startDelete(page, "18:00 works.");
    const everyone = ask(page).getByRole("radio", { name: /^For everyone/ });
    await expect(everyone).toBeChecked();
    await expect(everyone).toContainText(
      "It goes from WhatsApp for Inès too. Possible for 2 days and 12 hours after you send it.",
    );
    await expect(ask(page).getByRole("radio", { name: /^For me/ })).toContainText(
      "It goes from Tutti on all your devices. Inès keeps it.",
    );
    await shot(page, info, "dialog");
    // A phone has no cross: the question has its own way out.
    const phone = width < 600;
    await expect(ask(page).getByRole("button", { name: "Close" })).toHaveCount(phone ? 0 : 1);
    await ask(page).getByRole("button", { name: "Delete" }).click();
    await expect(ask(page)).toHaveCount(0);
    await expect(bubble(page, "You deleted this message")).toBeVisible();
    await expect(page.getByRole("status").filter({ hasText: "Deleted for everyone" })).toBeVisible();
    await shot(page, info, "undo");
    if (phone) {
      const bar = page.getByRole("status").filter({ hasText: "Deleted for everyone" });
      const { x, width, height } = (await bar.boundingBox()) ?? { x: 0, width: 0, height: 0 };
      expect({ x, width, height }).toEqual({ x: 16, width: 358, height: 60 });
      // The bar comes up from below, and stops above the field. Linux draws the field a little lower.
      await expect.poll(async () => Math.abs(((await bar.boundingBox())?.y ?? 0) - 614)).toBeLessThan(5);
    }
    await button(page, "Undo the deletion").click();
    await expect(bubble(page, "18:00 works.")).toBeVisible();
    expect(await deletions(hub)).toEqual([]);

    // The hub waits, so a closed page changes nothing.
    await startDelete(page, "18:00 works.");
    await ask(page).getByRole("button", { name: "Delete" }).click();
    await expect(bubble(page, "You deleted this message")).toBeVisible();
    await page.goto("about:blank");
    expect(await deletions(hub)).toEqual([]);
    await expect.poll(() => deletions(hub), { timeout: 10_000 }).toHaveLength(1);
  });
}

test("you delete a message for you only", async ({ page, hub }) => {
  await toInes(page, hub, "18:00 works.");
  await startDelete(page, "18:00 works.");
  await ask(page)
    .getByRole("radio", { name: /^For me/ })
    .click();
  await ask(page).getByRole("button", { name: "Delete" }).click();
  await expect(bubble(page, "18:00 works.")).toHaveCount(0);
  await expect(page.getByRole("status").filter({ hasText: "Deleted for you" })).toBeVisible();
  await button(page, "Undo the deletion").click();
  await expect(bubble(page, "18:00 works.")).toBeVisible();
});

test("a message stays with the reason when the network refuses", async ({ page, hub }, info) => {
  await toInes(page, hub, "18:00 works.");
  await hub.call("SetBehavior", { network: "whatsapp", sendError: "offline" });
  await startDelete(page, "18:00 works.");
  await ask(page).getByRole("button", { name: "Delete" }).click();
  const message = bubble(page, "18:00 works.");
  await expect(message.getByRole("alert")).toHaveText("Still there for Inès. WhatsApp refused: offline.", {
    timeout: 10_000,
  });
  await shot(page, info, "refused");
  await hub.call("SetBehavior", { network: "whatsapp" });
  await message.getByRole("button", { name: "Try again to delete the message" }).click();
  await expect(bubble(page, "You deleted this message")).toBeVisible();
  await expect.poll(() => deletions(hub), { timeout: 10_000 }).toHaveLength(1);
});

test("the dialog tells why a message can only go from Tutti", async ({ page, hub }, info) => {
  await toInes(page, hub, "18:00 works.");
  await hub.sql("UPDATE message SET sent_at = now() - interval '61 hours' WHERE body = '18:00 works.'");
  await hub.call("Receive", { ...ines, body: "See you!" });
  await expect(bubble(page, "See you!")).toBeVisible();
  const reason = async (text: string, expected: string) => {
    await startDelete(page, text);
    await expect(ask(page)).toContainText(expected);
    await expect(ask(page).getByRole("radio")).toHaveCount(0);
  };
  await reason("See you!", "Only the person who wrote it can delete it for everyone.");
  await ask(page).getByRole("button", { name: "Cancel" }).click();
  await reason(
    "18:00 works.",
    "WhatsApp allows this for 2 days and 12 hours. This takes it out of Tutti, and Inès keeps it.",
  );
  await shot(page, info, "late");
  await ask(page).getByRole("button", { name: "Cancel" }).click();

  await open(page, "Bob Chen");
  const bob = { personId: await personOf(hub, "Bob Chen"), network: "sms" };
  await hub.call("SendMessage", { ...bob, body: "On my way" });
  await expect(bubble(page, "On my way").getByRole("button", { name: /Show when$/ })).toBeVisible();
  await reason("On my way", "SMS cannot take a message back. This takes it out of Tutti, and Bob keeps it.");
  await ask(page).getByRole("button", { name: "Cancel" }).click();
  await hub.call("SetBehavior", { network: "sms", sendError: "offline" });
  await hub.call("SendMessage", { ...bob, body: "Not gone" });
  await expect(bubble(page, "Not gone").getByRole("alert")).toBeVisible();
  await reason("Not gone", "It was never sent, so nobody else has it.");
});

test("the dialog tells that the network is not connected", async ({ page, hub }) => {
  await page.route("**/GetPersonChat", async (r) => {
    const response = await r.fetch();
    const json = await response.json();
    for (const m of json.messages.filter((m: Json) => m.copies)) {
      m.canDeleteForEveryone = false;
      m.copies = m.copies.map((c: Json) => ({
        ...c,
        canDelete: false,
        limitSeconds: "0",
        notConnected: true,
      }));
    }
    await r.fulfill({ response, json });
  });
  await toInes(page, hub, "18:00 works.");
  await startDelete(page, "18:00 works.");
  await expect(ask(page)).toContainText(
    "WhatsApp is not connected. This takes it out of Tutti, and Inès keeps it.",
  );
  // The page still asks for the chat, and the hub stops before the page.
  await page.unrouteAll({ behavior: "ignoreErrors" });
});

test("a team tells who still has a message", async ({ page, hub }, info) => {
  await hub.call("Receive", {
    network: "email",
    fromAddress: "priya@example.com",
    fromName: "Priya N",
    body: "Hi",
  });
  await expect(page.getByRole("button", { name: /^Priya N/ })).toBeVisible();
  const members = await Promise.all(
    [
      ["Carol Diaz", "slack"],
      ["Alice Martin", "whatsapp"],
      ["Priya N", "email"],
    ].map(async ([name = "", network]) => ({ personId: await personOf(hub, name), network })),
  );
  const { team } = await hub.call("CreateTeam", { name: "Climbers", acceptRelay: true, members });
  await hub.call("SendTeamMessage", { teamId: team.id, body: "I bring the van." });
  await open(page, "Climbers");
  await expect(bubble(page, "the van").getByRole("button", { name: /Show when$/ })).toBeVisible();
  // Slack has no limit, and the limit of WhatsApp is over.
  await hub.sql("UPDATE message SET sent_at = now() - interval '61 hours' WHERE body = 'I bring the van.'");
  await page.reload();
  await open(page, "Climbers");
  await startDelete(page, "the van");
  const everyone = ask(page).getByRole("radio", { name: /^For everyone/ });
  await expect(everyone).toContainText("It goes from Slack for Carol too. It stays with");
  await expect(ask(page).getByRole("radio", { name: /^For me/ })).toContainText("The others keep it.");
  await shot(page, info, "team-dialog");
  await ask(page).getByRole("button", { name: "Delete" }).click();
  const gone = bubble(page, "You deleted this message");
  await gone.getByRole("button", { name: /still have it$/ }).click({ timeout: 10_000 });
  const list = page.getByRole("dialog", { name: "Who still has it" });
  await expect(list).toContainText("Carol");
  await expect(list).toContainText("Deleted");
  await expect(list).toContainText("Too late. WhatsApp allows this for 2 days and 12 hours.");
  await expect(list).toContainText("Email stays with Priya");
  await shot(page, info, "team");
});

test("in the style with lines, a deleted message keeps its time and its mark", async ({ page, hub }) => {
  await toInes(page, hub, "18:00 works.");
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, messageLines: true } });
  // The message moves with the new style, away from a mouse that came before.
  await expect(bubble(page, "18:00 works.")).toContainText(/^You/);
  await startDelete(page, "18:00 works.");
  await ask(page).getByRole("button", { name: "Delete" }).click();
  const gone = bubble(page, "You deleted this message");
  await expect(gone).toContainText(/^You.*\d?\d:\d\d/);
  await expect(gone.getByRole("button", { name: /Show when$/ })).toBeVisible();
});

test("an answer to a deleted message opens its thread, without the name of the author", async ({
  page,
  hub,
}) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, repliesInChat: true } });
  const ferry = await hub.call("Receive", { ...ines, body: "Take the ferry." });
  await hub.call("Receive", { ...ines, body: "It leaves at nine.", replyTo: ferry.externalId });
  await open(page, "Inès Carrel");
  await expect(button(page, "Open the thread of Inès Carrel: Take the ferry.")).toBeVisible();
  await hub.call("DeleteReceived", { network: "whatsapp", ...ferry });
  await button(page, "Open the thread of Deleted message").click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toContainText("It leaves at nine.");
});

test("a line tells who deleted a message", async ({ page, hub }, info) => {
  await takeBack(hub, { body: "Actually, take the ferry." });
  await open(page, "Inès Carrel");
  await expect(bubble(page, "Inès deleted this message")).toBeVisible();
  await expect(messages(page)).not.toContainText("ferry");
  await shot(page, info, "author");
});

for (const width of [390, 1360]) {
  test(`Tutti keeps a message that its author deletes, at ${width}`, async ({ page, hub }, info) => {
    await page.setViewportSize({ width, height: 844 });
    await openSettings(page, "Privacy and data");
    await expect(page.getByText("Off: the message goes, and a line says who deleted it")).toBeVisible();
    const everywhere = page.getByRole("switch", { name: "Keep messages that the author deletes" });
    await expect(everywhere).not.toBeChecked();
    await everywhere.scrollIntoViewIfNeeded();
    await shot(page, info, "settings");
    await page.goto(page.url().replace(/#.*|\?.*/g, ""));
    await hub.call("Receive", { ...ines, body: "Hello" });
    await open(page, "Inès Carrel");
    await button(page, "Chat options").click();
    const here = page.getByRole("switch", { name: "Keep messages that Inès deletes" });
    await expect(page.getByText("Only you see them. Inès is not told.")).toBeVisible();
    await here.scrollIntoViewIfNeeded();
    await here.click();
    await expect(here).toBeChecked();
    await shot(page, info, "options");
    await page.keyboard.press("Escape");

    const files = [
      { name: "plan.png", mediaType: "image/png", data: picture },
      { name: "Plan C.txt", mediaType: "text/plain", data: picture },
    ];
    const kept = bubble(page, "take the ferry");
    // Tutti can keep a file only when it had it before.
    const photo = kept.getByRole("button", { name: "Open plan.png" }).locator("img");
    await takeBack(hub, { body: "Actually, take the ferry.", files }, async () => {
      await expect(photo).toBeVisible();
      const download = page.waitForEvent("download");
      await kept.getByRole("button", { name: "Download Plan C.txt" }).click();
      await download;
    });
    await expect(kept).toContainText("Kept in Tutti. Inès deleted it on WhatsApp.");
    await expect(photo).toBeVisible();
    // The dashed line is around the picture, the file, and the text.
    const dashed = await kept
      .locator("*")
      .evaluateAll((all) => all.filter((e) => getComputedStyle(e).borderStyle === "dashed").length);
    expect(dashed).toBe(3);
    await expect(kept.getByText(/^\. Kept in Tutti/)).toHaveCSS("text-decoration-line", "none");
    await shot(page, info, "kept");
    // An answer or a reaction tells Inès that the message is still here.
    await kept.hover();
    await expect(kept.getByRole("button", { name: /^React|^Reply|^Add a reaction/ })).toHaveCount(0);

    await kept.getByRole("button", { name: "Forward" }).click();
    const sheet = page.getByRole("dialog", { name: "Forward" });
    await sheet.getByLabel("Find a person or a team").fill("carol");
    await sheet.getByRole("checkbox", { name: /^Carol Diaz/ }).click();
    await sheet.getByRole("button", { name: "Forward the message" }).click();
    await expect(sheet.getByRole("alert")).toContainText("The author took this message back.");
    expect(await hub.sent()).toEqual([]);
    await sheet.getByRole("button", { name: "Forward anyway" }).click();
    await expect(sheet).toHaveCount(0);
    await expect.poll(() => hub.sent()).toHaveLength(1);

    await kept.getByText("take the ferry").click();
    const why = page.getByRole("dialog", { name: "Inès deleted this message" });
    await expect(why).toContainText("Tutti kept its copy. Only you see it, and Inès is not told.");
    const chosen = why.getByRole("switch", { name: "Keep messages that Inès deletes" });
    await expect(chosen).toBeChecked();
    const drop = why.getByRole("button", { name: "Delete it here too" });
    await expect(drop).toHaveCSS("background-color", "rgb(255, 255, 255)");
    await shot(page, info, "why");
    await chosen.click();
    await expect(chosen).not.toBeChecked();
    await expect(why.getByRole("button", { name: "Close" })).toHaveCount(width < 600 ? 1 : 2);
    await why.getByRole("button", { name: "Close" }).last().click();
    await expect(why).toHaveCount(0);

    // The line below a picture without a text opens the same sheet, which shows the last choice.
    await kept.getByText("Kept in Tutti.").click();
    await expect(chosen).not.toBeChecked();
    await drop.click();
    await expect(why).toHaveCount(0);
    await expect(kept).toHaveCount(0);
    await expect(bubble(page, "Inès deleted this message")).toBeVisible();
    await button(page, "Undo the deletion").click();
    await expect(kept).toBeVisible();
  });
}
