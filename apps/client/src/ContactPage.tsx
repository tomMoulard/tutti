import { useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { ContactPhoto, PhotoButton } from "./ContactPhoto";
import { region } from "./device";
import type { Contact, Person } from "./gen/tutti/v1/tutti_pb";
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
  Net,
  Page,
  Row,
  Section,
  T,
} from "./kit";
import type { Face } from "./photos";
import { usePrefs } from "./prefs";

export const contactName = (c: Contact) => `${c.firstName} ${c.lastName}`.trim();
export const addressesOf = (c: Contact) => [...c.phones, ...c.emails];

/** The photo of a contact. With a chat, it is the one that the user selected for the person. */
export function faceOf(c: Contact, initialsOnly: boolean): { of?: Face; photo?: string } {
  const value = c.personIds[0];
  if (value) return { of: { case: "personId", value } };
  return { photo: initialsOnly ? "" : c.photoId };
}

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

/** Makes a contact, or changes the one of a person. It sends nothing. */
export function ContactPage(props: {
  contact?: Contact;
  person?: Person;
  /** A name, a number, or an email address that the user wrote before. */
  text?: string;
  onBack: () => void;
  onSaved: (contact?: Contact) => void;
}) {
  const { contact, person } = props;
  const { initialsOnly } = usePrefs();
  const [photo, setPhoto] = useState(false);
  const [start] = useState(() => startOf(contact, person, props.text));
  const [first, setFirst] = useState(start.first);
  const [last, setLast] = useState(start.last);
  const [addresses, setAddresses] = useState(start.addresses);
  const [added, setAdded] = useState(start.addresses.length > 0 || person ? [] : [start.added ?? ""]);
  const [note, setNote] = useState(contact?.note ?? "");
  const { run, error, busy } = useAction();
  const save = () =>
    void run(async () => {
      const all = uniqueTexts([...addresses, ...added.map((a) => a.trim())]);
      const answer = await api.saveContact({
        contact: {
          id: contact?.id,
          firstName: first,
          lastName: last,
          phones: all.filter((a) => !a.includes("@")),
          emails: all.filter((a) => a.includes("@")),
          note,
        },
        personId: person?.id,
        region: region(),
      });
      props.onSaved(answer.contact);
    });
  const shown = `${first} ${last}`.trim() || "?";
  const networksOf = (address: string) =>
    uniqueTexts(
      (person?.identities ?? [])
        .filter((i) => i.phone === address || i.email === address)
        .map((i) => i.network),
    );
  // All the addresses start at the same place, after the longest line of icons.
  const icons = Math.max(...addresses.map((a) => networksOf(a).length), 0);
  return (
    <View style={{ flex: 1 }}>
      <Header title={contact || person ? "Edit contact" : "New contact"} closes onBack={props.onBack}>
        <Button kind="solid" label="Save" disabled={busy || !(first + last).trim()} onPress={save} />
      </Header>
      <Page max={560}>
        <Column gap={20}>
          {person ? (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 18 }}>
              <PhotoButton name={shown} personId={person.id} onPress={() => setPhoto(true)} />
              <Button label="Change photo" onPress={() => setPhoto(true)} />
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
                      key={a}
                      style={{
                        flexDirection: "row",
                        alignItems: "center",
                        gap: 10,
                        minHeight: 60,
                        paddingLeft: 16,
                        paddingRight: 6,
                      }}
                    >
                      {icons > 0 && (
                        <View style={{ width: Math.max(icons, 2) * 27 - 6, flexDirection: "row", gap: 6 }}>
                          {networksOf(a).map((n) => (
                            <Net key={n} network={n} />
                          ))}
                        </View>
                      )}
                      <T weight="medium" lines={1} style={{ flex: 1 }}>
                        {a}
                      </T>
                      <IconButton
                        label={`Remove ${a}`}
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
              <Button icon={Plus} label="Add an address" onPress={() => setAdded([...added, ""])} />
            </Row>
          </Section>
          <Field label="Note, only for you" placeholder="Add a note" value={note} onChangeText={setNote} />
          <T size={14} muted>
            Changes stay in Tutti. It never changes the contacts on your phone or on your computer. If you
            remove an address here, its messages stay in the chat.
          </T>
          <ErrorText text={error} />
          {contact?.madeHere && (
            // The text is in line with the form, and not the edge of the button.
            <View style={{ flexDirection: "row", marginLeft: -17 }}>
              <Button
                kind="quiet"
                danger
                label="Delete in Tutti"
                disabled={busy}
                onPress={() =>
                  void run(async () => {
                    await api.deleteContact({ contactId: contact.id });
                    props.onSaved();
                  })
                }
              />
            </View>
          )}
        </Column>
      </Page>
    </View>
  );
}
