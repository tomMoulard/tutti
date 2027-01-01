import type { Locator, Page } from "@playwright/test";
import {
  box,
  button,
  dialog,
  expect,
  type Hub,
  lockAgain,
  openHidden,
  openSettings,
  test,
  unfold,
} from "./hub.ts";

const alice = { network: "whatsapp", address: "+33600000002" };
const list = (page: Page) => page.getByRole("list", { name: "Chats" });
const row = (page: Page, name: string) => list(page).getByRole("button", { name: new RegExp(`^${name}`) });
/** The row of the direct chat, because Alice writes on Slack too. */
const aliceRow = (page: Page) => row(page, "Alice Martin").filter({ hasText: "photos from the trip" });
const picture = (page: Page, name: string) => page.getByRole("radio", { name, exact: true });

/** A picture with one color, as base64. */
const paint = (page: Page, color: string, type = "image/png") =>
  page.evaluate(
    ([fill = "", kind = ""]) => {
      const canvas = Object.assign(document.createElement("canvas"), { width: 600, height: 600 });
      const c = canvas.getContext("2d");
      if (c) c.fillStyle = fill;
      c?.fillRect(0, 0, 600, 600);
      return canvas.toDataURL(kind).split(",")[1] ?? "";
    },
    [color, type],
  );

/** The color of a photo: "red", "green", "blue", or "none" for the initials. */
const colorOf = (place: Locator) =>
  place.evaluate(async (node) => {
    const image = node.querySelector("img");
    if (!image) return "none";
    await image.decode().catch(() => undefined);
    const canvas = Object.assign(document.createElement("canvas"), { width: 1, height: 1 });
    const c = canvas.getContext("2d");
    c?.drawImage(image, 0, 0, 1, 1);
    const [r = 0, g = 0, b = 0] = c?.getImageData(0, 0, 1, 1).data ?? [];
    return r > 200 ? "red" : g > 100 ? "green" : b > 200 ? "blue" : `${r}, ${g}, ${b}`;
  });
const expectColor = (place: Locator, color: string) => expect.poll(() => colorOf(place)).toBe(color);

const profile = async (page: Page, hub: Hub, who: { network: string; address: string }, color: string) =>
  hub.call("SetProfilePhoto", { ...who, data: color && (await paint(page, color)) });

async function openPerson(page: Page) {
  await aliceRow(page).click();
  await page.getByRole("link", { name: "Alice Martin" }).click();
}

test("a photo of a network takes the place of the initials", async ({ page, hub }, info) => {
  await expectColor(aliceRow(page), "none");
  await profile(page, hub, alice, "red");
  await expectColor(aliceRow(page), "red");
  await expectColor(row(page, "Bob Chen"), "none");

  // A group has its own photo.
  const { groupId } = await hub.call("CreateGroup", {
    network: "whatsapp",
    title: "Flat visit",
    members: [{ address: alice.address, name: "Alice Martin" }],
  });
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: alice.address,
    groupId,
    body: "At nine?",
  });
  await profile(page, hub, { network: "whatsapp", address: groupId }, "blue");
  await expectColor(row(page, "Flat visit"), "blue");
  await page.screenshot({ path: info.outputPath("list.png") });

  // The device keeps the photos, so they are here before the hub answers.
  await page.route("**/GetPhotos", (r) => r.abort());
  await page.reload();
  await expectColor(aliceRow(page), "red");
  await profile(page, hub, alice, "green");
  await expectColor(aliceRow(page), "none"); // The new photo is not here yet.
  await page.unroute("**/GetPhotos");
  await expect.poll(() => colorOf(aliceRow(page)), { timeout: 15_000 }).toBe("green");

  await openSettings(page, "Appearance");
  await unfold(page);
  await button(page, "Contact photo: Photo, or initials").click();
  await button(page, "Initials only").click();
  await expect(button(page, "Contact photo: Initials only")).toBeVisible();
  await button(page, "Chats").click();
  await expectColor(aliceRow(page), "none");
  await expectColor(row(page, "Flat visit"), "none");
});

test("the preview of a new team has the photos of its people", async ({ page, hub }) => {
  await profile(page, hub, alice, "red");
  await button(page, "New").click();
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Studio move");
  await button(page, "Add a person").click();
  await box(page, "Member Bob Chen, SMS").click();
  await box(page, "Member Alice Martin, WhatsApp").click();
  await button(page, "Done").click();
  const preview = page
    .getByText("Who can carry boxes on Friday?")
    .locator("xpath=ancestor::*[@aria-hidden][1]");
  await expect(preview).toContainText("I can, from 8 to 12.");
  await expectColor(preview, "red");
});

test("the picture of a group follows the group", async ({ page, hub }, info) => {
  const { groupId } = await hub.call("CreateGroup", {
    network: "whatsapp",
    title: "Flat visit",
    members: [{ address: alice.address, name: "Alice Martin" }],
  });
  await hub.call("Receive", { network: "whatsapp", fromAddress: alice.address, groupId, body: "At nine?" });
  const group = { network: "whatsapp", address: groupId };
  await expectColor(row(page, "Flat visit"), "none");
  await profile(page, hub, group, "blue");
  await expectColor(row(page, "Flat visit"), "blue");
  // The picture is not the photo of a member.
  await expectColor(aliceRow(page), "none");

  // Each avatar of the group has it, also outside of the list.
  await page.keyboard.press("ControlOrMeta+k");
  const quick = page.getByRole("dialog", { name: "Command palette" });
  await page.getByLabel("Find a person or an action").fill("flat visit");
  await expectColor(quick.getByRole("button", { name: "Flat visit" }).first(), "blue");
  await page.screenshot({ path: info.outputPath("palette.png") });
  await page.keyboard.press("Escape");

  // The group changes its picture, and then removes it.
  await profile(page, hub, group, "green");
  await expectColor(row(page, "Flat visit"), "green");
  await profile(page, hub, group, "");
  await expectColor(row(page, "Flat visit"), "none");
});

test("the user selects the photo of a person", async ({ page, hub }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openPerson(page);
  const change = button(page, "Change contact photo");
  const sheet = dialog(page);
  await change.click();
  // Without a photo, only the initials are here.
  await expect(picture(page, "Initials")).toBeChecked();
  await expect(sheet.getByRole("radio")).toHaveCount(1);
  await expect(sheet.getByRole("switch")).toHaveCount(0);
  // The sheet shows a photo that arrives now.
  await profile(page, hub, alice, "red");
  await expect(picture(page, "WhatsApp")).toBeChecked();
  await expectColor(picture(page, "WhatsApp"), "red");
  await expect(sheet.getByText("When Alice changes the photo")).toBeVisible();
  await page.screenshot({ path: info.outputPath("sheet.png") });

  // The question stays with the initials, because a network has a photo.
  await picture(page, "Initials").click();
  const follows = sheet.getByRole("switch", { name: "Keep it up to date" });
  await expect(follows).toBeEnabled();
  await expect(follows).toBeChecked();
  await expect(sheet.getByText("The initials stay the same")).toBeVisible();
  await button(page, "Use this photo").click();
  await change.click();
  await expect(picture(page, "Initials")).toBeChecked();
  await expect(follows).toBeChecked();
  await picture(page, "WhatsApp").click();
  await expect(follows).toBeChecked();
  await expect(sheet.getByText("When Alice changes the photo")).toBeVisible();

  // This photo stays when the person changes it.
  await sheet.getByRole("switch", { name: "Keep it up to date" }).click();
  await button(page, "Use this photo").click();
  await expect(sheet).toHaveCount(0);
  await profile(page, hub, alice, "green");
  await change.click();
  await expectColor(picture(page, "WhatsApp"), "green");
  await expect(picture(page, "Your photo")).toBeChecked();
  await expect(sheet.getByText("Your photo stays the same")).toBeVisible();
  await expectColor(picture(page, "Your photo"), "red");
  await expectColor(change, "red");

  // A photo of the device. A file that is not a picture changes nothing.
  const give = async (mimeType: string, buffer: Buffer) => {
    const chooser = page.waitForEvent("filechooser");
    await button(page, "Choose from your photos").click();
    await (await chooser).setFiles({ name: "alice", mimeType, buffer });
  };
  await give("image/png", Buffer.from("no picture"));
  await expect(sheet.getByRole("alert")).toContainText("cannot read this picture");
  await give("image/png", Buffer.from(await paint(page, "blue"), "base64"));
  await expectColor(picture(page, "Your photo"), "blue");
  await expect(sheet.getByRole("alert")).toHaveCount(0);
  await expect(button(page, "Take a photo")).toHaveCount(0); // A mouse has no camera.
  await button(page, "Use this photo").click();
  await expect(sheet).toHaveCount(0);
  await expectColor(change, "blue");

  // The form of the contact has the same sheet.
  await button(page, "Add to contacts").click();
  await page.screenshot({ path: info.outputPath("form.png") });
  await button(page, "Change photo").click();
  await picture(page, "Initials").click();
  await button(page, "Use this photo").click();
  await expect(sheet).toHaveCount(0);
  await expectColor(change, "none");
  await change.click();
  await picture(page, "WhatsApp").click();
  await expect(sheet.getByRole("switch")).toBeChecked();
  await button(page, "Use this photo").click();
  await expectColor(change, "green");
  await profile(page, hub, alice, "red");
  await expectColor(change, "red");
  expect(await hub.sent()).toEqual([]);
});

test("the lock removes the photo of a hidden chat", async ({ page, hub }) => {
  await profile(page, hub, alice, "red");
  await expectColor(aliceRow(page), "red");
  await hub.call("SetPassphrase", { new: "open sesame" });
  const { chats } = await hub.call("ListChats");
  const chat = chats.find((c: { lastBody?: string }) => c.lastBody?.includes("photos from the trip"));
  await hub.call("SetChatFlags", { personId: chat.personId, flags: { hidden: true } });
  await expect(aliceRow(page)).toHaveCount(0);
  await page.reload();
  const asked: string[] = [];
  page.on("request", (r) => r.url().endsWith("/GetPhotos") && asked.push(r.postData() ?? ""));
  await openSettings(page, "Privacy and data");
  expect(asked).toEqual([]); // The locked device does not know the photo.
  await openHidden(page, "open sesame");
  await expect(button(page, lockAgain)).toBeVisible();
  await button(page, "Chats").click();
  await expectColor(aliceRow(page), "red");
  await openSettings(page, "Privacy and data");
  await button(page, lockAgain).click();
  await button(page, "Chats").click();
  await expect(aliceRow(page)).toHaveCount(0);
  await expect(row(page, "Bob Chen")).toBeVisible();
});

test("a lock during a load does not lose the photos of the screen", async ({ page, hub }) => {
  await hub.call("SetPassphrase", { new: "open sesame" });
  await openSettings(page, "Privacy and data");
  await openHidden(page, "open sesame");
  await button(page, "Chats").click();
  await expect(aliceRow(page)).toBeVisible();
  let release = () => {};
  const wait = new Promise<void>((done) => {
    release = done;
  });
  let asked = 0;
  await page.route("**/GetPhotos", async (r) => {
    if (asked++ === 0) await wait;
    await r.continue().catch(() => undefined);
  });
  await profile(page, hub, alice, "red");
  await expect.poll(() => asked).toBe(1);
  // The list stays on the screen, so nothing else starts the load again.
  await button(page, "Lock hidden chats").click();
  await expect(button(page, "Lock hidden chats")).toHaveCount(0);
  release();
  await expectColor(aliceRow(page), "red");
});

test.describe("on a phone", () => {
  test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });

  test("the camera gives the photo of a person", async ({ page }) => {
    await openPerson(page);
    await button(page, "Change contact photo").click();
    const chooser = page.waitForEvent("filechooser");
    await button(page, "Take a photo").click();
    const input = (await chooser).element();
    expect(await input.evaluate((x: HTMLInputElement) => x.getAttribute("capture"))).toBe("environment");
    const buffer = Buffer.from(await paint(page, "green", "image/jpeg"), "base64");
    await (await chooser).setFiles({ name: "photo.jpg", mimeType: "image/jpeg", buffer });
    await expect(picture(page, "Your photo")).toBeChecked();
    await button(page, "Use this photo").click();
    await expectColor(button(page, "Change contact photo"), "green");
  });
});

test("the address book gives the photos of its contacts", async ({ page, hub }) => {
  const [red, green] = [await paint(page, "red", "image/jpeg"), await paint(page, "green")];
  await profile(page, hub, alice, "blue");
  await openSettings(page, "People");
  const cards = [
    `BEGIN:VCARD\nFN:Alice Martin\nTEL:+33600000002\nPHOTO;ENCODING=b;TYPE=JPEG:${red.replace(/(.{70})/g, "$1\n ")}\nEND:VCARD`,
    `BEGIN:VCARD\nFN:Zoe Petit\nTEL:+33600000910\nPHOTO:data:image/png;base64,${green}\nEND:VCARD`,
    "BEGIN:VCARD\nFN:Ada Petit\nTEL:+33600000911\nPHOTO;VALUE=uri:https://example.com/ada.jpg\nEND:VCARD",
  ];
  const chooser = page.waitForEvent("filechooser");
  await button(page, "Import a contacts file").click();
  await (await chooser).setFiles({
    name: "contacts.vcf",
    mimeType: "text/vcard",
    buffer: Buffer.from(cards.join("\n")),
  });
  await expect(page.getByText("Tutti uses 3 contacts")).toBeVisible();

  // The address book comes before the network, and a new contact has its photo too.
  await button(page, "Chats").click();
  await expectColor(aliceRow(page), "red");
  await openPerson(page);
  await button(page, "Change contact photo").click();
  await expect(picture(page, "Contacts")).toBeChecked();
  await expectColor(picture(page, "WhatsApp"), "blue");
  await button(page, "Close").click();
  await button(page, "New").click();
  await button(page, "New chat").click();
  await page.getByLabel("Name, phone number, or email address").fill("petit");
  await expectColor(button(page, "Contact Zoe Petit"), "green");
  await expectColor(button(page, "Contact Ada Petit"), "none");

  // This list follows the photo that the user selected.
  const search = page.getByLabel("Name, phone number, or email address");
  await search.fill("alice");
  await expectColor(button(page, "Contact Alice Martin"), "red");
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { lastBody?: string }) => c.lastBody?.includes("photos from the trip"));
  await hub.call("SetPhoto", { personId, initials: true });
  await expectColor(button(page, "Contact Alice Martin"), "none");
  await button(page, "Contact Alice Martin").click();
  await button(page, "Edit contact").click();
  await expect(page.getByLabel("First name")).toHaveValue("Alice");
  const large = page.locator("[aria-hidden]").filter({ hasText: /^AM$/ }).last();
  await expect.poll(async () => (await large.boundingBox())?.width).toBe(84);
});
