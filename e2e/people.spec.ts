import type { Locator, Page } from "@playwright/test";
import {
  box,
  button,
  dialog,
  expect,
  type Hub,
  type Json,
  messages,
  openMerged,
  openSettings,
  test,
} from "./hub.ts";

const chat = (page: Page, name: string) =>
  page.getByRole("list", { name: "Chats" }).getByRole("button", { name: new RegExp(`^${name}`) });
const card = (page: Page) => page.getByRole("region", { name: "Is this the same person?" });
const samePerson = (page: Page) => button(page, "Same person?");
const inCard = (page: Page, name: string) => card(page).getByRole("button", { name, exact: true });

/** Two entries of Noor, and an email of the same family. */
async function noor(hub: Hub) {
  const from = async (network: string, fromAddress: string, fromName: string, body: string) => {
    await hub.call("Receive", { network, fromAddress, fromName, body });
    await expect
      .poll(async () => (await hub.call("ListChats")).chats.some((c: Json) => c.lastBody === body))
      .toBe(true);
  };
  await from("sms", "+33655506420", "", "It is Noor. This is my new number.");
  await from("email", "noor.h@haddad.example", "", "The plans");
  await from("telegram", "@noorh", "Noor Haddad", "Yes, if we take the legs off.");
}

/** Answers "no" to all the suggestions of the example data. */
async function noSuggestions(hub: Hub) {
  const { suggestions } = await hub.call("ListMergeSuggestions");
  for (const s of suggestions ?? [])
    await hub.call("DismissMergeSuggestion", { personId: s.keep.id, otherPersonId: s.merge.id });
}

test("the chat list asks nothing when the user turns the suggestions off", async ({ page }) => {
  await expect(samePerson(page)).toBeVisible();
  await openSettings(page, "People");
  const suggest = page.getByRole("switch", { name: "Suggest chats of the same person" });
  await expect(button(page, "Not the same").first()).toBeVisible();
  await suggest.click();
  await expect(button(page, "Not the same")).toHaveCount(0);
  await expect(suggest).not.toBeChecked();
  await button(page, "Chats").click();
  await expect(page.getByRole("list", { name: "Chats" })).toBeVisible();
  await expect(samePerson(page)).toHaveCount(0);
});

test("the chat list asks about each suggestion, and a merge has a way back", async ({ page, hub }) => {
  const total = (await hub.call("ListMergeSuggestions")).suggestions.length;
  await expect(samePerson(page)).toHaveAccessibleDescription(`${total} to check`);
  await expect(card(page)).toHaveCount(0);
  await samePerson(page).click();
  await expect(card(page)).toContainText(`1 of ${total}`);
  await inCard(page, "Not the same person").click();
  await expect(card(page)).toContainText(`2 of ${total}`);
  await noSuggestions(hub);
  await expect(card(page)).toHaveCount(0);
  await expect(samePerson(page)).toHaveCount(0);

  await noor(hub);
  await expect(card(page)).toContainText("1 of 1");
  await expect(card(page)).toContainText("Noor Haddad");
  await expect(card(page)).toContainText("+33 6 55 50 64 20");
  const box = async (part: Locator) => {
    const b = await part.boundingBox();
    if (!b) throw new Error("it is not on the screen");
    return b;
  };
  const icon = await box(card(page).locator("[data-network]").first());
  const question = await box(card(page).getByText("Is this the same person?"));
  const person = await box(card(page).getByText("Noor Haddad"));
  expect(person.x - icon.x - icon.width).toBe(6);
  expect(Math.round(Math.min(icon.y, person.y) - question.y - question.height)).toBe(4);
  // A search needs the place of the question.
  await page.getByLabel("Find a chat").fill("noor");
  await expect(samePerson(page)).toHaveCount(0);
  await page.getByLabel("Find a chat").fill("");
  await samePerson(page).click();

  await inCard(page, "Merge").click();
  await expect(page.getByRole("status")).toContainText("Merged into one chat with Noor.");
  await expect(chat(page, "\\+33 6 55 50 64 20")).toHaveCount(0);
  await expect(chat(page, "Noor Haddad, .* and ")).toHaveCount(1);
  await button(page, "Undo the merge").click();
  await expect(chat(page, "\\+33 6 55 50 64 20")).toHaveCount(1);
  await expect(card(page)).toBeVisible();
  await inCard(page, "Not the same person").click();
  await expect(card(page)).toHaveCount(0);
  await expect(chat(page, "\\+33 6 55 50 64 20")).toHaveCount(1);
});

test("the merge sheet shows the chat before the merge", async ({ page, hub }) => {
  await noSuggestions(hub);
  await noor(hub);
  await samePerson(page).click();
  await inCard(page, "Preview").click();
  const sheet = page.getByRole("dialog", { name: "Merge with Noor Haddad" });
  const after = page.getByRole("log", { name: "The chat after the merge" });
  await expect(sheet).toContainText("Probably Noor too");
  await expect(sheet).toContainText("Same family name");
  await expect(after).toContainText("This is my new number.");
  await expect(after).toContainText("if we take the legs off");
  await expect(sheet).toContainText("Replies go to @noorh");
  await expect(sheet).toContainText("Shown in Tutti as Noor Haddad");
  await expect(sheet).toContainText("Noor is not told.");
  await expect(button(page, "Merge 2 chats")).toBeEnabled();
  // Nothing changed before the last button.
  expect((await hub.call("ListMerges")).merges).toBeUndefined();

  const search = page.getByLabel("Search a name, number or address");
  await search.fill("6 00 00 00 03");
  await expect(box(page, "Merge Bob Chen, SMS")).toBeVisible();
  await expect(box(page, "Merge Carol Diaz, Slack")).toHaveCount(0);
  await search.fill("nobody at all");
  await expect(box(page, "Merge Bob Chen, SMS")).toHaveCount(0);
  await search.fill("");
  const mail = box(page, "Merge noor.h@haddad.example, Email");
  await mail.click();
  await expect(button(page, "Merge 3 chats")).toBeVisible();
  await mail.click();
  await mail.click();
  await button(page, "Merge 3 chats").click();
  await expect(sheet).toHaveCount(0);
  const { merges } = await hub.call("ListMerges");
  expect(merges).toHaveLength(2);
  await button(page, "Undo the merge").click();
  await expect.poll(async () => (await hub.call("ListMerges")).merges?.length ?? 0).toBe(0);
  expect(await hub.sent()).toEqual([]);
});

test("a chat merges from its options, and one network gets its own chat again", async ({ page, hub }) => {
  await noSuggestions(hub);
  await chat(page, "Bob Chen").click();
  await button(page, "Chat options").click();
  await expect(button(page, "Split this chat")).toHaveCount(0);
  await hub.call("ImportContacts", {
    source: "CONTACT_SOURCE_PHONE",
    contacts: [{ name: "Bob Chen", phones: ["+33600000003"] }],
  });
  await button(page, "Merge with another chat").click();
  await expect(page.getByText("Also in your contacts")).toBeVisible();
  await expect(button(page, "Select a chat to merge")).toBeDisabled();
  await page.getByLabel("Search a name, number or address").fill("carol");
  await box(page, "Merge Carol Diaz, Slack").click();
  await expect(dialog(page)).toContainText("Replies go to Carol Diaz");
  await button(page, "Merge 2 chats").click();
  await expect(messages(page)).toContainText("I pushed the new mockups.");

  await button(page, "Chat options").click();
  await button(page, "Split this chat").click();
  await expect(page.getByText("One person, two addresses.")).toBeVisible();
  // The network of the next message has the label, and no button.
  await expect(page.getByText("Replies go here")).toHaveCount(1);
  await expect(button(page, "Split Slack, U0CAROL")).toHaveCount(0);
  await button(page, "Split SMS, +33 6 00 00 00 03").click();
  // The keyboard stays on the button, which now has the way back.
  await expect(button(page, "Join again SMS, +33 6 00 00 00 03")).toBeFocused();
  // The page is about Bob, so the address of Carol leaves. The row that the user pressed has the way back.
  const row = page.getByText("SMS", { exact: true }).last().locator("../..");
  await expect(row).toContainText("Its own chat now");
  await expect(page.getByText("One person, two addresses.")).toBeVisible();
  await expect(page.getByRole("status")).toHaveCount(0);
  // Each of the two old chats is there again.
  await expect(chat(page, "Carol Diaz")).toHaveCount(1);
  await expect(chat(page, "Bob Chen")).toHaveCount(1);
  await expect(button(page, "Join again SMS, +33 6 00 00 00 03")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(row).not.toContainText("Its own chat now");
  await expect(row.getByRole("button", { name: /^Split / })).toBeFocused();
  await expect(button(page, "Join again SMS, +33 6 00 00 00 03")).toHaveCount(0);
  await expect(chat(page, "Carol Diaz")).toHaveCount(0);
});

const addTo = async (page: Page, ...names: string[]) => {
  await button(page, "Add a person").click();
  for (const name of names) await box(page, `Member ${name}`).click();
};

test("a new team shows no code of a person without a name on Slack", async ({ page, hub }) => {
  // Slack refuses the profile of a person of a different company, so its code takes the place of the name.
  await hub.call("Receive", { network: "slack", fromAddress: "U0NEW", fromName: "U0NEW", body: "Hello" });
  await button(page, "New").click();
  await button(page, "New team").click();
  await addTo(page, "U0NEW, Slack");
  await button(page, "Done").click();
  await expect(button(page, "Network for U0NEW: Slack")).toBeVisible();
  await expect(page.getByText("@U0NEW")).toHaveCount(0);
  await expect(page.getByText("in Northlight")).toHaveCount(0);
});

test("the preview of a team has the handles of Slack, and the spaces of the mockup", async ({
  page,
  hub,
}) => {
  const receive = (network: string, fromAddress: string, fromName: string) =>
    hub.call("Receive", { network, fromAddress, fromName, body: "Hello" });
  await receive("slack", "@theo", "Theo Okafor");
  await receive("slack", "@noor", "Noor Haddad");
  await receive("teams", "jonas@halden.example", "Jonas Weber");
  await button(page, "New").click();
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Studio move");
  await addTo(page, "Noor Haddad, Slack", "Theo Okafor, Slack", "Jonas Weber, Teams");
  await button(page, "Done").click();
  await expect(page.getByText("@theo in Northlight")).toBeVisible();
  await expect(page.getByText("@noor in Northlight")).toBeVisible();
  const top = async (text: string) =>
    (await page.getByText(text, { exact: true }).last().boundingBox())?.y ?? Number.NaN;
  await expect(page.getByText("Jonas", { exact: true })).toBeVisible();
  expect((await top("Jonas")) - (await top("Theo"))).toBeCloseTo(86.6, 0);
  expect((await button(page, "Add a person").boundingBox())?.width).toBeAbout(154.1);
});

test("a new team has a preview, and each person has a network", async ({ page, hub }) => {
  await button(page, "New").click();
  await button(page, "New team").click();
  await expect(button(page, "Create team")).toBeDisabled();
  await page.getByLabel("Team name").fill("Studio move");
  await addTo(page, "Bob Chen, SMS", "Carol Diaz, Slack", "Alice Martin, WhatsApp", "Dan Okafor, Telegram");
  // The circle of the initials keeps its color on a selected row.
  await expect(box(page, "Member Bob Chen, SMS").getByText("BC").locator("..")).toHaveCSS(
    "background-color",
    "rgb(228, 228, 224)",
  );
  await page.getByLabel("Find a person").fill("zzz");
  await expect(dialog(page)).toContainText("No person matches this search.");
  await page.getByLabel("Find a person").fill("dan");
  await box(page, "Member Dan Okafor, Telegram").click(); // The user changes the choice.
  await button(page, "Done").click();
  await expect(page.getByText("Addresses stay private.")).toBeVisible();
  await expect(page.getByText("Bob, Carol, Alice")).toBeVisible();
  await expect(page.getByText("Who can carry boxes on Friday?")).toBeVisible();
  await expect(page.getByText("+33 6 00 00 00 03")).toBeVisible();
  // A person on Slack is in a workspace. Without a handle, the name takes its place.
  await expect(page.getByText("@Carol Diaz in Northlight")).toBeVisible();
  await expect(button(page, "Network for Bob Chen: SMS")).toBeVisible();
  // The button of the network fills its row, and the line between two rows is outside of it.
  const top = async (name: string) =>
    (await button(page, `Network for ${name}`).boundingBox())?.y ?? Number.NaN;
  expect((await top("Carol Diaz: Slack")) - (await top("Bob Chen: SMS"))).toBe(61);
  await button(page, "Create team").click();
  await expect(dialog(page)).toContainText("Messages from Slack leave the company");
  await expect(dialog(page)).toContainText("start your message with #studiomove");
  expect(await hub.sent()).toEqual([]);
  await button(page, "Send these messages and start").click();
  await expect(page.getByRole("heading", { name: "Studio move" })).toBeVisible();
  await expect.poll(async () => (await hub.sent()).length).toBe(3);

  // A new member: the network is a choice, and the others see who joined.
  await button(page, "Chat options").click();
  await button(page, "Team and members").click();
  await expect(page.getByText("Tutti copies the messages between their networks.")).toBeVisible();
  await button(page, "Add a person").click();
  await button(page, "Member Dan Okafor, Telegram").click();
  await expect(dialog(page)).toContainText('added Dan Okafor (Telegram) to the team "Studio move"');
  expect(await hub.sent()).toHaveLength(3);
  await button(page, "Send these messages and add").click();
  await expect(button(page, "Remove Dan Okafor")).toBeVisible();
  await expect.poll(async () => (await hub.sent()).length).toBe(7);
  await button(page, "Remove Dan Okafor").click();
  await dialog(page).getByRole("button", { name: "Remove", exact: true }).click();
  await expect(button(page, "Remove Dan Okafor")).toHaveCount(0);
  expect(await hub.sent()).toHaveLength(7);

  await button(page, "Stop this team").click();
  await expect(dialog(page)).toContainText("stopped the team");
  await button(page, "Send these messages and stop").click();
  await expect(page.getByText("You are not in this team now.")).toBeVisible();
  await expect.poll(async () => (await hub.sent()).length).toBe(10);
  await button(page, "Back").click();
  await expect(messages(page)).toBeVisible();
  await expect(page.getByLabel("Message", { exact: true })).toHaveCount(0);
});

test("a person with many networks joins a team on the network of the user", async ({ page, hub }) => {
  const people = (await hub.call("ListChats")).chats;
  const id = (title: string, network: string) =>
    people.find((c: Json) => c.title === title && c.networks[0] === network).personId;
  await hub.call("MergePersons", {
    keepPersonId: id("Sam Rivera", "sms"),
    mergePersonId: id("Sam Rivera", "whatsapp"),
  });
  await button(page, "New").click();
  await button(page, "New team").click();
  await page.getByLabel("Team name").fill("Trip");
  await addTo(page, "Sam Rivera, WhatsApp, SMS", "Alice Martin, WhatsApp");
  await button(page, "Done").click();
  await expect(page.getByText("Tutti creates a group on WhatsApp.")).toBeVisible();
  await button(page, "Network for Sam Rivera: WhatsApp").click();
  await button(page, "SMS").click();
  await expect(button(page, "Network for Sam Rivera: SMS")).toBeVisible();
  await expect(page.getByText("Tutti passes them on.")).toBeVisible();
  expect(await hub.sent()).toEqual([]);
});

test("a new team shows the address that gets the first message", async ({ page, hub }) => {
  const from = async (fromAddress: string, body: string) => {
    await hub.call("Receive", { network: "sms", fromAddress, fromName: "Zoe Park", body });
    let id = "";
    await expect
      .poll(async () => {
        id = (await hub.call("ListChats")).chats.find((c: Json) => c.lastBody === body)?.personId ?? "";
        return id;
      })
      .not.toBe("");
    return id;
  };
  const keepPersonId = await from("+33600000103", "from my old number");
  await hub.call("MergePersons", {
    keepPersonId,
    mergePersonId: await from("+33600000199", "from my new one"),
  });
  await expect(page.getByRole("button", { name: "Zoe Park, SMS, 2 unread" })).toBeVisible();
  await button(page, "New").click();
  await button(page, "New team").click();
  await addTo(page, "Zoe Park, SMS", "Alice Martin, WhatsApp");
  await button(page, "Done").click();
  // Before the hub selects the address, the page names none.
  await expect(button(page, "Network for Zoe Park: SMS")).toBeVisible();
  await expect(page.getByText("+33 6 00 00 01 03")).toHaveCount(0);
  await page.getByLabel("Team name").fill("Trip");
  await expect(page.getByText("+33 6 00 00 01 99")).toBeVisible();
  await expect(page.getByText("+33 6 00 00 01 03")).toHaveCount(0);
});

test("the group of a network changes its name and its members", async ({ page, hub }) => {
  await hub.call("CreateGroup", {
    network: "slack",
    title: "Design",
    members: [{ address: "U0CAROL", name: "Carol Diaz" }],
  });
  await hub.call("Receive", {
    network: "slack",
    groupId: (
      await hub.call("CreateGroup", {
        network: "slack",
        title: "Office",
        members: [
          { address: "U0CAROL", name: "Carol Diaz" },
          { address: "U0ERIN", name: "Erin" },
        ],
      })
    ).groupId,
    fromAddress: "U0CAROL",
    fromName: "Carol Diaz",
    body: "Lunch?",
  });
  await chat(page, "Office").click();
  await expect(messages(page)).toContainText("Lunch?");
  // The title of the chat opens the members, and a member opens their own chat.
  await page.getByRole("link", { name: "Office" }).click();
  await expect(page.getByText("A Slack group, 2 people and you")).toBeVisible();
  await button(page, "Open the chat with Carol Diaz").click();
  await expect(page.getByRole("heading", { name: "Carol Diaz", exact: true })).toBeVisible();
  await chat(page, "Office").click();
  await expect(messages(page)).toContainText("Lunch?");
  await page.keyboard.press("ControlOrMeta+i");
  await expect(page.getByRole("heading", { name: "About this chat" }).first()).toBeVisible();
  await page.getByLabel("Team name").fill("Kitchen");
  await button(page, "Save the name").click();
  await expect(chat(page, "Kitchen")).toBeVisible();
  // Only the people of the same network can join.
  await button(page, "Add a person").click();
  await expect(button(page, "Member Bob Chen, SMS")).toHaveCount(0);
  await button(page, "Member Alice Martin, Slack").click();
  await expect(button(page, "Remove Alice Martin")).toBeVisible();
  await button(page, "Remove Erin").click();
  await dialog(page).getByRole("button", { name: "Remove", exact: true }).click();
  await expect(button(page, "Remove Erin")).toHaveCount(0);

  await hub.call("SetBehavior", { network: "slack", sendError: "you are not an administrator" });
  await button(page, "Remove Alice Martin").click();
  await expect(dialog(page)).toContainText("You remove Alice Martin from Kitchen on Slack.");
  await dialog(page).getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.getByRole("alert")).toHaveCount(0);
  await button(page, "Remove Alice Martin").click();
  await dialog(page).getByRole("button", { name: "Remove", exact: true }).click();
  await expect(page.getByRole("alert")).toContainText("Slack: you are not an administrator");
  await hub.call("SetBehavior", { network: "slack" });
  await button(page, "Leave the group").click();
  await button(page, "Cancel").click();
  await button(page, "Leave the group").click();
  await button(page, "Leave").click();
  await expect(page.getByText("You are not in this team now.")).toBeVisible();
  await expect(page.getByText(/^A Slack group, \d (person|people)$/)).toBeVisible();
  await button(page, "Back").click();
  await expect(messages(page)).toContainText("Lunch?");
  await expect(page.getByLabel("Message", { exact: true })).toHaveCount(0);
  expect(await hub.sent()).toEqual([]);
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("the merge sheet has one column", async ({ page, hub }) => {
    await noSuggestions(hub);
    await noor(hub);
    await samePerson(page).click();
    await inCard(page, "Preview").click();
    await expect(page.getByText("Replies go to @noorh")).toBeVisible();
    await expect(page.getByRole("log", { name: "The chat after the merge" })).toHaveCount(0);
    await button(page, "Merge 2 chats").click();
    await expect(page.getByRole("status")).toContainText("Merged into one chat with Noor.");
  });
});

test("the merge of two chats offers few others, and tells that a contact comes along", async ({
  page,
  hub,
}) => {
  await noSuggestions(hub);
  await hub.call("ImportContacts", {
    source: "CONTACT_SOURCE_PHONE",
    contacts: [{ name: "Bob Chen", phones: ["+33600000003"] }],
  });
  const others = dialog(page).getByRole("checkbox", { name: /^Merge .*, / });
  await chat(page, "Bob Chen").click();
  const merge = async () => {
    await button(page, "Chat options").click();
    await button(page, "Merge with another chat").click();
  };
  await merge();
  await expect(others).toHaveCount(2);
  await expect(dialog(page)).toContainText("Same phone number");
  await button(page, "Close").click();
  await page.setViewportSize({ width: 390, height: 844 });
  await merge();
  await expect(others).toHaveCount(0);
  await page.getByLabel("Search a name, number or address").fill("carol");
  await expect(others).toHaveCount(1);
});

test("the replies go to the first network of the page of a person", async ({ page, hub }) => {
  await openMerged(page, "Sam Rivera");
  const rows = page.getByRole("button", { name: /^Split / }).or(page.getByText("Replies go here"));
  for (const network of ["whatsapp", "sms"]) {
    const { chats } = await hub.call("ListChats");
    const { personId, options } = chats.find((c: Json) => c.title === "Sam Rivera");
    await hub.call("SetChatOptions", { personId, options: { ...options, replyBy: network } });
    await page.keyboard.press("ControlOrMeta+i");
    await expect(rows).toHaveCount(2);
    await expect(rows.first()).toHaveText("Replies go here");
    await button(page, "Back").click();
  }
});
