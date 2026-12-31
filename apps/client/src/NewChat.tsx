import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { addressesOf, contactName, faceOf } from "./ContactPage";
import { region } from "./device";
import { ChangeKind, type Contact, type Network } from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  Page,
  Row,
  Section,
  T,
} from "./kit";
import { spaced } from "./phone";
import { usePrefs } from "./prefs";
import { accountName, offered, targetId } from "./targets";

/** The text can be a phone number, with or without its country code. */
export const isNumber = (text: string) => /^[+(\d][\d\s().-]{5,}$/.test(text.trim());

const looksLikeNumber = (text: string) => /^[+(\d][\d\s().-]*$/.test(text.trim());
const isEmail = (text: string) => /^\S+@\S+$/.test(text.trim());

/** At most this many contacts show at a time. The user writes more of the name. */
const maxShown = 50;

/** The contacts with this text in the name or in an address. */
function search(contacts: Contact[], text: string): Contact[] {
  const words = text.trim().toLowerCase();
  const digits = looksLikeNumber(text) ? text.replace(/\D/g, "").replace(/^0+/, "") : "";
  return contacts.filter(
    (c) =>
      contactName(c).toLowerCase().includes(words) ||
      c.emails.some((e) => e.includes(words)) ||
      (digits !== "" && c.phones.some((p) => p.includes(digits))),
  );
}

/** The accounts that can write to an address. Nothing leaves before the first message. */
function WriteWith(props: {
  title: string;
  address: string;
  networks: Network[];
  onOpen: (personId: string, target: string) => void;
}) {
  const { address } = props;
  const { run, error, busy } = useAction();
  const mail = isEmail(address);
  const rows = offered(props.networks.filter((n) => (mail ? n.id === "email" : n.canFindNumbers))).flatMap(
    (n) => n.accounts.map((a) => ({ network: n, accountId: a.id, from: accountName(n, a.id) })),
  );
  const start = (network: Network, accountId: string) =>
    void run(async () => {
      const to = mail ? { email: address } : { phone: address, region: region() };
      const r = await api.startChat({ ...to, network: network.id, accountId });
      props.onOpen(r.personId, targetId(network, r.accountId));
    });
  if (rows.length === 0) {
    return (
      <T muted>
        {mail
          ? `To write to ${address}, connect an email account in the settings.`
          : "No connected network finds a person by the phone number. Connect WhatsApp, Signal, SMS, or Telegram in the settings."}
      </T>
    );
  }
  return (
    <Section
      title={props.title}
      note={busy ? "Tutti looks for this address." : "This opens the chat. It sends nothing."}
    >
      <Card>
        {rows.map(({ network: n, accountId, from }) => (
          <ListRow
            key={accountId}
            left={<Net network={n.id} />}
            title={n.label}
            subtitle={from && `From ${from}`}
            hint={`Write with ${n.label}${from && `, from ${from}`}`}
            opens
            onPress={() => !busy && start(n, accountId)}
          />
        ))}
      </Card>
      <ErrorText text={error} />
    </Section>
  );
}

/** Starts a chat with a contact, a phone number, or an email address. */
export function NewChatPage(props: {
  networks: Network[];
  number: string;
  /** The contact that the user just saved. */
  contactId?: string;
  onBack: () => void;
  onOpen: (personId: string, target: string) => void;
  onContact: (contact?: Contact, text?: string) => void;
  onImport: () => void;
}) {
  const { initialsOnly } = usePrefs();
  const [text, setText] = useState(props.number);
  const [chosen, setChosen] = useState(props.contactId);
  const { data, error } = useLive("contact-list", [ChangeKind.DIRECTORY], (hub) => hub.listContacts({}));
  const all = data?.contacts ?? [];
  const contact = all.find((c) => c.id === chosen);
  const found = contact ? [] : search(all, text);
  const write = !contact && (looksLikeNumber(text) || isEmail(text));
  return (
    <View style={{ flex: 1 }}>
      <Header title="New chat" onBack={props.onBack} />
      <Page max={640}>
        <Column>
          <Field
            label="Name, phone number, or email address"
            placeholder="Ana, +33 6 12 34 56 78, or ana@example.com"
            autoComplete="off"
            autoCapitalize="none"
            autoFocus
            value={contact ? contactName(contact) : text}
            onChangeText={(to) => {
              setChosen(undefined);
              setText(to);
            }}
          />
          {write && (
            <WriteWith
              key={isEmail(text) ? "email" : "phone"}
              title="Write with"
              address={text}
              networks={props.networks}
              onOpen={props.onOpen}
            />
          )}
          {contact &&
            addressesOf(contact).map((a) => (
              <WriteWith
                key={a}
                title={`Write to ${spaced(a)}`}
                address={a}
                networks={props.networks}
                onOpen={props.onOpen}
              />
            ))}
          <Row>
            {contact ? (
              <Button label="Edit contact" onPress={() => props.onContact(contact)} />
            ) : (
              <Button icon={Plus} label="New contact" onPress={() => props.onContact(undefined, text)} />
            )}
            {data && all.length === 0 && (
              <Button kind="quiet" label="Import your contacts" onPress={props.onImport} />
            )}
          </Row>
          {found.length > 0 && (
            <Section
              title="Contacts"
              note={
                found.length > maxShown
                  ? `The first ${maxShown} of ${found.length}. Write a name.`
                  : undefined
              }
            >
              <Card>
                {found.slice(0, maxShown).map((c) => (
                  <ListRow
                    key={c.id}
                    left={<Avatar name={contactName(c) || "?"} {...faceOf(c, initialsOnly)} size={40} />}
                    title={contactName(c) || (addressesOf(c)[0] ?? "")}
                    subtitle={addressesOf(c).map(spaced).join(", ")}
                    hint={`Contact ${contactName(c) || addressesOf(c)[0]}`}
                    opens
                    onPress={() => setChosen(c.id)}
                  />
                ))}
              </Card>
            </Section>
          )}
          {data && all.length > 0 && found.length === 0 && !contact && !write && (
            <T muted>No contact has this name.</T>
          )}
          <ErrorText text={error} />
        </Column>
      </Page>
    </View>
  );
}
