import type { Locator, Page } from "@playwright/test";
import {
  button,
  dialog,
  expect,
  expectTarget,
  type Hub,
  messages,
  nextMessage,
  openSettings,
  test,
} from "./hub.ts";

const ines = { address: "ines@northlight.example", name: "Inès Carrel" };
const camille = { address: "camille@agence.example", name: "Camille Roy" };
const paul = { address: "paul@girard.example", name: "Paul Girard" };
type Person = typeof ines;

/** An email of the network comes in. */
async function receive(hub: Hub, from: Person, more: object): Promise<string> {
  const { externalId } = await hub.call("Receive", {
    network: "email:me@northlight.example",
    fromAddress: from.address,
    fromName: from.name,
    ...more,
  });
  return externalId;
}

const change = async (hub: Hub, values: object) => {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, ...values } });
};
const text = (page: Page) => page.getByLabel("Message", { exact: true });
const line = (page: Page) => page.getByRole("button", { name: /Change people$/ });
const people = (page: Page) => page.getByRole("dialog", { name: "Who gets this reply" });

/** Opens the chat of an email from Inès, with a copy for Camille. */
async function openLease(page: Page, hub: Hub) {
  const id = await receive(hub, ines, {
    subject: "Lease for rue Oberkampf",
    body: "Here is the lease.",
    copy: [camille],
  });
  await page.getByRole("button", { name: /^Inès Carrel, Camille Roy: Lease for rue Oberkampf/ }).click();
  // The buttons of the send bar move when the email arrives.
  await expect(line(page)).toBeVisible();
  return id;
}

/** The last email of the user: its text, all the people who get it, and who gets only a copy. */
const lastSent = async (hub: Hub) => {
  const m = (await hub.call("ListSent")).messages?.at(-1);
  return m && [m.body, m.to?.join() ?? "", m.copy?.join() ?? ""];
};

test.beforeEach(async ({ hub }) => {
  await hub.call("AddAccount", { network: "email", address: "me@northlight.example" });
});

test("the activity names an email by its subject", async ({ page, hub }) => {
  const replyTo = await openLease(page, hub);
  await text(page).fill("Thank you both");
  await button(page, "Send by email to Inès and Camille").click();
  await expect.poll(() => lastSent(hub)).toBeTruthy();
  await receive(hub, ines, {
    subject: "Lease for rue Oberkampf",
    body: "And the keys.",
    copy: [camille],
    replyTo,
  });
  await button(page, "Activity").first().click();
  await expect(
    page
      .getByRole("list", { name: "Activity" })
      .getByText("In Inès Carrel, Camille Roy: Lease for rue Oberkampf", { exact: true }),
  ).toBeVisible();
});

test("an email with several people is one chat, and each reply shows who gets it", async ({ page, hub }) => {
  await openLease(page, hub);
  await expect(page.getByRole("heading", { name: "Inès Carrel, Camille Roy" })).toBeVisible();
  await expect(page.getByText("From Inès. To you. Copy Camille.")).toBeVisible();
  // The subject is stronger than the text. Each weight of a font is its own family.
  const subject = messages(page).getByText("Lease for rue Oberkampf", { exact: true });
  await expect(subject).toHaveCSS("font-family", /_semibold/);
  await expect(line(page)).toHaveAccessibleName(
    "This reply goes to Inès and Camille. Everyone in this email. Change people",
  );
  await text(page).fill("Thank you both");
  await button(page, "Send by email to Inès and Camille").click();
  await expect(messages(page)).toContainText("Thank you both");
  await expect
    .poll(() => lastSent(hub))
    .toEqual(["Thank you both", `${ines.address},${camille.address}`, camille.address]);

  await button(page, "Reply to only Inès").click();
  await expect(line(page)).toContainText("Camille does not get it");
  await text(page).fill("Between us");
  await button(page, "Send by email to Only Inès").click();
  await expect(messages(page)).toContainText("Only Inès got this");
  await expect(messages(page)).toContainText("Camille does not see it.");
  // A private answer has only its text, and the people take the place of the mark.
  const only = messages(page).getByRole("article").filter({ hasText: "Between us" });
  await expect(only).not.toContainText("Lease");
  await expect(only.getByRole("button", { name: /^Sent\./ })).toHaveCount(0);
  await expect.poll(() => lastSent(hub)).toEqual(["Between us", ines.address, ""]);
  // The next one goes to everyone again.
  await expect(line(page)).toContainText("Everyone in this email");

  // The private message is also in the chat with this person.
  await page.getByRole("link", { name: "Also in your chat with Inès" }).click();
  await expect(page.getByRole("heading", { name: "Inès Carrel", exact: true })).toBeVisible();
  await expect(messages(page)).toContainText("Between us");
  await expect(messages(page)).not.toContainText("Thank you both");
  await expect(only).toContainText("From Lease for rue Oberkampf");
  await expect(only.getByText("Lease for rue Oberkampf", { exact: true })).toHaveCount(1);
  await expect(only.getByRole("button", { name: /^Sent\./ })).toHaveCount(0);
  await page.getByRole("link", { name: "Lease for rue Oberkampf" }).click();
  await expect(messages(page)).toContainText("Thank you both");
});

test("a list that asks for a chat shows each person of an email", async ({ page, hub }) => {
  await openLease(page, hub);
  await hub.call("SaveSection", { section: { name: "Work" } });
  const faces = async (row: Locator) => {
    for (const initials of ["IC", "CR"]) await expect(row.getByText(initials, { exact: true })).toBeVisible();
  };
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: /^Bob Chen/ })
    .click();
  const message = messages(page).getByRole("article").first();
  await message.hover();
  await message.getByRole("button", { name: "Forward" }).click();
  await faces(dialog(page).getByRole("checkbox", { name: /^Inès Carrel, Camille Roy/ }));
  await dialog(page).getByRole("button", { name: "Close" }).click();

  await openSettings(page, "Chats and messages");
  await button(page, "Organise the sections").click();
  await button(page, "Change Work").click();
  await button(page, "Change the chats").click();
  await faces(button(page, "Put Inès Carrel, Camille Roy here"));
});

test("the title of an email opens the list of its people", async ({ page, hub }) => {
  await openLease(page, hub);
  await page.getByRole("link", { name: "Inès Carrel, Camille Roy" }).click();
  await expect(page.getByText("An email, 2 people and you")).toBeVisible();
  await expect(page.getByText(ines.address)).toBeVisible();
  await expect(page.getByText(camille.address)).toBeVisible();
  // The people of an email change with each reply, not here.
  await expect(button(page, "Add a person")).toHaveCount(0);
  await expect(page.getByText("Change this group in the app")).toHaveCount(0);
  await button(page, "Back").click();
  await expect(messages(page)).toContainText("Here is the lease.");
  await button(page, "Chat options").click();
  await button(page, "People in this email").click();
  await button(page, "Open the chat with Camille Roy").click();
  await expect(page.getByRole("heading", { name: "Camille Roy", exact: true })).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("the user changes who gets a reply", async ({ page, hub }) => {
  await openLease(page, hub);
  await line(page).click();
  await expect(line(page)).toHaveAttribute("aria-expanded", "true");
  // The line is gray only below the mouse, also while its panel is open.
  await people(page).getByText("Who gets this reply").hover();
  await expect(line(page)).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
  const of = (name: string) => people(page).getByRole("group", { name });
  await expect(of("Camille Roy").getByRole("button", { name: "Copy" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await of("Camille Roy").getByRole("button", { name: "To", exact: true }).click();
  await of("Inès Carrel").getByRole("button", { name: "Copy" }).click();
  const field = people(page).getByLabel("Add a name or an address");
  await field.fill("emma");
  await people(page).getByRole("button", { name: "Add Emma Rossi" }).click();
  await expect(line(page)).toContainText("Emma only for this reply");
  await field.fill("nobody");
  await field.press("Enter");
  await expect(field).toHaveValue("nobody");
  await field.fill("Guest@Hotel.example");
  await field.press("Enter");
  await expect(of("guest@hotel.example")).toBeVisible();
  await of("Emma Rossi").getByRole("button", { name: "Out" }).click();
  await people(page).getByRole("button", { name: "Done" }).click();
  await expect(line(page)).toContainText("guest@hotel.example only for this reply");
  await text(page).fill("With a guest");
  await text(page).press("Enter");
  await expect
    .poll(() => lastSent(hub))
    .toEqual([
      "With a guest",
      `${ines.address},${camille.address},guest@hotel.example`,
      `${ines.address},guest@hotel.example`,
    ]);

  // Without people, nothing leaves.
  await line(page).click();
  await of("Camille Roy").getByRole("button", { name: "Out" }).click();
  await of("Inès Carrel").getByRole("button", { name: "Out" }).click();
  await expect(line(page)).toContainText("Nobody");
  await people(page).getByRole("button", { name: "Select everyone" }).click();
  await expect(line(page)).toContainText("Inès and Camille");
  await page.keyboard.press("Escape");
  await expect(people(page)).toHaveCount(0);
  await button(page, "Reply to only Inès").click();
  await button(page, "Reply to everyone").click();
  await expect(line(page)).toContainText("Everyone in this email");
});

test("a reply to one person who did not ask names this person, and not the other ones", async ({
  page,
  hub,
}) => {
  await openLease(page, hub);
  await line(page).click();
  await people(page).getByRole("group", { name: "Inès Carrel" }).getByRole("button", { name: "Out" }).click();
  await people(page).getByRole("button", { name: "Done" }).click();
  await expect(line(page)).toHaveAccessibleName(
    "This reply goes to Camille. Inès does not get it. Change people",
  );
  await text(page).fill("Is it your flat?");
  await button(page, "Send by email to Camille").click();
  const sent = messages(page).getByRole("article").filter({ hasText: "Is it your flat?" });
  await expect(sent.getByText("Camille got this", { exact: true })).toBeVisible();
  await expect(sent).not.toContainText("does not see it");
  await expect(sent.getByRole("link")).toHaveCount(0);
  await expect.poll(() => lastSent(hub)).toEqual(["Is it your flat?", camille.address, camille.address]);
});

test("a person who joins an email later does not change the private replies of before", async ({
  page,
  hub,
}) => {
  const replyTo = await openLease(page, hub);
  const sendToInes = async (body: string) => {
    await button(page, "Reply to only Inès").click();
    await text(page).fill(body);
    await text(page).press("Enter");
    return messages(page).getByRole("article").filter({ hasText: body });
  };
  const before = await sendToInes("Before Paul");
  await expect(before).toContainText(". Camille does not see it. Also");
  await receive(hub, camille, { subject: "Lease", body: "I add Paul.", replyTo, to: [ines], copy: [paul] });
  await expect(messages(page)).toContainText("Camille added Paul Girard");
  const after = await sendToInes("After Paul");
  await expect(after).toContainText(". The others do not see it. Also");
  await expect(before).toContainText(". Camille does not see it. Also");
});

test("the list of a reply offers the first person of the chats, before the user types", async ({
  page,
  hub,
}) => {
  await receive(hub, paul, { subject: "Keys", body: "I have the keys." });
  await openLease(page, hub);
  await line(page).click();
  const field = people(page).getByLabel("Add a name or an address");
  await field.press("Enter");
  await expect(people(page).getByRole("group")).toHaveCount(2);
  await people(page).getByRole("button", { name: /^Add / }).click();
  await expect(people(page).getByRole("group", { name: "Paul Girard" })).toBeVisible();
  await expect(line(page)).toContainText("Paul only for this reply");
});

test("an email names the person who started it, and then a new person who answers", async ({ page, hub }) => {
  const [priya, theo] = ["Priya Raman", "Theo Okafor"].map((name) => ({
    name,
    address: `${name.split(" ")[0]?.toLowerCase()}@northlight.example`,
  })) as [Person, Person];
  for (const known of [camille, ines, theo]) await receive(hub, known, { subject: "Hello", body: "Hi" });
  const replyTo = await receive(hub, priya, {
    subject: "Moving day",
    body: "The van comes at 8.",
    to: [theo],
    copy: [ines, camille],
  });
  await page.getByRole("button", { name: /^Priya Raman, Theo Okafor \+2: Moving day/ }).click();
  await receive(hub, ines, { subject: "Moving day", body: "I come.", replyTo, to: [priya, theo, camille] });
  await expect(messages(page)).toContainText("I come.");
  await expect(page.getByRole("heading", { name: "Priya Raman, Theo Okafor and 2 more" })).toBeVisible();
  await expect(page.getByText("From Priya. To you and Theo. Copy Inès and Camille.")).toBeVisible();
  await expect(line(page)).toContainText("All 4: Priya, Theo and 2 more");
  await expect(button(page, "Reply to only Priya")).toBeVisible();
  // An answer to one message is for the person who wrote it.
  const answer = messages(page).getByRole("article").filter({ hasText: "I come." });
  await answer.hover();
  await answer.getByRole("button", { name: "Reply", exact: true }).click();
  await expect(button(page, "Reply to only Inès")).toBeVisible();

  await receive(hub, paul, {
    subject: "Moving day",
    body: "I drive.",
    replyTo,
    to: [priya, theo, ines, camille],
  });
  await expect(page.getByText("From Paul. To you, Priya and Theo. Copy Inès and Camille.")).toBeVisible();
  await expect(line(page)).toContainText("All 5: Paul, Priya and 3 more");
});

test("the line of an email in two accounts is about the newest one", async ({ page, hub }) => {
  await openLease(page, hub);
  await expect(page.getByText("From Inès. To you. Copy Camille.")).toBeVisible();
  await hub.call("AddAccount", { network: "email", address: "me@home.example" });
  await receive(hub, camille, {
    network: "email:me@home.example",
    subject: "Keys",
    body: "Who has them?",
    to: [ines],
  });
  await expect(messages(page)).toContainText("Who has them?");
  await expect(button(page, "Reply to only Camille")).toBeVisible();
  await expect(page.getByText("From Camille. To you and Inès.")).toBeVisible();
});

test("the line of a hidden copy does not name the user", async ({ page, hub }) => {
  await receive(hub, ines, {
    subject: "Lease",
    body: "Look.",
    to: [paul],
    copy: [camille],
    hiddenCopy: true,
  });
  await page.getByRole("button", { name: /^Inès Carrel, .*: Lease/ }).click();
  await expect(page.getByText("From Inès. To Paul. Copy Camille.")).toBeVisible();
});

test("the quote of an email shows its subject and its text", async ({ page, hub }) => {
  await openLease(page, hub);
  const email = messages(page).getByRole("article").filter({ hasText: "Here is the lease." });
  await email.hover();
  await email.getByRole("button", { name: "Reply", exact: true }).click();
  const quote = page.getByText(/^Lease for rue Oberkampf\s+Here is the lease\.$/);
  await expect.poll(() => quote.innerText()).toBe("Lease for rue Oberkampf\nHere is the lease.");
});

const lease = { name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") };

test("a reply with a file goes only to the people that the user saw", async ({ page, hub }) => {
  const replyTo = await openLease(page, hub);
  const answer = Promise.withResolvers<void>();
  await page.route("**/files?*", async (r) => {
    await answer.promise;
    await r.continue();
  });
  await button(page, "Attach").click();
  const chooser = page.waitForEvent("filechooser");
  await button(page, "File").click();
  await (await chooser).setFiles(lease);
  await dialog(page).getByLabel("Message", { exact: true }).fill("Signed");
  await dialog(page).getByRole("button", { name: "Send by email to Inès and Camille" }).click();
  await expect(page.getByRole("group", { name: "On its way" })).toContainText("a.txt");

  await receive(hub, camille, { subject: "Lease", body: "I add Paul.", replyTo, to: [ines], copy: [paul] });
  await expect(messages(page)).toContainText("Camille added Paul Girard");
  answer.resolve();
  await expect
    .poll(() => lastSent(hub))
    .toEqual(["Signed", `${ines.address},${camille.address}`, camille.address]);
});

test("the sheet of the files shows and changes who gets a reply", async ({ page, hub }, info) => {
  await openLease(page, hub);
  await button(page, "Attach").click();
  await expect(line(page)).toContainText("Inès and Camille");
  await page.screenshot({ path: info.outputPath("sheet.png") });
  await line(page).click();
  await people(page).getByRole("group", { name: "Camille Roy" }).getByRole("button", { name: "Out" }).click();
  await people(page).getByRole("button", { name: "Done" }).click();
  await expect(line(page)).toContainText("Camille does not get it");
  await dialog(page).getByLabel("Message", { exact: true }).fill("For you");
  await dialog(page).getByRole("button", { name: "Send by email to Only Inès" }).click();
  await expect.poll(() => lastSent(hub)).toEqual(["For you", ines.address, ""]);
});

test("the people of a reply are a sheet on a phone", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await openLease(page, hub);
  await line(page).click();
  await expect(people(page)).toContainText("Only for this reply.");
});

test("Tutti asks one time before a new person outside the company gets a reply", async ({ page, hub }) => {
  const replyTo = await openLease(page, hub);
  await receive(hub, camille, { subject: "Lease", body: "I add Paul.", replyTo, to: [ines], copy: [paul] });
  await expect(messages(page)).toContainText("Camille added Paul Girard");
  // A person outside your company shows the complete name.
  const by = (body: string) => messages(page).getByRole("article").filter({ hasText: body });
  await expect(by("I add Paul.").getByText("Camille Roy", { exact: true })).toBeVisible();
  await expect(by("Here is the lease.").getByText("Inès", { exact: true })).toBeVisible();
  await expect(line(page)).toContainText("Paul is new here");
  await text(page).fill("Hello Paul");
  await text(page).press("Enter");
  const warning = dialog(page);
  await expect(warning).toHaveAccessibleName("Paul Girard is outside Northlight");
  await expect(warning).toContainText(
    "Camille added Paul since your last reply to everyone. Paul gets this one too.",
  );
  await warning.getByRole("button", { name: "Leave Paul out" }).click();
  await expect(line(page)).toContainText("Paul does not get it");
  expect(await lastSent(hub)).toBeUndefined();
  await button(page, "Reply to everyone").click();
  await text(page).press("Enter");
  await warning.getByRole("button", { name: "Send to everyone" }).click();
  await expect.poll(async () => (await lastSent(hub))?.[2]).toBe(`${camille.address},${paul.address}`);
  await expect(line(page)).toContainText("Everyone in this email");
  await text(page).fill("Hello again");
  await text(page).press("Enter");
  await expect.poll(async () => (await lastSent(hub))?.[0]).toBe("Hello again");
});

test("a reply to only the new person leaves without a question, and a later one to everyone asks", async ({
  page,
  hub,
}) => {
  const replyTo = await openLease(page, hub);
  await receive(hub, paul, { subject: "Lease", body: "I am new.", replyTo, to: [ines], copy: [camille] });
  await button(page, "Reply to only Paul").click();
  await text(page).fill("Hello Paul");
  await text(page).press("Enter");
  await expect.poll(() => lastSent(hub)).toEqual(["Hello Paul", paul.address, ""]);
  await expect(dialog(page)).toHaveCount(0);
  await text(page).fill("Hello all");
  await text(page).press("Enter");
  await expect(dialog(page)).toHaveAccessibleName("Paul Girard is outside Northlight");
});

test("a private reply says only Sending until it left", async ({ page, hub }) => {
  await openLease(page, hub);
  await hub.call("SetBehavior", { network: "email:me@northlight.example", sendDelay: "3s" });
  await button(page, "Reply to only Inès").click();
  await text(page).fill("Between us");
  await text(page).press("Enter");
  const sent = messages(page).getByRole("article").filter({ hasText: "Between us" });
  await expect(sent.getByText("Sending", { exact: true })).toBeVisible();
  await expect(sent).not.toContainText("does not see it");
  await expect(sent).toContainText("Camille does not see it. Also in your chat with Inès");
});

test("the folded list tells the people and the subject of an email", async ({ page, hub }) => {
  const crowd = ["Priya Raman", "Theo Okafor", "Jonas Weber"].map((name) => ({
    name,
    address: `${name.split(" ")[0]?.toLowerCase()}@northlight.example`,
  }));
  await openLease(page, hub);
  await receive(hub, ines, { subject: "Moving day", body: "Friday?", to: crowd });
  await button(page, "Fold the chat list").click();
  const names = [
    "Inès Carrel, Camille Roy: Lease for rue Oberkampf",
    "Inès Carrel, Priya Raman and 2 more: Moving day, 1 new",
  ];
  for (const name of names) await expect(button(page, name)).toHaveAttribute("title", name);
});

test("the messages of an email stand 16 above its send bar, and its parts have the sizes of the mockups", async ({
  page,
  hub,
}, info) => {
  await openLease(page, hub);
  await expect(messages(page).locator("..")).toHaveCSS("padding-bottom", "16px");
  const only = button(page, "Reply to only Inès");
  await only.hover();
  await expect(only).toHaveCSS("background-color", "rgb(239, 239, 237)");
  const initials = (place: Locator) => place.getByText("IC", { exact: true }).first();
  await expect(initials(messages(page))).toHaveCSS("font-size", "12px");
  await line(page).click();
  await expect(initials(people(page))).toHaveCSS("font-size", "11px");
  await page.screenshot({ path: info.outputPath("email.png") });
});

test("Tutti asks before a reply to many people", async ({ page, hub }) => {
  const crowd = Array.from({ length: 12 }, (_, i) => ({
    name: `Guest${i} Martin`,
    address: `guest${i}@${i < 3 ? "other" : "northlight"}.example`,
  }));
  await receive(hub, ines, { subject: "Offsite in June", body: "Who comes?", to: crowd });
  await page.getByRole("button", { name: /Offsite in June/ }).click();
  await expect(page.getByRole("heading", { name: /^\S+ \S+, \S+ \S+ and 11 more$/ })).toBeVisible();
  await expect(page.getByText("From Inès. To 13 people.")).toBeVisible();
  await expect(line(page)).toContainText(/^All 13: /);
  await text(page).fill("I come");
  await text(page).press("Enter");
  await expect(dialog(page)).toHaveAccessibleName("Send to 13 people?");
  await expect(dialog(page)).toContainText("3 of them are outside your company, Northlight.");
  await dialog(page).getByRole("button", { name: "Change to only Inès" }).click();
  await expect(line(page)).toContainText("The other 12 do not get it");
  await button(page, "Reply to everyone").click();
  await line(page).click();
  await people(page)
    .getByRole("group", { name: "Guest0 Martin" })
    .getByRole("button", { name: "Out" })
    .click();
  await expect(line(page)).toContainText(/^12 people: /);
  await people(page).getByRole("button", { name: "Done" }).click();
  await text(page).press("Enter");
  await dialog(page).getByRole("button", { name: "Send to 12 people" }).click();
  await expect.poll(async () => (await lastSent(hub))?.[1].split(",").length).toBe(12);
});

test("the options say who gets a reply, and when Tutti asks", async ({ page, hub }) => {
  await openLease(page, hub);
  await change(hub, { mailReply: "MAIL_REPLY_SENDER", warnPeople: -1 });
  await expect(line(page)).toContainText("Only Inès");
  await change(hub, { mailReply: "MAIL_REPLY_ASK" });
  await expect(line(page)).toHaveAccessibleName("Who gets this? Change people");
  await text(page).fill("Not yet");
  await expect(button(page, "Send")).toBeDisabled();
  await expect(button(page, "Send")).toHaveCSS("background-color", "rgb(196, 197, 194)");
  await expect(button(page, "Send").locator("svg")).toHaveAttribute("stroke", "#FFFFFF");
  for (const name of ["Reply to everyone", "Reply to only Inès"])
    await expect(button(page, name)).toHaveCSS("padding-left", "12px");
  await button(page, "Reply to everyone").click();
  await button(page, "Send by email to Inès and Camille").click();
  await expect.poll(async () => (await lastSent(hub))?.[0]).toBe("Not yet");
  await expect(line(page)).toContainText("Who gets this?");
  await openSettings(page, "Chats and messages");
  const pick = async (label: string, from: string, to: string) => {
    await button(page, `${label}: ${from}`).click();
    await page.getByRole("menu", { name: label }).getByRole("button", { name: to, exact: true }).click();
    await expect(button(page, `${label}: ${to}`)).toBeVisible();
  };
  await expect(button(page, "Ask me")).toHaveAttribute("aria-pressed", "true");
  await button(page, "Sender only").click();
  await expect(button(page, "Sender only")).toHaveAttribute("aria-pressed", "true");
  await pick("Warn before a reply to many people", "Never", "More than 5");
  const { settings } = await hub.call("GetSettings");
  expect(settings).toMatchObject({ mailReply: "MAIL_REPLY_SENDER", warnPeople: 5 });
});

test("the answers of an email are plain messages in its chat", async ({ page, hub }) => {
  const replyTo = await openLease(page, hub);
  await receive(hub, camille, { subject: "Lease", body: "We ask for a deposit.", replyTo, to: [ines] });
  await expect(messages(page)).toContainText("We ask for a deposit.");
  await expect(page.getByRole("button", { name: /^Open the thread of/ })).toHaveCount(0);
  await expect(messages(page).getByRole("button", { name: /^1 reply/ })).toHaveCount(0);
  // An answer goes to the people of the email, from the field of the chat.
  const answer = messages(page).getByRole("article").filter({ hasText: "We ask for a deposit." });
  await answer.hover();
  await answer.getByRole("button", { name: "Reply", exact: true }).click();
  await expect(page.getByRole("region", { name: "Thread", exact: true })).toHaveCount(0);
  await expect(line(page)).toBeVisible();
  await text(page).fill("One month is enough");
  await button(page, "Send by email to Inès and Camille").click();
  await expect(messages(page)).toContainText("One month is enough");
  await expect.poll(async () => (await lastSent(hub))?.[0]).toBe("One month is enough");
});

test("the people of a reply stay with its draft", async ({ page, hub }) => {
  const lease = page.getByRole("button", { name: /^Inès Carrel, Camille Roy: Lease for rue Oberkampf/ });
  await openLease(page, hub);
  await button(page, "Reply to only Inès").click();
  await text(page).fill("Between us");
  await expect(line(page)).toContainText("Camille does not get it");
  // A different chat, and back.
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expect(page.getByRole("heading", { name: "Bob Chen" })).toBeVisible();
  await lease.click();
  await expect(text(page)).toHaveValue("Between us");
  await expect(line(page)).toContainText("Camille does not get it");
  // A new start of the page.
  await page.reload();
  await lease.click();
  await expect(text(page)).toHaveValue("Between us");
  await expect(line(page)).toContainText("Camille does not get it");
  await button(page, "Send by email to Only Inès").click();
  await expect.poll(() => lastSent(hub)).toEqual(["Between us", ines.address, ""]);
  await expect(line(page)).toContainText("Everyone in this email");
});

test("the subject of an email stays above its translation", async ({ page, hub }) => {
  await hub.call("SaveModel", { model: { name: "Fake", baseUrl: `${hub.url}/fake/llm/v1`, model: "fake" } });
  await change(hub, { autoTranslate: true });
  await receive(hub, ines, { subject: "Bonjour", body: "Le plan est ici.", copy: [camille] });
  await page.getByRole("button", { name: /^Inès Carrel, Camille Roy: Bonjour/ }).click();
  await expect(messages(page).getByText("Translated from French")).toBeVisible();
  await expect(messages(page).getByText("Translation of: Bonjour", { exact: true })).toBeVisible();
  await expect(messages(page).getByText("Le plan est ici.", { exact: true })).toBeVisible();
});

test("a reply to some of the people says who got it", async ({ page, hub }, info) => {
  const crowd = ["Priya Raman", "Theo Okafor", "Jonas Weber", "Noor Haddad", "Emma Blanc", "Paul Girard"].map(
    (name) => ({ name, address: `${name.split(" ")[0]?.toLowerCase()}@northlight.example` }),
  );
  await receive(hub, ines, {
    subject: "Moving day",
    body: "Friday?",
    to: crowd.slice(0, 2),
    copy: crowd.slice(2),
  });
  await page.getByRole("button", { name: /Moving day/ }).click();
  await expect(line(page)).toContainText("All 7: Inès, Priya and 5 more");
  await expect(page.getByText("Copy Jonas, Noor, Emma and Paul.")).toBeVisible();
  await line(page).click();
  const out = (name: string) =>
    people(page).getByRole("group", { name }).getByRole("button", { name: "Out" }).click();
  await out("Inès Carrel");
  await expect(line(page)).toContainText("6 people: Priya, Theo and 4 more");
  await out("Priya Raman");
  await people(page).getByRole("button", { name: "Done" }).click();
  await expect(line(page)).toContainText("Inès and Priya do not get it");
  await text(page).fill("We are ready");
  await text(page).press("Enter");
  await expect(messages(page)).toContainText("Theo, Jonas and 3 more got this");
  await page.screenshot({ path: info.outputPath("some.png") });
  // The next one goes to everyone again, and has no mark.
  await text(page).fill("Thank you all");
  await text(page).press("Enter");
  await expect(messages(page).getByText("Thank you all")).toBeVisible();
  await expect(messages(page).getByText(/got this$/)).toHaveCount(1);
});

test("the list of a large email opens with a press", async ({ page, hub }) => {
  const crowd = Array.from({ length: 9 }, (_, i) => ({
    name: `Guest${i} Martin`,
    address: `g${i}@x.example`,
  }));
  await page.setViewportSize({ width: 1360, height: 960 });
  await receive(hub, ines, { subject: "Offsite", body: "Who comes?", copy: crowd });
  await page.getByRole("button", { name: /Offsite/ }).click();
  await line(page).click();
  const last = people(page).getByRole("group", { name: "Guest8 Martin" });
  await expect(last).toHaveCount(0);
  await expect(people(page)).toContainText("and 4 more people in copy");
  await people(page).getByRole("button", { name: "Show 4 more people" }).click();
  await expect.poll(async () => (await people(page).boundingBox())?.height).toBe(560);
  await last.getByRole("button", { name: "Out" }).click();
  await expect(line(page)).toContainText("Guest8 does not get it");
});

test("the menu of an email shows the complete address of each account", async ({ page, hub }, info) => {
  const second = "the.second.account@northlight.example";
  await hub.call("AddAccount", { network: "email", address: second });
  await receive(hub, ines, { subject: "Floor plans", body: "Here are the floor plans." });
  await page.getByRole("button", { name: /^Inès Carrel, / }).click();
  await nextMessage(page, "Email").click();
  const address = page.getByRole("menu", { name: "Send with" }).getByText(second).first();
  await expect(address).toBeVisible();
  const hidden = (e: Element) => [e.scrollWidth - e.clientWidth, e.scrollHeight - e.clientHeight];
  expect(await address.evaluate(hidden)).toEqual([0, 0]);
  await page.screenshot({ path: info.outputPath("addresses.png") });
});

test("a long title of an email leaves its arrow complete on a phone", async ({ page, hub }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await receive(
    hub,
    { address: "priya@northlight.example", name: "Priya Raman Chandrasekhar" },
    {
      subject: "Offsite",
      body: "Who comes?",
      copy: [ines, camille, paul],
    },
  );
  await page.getByRole("button", { name: /Offsite/ }).click();
  const arrow = page.getByRole("heading", { name: /^Priya Raman/ }).locator("xpath=following-sibling::*");
  await expect.poll(async () => (await arrow.boundingBox())?.width).toBe(16);
});

test("an email to one person continues a discussion, or starts one", async ({ page, hub }, info) => {
  await receive(hub, ines, { subject: "Floor plans", body: "Here are the floor plans." });
  await receive(hub, ines, { subject: "Moving day", body: "Is Friday good?" });
  await page.getByRole("button", { name: /^Inès Carrel, / }).click();
  await expect(messages(page)).toContainText("Is Friday good?");
  const place = nextMessage(page, "Email");
  // The usual one is the newest one.
  await expect(place).toHaveText("Moving dayTo Inès, from me@northlight.example");
  await place.click();
  const menu = page.getByRole("menu", { name: "Send with" });
  await expect(menu).toContainText("New email");
  await page.screenshot({ path: info.outputPath("menu.png") });
  await page.getByRole("button", { name: /^In Floor plans, to Inès/ }).click();
  await expect(place).toHaveAccessibleName(/^Send by Email\. In Floor plans, to Inès.*\. Change$/);
  await text(page).fill("I prefer the second plan.");
  await text(page).press("Enter");
  const last = async () => (await hub.call("ListSent")).messages?.at(-1);
  await expect.poll(async () => (await last())?.replyTo).toBeTruthy();
  await expect(messages(page)).toContainText("I prefer the second plan.");
  await expect(place).toContainText("Floor plansTo Inès");

  await place.click();
  await page.getByRole("button", { name: /^New email/ }).click();
  await page.getByLabel("Subject", { exact: true }).fill("The keys");
  await text(page).fill("Who has them?");
  // The draft keeps its subject.
  await page.reload();
  await page.getByRole("button", { name: /^Inès Carrel, / }).click();
  await expect(page.getByLabel("Subject", { exact: true })).toHaveValue("The keys");
  await page.screenshot({ path: info.outputPath("new.png") });
  await button(page, "Send by Email").click();
  await expect.poll(last).toMatchObject({ subject: "The keys", body: "Who has them?", newThread: true });
  await expect(messages(page).getByText("The keys", { exact: true })).toBeVisible();
  // The next one continues it.
  await expect(place).toContainText("The keysTo Inès");
  await expect(page.getByLabel("Subject", { exact: true })).toHaveCount(0);

  // An undo gives the subject and the discussion back.
  await change(hub, { undoSendSeconds: 30 });
  await place.click();
  await page.getByRole("button", { name: /^New email/ }).click();
  await page.getByLabel("Subject", { exact: true }).fill("The door code");
  await text(page).fill("It is new.");
  await text(page).press("Enter");
  await messages(page).getByRole("button", { name: "Undo the message" }).click();
  await expect(page.getByLabel("Subject", { exact: true })).toHaveValue("The door code");
  await expect(text(page)).toHaveValue("It is new.");
  await expect(place).toContainText("New email");
});

test("a draft stays in its discussion, and asks when the discussion left the list", async ({
  page,
  hub,
}, info) => {
  await receive(hub, ines, { subject: "Lease", body: "Do you sign?" });
  const chat = page.getByRole("button", { name: /^Inès Carrel, / });
  await chat.click();
  const place = nextMessage(page, "Email");
  await expect(place).toContainText("LeaseTo Inès");
  await text(page).fill("I agree, sign it");
  await receive(hub, ines, { subject: "Floor plans", body: "Here are the floor plans." });
  await expect(messages(page)).toContainText("Here are the floor plans.");
  await expect(place).toContainText("LeaseTo Inès");

  for (const subject of ["Keys", "Van", "Boxes", "Paint"])
    await receive(hub, ines, { subject, body: `About: ${subject}` });
  await expect(messages(page)).toContainText("About: Paint");
  await page.reload();
  await chat.click();
  await expectTarget(page, "Select a discussion");
  await page.screenshot({ path: info.outputPath("asks.png") });
  await text(page).press("Enter");
  await page.getByRole("button", { name: /^In Van, to Inès/ }).click();
  expect((await hub.call("ListSent")).messages ?? []).toEqual([]);
  await text(page).press("Enter");
  await expect
    .poll(async () => (await hub.call("ListSent")).messages?.at(-1))
    .toMatchObject({ body: "I agree, sign it", subject: "Van" });
});

test("a subject without a text is a draft", async ({ page, hub }) => {
  await receive(hub, ines, { subject: "Lease", body: "Do you sign?" });
  const chat = page.getByRole("button", { name: /^Inès Carrel, / });
  await chat.click();
  const place = nextMessage(page, "Email");
  await place.click();
  await page.getByRole("button", { name: /^New email/ }).click();
  const subject = page.getByLabel("Subject", { exact: true });
  await subject.fill("Keys of the flat");
  await page.getByRole("button", { name: /^Bob Chen/ }).click();
  await expect(page.getByRole("heading", { name: "Bob Chen", exact: true })).toBeVisible();
  await chat.click();
  await expect(subject).toHaveValue("Keys of the flat");
  await expect(place).toContainText("New email");
  await subject.fill("");
  await place.click();
  await page.getByRole("button", { name: /^In Lease, to Inès/ }).click();
  await expect(subject).toHaveCount(0);
});

test("the thread of an email has its subject as its title", async ({ page, hub }) => {
  const replyTo = await receive(hub, ines, { subject: "Lease", body: "Do you sign?" });
  await receive(hub, ines, { subject: "Lease", body: "The date is Friday.", replyTo });
  await page.getByRole("button", { name: /^Inès Carrel, / }).click();
  await messages(page)
    .getByRole("button", { name: /^1 reply/ })
    .click();
  const thread = page.getByRole("region", { name: "Thread", exact: true });
  await expect(thread.getByRole("heading", { name: "Lease" })).toBeVisible();
  await expect(thread).toContainText("1 reply. Inès.");
});
