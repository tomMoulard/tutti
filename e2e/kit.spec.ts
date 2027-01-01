import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { button, dialog, expect, test } from "./hub.ts";

const root = resolve(import.meta.dirname, "..");
const kit = resolve(root, "apps/client/src/kit");
const read = (path: string) => readFileSync(path, "utf8");

/** The components that the index of the kit exports, from its source. */
function exportedParts() {
  const index = read(resolve(kit, "index.ts"));
  return readdirSync(kit).flatMap((file) => {
    const name = file.replace(/\.tsx?$/, "");
    const parts = [
      ...read(resolve(kit, file)).matchAll(/^export (?:function|const) ([A-Z]\w*)\b(?! = createContext)/gm),
    ].map((m) => m[1] ?? "");
    if (index.includes(`export * from "./${name}"`)) return parts;
    const some = new RegExp(`export \\{(.*)\\} from "./${name}"`).exec(index)?.[1]?.split(/[\s,]+/) ?? [];
    return parts.filter((part) => some.includes(part));
  });
}

const part = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const state = (page: Page, of: string, name: string) =>
  part(page, of).getByRole("group", { name, exact: true });
const style = (of: Locator, name: string) =>
  of.evaluate((e, key) => getComputedStyle(e).getPropertyValue(key), name);

test.describe("the gallery of the parts", () => {
  test.beforeEach(async ({ page, hub }) => {
    await page.goto(`${hub.url}/kit`);
    await expect(page.getByRole("heading", { name: "Parts of Tutti" })).toBeVisible();
  });

  test("shows each part that the kit exports, and no other one", async ({ page }) => {
    const shown = await page
      .getByRole("region")
      .evaluateAll((all) => all.map((e) => e.getAttribute("aria-label")));
    expect(exportedParts().length).toBeGreaterThan(30);
    expect(shown.sort()).toEqual(exportedParts().sort());
    // Without an example, the region of a part is empty.
    for (const name of shown)
      await expect(
        part(page, name ?? "")
          .getByRole("group")
          .first(),
      ).toBeVisible();
  });

  test("the examples of a state look as the pointer and the keyboard make the part", async ({ page }) => {
    const retry = (name: string) => state(page, "Button", name).getByRole("button", { name: "Retry" });
    const color = (name: string) => style(retry(name), "background-color");
    const rest = retry("soft, rest");
    const pressed = await color("soft, pressed");
    // A soft button changes only while it is down.
    expect(await color("soft, hover")).toBe(await color("soft, rest"));
    expect(pressed).not.toBe(await color("soft, rest"));
    await retry("solid, rest").hover();
    await expect(retry("solid, rest")).toHaveCSS("background-color", await color("solid, hover"));
    await rest.hover();
    await expect(rest).toHaveCSS("background-color", await color("soft, rest"));
    await page.mouse.down();
    await expect(rest).toHaveCSS("background-color", pressed);
    await page.mouse.up();

    // The part before it has the focus now, so the next key goes to the button.
    await retry("solid, disabled").evaluate((e) => (e as HTMLElement).blur());
    await rest.focus();
    await page.keyboard.press("Shift+Tab");
    await page.keyboard.press("Tab");
    await expect(rest).toBeFocused();
    for (const key of ["outline-width", "outline-style", "outline-offset", "outline-color"])
      expect(await style(rest, key), key).toBe(await style(retry("soft, focus"), key));
    await expect(retry("soft, disabled")).toBeDisabled();

    const field = (name: string) => state(page, "Field", name).getByLabel("Team name");
    const frame = (name: string) => field(name).locator("..");
    await field("Rest").focus();
    for (const key of ["border-color", "box-shadow"])
      await expect(frame("Rest")).toHaveCSS(key, await style(frame("Focus"), key));

    const large = (name: string) => state(page, "Segments", name).getByRole("button", { name: "Large" });
    await large("Rest").hover();
    await expect(large("Rest")).toHaveCSS(
      "background-color",
      await style(large("Hover"), "background-color"),
    );

    // The usual ring has the color of this bar.
    const undo = state(page, "ActionBar", "Rest").getByRole("button");
    await undo.focus();
    await expect(undo).toHaveCSS("outline-color", "rgb(255, 255, 255)");
  });

  test("the parts have the grays of the mockups", async ({ page }) => {
    const retry = (name: string) => state(page, "Button", name).getByRole("button", { name: "Retry" });
    for (const [name, color] of [
      ["soft, hover", "rgb(239, 239, 237)"],
      ["soft, pressed", "rgb(226, 226, 222)"],
      ["soft, disabled", "rgb(241, 241, 239)"],
      ["raised, rest", "rgb(255, 255, 255)"],
    ] as const)
      await expect(retry(name)).toHaveCSS("background-color", color);
    await expect(retry("soft, disabled").getByText("Retry")).toHaveCSS("color", "rgb(107, 109, 113)");
    await expect(state(page, "Field", "Disabled").locator("input")).toHaveCSS("color", "rgb(107, 109, 113)");
    await expect(state(page, "Switch", "Disabled").getByRole("switch")).toHaveCSS(
      "background-color",
      "rgb(222, 222, 218)",
    );
    await state(page, "Sheet", "A dialog, and a sheet from the bottom on a phone")
      .getByRole("button")
      .click();
    await expect(dialog(page)).toHaveCSS("border-radius", "22px");
  });

  test("a wait, a notice, and an empty field have the look of the mockups", async ({ page }) => {
    const ring = (name: string) => state(page, "Spinner", name).locator("svg");
    await expect(ring("In a card")).toHaveAttribute("width", "22");
    await expect(ring("In a bar")).toHaveAttribute("width", "20");
    for (const [name, track] of [
      ["In a card", "rgb(228, 228, 226)"],
      ["In a bar", "rgb(196, 197, 194)"],
    ] as const) {
      await expect(ring(name).locator("circle")).toHaveCSS("stroke", track);
      await expect(ring(name).locator("path")).toHaveCSS("stroke", "rgb(24, 25, 27)");
      await expect(ring(name).locator("..")).toHaveCSS("animation-duration", "1s");
    }
    const notice = (name: string) => state(page, "Notice", name).getByRole("status");
    await expect(notice("Rest")).toHaveCSS("background-color", "rgb(247, 247, 246)");
    await expect(notice("Rest")).toHaveCSS("border-top-width", "0px");
    expect((await notice("Rest").boundingBox())?.height).toBeCloseTo(70, 0);
    await expect(notice("A bar below the top of a page")).toHaveCSS("background-color", "rgb(239, 239, 237)");
    const field = state(page, "Field", "Rest").locator("input");
    expect(await field.evaluate((e) => getComputedStyle(e, "::placeholder").color)).toBe(
      "rgb(117, 117, 117)",
    );
  });

  test("the parts have the sizes and the names of the mockups", async ({ page }) => {
    const height = async (of: Locator) => (await of.boundingBox())?.height;
    expect(await height(state(page, "Button", "solid, rest").getByRole("button"))).toBe(44);
    expect(await height(state(page, "IconButton", "Rest").getByRole("button", { name: "Call" }))).toBe(44);
    expect(await height(state(page, "Chip", "Rest").getByRole("button", { name: "Unread" }))).toBe(44);
    expect(await height(state(page, "MenuRow", "Rest").getByRole("button", { name: "SMS" }))).toBe(48);
    expect(await height(state(page, "MenuRow", "With a second line").getByRole("button"))).toBe(56);
    expect(await height(state(page, "MenuRow", "Low").getByRole("button"))).toBe(40);
    expect(await height(state(page, "Segments", "Rest").getByRole("button").first())).toBe(38);
    const parts = await state(page, "Segments", "High, with equal parts").getByRole("button").all();
    const boxes = await Promise.all(parts.map((p) => p.boundingBox()));
    expect(boxes.map((b) => b?.height)).toEqual([44, 44, 44]);
    expect(new Set(boxes.map((b) => Math.round(b?.width ?? 0))).size).toBe(1);
    const asButton = state(page, "Segments", "As high as a button").getByRole("button");
    expect(await height(asButton.first())).toBe(40);
    for (const [name, side] of [
      ["solid, rest", "14px"],
      ["soft, rest", "14px"],
      ["light, rest", "16px"],
      ["Less space at its sides", "9px"],
      ["Beside the name of an app", "14px"],
      ["More space at its sides", "16px"],
    ] as const)
      await expect(state(page, "Button", name).getByRole("button")).toHaveCSS("padding-left", side);
    await expect(state(page, "Button", "Without a line around it").getByRole("button")).toHaveCSS(
      "border-width",
      "0px",
    );
    const rows = state(page, "Card", "With a pixel for each line");
    const top = async (name: string) => (await rows.getByText(name, { exact: true }).boundingBox())?.y ?? 0;
    expect((await top("Email")) - (await top("WhatsApp"))).toBe(61);
    await expect(state(page, "Button", "High, at the end of a sheet").getByRole("button")).toHaveCSS(
      "border-radius",
      "14px",
    );
    const answer = state(page, "ChoiceCards", "Rest").getByRole("radio").first();
    expect(await height(answer)).toBeLessThanOrEqual(82);
    await expect(answer).toHaveCSS("box-shadow", "none");
    for (const name of ["Button", "IconButton"])
      await expect(state(page, name, "Strong, disabled").getByRole("button")).toHaveCSS(
        "background-color",
        "rgb(24, 25, 27)",
      );
    // On a bar with the color of a solid button, it has a color of its own.
    await expect(state(page, "IconButton", "Raised").getByRole("button")).toHaveCSS(
      "background-color",
      "rgb(54, 56, 60)",
    );
    for (const [name, size] of [
      ["On", 24],
      ["In a card", 22],
      ["In a form", 20],
      ["For all the rows", 18],
    ] as const)
      expect(await height(state(page, "CheckBox", name).locator("> :first-child > :first-child"))).toBe(size);
    expect(
      await height(state(page, "Badge", "Low, at the end of a line").locator("> :first-child > *")),
    ).toBe(16);
    const sizeOf = async (of: Locator) => [(await of.boundingBox())?.width, await height(of)];
    expect(await sizeOf(state(page, "Switch", "On").getByRole("switch"))).toEqual([48, 28]);
    expect(await height(state(page, "CheckRow", "High").getByRole("checkbox"))).toBe(64);
    await expect(state(page, "CheckRow", "Always selected").getByRole("checkbox")).toBeDisabled();
    await expect(state(page, "Card", "Strong").locator("> * > :first-child")).toHaveCSS(
      "border-width",
      "2px",
    );
    expect(await height(state(page, "PickItem", "Selected").getByRole("button"))).toBe(48);
    expect(await height(state(page, "PickItem", "High, with a second line").getByRole("button"))).toBe(56);
    await state(page, "PickItem", "Selected").getByRole("button").hover();
    await expect(state(page, "PickItem", "Selected").getByRole("button")).toHaveCSS(
      "background-color",
      "rgb(237, 237, 234)",
    );
    expect(await height(state(page, "MediaTile", "Rest").getByRole("button"))).toBe(94);
    const search = state(page, "PickList", "With a search").getByRole("textbox");
    expect(await height(search.locator(".."))).toBe(44);
    await expect(search).toHaveCSS("padding-left", "2px");
    const next = state(page, "Picker", "The network of the next message").getByRole("button");
    expect(await sizeOf(next)).toEqual([67, 44]);
    await expect(state(page, "Chip", "Selected").getByRole("button")).toHaveAttribute("aria-pressed", "true");
    await expect(state(page, "Switch", "Disabled").getByRole("switch")).toBeDisabled();
    await expect(state(page, "SwitchRow", "Disabled").getByRole("switch")).toBeDisabled();
    await expect(state(page, "Field", "Disabled").getByLabel("Workspace")).not.toBeEditable();
    const phone = state(page, "Field", "Error");
    await expect(phone.getByLabel("Phone number")).toHaveAttribute("aria-invalid", "true");
    await expect(phone.getByRole("alert")).toHaveText("This number is too short.");
  });

  test("a bubble shortens a long text, and lets the user select it", async ({ page }) => {
    const words = (name: string) => state(page, "BubbleText", name).getByText(/^I will be there/);
    const long = words("Two lines of a long text");
    const height = async (of: Locator) => (await of.boundingBox())?.height ?? 0;
    expect(await height(long)).toBe(2 * (await height(words("later"))));
    await expect(long).toHaveCSS("user-select", "text");
    await expect(long).toHaveCSS("color", await style(words("later"), "color"));
  });

  test("a sheet that is a page has the space of the mockups below its title", async ({ page }) => {
    const top = async (of: Locator) => (await of.boundingBox())?.y ?? Number.NaN;
    for (const [width, space] of [
      [1360, 46.5],
      [390, 40.5],
    ] as const) {
      await page.setViewportSize({ width, height: 844 });
      await button(page, "Open the page").click();
      const title = dialog(page).getByRole("heading", { name: "Chat options" });
      const pin = dialog(page).getByRole("button", { name: "Pin" });
      // The sheet moves when it opens.
      await expect.poll(async () => (await top(pin)) - (await top(title))).toBeCloseTo(space, 0);
      await pin.click();
    }
  });

  test("a screen reader knows what each part is, and which one is selected", async ({ page }) => {
    await expect(page.locator('[tabindex="0"]:not([role])')).toHaveCount(0);
    await expect(
      state(page, "MediaCard", "Rest").getByRole("button", { name: "Open Plan A.pdf" }),
    ).toBeVisible();
    await expect(state(page, "Tap", "card, selected").getByRole("button")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(state(page, "Tap", "Open now").getByRole("button")).toHaveAttribute("aria-current", "true");
    await expect(state(page, "Tap", "Disabled").getByRole("button")).toBeDisabled();
    await expect(state(page, "NavItem", "Open now").getByRole("button")).toHaveAttribute(
      "aria-current",
      "page",
    );
    await expect(state(page, "LineTab", "Selected").getByRole("button")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(state(page, "QuoteBox", "Opens the thread").getByRole("button")).toBeVisible();
    await expect(state(page, "SwitchRow", "Off").getByRole("switch")).not.toBeChecked();
    await expect(state(page, "MenuRow", "Checked").getByRole("button")).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(state(page, "ActionBar", "Without an action").getByRole("button")).toHaveCount(0);
    await expect(state(page, "MediaCard", "Error").getByRole("button")).toHaveCount(0);
    await expect(state(page, "Reaction", "With yours").getByRole("button")).toHaveAccessibleName(
      "👍, You. See who reacted",
    );
    await expect(state(page, "CheckRow", "Disabled").getByRole("checkbox")).toBeDisabled();
    // The keyboard has the buttons of a message, and not its bubble.
    await expect(part(page, "MessageBox").locator('[tabindex="0"]')).toHaveCount(0);
  });

  test("the parts work, also from the keyboard", async ({ page }) => {
    const undo = state(page, "Switch", "Off").getByRole("switch");
    await undo.focus();
    await page.keyboard.press("Enter");
    await expect(undo).toBeChecked();
    await state(page, "Segments", "Rest").getByRole("button", { name: "Large" }).click();
    await state(page, "Slider", "Rest").getByLabel("Text").fill("20");
    await expect(state(page, "Slider", "Rest")).toContainText("20 px");
    await state(page, "Select", "changed").getByRole("button", { name: "Size: Medium" }).click();
    await page.getByRole("menu", { name: "Size" }).getByRole("button", { name: "Large" }).click();
    await expect(state(page, "Select", "changed")).toContainText("Large");
    // A choice from before stays only until the user selects another one.
    const sound = state(page, "Select", "A choice from before").getByRole("button");
    await sound.click();
    const sounds = page.getByRole("menu", { name: "Sound" }).getByRole("button");
    await expect(sounds).toHaveText(["Short tone", "Bell"]);
    await sounds.first().click();
    await sound.click();
    await expect(sounds).toHaveText(["Short tone"]);
    await page.keyboard.press("Escape");
    const models = state(page, "PickList", "With a search");
    await models.getByRole("button", { name: "Phi-4 mini" }).click();
    await expect(models.getByRole("button", { name: "Phi-4 mini" })).toHaveAttribute("aria-pressed", "true");
    await models.getByLabel("Search models").fill("nothing");
    await expect(models.getByRole("status")).toHaveText("No model has this name.");
    for (const name of ["CheckLine", "CheckRow", "SelectableRow"]) {
      const box = state(page, name, "Rest").getByRole("checkbox");
      const before = await box.isChecked();
      await box.focus();
      await page.keyboard.press("Enter");
      await expect(box).toBeChecked({ checked: !before });
    }
    await state(page, "SendField", "In its box").getByLabel("Message").fill("One\nTwo");
    await button(page, "Open the menu").click();
    await page.getByRole("menu", { name: "Example menu" }).getByRole("button").click();
    await button(page, "Open the sheet").click();
    await dialog(page).getByRole("button", { name: "Merge" }).click();
    await button(page, "Open the top dialog").click();
    await expect(dialog(page)).toHaveAccessibleName("Command palette");
    await page.mouse.click(5, 5);
    await expect(dialog(page)).toHaveCount(0);
    await button(page, "Open the top dialog").click();
    // The dialog takes the keys when it has the focus.
    await expect(page.locator('[role="dialog"]:focus, [role="dialog"] :focus')).toHaveCount(1);
    await page.keyboard.press("Escape");
    await expect(dialog(page)).toHaveCount(0);
    await button(page, "Open the pane").click();
    await dialog(page).getByRole("button", { name: "Send the files" }).click();
    await button(page, "Open the complete screen").click();
    await dialog(page).getByRole("button", { name: "Back" }).click();
    await expect(dialog(page)).toHaveCount(0);
  });

  test("a card shows with its border what it waits for, and which one is selected", async ({ page }) => {
    const card = (name: string) => state(page, "Tap", `card, ${name}`).getByRole("button");
    const ink = "rgb(24, 25, 27)";
    await expect(card("rest")).toHaveCSS("border-style", "solid");
    await expect(card("dashed")).toHaveCSS("border-style", "dashed");
    await expect(card("selected")).toHaveCSS("border-color", ink);
    expect(await style(card("faint"), "border-color")).not.toBe(await style(card("rest"), "border-color"));
    // The text does not move when the border becomes thicker.
    await expect(card("selected")).toHaveCSS("border-width", "1px");
    await expect(card("selected")).toHaveCSS("box-shadow", `${ink} 0px 0px 0px 1px inset`);
    // A selected card still waits, and its thicker border takes the space of the padding.
    const waiting = card("dashed, selected");
    await expect(waiting).toHaveCSS("border", `2px dashed ${ink}`);
    await expect(waiting).toHaveCSS("box-shadow", "none");
    await expect(waiting).toHaveCSS("padding-left", "11px");
    await expect(card("dashed")).toHaveCSS("padding-left", "12px");
  });

  test("each theme changes the colors of the parts", async ({ page }) => {
    const solid = state(page, "Button", "solid, rest").getByRole("button");
    await expect(solid).toHaveCSS("background-color", "rgb(24, 25, 27)");
    await button(page, "Dark").click();
    await expect(solid).toHaveCSS("background-color", "rgb(242, 242, 240)");
    await button(page, "Black").click();
    await expect(solid).toHaveCSS("background-color", "rgb(255, 255, 255)");
  });
});

test("the normal page does not load the gallery", async ({ page, hub }) => {
  const scripts: string[] = [];
  page.on("request", (r) => r.resourceType() === "script" && scripts.push(r.url()));
  await page.reload();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  expect(scripts.filter((url) => url.includes("Gallery"))).toEqual([]);
  const kept: string[] = await (await fetch(`${hub.url}/page-files.json`)).json();
  expect(kept.filter((name) => name.includes("Gallery"))).toEqual([]);
  await page.goto(`${hub.url}/kit`);
  await expect(page.getByRole("heading", { name: "Parts of Tutti" })).toBeVisible();
  expect(scripts.filter((url) => url.includes("Gallery"))).toHaveLength(1);
});

test("only the kit has an exception from the lint rule", () => {
  const { overrides } = JSON.parse(read(resolve(root, "biome.json")));
  expect(overrides.map((o: { includes: string[] }) => o.includes)).toEqual([["apps/client/src/kit/**"]]);
});
