import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import { button, expect, expectTarget, type Hub, openSettings, test } from "./hub.ts";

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
  await expect(page.getByText("Write to +33655504118")).toBeVisible();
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
  await button(page, "Remove ines@carrel.example").click();
  await button(page, "Save").click();
  await expect(page.getByRole("heading", { name: "Inès Martin" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Note" })).toHaveCount(0);
  expect(await names(hub)).toEqual(["Inès Martin +33655504118"]);

  await button(page, "Edit contact").click();
  await button(page, "Close without saving").click();
  await button(page, "Edit contact").click();
  await button(page, "Delete in Tutti").click();
  await expect(button(page, "Add to contacts")).toBeVisible();
  expect(await names(hub)).toEqual([]);
});

test("a person of a chat becomes a contact", async ({ page, hub }) => {
  await hub.call("Receive", { network: "sms", fromAddress: "+33600000901", body: "who am I" });
  await page.getByRole("button", { name: /^\+33600000901/ }).click();
  await page.getByRole("link", { name: "+33600000901" }).click();
  await button(page, "Add to contacts").click();
  await expect(field(page, "First name")).toHaveValue("");
  await expect(button(page, "Remove +33600000901")).toBeVisible();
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
  await button(page, "Delete in Tutti").click();
  await button(page, "Contact Zoé").click();
  await expect(page.getByText("Write to +33600000901")).toBeVisible();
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
  await expect(page.getByRole("button", { name: /^\+33600000903/ })).toBeVisible();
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

type Answer = { region?: string; contacts?: object[]; error?: string };

test("the phone app gives the contacts of the phone", async ({ page, hub }) => {
  await page.addInitScript(() => {
    const g = globalThis as unknown as { answer: Answer; tuttiContacts: (a: Answer) => void };
    g.answer = { error: "Tutti has no permission to read your contacts." };
    Object.assign(g, {
      TuttiShell: {
        looks: () => true,
        notifyState: () => "granted",
        takeTarget: () => "",
        colors: () => undefined,
        readContacts: () => setTimeout(() => g.tuttiContacts(g.answer)),
      },
    });
  });
  await page.reload();
  await openSettings(page, "People");
  await button(page, "Use my contacts").click();
  await expect(page.getByRole("alert")).toContainText("no permission");
  await page.evaluate(() => {
    (globalThis as unknown as { answer: Answer }).answer = {
      region: "FR",
      contacts: [
        { name: "Mum", phones: ["06 00 00 09 07"], emails: [] },
        { name: "No address", phones: [], emails: [] },
      ],
    };
  });
  await button(page, "Use my contacts").click();
  await expect(page.getByText("Tutti uses 1 contact to")).toBeVisible();
  expect(await names(hub)).toEqual(["Mum +33600000907"]);
  await button(page, "Update contacts").click();
  await expect(button(page, "Update contacts")).toBeEnabled();
  expect(await names(hub)).toEqual(["Mum +33600000907"]);

  // An installed app from before the contacts continues to work.
  await page.addInitScript(() => {
    delete (globalThis as unknown as { TuttiShell: { readContacts?: unknown } }).TuttiShell.readContacts;
  });
  await page.reload();
  await openSettings(page, "People");
  await expect(page.getByText("This version of the app cannot read the contacts.")).toBeVisible();
  await expect(button(page, "Import a contacts file")).toBeVisible();
});

test("the Mac app gives the contacts of the Mac", async ({ page, hub }) => {
  const script = readFileSync(new URL("../apps/apple/page.js", import.meta.url), "utf8");
  // It does what Page.swift does with the messages of page.js.
  await page.addInitScript(`
    var tuttiPermission = "granted";
    window.webkit = { messageHandlers: { tutti: { postMessage: (m) => {
      if (m.kind === "contacts") setTimeout(() => tuttiContactsRead(JSON.stringify(
        { region: "FR", contacts: [{ name: "Papa", phones: ["06 00 00 09 08"], emails: ["papa@example.com"] }] })));
    } } } };
    ${script}`);
  await page.reload();
  await openSettings(page, "People");
  await button(page, "Use my contacts").click();
  await expect(page.getByText("Tutti uses 1 contact to")).toBeVisible();
  expect(await names(hub)).toEqual(["Papa +33600000908 papa@example.com"]);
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
  test("Chrome on a phone lets the user select some contacts", async ({ page, hub }) => {
    await page.addInitScript(() => {
      const lists: object[][] = [
        [],
        [{ name: ["Cleo"], tel: ["+33600000909"] }, { email: ["x@example.com"] }],
      ];
      Object.defineProperty(navigator, "contacts", { value: { select: async () => lists.shift() ?? [] } });
    });
    await page.reload();
    await openSettings(page, "People");
    await expect(button(page, "Use my contacts")).toHaveCount(0);
    await button(page, "Select contacts").click();
    await expect(button(page, "Select contacts")).toBeEnabled();
    expect(await names(hub)).toEqual([]);
    await button(page, "Select contacts").click();
    await expect(page.getByText("Tutti uses 2 contacts")).toBeVisible();
    await button(page, "Chats").click();
    await add(page, "New chat");
    await button(page, "Contact x@example.com").click();
    await expect(page.getByText("connect an email account")).toBeVisible();
    await page.getByLabel("Name, phone number, or email address").fill("+33600000909");
    await expect(page.getByText("No connected network finds a person")).toBeVisible();
  });
});
