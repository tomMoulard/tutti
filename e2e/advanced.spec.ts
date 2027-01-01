import { readFile } from "node:fs/promises";
import type { Page } from "@playwright/test";
import { button, dialog, expect, type Hub, type Json, openSettings, test, unfold } from "./hub.ts";

const large = { width: 1360, height: 900 };
const small = { width: 390, height: 844 };
test.use({ viewport: large });

const file = (page: Page) => page.getByLabel("Config file", { exact: true }).and(page.getByRole("textbox"));
const settings = async (hub: Hub): Promise<Json> => (await hub.call("GetSettings")).settings;
const optionsOf = async (hub: Hub, title: string) =>
  (await hub.call("ListChats")).chats.find((c: Json) => c.title === title);

/** Puts a value in the place of the one of a line. */
async function change(page: Page, line: string, value: string) {
  const text = await file(page).inputValue();
  const next = text.replace(new RegExp(`^(${line} += ).*$`, "m"), `$1${value}`);
  expect(next).not.toBe(text);
  await file(page).fill(next);
}
const save = (page: Page) => page.getByRole("button", { name: "Save", exact: true });
async function saveFile(page: Page) {
  await save(page).click();
  await expect(button(page, "Cancel")).toHaveCount(0);
}

test.describe("with the values of a new user", () => {
  test.use({ startValues: true });

  test("the config file has each option, and changes them", async ({ page, hub }) => {
    const bob = await optionsOf(hub, "Bob Chen");
    await hub.call("SetChatOptions", { personId: bob.personId, options: { alwaysNotify: true } });
    await openSettings(page, "Advanced");
    await expect(file(page)).toHaveValue(
      /^# Tutti reads this file when you save it\.\n\[composer\]\nsend_with/,
    );
    await expect(file(page)).toHaveValue(/\[person\."Bob Chen"\]\nnotify {7}= "always"/);
    await expect(page.getByText("No errors. 1 value differs from the default.")).toBeVisible();
    await expect(save(page)).toBeDisabled();
    await expect(button(page, "Reset all settings")).toHaveCount(0);

    await change(page, "undo_send", '"10s"');
    await change(page, "group", '"0m"');
    await change(page, "density", '"compact"');
    await change(page, "notify", '"normal"');
    await change(page, "summary_times", '["08:00", "18:30"]');
    await file(page).fill(
      `${await file(page).inputValue()}\n[network.slack]\nquiet_hours = "18:00-09:00"\non_message = "draft"\n`,
    );
    await saveFile(page);
    expect(await settings(hub)).toMatchObject({
      undoSendSeconds: 10,
      density: "DENSITY_COMPACT",
      enterIsSend: true,
      notifications: { summaryMinutes: [480, 1110] },
      networkRules: {
        slack: { quiet: { startMinute: 1080, endMinute: 540 }, assistant: "ASSISTANT_LEVEL_DRAFT" },
      },
    });
    expect((await optionsOf(hub, "Bob Chen")).options?.alwaysNotify ?? false).toBe(false);

    await button(page, "Reset all settings").click();
    await dialog(page).getByRole("button", { name: "Reset all settings" }).click();
    await expect(dialog(page)).toHaveCount(0);
    expect(await settings(hub)).toMatchObject({ enterIsSend: true, autoLockMinutes: 5 });
    expect((await settings(hub)).undoSendSeconds).toBe(5);
    expect((await settings(hub)).groupMinutes).toBeUndefined();

    // The file has no time zone, but it is also a setting of the user.
    await hub.call("UpdateSettings", {
      settings: { ...(await settings(hub)), ownTimeZone: true, timeZone: "Pacific/Auckland" },
    });
    await button(page, "Reset all settings").click();
    await dialog(page).getByRole("button", { name: "Reset all settings" }).click();
    await expect(button(page, "Reset all settings")).toHaveCount(0);
    await expect.poll(async () => (await settings(hub)).timeZone).not.toBe("Pacific/Auckland");
  });

  test("the config file leaves and comes back, and its history stays", async ({ page, hub }) => {
    await openSettings(page, "Advanced");
    await button(page, "History").click();
    await expect(dialog(page)).toContainText("You did not change a setting yet.");
    await button(page, "Close").click();
    await button(page, "Compare with default").click();
    await expect(dialog(page)).toContainText("No value differs from the default.");
    await button(page, "Close").click();

    const [exported] = await Promise.all([page.waitForEvent("download"), button(page, "Export").click()]);
    expect(exported.suggestedFilename()).toBe("tutti.toml");
    const text = await readFile(await exported.path(), "utf8");
    expect(text).toBe(await file(page).inputValue());

    const [chooser] = await Promise.all([page.waitForEvent("filechooser"), button(page, "Import").click()]);
    await chooser.setFiles({
      name: "other.toml",
      mimeType: "application/toml",
      buffer: Buffer.from(text.replace(/^corners .*$/m, "corners = 4")),
    });
    await expect(file(page)).toHaveValue(/corners = 4/);
    // An import changes nothing before the user saves it.
    expect((await settings(hub)).corners).toBeUndefined();
    await saveFile(page);
    expect((await settings(hub)).corners).toBe(4);

    await button(page, "Compare with default").click();
    await expect(dialog(page)).toContainText("look.corners4. The default is 16.");
    await button(page, "Close").click();
    await button(page, "History").click();
    await dialog(page)
      .getByRole("button", { name: /^Until / })
      .filter({ hasText: "1 value differs from now" })
      .click();
    await expect(file(page)).toHaveValue(/corners += 16/);
    await saveFile(page);
    expect((await settings(hub)).corners).toBeUndefined();
  });
});

test("a phone resets all the settings on the page Advanced", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await hub.call("UpdateSettings", { settings: { ...(await settings(hub)), density: "DENSITY_COMPACT" } });
  await openSettings(page, "Advanced");
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await unfold(page);
  await button(page, "Reset all settings").click();
  await dialog(page).getByRole("button", { name: "Reset all settings" }).click();
  await expect(button(page, "Reset all settings")).toHaveCount(0);
  expect((await settings(hub)).density).toBeUndefined();
});

test("the config file shows each value as it is", async ({ page, hub }) => {
  await hub.call("UpdateSettings", {
    settings: {
      ...(await settings(hub)),
      colorSet: "COLOR_SET_OCEAN",
      notifications: { ways: { person: { banner: true } }, wordRules: [{ words: ["urgent"] }] },
    },
  });
  await openSettings(page, "Advanced");
  await expect(file(page)).toHaveValue(/\[look\]\n(.+\n)*color_set += "ocean"/);
  await expect(file(page)).toHaveValue(/\[notifications\]\n(.+\n)*sound += "device"/);
  await expect(file(page)).toHaveValue(/\[notifications\.ways\.person\]\nbanner += true\nsound += false/);
  // A rule without an end is always on.
  await expect(file(page)).toHaveValue(/word_rules += \[\{ words = \["urgent"\], networks = \[\] \}\]/);
  await change(page, "color_set", '"tutti"');
  await saveFile(page);
  expect((await settings(hub)).colorSet).toBeUndefined();
});

test("the config file tells what is wrong in it", async ({ page }) => {
  await openSettings(page, "Advanced");
  const start = await file(page).inputValue();
  const wrong: [text: string, problem: string][] = [
    ["[look", "Line 1:"],
    ['[look]\ntheme = "blue"', 'look.theme cannot be "blue". Use device, light, dark, black.'],
    ["[look]\nwidth = 3", "Tutti does not know look.width."],
    ["look = 3", "Tutti does not know look."],
    ['[look]\ncorners = "round"', 'look.corners cannot be "round". Write a number.'],
    [
      "[composer]\nundo_send = 5",
      'composer.undo_send cannot be 5. Write a number and its unit, such as "5s".',
    ],
    ["[composer]\nsend_with = 1", "composer.send_with cannot be 1. Use enter, mod_enter."],
    ["[composer]\nspelling = 1", "composer.spelling cannot be 1. Write true or false."],
    ["[composer]\nquick_reactions = 1", "Write a list in square brackets."],
    ["[chats]\nviews = [1]", "chats.views cannot be 1. It is a section with its own lines."],
    ['[network.slack]\nquiet_hours = "18:00"', 'Write two times such as "18:00-09:00", or "never".'],
    ['[notifications]\nsummary_times = ["8"]', 'Write a time such as "08:00".'],
    ['[notifications]\nword_rules = [{ until = "soon" }]', "Write a moment such as"],
    ['[person."Nobody"]\nnotify = "always"', "You have no chat with the name “Nobody”, or it is hidden."],
  ];
  for (const [text, problem] of wrong) {
    await file(page).fill(text);
    await expect(page.getByRole("alert")).toContainText(problem);
    await expect(save(page)).toBeDisabled();
    await expect(button(page, "Compare with default")).toBeDisabled();
  }
  await button(page, "Cancel").click();
  await expect(file(page)).toHaveValue(start);
  // Only the hub knows what the CSS can load.
  await change(page, "css", '"a { background: url(//example.com) }"');
  await save(page).click();
  await expect(page.getByRole("alert")).toBeVisible();
  await change(page, "css", '""');
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("a file that deletes messages asks first", async ({ page, hub }) => {
  await openSettings(page, "Advanced");
  await change(page, "keep", '"30d"');
  await save(page).click();
  await expect(dialog(page)).toContainText("The file has new times to keep messages.");
  await dialog(page).getByRole("button", { name: "Cancel" }).click();
  expect((await settings(hub)).keepDays).toBeUndefined();
  await save(page).click();
  await button(page, "Save and delete").click();
  await expect(button(page, "Cancel")).toHaveCount(0);
  expect((await settings(hub)).keepDays).toBe(30);
});

test("a profile turns on with a space, or by hand", async ({ page, hub }, info) => {
  const { space } = await hub.call("SaveSpace", { space: { name: "Work" } });
  await page.reload();
  await openSettings(page, "Advanced");
  const add = async (name: string, when?: string) => {
    await button(page, "New profile").click();
    await dialog(page).getByLabel("Name").fill(name);
    if (when) {
      await dialog(page)
        .getByRole("button", { name: /^Turns on: / })
        .click();
      await page.getByRole("menu").getByRole("button", { name: when }).click();
    }
    await save(page).last().click();
    await expect(dialog(page)).toHaveCount(0);
  };
  await add("Work", "When you are in Work");
  await add("Holidays");
  const work = button(page, "Work").filter({ hasText: "When you are in Work" });
  const holidays = button(page, "Holidays").filter({ hasText: "You turn it on" });
  await expect(work).not.toContainText("On now");

  await holidays.click();
  await button(page, "Turn on").click();
  await expect(holidays).toContainText("On now");
  await change(page, "theme", '"dark"');
  await saveFile(page);
  expect((await settings(hub)).theme).toBe("THEME_DARK");
  await holidays.click();
  await button(page, "Turn off").click();
  await expect(holidays).not.toContainText("On now");
  await expect(file(page)).toHaveValue(/theme .*"device"/);

  await hub.call("OpenSpace", { spaceId: space.id });
  await expect(work).toContainText("On now");
  await page.screenshot({ path: info.outputPath("advanced.png") });
  await work.click();
  await button(page, "Delete the profile").click();
  await expect(work).toHaveCount(0);
  await expect(holidays).toBeVisible();
});

test("the user gives an address to the webhooks, and a token to an agent", async ({ page, hub }) => {
  await openSettings(page, "Advanced");
  await button(page, "Webhooks").click();
  const sheet = dialog(page);
  await sheet.getByLabel("Address").fill("ftp://example.com");
  await sheet.getByRole("button", { name: "Add" }).click();
  await expect(sheet.getByRole("alert")).toBeVisible();
  // Nobody answers there, so this test calls nobody.
  const address = "http://127.0.0.1:9/tutti";
  await sheet.getByLabel("Address").fill(address);
  await sheet.getByRole("button", { name: "Add" }).click();
  await expect(sheet.getByRole("group", { name: "Secret of the webhook" })).toBeVisible();
  await expect(sheet.getByRole("group", { name: address })).toContainText("Tutti did not use it yet");
  await sheet.getByRole("switch", { name: address }).click();
  await button(page, "Close").click();
  const row = button(page, "Webhooks");
  await expect(row).toContainText("0 active");
  await row.click();
  await button(page, `Delete ${address}`).click();
  await button(page, "Close").click();
  await expect(row).toContainText("None");

  await expect(button(page, "Agents")).toHaveCount(0);
  await page.getByRole("switch", { name: "MCP server" }).click();
  await button(page, "Agents").click();
  await expect(sheet.getByRole("group", { name: "Address of the MCP server" })).toContainText("/mcp");
  await sheet.getByLabel("Name").fill("Notes");
  await sheet.getByRole("button", { name: "Add" }).click();
  await expect(sheet.getByRole("group", { name: "Token of the agent" })).toBeVisible();
  await expect(sheet).toContainText("It did not ask yet");
  expect((await hub.call("ListAgents")).agents).toHaveLength(1);
  await button(page, "Remove Notes").click();
  await expect(button(page, "Remove Notes")).toHaveCount(0);
  await button(page, "Close").click();

  await page.getByRole("switch", { name: "API", exact: true }).click();
  await page.getByRole("switch", { name: "Command line" }).click();
  const sort = page.getByRole("switch", { name: "Sort messages by topic" });
  await sort.click();
  await expect.poll(async () => (await settings(hub)).assistant?.noTopicSort).toBe(true);
  await expect.poll(() => settings(hub)).toMatchObject({ noApi: true, noCommandLine: true, mcp: true });
  await button(page, "Reset this page").click();
  await expect(button(page, "Reset this page")).toHaveCount(0);
  await expect(sort).toBeChecked();
  await button(page, "Open the logs").click();
  await expect(dialog(page).getByRole("log")).toContainText("INFO");
});

test("the CSS of the user changes the page, and an address opens it without", async ({ page }) => {
  await openSettings(page, "Advanced");
  const heading = page.getByRole("heading", { name: "Profiles" });
  const css = async (text: string) => {
    await button(page, "Edit your own CSS").click();
    await dialog(page).getByLabel("CSS").fill(text);
    await dialog(page).getByRole("button", { name: "Save" }).click();
  };
  await css('[role="heading"], h2 { background: url(//example.com/x) }');
  await expect(dialog(page).getByRole("alert")).toBeVisible();
  await button(page, "Close").click();
  await css('[role="heading"], h1, h2, h3 { letter-spacing: 7px !important }');
  await expect(dialog(page)).toHaveCount(0);
  await expect(heading).toHaveCSS("letter-spacing", "7px");
  await page.goto(`${new URL(page.url()).origin}/?plain`);
  await openSettings(page, "Advanced");
  await expect(heading).not.toHaveCSS("letter-spacing", "7px");
});

test.describe("on a phone", () => {
  test.use({ viewport: small });
  test("the page shows a part of the file, and opens all of it", async ({ page, hub }, info) => {
    await hub.call("SaveProfile", { profile: { name: "Holidays" } });
    await openSettings(page, "Advanced");
    await expect(page.getByRole("group", { name: "Part of the config file" })).toContainText("send_with");
    await page.screenshot({ path: info.outputPath("advanced-phone.png") });
    await button(page, "Edit").click();
    await change(page, "clock", '"24"');
    await button(page, "Compare").click();
    await expect(dialog(page).last()).toContainText('look.clock"24". The default is "device".');
    await button(page, "Close").last().click();
    await expect(button(page, "History")).toBeVisible();
    await page.screenshot({ path: info.outputPath("editor-phone.png") });
  });
});
