import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import {
  button,
  expect,
  expectTarget,
  type Hub,
  leaveFirstScreen,
  openHidden,
  openSettings,
  startMailServer,
  test,
} from "./hub.ts";

const names = async (hub: Hub) =>
  ((await hub.call("ListContacts")).contacts ?? []).map(
    (c: { firstName?: string; lastName?: string; phones?: string[]; emails?: string[] }) =>
      [c.firstName, c.lastName, ...(c.phones ?? []), ...(c.emails ?? [])].filter(Boolean).join(" "),
  );

const field = (page: Page, name: string) => page.getByLabel(name, { exact: true });

async function add(page: Page, what: string) {
  await button(page, "New").click();
  await button(page, what).click();
}

test("the user makes a contact, writes to it, and changes it", async ({ page, hub }) => {
  await expect(button(page, "New")).toBeVisible();
  await page.keyboard.press("Alt+Shift+N");
  await expect(page.getByRole("heading", { name: "New contact" })).toBeVisible();
  await button(page, "Close without saving").click();
  await add(page, "New contact");
  await expect(button(page, "Save")).toBeDisabled();
  await expect(
    page.getByText("The contact stays in Tutti, because a browser cannot add it to your address book."),
  ).toBeVisible();
  await field(page, "First name").fill("Inès");
  await field(page, "Last name").fill("Carrel");
  await field(page, "Phone number or email address 1").fill("12");
  await button(page, "Save").click();
  await expect(page.getByRole("alert")).toContainText("country code");
  await field(page, "Phone number or email address 1").fill("+33 6 55 50 41 18");
  await button(page, "Add an address").click();
  await field(page, "Phone number or email address 2").fill("Ines@Carrel.example");
  await field(page, "Note, only for you").fill("The flat");
  await button(page, "Save").click();

  // The new contact is ready for its first message, on each of its addresses.
  await expect(page.getByLabel("Name, phone number, or email address")).toHaveValue("Inès Carrel");
  await expect(page.getByText("Write to +33 6 55 50 41 18")).toBeVisible();
  await button(page, "Write with Email").click();
  await expect(page.getByRole("heading", { name: "Inès Carrel" })).toBeVisible();
  await expectTarget(page, "Email");
  expect(await hub.sent()).toEqual([]);

  // A part of the name or of the number finds it later. The two addresses are one chat.
  await add(page, "New chat");
  const search = page.getByLabel("Name, phone number, or email address");
  await search.fill("nobody");
  await expect(page.getByText("No contact has this name.")).toBeVisible();
  await search.fill("06 55 50");
  await expect(button(page, "Contact Inès Carrel")).toBeVisible();
  await search.fill("carr");
  await button(page, "Contact Inès Carrel").click();
  await button(page, "Write with WhatsApp").click();
  await expectTarget(page, "WhatsApp");

  await page.getByRole("link", { name: "Inès Carrel" }).click();
  await expect(page.getByText("The flat")).toBeVisible();
  await button(page, "Edit contact").click();
  await expect(field(page, "Note, only for you")).toHaveValue("The flat");
  await field(page, "Note, only for you").fill("");
  await field(page, "Last name").fill("Martin");
  // Each address has its network, and changes in its place.
  const phone = field(page, "Phone number");
  await expect(phone.locator("..").locator('[data-network="whatsapp"]')).toBeVisible();
  await phone.fill("+33 6 55 50 41 19");
  await button(page, "Save").click();
  await expect(page.getByRole("heading", { name: "Inès Martin" })).toBeVisible();
  expect(await names(hub)).toEqual(["Inès Martin +33655504119 ines@carrel.example"]);
  await button(page, "Edit contact").click();
  await field(page, "Phone number").fill("+33 6 55 50 41 18");
  await button(page, "Remove ines@carrel.example").click();
  await button(page, "Save").click();
  await expect(page.getByRole("heading", { name: "Inès Martin" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Note" })).toHaveCount(0);
  expect(await names(hub)).toEqual(["Inès Martin +33655504118"]);

  await button(page, "Edit contact").click();
  await button(page, "Close without saving").click();
  await button(page, "Edit contact").click();
  for (const [name, width] of [
    ["Change photo", 132.5],
    ["Add an address", 171],
    ["Delete in Tutti", 130.8],
  ] as const)
    expect((await button(page, name).boundingBox())?.width).toBeCloseTo(width, 0);
  await button(page, "Delete in Tutti").click();
  await expect(button(page, "Add to contacts")).toBeVisible();
  expect(await names(hub)).toEqual([]);
  await button(page, "Undo").click();
  await expect(button(page, "Edit contact")).toBeVisible();
  expect(await names(hub)).toEqual(["Inès Martin +33655504118"]);
});

test("a person of a chat becomes a contact", async ({ page, hub }) => {
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000901", body: "who am I" });
  await page.getByRole("button", { name: /^\+33 6 00 00 09 01/ }).click();
  await page.getByRole("link", { name: "+33 6 00 00 09 01" }).click();
  await button(page, "Add to contacts").click();
  await expect(field(page, "First name")).toHaveValue("");
  await expect(button(page, "Remove +33 6 00 00 09 01")).toBeVisible();
  await field(page, "First name").fill("Zoé");
  await button(page, "Save").click();
  await expect(page.getByRole("heading", { name: "Zoé" })).toBeVisible();
  expect(await names(hub)).toEqual(["Zoé +33600000901"]);

  // A name of the network fills the form. The way back leaves everything as it was.
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await page.getByRole("link", { name: "Bob Chen" }).click();
  await button(page, "Add to contacts").click();
  await expect(field(page, "First name")).toHaveValue("Bob");
  await expect(field(page, "Last name")).toHaveValue("Chen");
  await button(page, "Close without saving").click();

  // What the user wrote in the new chat goes in the form.
  await add(page, "New chat");
  const search = page.getByLabel("Name, phone number, or email address");
  await search.fill("Ana Maria Lopez");
  await button(page, "New contact").click();
  await expect(field(page, "Last name")).toHaveValue("Maria Lopez");
  await button(page, "Close without saving").click();
  await search.fill("ana@example.com");
  await expect(button(page, "Write with Email")).toBeVisible();
  await button(page, "New contact").click();
  await expect(field(page, "Phone number or email address 1")).toHaveValue("ana@example.com");
  await field(page, "First name").fill("Ana");
  await button(page, "Save").click();
  await button(page, "Edit contact").click();
  const before = await names(hub);
  await button(page, "Delete in Tutti").click();
  await button(page, "Undo").click();
  await expect.poll(() => names(hub)).toEqual(before);
  await button(page, "Contact Zoé").click();
  await expect(page.getByText("Write to +33 6 00 00 09 01")).toBeVisible();
});

const cards = `BEGIN:VCARD
VERSION:3.0
N:Chen;Robert;;;
FN:Robert Chen
item1.TEL;type=CELL;type="a:b":06 00 00
  00 03
TEL;TYPE=WORK:+33 6 00 00 09 02
EMAIL;TYPE=INTERNET:Bob@chen.example
PHOTO;ENCODING=b;TYPE=JPEG:AAAA
 BBBB=
END:VCARD
BEGIN:VCARD
VERSION:4.0
FN:Doe\\, Jane
TEL;VALUE=uri:tel:+33-6-00-00-09-03;ext=1
EMAIL:mailto:jane@example.com
END:VCARD
BEGIN:VCARD
VERSION:2.1
N;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:Caf=C3=A9;Zo=
=C3=A9
TEL;CELL:0600000904
END:VCARD
BEGIN:VCARD
VERSION:3.0
N:;;;;
ORG:Town Hall;Desk
TEL:+33600000905
END:VCARD
no card
`;

const giveFile = async (page: Page, content: Buffer) => {
  const chooser = page.waitForEvent("filechooser");
  await button(page, "Import a contacts file").click();
  await (await chooser).setFiles({ name: "contacts.vcf", mimeType: "text/vcard", buffer: content });
};

test("a file gives names, merges, and new chats", async ({ page, hub }) => {
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000903", body: "who am I" });
  await expect(page.getByRole("button", { name: /^\+33 6 00 00 09 03/ })).toBeVisible();
  await add(page, "New chat");
  await button(page, "Import your contacts").click();
  await giveFile(page, Buffer.from("nothing"));
  await expect(page.getByRole("alert")).toContainText("found no phone number");
  await page.evaluate(() => Object.defineProperty(navigator, "language", { value: "fr-FR" }));
  await giveFile(page, Buffer.from(cards.replaceAll("\n", "\r\n")));
  await expect(page.getByText("Tutti uses 4 contacts")).toBeVisible();
  expect(await names(hub)).toEqual([
    "Doe, Jane +33600000903 jane@example.com",
    "Robert Chen +33600000003 +33600000902 bob@chen.example",
    "Town Hall +33600000905",
    "Zoé Café +33600000904",
  ]);
  // An old file is not in UTF-8. It adds one contact.
  await giveFile(page, Buffer.from("BEGIN:VCARD\nFN:Ren\xe9\nTEL:+33600000906\nEND:VCARD", "latin1"));
  await expect(page.getByText("Tutti uses 5 contacts")).toBeVisible();
  expect(await names(hub)).toContain("René +33600000906");

  // A very large photo does not stop the page.
  const photo = "QUJD".repeat(18).concat("\n ").repeat(200_000);
  await giveFile(
    page,
    Buffer.from(`BEGIN:VCARD\nFN:Big\nPHOTO;ENCODING=b:${photo}\nTEL:+33600000907\nEND:VCARD`),
  );
  await expect(page.getByText("Tutti uses 6 contacts")).toBeVisible();

  await button(page, "Chats").click();
  await expect(page.getByRole("button", { name: /^Doe, Jane/ })).toBeVisible();
  await add(page, "New chat");
  await page.getByLabel("Name, phone number, or email address").fill("town");
  await button(page, "Contact Town Hall").click();
  await button(page, "Write with Signal").click();
  await expect(page.getByRole("heading", { name: "Town Hall" })).toBeVisible();
  await expectTarget(page, "Signal");
  expect(await hub.sent()).toEqual([]);
});

type Person = { name: string; phones: string[]; emails: string[]; photo?: string };
type Answer = { region?: string; contacts?: Person[]; error?: string };
type NewPerson = { firstName: string; lastName: string; phones: string[]; emails: string[]; photo?: string };
/** What the simulated phone does. A test changes it in the page. */
type Phone = {
  answer: () => Answer | Promise<Answer>;
  permits: boolean;
  reads: number;
  add: (contact: NewPerson) => { added?: boolean; error?: string };
  added: NewPerson[];
};

/** Makes the page the one of the Android app. `answer` runs in the page and gives the address book. */
async function becomePhone(page: Page, answer: () => Answer | Promise<Answer>) {
  await page.addInitScript(`globalThis.phone = {
    answer: ${answer}, permits: true, reads: 0, add: () => ({ added: true }), added: [] };`);
  await page.addInitScript(() => {
    const g = globalThis as unknown as {
      phone: Phone;
      tuttiContacts: (a: Answer) => void;
      tuttiContactAdded: (a: ReturnType<Phone["add"]>) => void;
    };
    Object.assign(g, {
      TuttiShell: {
        looks: () => true,
        notifyState: () => "granted",
        takeTarget: () => "",
        colors: () => undefined,
        readContacts: () => {
          g.phone.reads++;
          setTimeout(async () => g.tuttiContacts(await g.phone.answer()));
        },
        mayReadContacts: () => g.phone.permits,
        addContact: (json: string) => {
          const contact = JSON.parse(json);
          g.phone.added.push(contact);
          setTimeout(() => g.tuttiContactAdded(g.phone.add(contact)));
        },
      },
    });
  });
  await page.reload();
}

/** An installed app from before these methods. */
async function becomeOldPhone(page: Page, ...missing: string[]) {
  await page.addInitScript((names) => {
    const { TuttiShell } = globalThis as unknown as { TuttiShell: Record<string, unknown> };
    for (const name of names) delete TuttiShell[name];
  }, missing);
  await page.reload();
}

const reads = (page: Page) => page.evaluate(() => (globalThis as unknown as { phone: Phone }).phone.reads);
const addedTo = (page: Page) => page.evaluate(() => (globalThis as unknown as { phone: Phone }).phone.added);

/** The user leaves the app, and comes back. */
const comeBack = (page: Page) => page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));

/** The user comes back, and Tutti asks the hub if it must update the contacts. */
async function comeBackAndLook(page: Page) {
  const answers = ["GetContacts", "GetSettings"].map((name) => page.waitForResponse(`**/${name}`));
  await comeBack(page);
  for (const answer of await Promise.all(answers)) await answer.finished();
}

async function openPhone(page: Page, answer: () => Answer | Promise<Answer>) {
  await becomePhone(page, answer);
  await openSettings(page, "People");
}

/** Changes what the phone answers. */
const answers = (page: Page, answer: () => Answer) => page.evaluate(`phone.answer = ${answer}`);

test("the phone app gives the contacts of the phone", async ({ page, hub }) => {
  await openPhone(page, () => ({ error: "Tutti has no permission to read your contacts." }));
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("alert")).toContainText("no permission");
  await expect(page.getByText(/^No contact is lost. Try again./)).toBeVisible();
  await answers(page, () => ({
    region: "FR",
    contacts: [
      { name: "Mum", phones: ["06 00 00 09 07"], emails: [] },
      { name: "No address", phones: [], emails: [] },
    ],
  }));
  await button(page, "Use my contacts").click();
  await expect(page.getByText("Tutti uses 1 contact to")).toBeVisible();
  await expect(page.getByRole("status")).toHaveText(
    "1 contact came. Tutti left out 1 contact without an email address and without a complete phone number.",
  );
  await expect(page.getByText(/^Last update today at \d/)).toBeVisible();
  expect(await names(hub)).toEqual(["Mum +33600000907"]);
  await button(page, "Update contacts").click();
  await expect(button(page, "Update contacts")).toBeEnabled();
  expect(await names(hub)).toEqual(["Mum +33600000907"]);

  // A phone that hides its contacts does not remove the ones from before.
  await answers(page, () => ({ region: "FR", contacts: [] }));
  await button(page, "Update contacts").click();
  await expect(page.getByRole("alert")).toContainText("it changed nothing");
  expect(await names(hub)).toEqual(["Mum +33600000907"]);

  // An installed app from before the contacts continues to work.
  await becomeOldPhone(page, "readContacts");
  await openSettings(page, "People");
  await expect(page.getByText("This version of the app cannot read the contacts.")).toBeVisible();
  await expect(button(page, "Import a contacts file")).toBeVisible();
});

const mum = { name: "Mum", phones: ["06 00 00 09 07"], emails: [] };

test("the phone gives its contacts again by itself, once a day", async ({ page, hub }) => {
  await openPhone(page, () => ({
    region: "FR",
    contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [] }],
  }));
  // Without a first import, the app reads nothing.
  await comeBack(page);
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("status")).toHaveText("1 contact came.");
  expect(await reads(page)).toBe(1);

  await page.clock.setFixedTime(Date.now() + 23 * 3600_000);
  await comeBackAndLook(page);
  expect(await reads(page)).toBe(1);
  await answers(page, () => ({
    region: "FR",
    contacts: [
      { name: "Mum", phones: ["06 00 00 09 07"], emails: [] },
      { name: "Dad", phones: ["06 00 00 09 08"], emails: [] },
    ],
  }));
  await page.clock.setFixedTime(Date.now() + 25 * 3600_000);
  await comeBack(page);
  await expect(page.getByText("Tutti uses 2 contacts to")).toBeVisible();
  expect(await reads(page)).toBe(2);

  // A problem shows on the page, and the next opening tries again.
  await answers(page, () => ({ error: "The phone cannot read the contacts." }));
  await comeBack(page);
  const problem = page.getByText(/^Tutti could not update your contacts by itself: /);
  await expect(problem).toContainText("The phone cannot read the contacts.");
  expect(await reads(page)).toBe(3);
  await answers(page, () => ({ contacts: [] }));
  await comeBack(page);
  await expect(problem).toContainText("it changed nothing");
  expect(await names(hub)).toHaveLength(2);

  // The app never asks for the permission by itself.
  await page.evaluate(() => {
    (globalThis as unknown as { phone: Phone }).phone.permits = false;
  });
  await comeBack(page);
  await expect(problem).toContainText("Your phone does not permit Tutti to read your contacts now.");
  expect(await reads(page)).toBe(4);

  await page.evaluate(() => {
    (globalThis as unknown as { phone: Phone }).phone.permits = true;
  });
  // A different phone gave its contacts after this one, so this one stops.
  await hub.call("ImportContacts", { source: "CONTACT_SOURCE_PHONE", region: "FR", contacts: [mum] });
  await comeBackAndLook(page);
  expect(await reads(page)).toBe(4);
  await expect(problem).toHaveCount(0);
  const press = page.getByText(
    "Press Update contacts one time to start the automatic update on this device.",
  );
  await expect(press).toBeVisible();
  await answers(page, () => ({
    region: "FR",
    contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [] }],
  }));
  await button(page, "Update contacts").click();
  await expect(press).toHaveCount(0);
  await button(page, "Remove contacts").click();
  await expect(button(page, "Use my contacts")).toBeVisible();
  await expect(press).toHaveCount(0);
  await comeBackAndLook(page);
  expect(await reads(page)).toBe(5);
});

test("the contacts stay away when the user removes them during an update", async ({ page, hub }) => {
  await openPhone(page, () => ({
    region: "FR",
    contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [] }],
  }));
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("status")).toHaveText("1 contact came.");
  await page.evaluate(`{
    const { answer } = phone;
    phone.answer = () => new Promise((done) => { globalThis.finish = () => done(answer()); });
  }`);
  await page.clock.setFixedTime(Date.now() + 25 * 3600_000);
  await comeBack(page);
  await expect.poll(() => page.evaluate("typeof finish")).toBe("function");
  const both = ["ImportContacts", "DeleteContacts"].map((name) => page.waitForResponse(`**/${name}`));
  await button(page, "Remove contacts").click();
  await page.evaluate("finish()");
  await Promise.all(both);
  await expect(button(page, "Use my contacts")).toBeVisible();
  expect(await names(hub)).toEqual([]);
});

test("the switch stops the automatic update", async ({ page }) => {
  await openPhone(page, () => ({
    region: "FR",
    contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [] }],
  }));
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("status")).toHaveText("1 contact came.");
  const byItself = page.getByRole("switch", { name: "Update contacts by itself" });
  await expect(byItself).toBeChecked();
  await byItself.click();
  await expect(byItself).not.toBeChecked();
  await page.clock.setFixedTime(Date.now() + 25 * 3600_000);
  await comeBack(page);
  expect(await reads(page)).toBe(1);
  // The switch counts at once.
  await byItself.click();
  await expect.poll(() => reads(page)).toBe(2);

  await becomeOldPhone(page, "mayReadContacts");
  await openSettings(page, "People");
  await expect(
    page.getByText("This version of the app cannot update the contacts by itself. Install the new one."),
  ).toBeVisible();
  expect(await reads(page)).toBe(0);
});

test("the switch of a different device counts from the first look", async ({ page, hub }) => {
  await openPhone(page, () => ({
    region: "FR",
    contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [] }],
  }));
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("status")).toHaveText("1 contact came.");
  const { settings } = await hub.call("GetSettings");
  const app = page.url();
  await page.goto("about:blank");
  await hub.call("UpdateSettings", { settings: { ...settings, noContactUpdates: true } });
  await page.clock.setFixedTime(Date.now() + 25 * 3600_000);
  // The app starts with the options that it kept.
  await page.route("**/GetSettings", async (r) => {
    await new Promise((done) => setTimeout(done, 1000));
    await r.continue();
  });
  await page.goto(app);
  await openSettings(page, "People");
  await expect(page.getByRole("switch", { name: "Update contacts by itself" })).not.toBeChecked();
  expect(await reads(page)).toBe(0);
});

/** Starts an import that loses its connection before the photos. */
async function stopInTheMiddle(page: Page) {
  await openPhone(page, async () => {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 8;
    canvas.getContext("2d")?.fillRect(0, 0, 8, 8);
    const photo = canvas.toDataURL("image/png").split(",")[1];
    return { region: "FR", contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [], photo }] };
  });
  await page.route("**/ImportContactPhotos", (r) => r.abort());
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("alert")).toContainText("some photos are missing");
  await page.unroute("**/ImportContactPhotos");
}

test("an import that stopped in the middle does not replace the one of a newer phone", async ({
  page,
  hub,
}) => {
  await stopInTheMiddle(page);
  const dad = { name: "Dad", phones: ["06 00 00 09 08"], emails: [] };
  await hub.call("ImportContacts", { source: "CONTACT_SOURCE_PHONE", region: "FR", contacts: [dad] });
  await page.reload();
  await openSettings(page, "People");
  await expect(page.getByText("Press Update contacts one time")).toBeVisible();
  expect(await reads(page)).toBe(0);
  expect(await names(hub)).toEqual(["Dad +33600000908"]);
});

test("an import that stopped in the middle ends at the next opening", async ({ page, hub }) => {
  await stopInTheMiddle(page);
  await page.reload();
  await expect
    .poll(async () =>
      (await hub.call("ListContacts")).contacts.filter((c: { photoId?: string }) => c.photoId),
    )
    .toHaveLength(1);
});

test("the Mac of the hub gives its contacts again by itself", async ({ page, hub }) => {
  const importedAt = async () => Date.parse((await hub.call("GetContacts")).importedAt);
  await openSettings(page, "People");
  await button(page, "Use my contacts").click();
  await expect(page.getByText("Tutti uses 2 contacts to")).toBeVisible();
  await hub.sql("UPDATE contact SET imported_at = imported_at - interval '25 hours'");
  expect(await importedAt()).toBeLessThan(Date.now() - 24 * 3600_000);
  const request = page.waitForRequest("**/ImportContacts");
  await comeBack(page);
  expect((await request).postDataJSON()).toEqual({ automatic: true });
  await expect.poll(importedAt).toBeGreaterThan(Date.now() - 60_000);
});

/** Fills the form of a new contact. */
async function writeContact(page: Page, first: string, address: string) {
  await add(page, "New contact");
  await field(page, "First name").fill(first);
  await field(page, "Phone number or email address 1").fill(address);
}
const chosen = (page: Page) => page.getByLabel("Name, phone number, or email address");

test("a new contact also goes to the phone, one time", async ({ page, hub }) => {
  await becomePhone(page, () => ({ contacts: [] }));
  await writeContact(page, "Inès", "+33 6 55 50 41 18");
  await expect(
    page.getByText("Tutti also adds this contact to your phone. The note stays in Tutti."),
  ).toBeVisible();
  await field(page, "Note, only for you").fill("The flat");

  // The hub saves the contact, but its answer never arrives. The user tries again.
  await page.route("**/SaveContact", async (r) => {
    await r.fetch();
    await r.abort();
  });
  await button(page, "Save").click();
  await expect(page.getByRole("alert")).toContainText("cannot reach the hub");
  await page.unroute("**/SaveContact");
  await button(page, "Save").dblclick();
  await expect(chosen(page)).toHaveValue("Inès");
  expect(await names(hub)).toEqual(["Inès +33655504118"]);
  expect(await addedTo(page)).toEqual([
    { firstName: "Inès", lastName: "", phones: ["+33655504118"], emails: [] },
  ]);

  // A change stays in Tutti.
  await button(page, "Edit contact").click();
  await expect(
    page.getByText("Changes stay in Tutti. The contacts on your devices stay the same."),
  ).toBeVisible();
  await field(page, "Last name").fill("Carrel");
  await button(page, "Save").click();
  await expect(chosen(page)).toHaveValue("Inès Carrel");
  expect(await addedTo(page)).toHaveLength(1);

  // The phone brings the contact back, and it is one contact with the name of Tutti.
  await answers(page, () => ({
    region: "FR",
    contacts: [{ name: "Inès", phones: ["06 55 50 41 18"], emails: [] }],
  }));
  await openSettings(page, "People");
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("status")).toHaveText("1 contact came.");
  expect(await names(hub)).toEqual(["Inès Carrel +33655504118"]);
});

test("the page of a person makes a contact on the phone after a lost answer", async ({ page }) => {
  await becomePhone(page, () => ({ contacts: [] }));
  await page
    .getByRole("button", { name: /^Alice Martin/ })
    .filter({ hasText: "photos from the trip" })
    .click();
  await page.getByRole("link", { name: "Alice Martin" }).click();
  await button(page, "Add to contacts").click();
  await page.route("**/SaveContact", async (r) => {
    await r.fetch();
    await r.abort();
  });
  const saved = page.waitForResponse(
    async (r) => r.url().endsWith("/ListContacts") && (await r.text()).includes("madeHere"),
  );
  await button(page, "Save").click();
  await expect(page.getByRole("alert")).toContainText("cannot reach the hub");
  await saved;
  await page.unroute("**/SaveContact");
  await button(page, "Save").click();
  await expect(button(page, "Edit contact")).toBeVisible();
  expect(await addedTo(page)).toHaveLength(1);
});

test("a refusal of the phone keeps the contact in Tutti", async ({ page, hub }) => {
  await becomePhone(page, () => ({ contacts: [] }));
  await page.evaluate(() => {
    const { phone } = globalThis as unknown as { phone: Phone };
    phone.add = () => ({ error: "Tutti has no permission to add a contact." });
  });
  await writeContact(page, "Zoé", "+33600000911");
  await button(page, "Save").click();
  const problem = page.getByRole("alert");
  await expect(problem).toContainText("Zoé is in Tutti, but not on your phone");
  await expect(problem).toContainText("Tutti has no permission to add a contact.");
  expect(await names(hub)).toEqual(["Zoé +33600000911"]);
  await button(page, "Continue").click();
  await expect(chosen(page)).toHaveValue("Zoé");

  await writeContact(page, "Ana", "ana@example.com");
  await button(page, "Save").click();
  await expect(problem).toBeVisible();
  // The phone has a contact with this address already, so it adds nothing.
  await page.evaluate(() => {
    const { phone } = globalThis as unknown as { phone: Phone };
    phone.add = () => ({ added: false });
  });
  await button(page, "Try again").click();
  await expect(chosen(page)).toHaveValue("Ana");
  expect(await names(hub)).toEqual(["Ana ana@example.com", "Zoé +33600000911"]);

  await becomeOldPhone(page, "addContact");
  await add(page, "New contact");
  await expect(
    page.getByText("This version of the app cannot add the contact to your device. Install the new one."),
  ).toBeVisible();
});

test("the phone gets the photo of the person", async ({ page, hub }) => {
  const alice = { network: "whatsapp", address: "+33600000002" };
  const paint = (color: string) =>
    page.evaluate((fill) => {
      const canvas = Object.assign(document.createElement("canvas"), { width: 64, height: 64 });
      const pen = canvas.getContext("2d");
      if (pen) pen.fillStyle = fill;
      pen?.fillRect(0, 0, 64, 64);
      return canvas.toDataURL().split(",")[1] ?? "";
    }, color);
  await becomePhone(page, () => ({ contacts: [] }));
  await hub.call("SetProfilePhoto", { ...alice, data: await paint("red") });
  const { chats } = await hub.call("ListChats");
  const idOf = (title: string) => chats.find((c: { title: string }) => c.title === title).personId;
  const photoOf = async (personId: string) =>
    (await hub.call("ListPhotos")).photos?.find((p: { personId?: string }) => p.personId === personId)
      ?.photoId;
  await expect.poll(() => photoOf(idOf("Alice Martin"))).toBeTruthy();

  await page
    .getByRole("button", { name: /^Alice Martin/ })
    .filter({ hasText: "photos from the trip" })
    .click();
  await page.getByRole("link", { name: "Alice Martin" }).click();
  await expect(page.locator("img").first()).toBeVisible();
  await button(page, "Add to contacts").click();
  await button(page, "Save").click();
  await expect(button(page, "Edit contact")).toBeVisible();
  const [contact] = await addedTo(page);
  expect(contact).toMatchObject({ firstName: "Alice", lastName: "Martin", phones: ["+33600000002"] });
  expect(contact?.photo).toBeTruthy();

  // The photo comes back with the contacts. The new photo of Alice still shows.
  await hub.call("ImportContacts", {
    source: "CONTACT_SOURCE_PHONE",
    contacts: [{ name: "Alice Martin", phones: ["+33600000002"], photo: contact?.photo }],
  });
  const old = await photoOf(idOf("Alice Martin"));
  await hub.call("SetProfilePhoto", { ...alice, data: await paint("green") });
  await expect.poll(() => photoOf(idOf("Alice Martin"))).not.toBe(old);
});

test("a contact of a hidden chat stays in Tutti", async ({ page, hub }) => {
  await becomePhone(page, () => ({ contacts: [] }));
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000951", fromName: "Lou", body: "hi" });
  await expect(page.getByRole("button", { name: /^Lou/ })).toBeVisible();
  const { chats } = await hub.call("ListChats");
  const { personId } = chats.find((c: { title: string }) => c.title === "Lou");
  await hub.call("SetPassphrase", { new: "open sesame" });
  await hub.call("SetChatFlags", { personId, flags: { hidden: true } });
  await openSettings(page, "Privacy and data");
  await openHidden(page, "open sesame");
  await button(page, "Chats").click();
  await page.getByRole("button", { name: /^Lou/ }).click();
  await page.getByRole("link", { name: "Lou" }).click();
  await button(page, "Add to contacts").click();
  await expect(page.getByText("The chat is hidden, so the contact stays in Tutti.")).toBeVisible();
  await button(page, "Save").click();
  await expect(button(page, "Edit contact")).toBeVisible();
  await button(page, "Edit contact").click();
  await button(page, "Delete in Tutti").click();

  // The form does not know who has this number, and the open space does not show the chat.
  const { accounts } = await hub.call("ListAccounts");
  const slack = accounts.filter((a: { network: string }) => a.network === "slack");
  const work = { name: "Work", accountIds: slack.map((a: { id: string }) => a.id) };
  const { space } = await hub.call("SaveSpace", { space: work });
  await hub.call("OpenSpace", { spaceId: space.id });
  await expect(button(page, "Space: Work. Change")).toBeVisible();
  await writeContact(page, "Lou", "+33600000951");
  await button(page, "Save").click();
  await expect(page.getByRole("alert")).toContainText("The chat with this person is hidden.");
  expect(await addedTo(page)).toEqual([]);
});

/** A phone book of 2,500 contacts. 600 of them have a photo of the largest size. */
async function largeBook(): Promise<Answer> {
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 256;
  const pen = canvas.getContext("2d");
  const noise = new ImageData(256, 256);
  let noisy = 1;
  for (let at = 0; at < noise.data.length; at++) {
    noisy = (noisy * 48_271) % 2_147_483_647;
    noise.data[at] = at % 4 === 3 ? 255 : noisy % 256;
  }
  pen?.putImageData(noise, 0, 0);
  const photo = atob(canvas.toDataURL("image/jpeg", 0.95).split(",")[1] ?? "");
  const contacts = Array.from({ length: 2500 }, (_, i) => ({
    name: `Person ${i}`,
    phones: [`06 ${10_000_000 + i}`],
    emails: [],
    // Bytes after the end of a picture change nothing in it.
    ...(i < 600 && { photo: btoa(`${photo}${i}`) }),
  }));
  return { region: "FR", contacts };
}

test("a large phone book arrives in small parts, and an update sends only the rest", async ({
  page,
  hub,
}) => {
  test.setTimeout(120_000);
  await openPhone(page, largeBook);
  const parts: number[] = [];
  page.on("request", (r) => {
    if (r.url().includes("ImportContact")) parts.push(r.postDataBuffer()?.length ?? 0);
  });
  const photos = async () =>
    (await hub.call("ListContacts")).contacts.filter((c: { photoId?: string }) => c.photoId).length;

  // The connection ends in the middle. The names are there, and the user knows what to do.
  let served = 0;
  await page.route("**/ImportContactPhotos", (r) => (served++ < 2 ? r.continue() : r.abort()));
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("alert")).toContainText(
    "Your contacts are in Tutti, but some photos are missing",
    {
      timeout: 60_000,
    },
  );
  await expect(page.getByText("Tutti uses 2 500 contacts to")).toBeVisible();
  expect(await photos()).toBe(80);

  await page.unroute("**/ImportContactPhotos");
  await button(page, "Update contacts").click();
  await expect(page.getByText(/^Sending photos, \d+ of 520$/)).toBeVisible();
  await expect(page.getByRole("status")).toHaveText("2 500 contacts came.", { timeout: 60_000 });
  expect(await photos()).toBe(600);
  // A server on the internet refuses a request that takes more than one minute.
  expect(Math.max(...parts)).toBeLessThan(5_000_000);
});

test("one strange contact does not stop the others", async ({ page, hub }) => {
  await openPhone(page, () => ({
    region: "FR",
    contacts: [
      { name: "Cut \ud83d", phones: ["06 00 00 09 10"], emails: [] },
      {
        name: "Long",
        phones: ["06 00 00 09 11"],
        emails: [`${crypto.randomUUID().repeat(500)}@example.com`],
      },
      { name: "Bad photo", phones: ["06 00 00 09 12"], emails: [], photo: "AAAA" },
    ],
  }));
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("status")).toHaveText("3 contacts came.");
  expect(await names(hub)).toEqual([
    "Bad photo +33600000912",
    "Cut \ufffd +33600000910",
    "Long +33600000911",
  ]);
});

test("the Mac app gives the contacts of the Mac", async ({ page, hub }) => {
  const script = readFileSync(new URL("../apps/apple/page.js", import.meta.url), "utf8");
  // It does what Page.swift does with the messages of page.js.
  await page.addInitScript(`
    var tuttiPermission = "granted";
    window.webkit = { messageHandlers: { tutti: { postMessage: (m) => {
      if (m.kind === "contacts") setTimeout(() => tuttiContactsRead(JSON.stringify(
        { region: "FR", contacts: [{ name: "Papa", phones: ["06 00 00 09 08"], emails: ["papa@example.com"] }] })));
      if (m.kind === "mayContacts") setTimeout(() => tuttiContactsMay("yes"));
      if (m.kind === "addContact") {
        globalThis.added = m.contact;
        setTimeout(() => tuttiContactAdded(JSON.stringify({ added: true })));
      }
    } } } };
    ${script}`);
  await page.reload();
  await openSettings(page, "People");
  await button(page, "Use my contacts").click();
  await expect(page.getByText("Tutti uses 1 contact to")).toBeVisible();
  expect(await names(hub)).toEqual(["Papa +33600000908 papa@example.com"]);

  await page.clock.setFixedTime(Date.now() + 25 * 3600_000);
  const again = page.waitForResponse("**/ImportContacts");
  await comeBack(page);
  await again;
  await button(page, "Chats").click();
  await writeContact(page, "Zoé", "zoe@example.com");
  await expect(page.getByText("Tutti also adds this contact to your Mac.")).toBeVisible();
  await button(page, "Save").click();
  await expect(chosen(page)).toHaveValue("Zoé");
  expect(await page.evaluate("added")).toEqual({
    firstName: "Zoé",
    lastName: "",
    phones: [],
    emails: ["zoe@example.com"],
  });
});

test("one contact of the address book is one chat, and a split stays", async ({ page, hub }) => {
  await hub.call("Receive", {
    network: "whatsapp",
    fromAddress: "+33600000941",
    fromName: "Lou",
    body: "by WhatsApp",
  });
  await hub.call("Receive", {
    network: "email",
    fromAddress: "lou@example.com",
    fromName: "Lou Martin",
    body: "by email",
  });
  const card = "BEGIN:VCARD\nVERSION:3.0\nFN:Lou Martin\nTEL:+33600000941\nEMAIL:lou@example.com\nEND:VCARD";
  const rows = page.getByRole("button", { name: /^Lou/ });
  await expect(rows).toHaveCount(2);
  await openSettings(page, "People");
  await giveFile(page, Buffer.from(card));
  const split = page.getByRole("button", { name: /^Undo the merge of Lou/ });
  await expect(split).toBeVisible();
  await button(page, "Chats").click();
  await expect(rows).toHaveCount(1);
  await openSettings(page, "People");
  await split.click();
  await expect(split).toHaveCount(0);
  await giveFile(page, Buffer.from(card));
  await button(page, "Chats").click();
  await expect(rows).toHaveCount(2);
});

test.describe("a hub without a Mac", () => {
  test.use({ simulated: false });

  test("the first question about the contacts tells its result", async ({ page }) => {
    await becomePhone(page, () => ({
      region: "FR",
      contacts: [{ name: "Mum", phones: ["06 00 00 09 07"], emails: [], photo: "AAAA" }],
    }));
    const server = await startMailServer();
    try {
      await button(page, "Connect Zulip").click();
      await page.getByLabel("Address of your Zulip").fill(server.zulip);
      await page.getByLabel("Your email address in Zulip").fill(server.address);
      await page.getByLabel("API key", { exact: true }).fill(server.password);
      await button(page, "Connect Zulip").last().click();
      await page.route("**/ImportContactPhotos", (r) => r.abort());
      await button(page, "Use my contacts").click();
      await expect(page.getByRole("alert")).toContainText("some photos are missing");
      await expect(page.getByText("Tutti uses 1 contact to")).toBeVisible();
      await page.unroute("**/ImportContactPhotos");
      await button(page, "Update contacts").click();
      await expect(page.getByRole("status")).toHaveText("1 contact came.");
    } finally {
      server.stop();
    }
  });

  test("Chrome on a phone lets the user select some contacts", async ({ page, hub }) => {
    await page.addInitScript(() => {
      const lists: object[][] = [
        [],
        [{ name: ["Cleo"], tel: ["+33600000909"] }, { email: ["x@example.com"] }],
      ];
      Object.defineProperty(navigator, "contacts", { value: { select: async () => lists.shift() ?? [] } });
    });
    await page.reload();
    await leaveFirstScreen(page);
    await openSettings(page, "People");
    await expect(button(page, "Use my contacts")).toHaveCount(0);
    await button(page, "Select contacts").click();
    await expect(button(page, "Select contacts")).toBeEnabled();
    expect(await names(hub)).toEqual([]);
    await button(page, "Select contacts").click();
    await expect(page.getByText("Tutti uses 2 contacts")).toBeVisible();
    await button(page, "Chats").click();
    await page.keyboard.press("Alt+j"); // The first screen has no button for a new chat.
    await button(page, "Contact x@example.com").click();
    await expect(page.getByText("connect an email account")).toBeVisible();
    await page.getByLabel("Name, phone number, or email address").fill("+33600000909");
    await expect(page.getByText("No connected network finds a person")).toBeVisible();
  });
});
