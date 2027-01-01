import { useState } from "react";
import { View } from "react-native";
import { addToDevice, type SavedContact } from "./addressBook";
import { api, useAction, useLive } from "./api";
import { ContactPhoto, PhotoButton } from "./ContactPhoto";
import { region } from "./device";
import { isHiddenChat } from "./drafts";
import { ChangeKind, type Contact, type Person } from "./gen/tutti/v1/tutti_pb";
import { Close, Plus } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Header,
  IconButton,
  Input,
  Net,
  Notice,
  Page,
  Row,
  Section,
  T,
} from "./kit";
import { spaced } from "./phone";
import { type Face, usePhotoIdOf } from "./photos";
import { usePrefs } from "./prefs";
import { deviceBook, isOldApp } from "./shell";
import { networksOf } from "./targets";
import { offerUndo } from "./undo";

export const contactName = (c: Contact) => `${c.firstName} ${c.lastName}`.trim();
export const addressesOf = (c: Contact) => [...c.phones, ...c.emails];

/** The photo of a contact. With a chat, it is the one that the user selected for the person. */
export function faceOf(c: Contact, initialsOnly: boolean): { of?: Face; photo?: string } {
  const value = c.personIds[0];
  if (value) return { of: { case: "personId", value } };
  return { photo: initialsOnly ? "" : c.photoId };
}

/** An address of the form, and the one that it was at the start. */
type Line = { from: string; value: string };
const lineOf = (from: string): Line => ({ from, value: spaced(from) });
const isMail = (address: string) => address.includes("@");
/** A line without a change keeps its address as it was. */
const addressOf = ({ from, value }: Line) => (value === spaced(from) ? from : value.trim());

const uniqueTexts = (all: string[]) => [...new Set(all.filter(Boolean))];

/** What the form starts with: the contact, or what Tutti knows about the person. */
function startOf(contact?: Contact, person?: Person, text = "") {
  if (contact) return { first: contact.firstName, last: contact.lastName, addresses: addressesOf(contact) };
  if (person) {
    const addresses = uniqueTexts(person.identities.flatMap((i) => [i.phone, i.email]));
    // A person without a name has the address in its place.
    const known = /^\+\d/.test(person.name) || person.identities.some((i) => i.address === person.name);
    const [first = "", ...last] = known ? [] : person.name.split(" ");
    return { first, last: last.join(" "), addresses };
  }
  const isAddress = /^\+?[\d\s().-]+$|@/.test(text);
  const [first = "", ...last] = isAddress ? [] : text.trim().split(" ");
  return { first, last: last.join(" "), addresses: [], added: isAddress ? text.trim() : "" };
}

/** Tells why a new contact does not go to the address book of this device. */
function reasonToStay(person: Person | undefined, hasAddress: boolean): string | undefined {
  const device = deviceBook();
  if (device ? !device.add : isOldApp())
    return "This version of the app cannot add the contact to your device. Install the new one.";
  if (!device) return "The contact stays in Tutti, because a browser cannot add it to your address book.";
  if (person && isHiddenChat(person.id)) return "The chat is hidden, so the contact stays in Tutti.";
  if (person && !hasAddress)
    return "Without a phone number and an email address, the contact stays in Tutti.";
  return undefined;
}

/** The contact is in Tutti only, because the device did not take it. */
function OnlyInTutti(props: {
  contact: Contact;
  error: string;
  busy: boolean;
  onRetry: () => void;
  onDone: () => void;
}) {
  return (
    <View style={{ flex: 1 }}>
      <Header title="New contact" onBack={props.onDone} />
      <Page max={560}>
        <Column gap={20}>
          <Notice
            state="danger"
            title={`${contactName(props.contact)} is in Tutti, but not on your ${deviceBook()?.on}`}
            text={props.error}
          />
          <Row>
            <Button kind="solid" label="Continue" onPress={props.onDone} />
            <Button label="Try again" disabled={props.busy} onPress={props.onRetry} />
          </Row>
        </Column>
      </Page>
    </View>
  );
}

/** Makes a contact, or changes the one of a person. It sends nothing. */
export function ContactPage(props: {
  contact?: Contact;
  person?: Person;
  /** A name, a number, or an email address that the user wrote before. */
  text?: string;
  onBack: () => void;
  onSaved: (contact?: Contact) => void;
}) {
  const { person } = props;
  // A save without an answer can bring the new contact, and the form still makes it.
  const [contact] = useState(props.contact);
  const { initialsOnly } = usePrefs();
  const [photo, setPhoto] = useState(false);
  const [start] = useState(() => startOf(contact, person, props.text));
  const [first, setFirst] = useState(start.first);
  const [last, setLast] = useState(start.last);
  const [addresses, setAddresses] = useState(() => start.addresses.map(lineOf));
  const [added, setAdded] = useState(start.addresses.length > 0 || person ? [] : [start.added ?? ""]);
  const [note, setNote] = useState(contact?.note ?? "");
  const { run, error, busy } = useAction();
  // Saving again after a lost answer makes no second contact.
  const [key] = useState(() => crypto.getRandomValues(new Uint8Array(16)));
  const [notOnDevice, setNotOnDevice] = useState<SavedContact>();
  const photoIdOf = usePhotoIdOf();
  const { data: nets } = useLive("networks", [ChangeKind.ACCOUNT], (hub) => hub.listNetworks({}));
  const all = uniqueTexts([...addresses.map(addressOf), ...added.map((a) => a.trim())]);
  const stays = reasonToStay(person, all.length > 0);
  const add = async (saved: SavedContact) => {
    const { of, photo } = faceOf(saved.contact, initialsOnly);
    try {
      await addToDevice(saved, photo ?? photoIdOf(of));
    } catch (e) {
      setNotOnDevice(saved);
      throw e;
    }
    props.onSaved(saved.contact);
  };
  const save = () =>
    void run(async () => {
      const { contact: saved, hidden } = await api.saveContact({
        contact: {
          id: contact?.id,
          firstName: first,
          lastName: last,
          phones: all.filter((a) => !isMail(a)),
          emails: all.filter(isMail),
          note,
        },
        personId: person?.id,
        region: region(),
        key: contact ? undefined : key,
      });
      if (contact || stays || !saved) props.onSaved(saved);
      else await add({ contact: saved, hidden });
    });
  const remove = async (old: Contact) => {
    await api.deleteContact({ contactId: old.id });
    offerUndo({
      text: `${contactName(old)} is not a contact any more`,
      always: true,
      run: () => api.saveContact({ contact: { ...old, id: "" }, personId: old.personIds[0] }),
    });
    props.onSaved();
  };
  const shown = `${first} ${last}`.trim() || "?";
  const networksAt = (address: string) =>
    networksOf(nets?.networks ?? [], person).filter((n) =>
      person?.identities.some((i) => i.network === n.id && (i.phone === address || i.email === address)),
    );
  // All the addresses start at the same place, after the longest line of icons.
  const icons = Math.max(...addresses.map((a) => networksAt(a.from).length), 0);
  if (notOnDevice)
    return (
      <OnlyInTutti
        contact={notOnDevice.contact}
        error={error}
        busy={busy}
        onRetry={() => void run(() => add(notOnDevice))}
        onDone={() => props.onSaved(notOnDevice.contact)}
      />
    );
  return (
    <View style={{ flex: 1 }}>
      <Header title={contact || person ? "Edit contact" : "New contact"} closes onBack={props.onBack}>
        <Button
          space="roomy"
          kind="solid"
          label="Save"
          disabled={busy || !(first + last).trim()}
          onPress={save}
        />
      </Header>
      <Page max={560}>
        <Column gap={20}>
          {person ? (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 18 }}>
              <PhotoButton name={shown} personId={person.id} onPress={() => setPhoto(true)} />
              <Button space="roomy" label="Change photo" onPress={() => setPhoto(true)} />
              {photo && <ContactPhoto person={person} onClose={() => setPhoto(false)} />}
            </View>
          ) : (
            <Avatar name={shown} {...(contact && faceOf(contact, initialsOnly))} size={84} />
          )}
          <Row wrap={false} gap={10}>
            <Field label="First name" autoComplete="off" value={first} onChangeText={setFirst} />
            <Field label="Last name" autoComplete="off" value={last} onChangeText={setLast} />
          </Row>
          <Section title="Numbers and addresses">
            {addresses.length > 0 && (
              <Card>
                <View>
                  {addresses.map((a) => (
                    <View
                      key={a.from}
                      style={{
                        flexDirection: "row",
                        alignItems: "center",
                        gap: 10,
                        minHeight: 60,
                        paddingVertical: 4,
                        paddingLeft: 16,
                        paddingRight: 6,
                      }}
                    >
                      {icons > 0 && (
                        <View style={{ width: Math.max(icons, 2) * 27 - 6, flexDirection: "row", gap: 6 }}>
                          {networksAt(a.from).map((n) => (
                            <Net key={n.id} network={n.id} />
                          ))}
                        </View>
                      )}
                      <Input
                        label={isMail(a.from) ? "Email address" : "Phone number"}
                        weight="medium"
                        autoComplete="off"
                        autoCapitalize="none"
                        value={a.value}
                        onChangeText={(value) =>
                          setAddresses(addresses.map((x) => (x === a ? { ...a, value } : x)))
                        }
                        style={{ flex: 1, minWidth: 0, height: 44 }}
                      />
                      <IconButton
                        label={`Remove ${spaced(a.from)}`}
                        icon={Close}
                        onPress={() => setAddresses(addresses.filter((x) => x !== a))}
                      />
                    </View>
                  ))}
                </View>
              </Card>
            )}
            {added.map((a, i) => (
              <Field
                key={i}
                label={`Phone number or email address ${i + 1}`}
                hideLabel
                placeholder="+33 6 12 34 56 78 or name@example.com"
                autoComplete="off"
                autoCapitalize="none"
                value={a}
                onChangeText={(to) => setAdded(added.map((x, at) => (at === i ? to : x)))}
              />
            ))}
            <Row>
              <Button
                space="roomy"
                icon={Plus}
                label="Add an address"
                onPress={() => setAdded([...added, ""])}
              />
            </Row>
          </Section>
          <Field label="Note, only for you" placeholder="Add a note" value={note} onChangeText={setNote} />
          <T size={14} muted>
            {contact
              ? "Changes stay in Tutti. The contacts on your devices stay the same."
              : (stays ??
                `Tutti also adds this contact to your ${deviceBook()?.on}. The note stays in Tutti.`)}
            {person && !contact && " If you remove an address here, its messages stay in the chat."}
          </T>
          <ErrorText text={error} />
          {contact?.madeHere && (
            // The text is in line with the form, and not the edge of the button.
            <View style={{ flexDirection: "row", marginLeft: -16 }}>
              <Button
                space="roomy"
                kind="quiet"
                danger
                label="Delete in Tutti"
                disabled={busy}
                onPress={() => void run(() => remove(contact))}
              />
            </View>
          )}
        </Column>
      </Page>
    </View>
  );
}
