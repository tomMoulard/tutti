import { useState } from "react";
import { View } from "react-native";
import { AboutPage, type Ways } from "./AboutChat";
import { api, useAction, useLive } from "./api";
import { ContactPage } from "./ContactPage";
import { ContactPhoto, PhotoButton } from "./ContactPhoto";
import {
  ChangeKind,
  type Chat,
  type GetPersonChatResponse,
  type Identity,
  type Message,
  type Network,
  type Person,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Pencil, Plus } from "./icons";
import { Button, Card, ErrorText, ListRow, Net, Row, Section, T } from "./kit";
import { TopicsOfPerson, TopicsSheet } from "./Topics";
import { placeName, withArticle } from "./targets";
import { useTheme } from "./theme";
import { lastSaid } from "./time";

const numbers = ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"];
const addressNote = (n: number) => (n === 1 ? "One address." : `One person, ${numbers[n] ?? n} addresses.`);

/** Tells which address gets the next message, also without the color. */
function NextMark() {
  const t = useTheme();
  return (
    <View style={{ paddingHorizontal: 8, paddingVertical: 3, borderRadius: 7, backgroundColor: t.signal }}>
      <T size={13} weight="medium" color={t.onSignal} lines={1}>
        Replies go here
      </T>
    </View>
  );
}

/** The page about the chat with one person: the addresses, the merges, and the topics. */
export function PersonPage(
  props: Ways & {
    data: GetPersonChatResponse;
    chat?: Chat;
    networks: Network[];
    topics: Topic[];
    /** Shows only the messages of a topic. */
    onTopic: (topicId: string) => void;
    onMerge: () => void;
    pinned: Message[];
  },
) {
  const { data, chat, networks, topics, onTopic, onMerge, ...ways } = props;
  const { person } = data;
  const { data: contacts } = useLive(`contact/${person?.id}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.listContacts({ personId: person?.id }),
  );
  const [edits, setEdits] = useState(false);
  const [sheet, setSheet] = useState<"photo" | "topics">();
  if (!person) return null;
  // The contact that the user made comes before the one of an address book. Two
  // persons can share a number, and the first person is the one of the contact.
  const contact =
    contacts?.contacts.find((c) => c.madeHere && c.personIds[0] === person.id) ??
    contacts?.contacts.find((c) => !c.madeHere);
  if (edits) {
    const close = () => setEdits(false);
    return <ContactPage contact={contact} person={person} onBack={close} onSaved={close} />;
  }
  const closeSheet = () => setSheet(undefined);
  return (
    <AboutPage
      {...ways}
      id={{ personId: person.id }}
      chat={chat}
      networks={networks}
      name={person.name}
      line={lineOf(person, chat, networks)}
      avatar={<PhotoButton plain name={person.name} personId={person.id} onPress={() => setSheet("photo")} />}
      buttons={
        contacts && (
          <Button
            kind="quiet"
            icon={contact ? Pencil : Plus}
            label={contact ? "Edit" : "Add to contacts"}
            hint={contact ? "Edit contact" : undefined}
            space="narrow"
            onPress={() => setEdits(true)}
          />
        )
      }
      topics={<TopicsOfPerson personId={person.id} onOpen={onTopic} onChange={() => setSheet("topics")} />}
    >
      {sheet === "photo" && <ContactPhoto person={person} onClose={closeSheet} />}
      {sheet === "topics" && (
        <TopicsSheet
          person={person}
          rules={data.topicRules}
          networks={networks}
          all={topics}
          onClose={closeSheet}
        />
      )}
      {contact?.note && (
        <Section title="Note" note="Only you see it.">
          <Card padded>
            <T>{contact.note}</T>
          </Card>
        </Section>
      )}
      <Addresses person={person} data={data} networks={networks} />
      <Row>
        <Button space="roomy" label="Merge a chat" onPress={onMerge} />
      </Row>
    </AboutPage>
  );
}

/** For example "Last message at 09:42". */
function lineOf(person: Person, chat: Chat | undefined, networks: Network[]): string {
  const [first] = person.identities;
  if (first && person.identities.every((i) => i.noReply)) {
    const label = networks.find((n) => n.id === first.network)?.label ?? first.network;
    return `${withArticle(label)} sender. You cannot reply`;
  }
  return chat?.lastAt ? `Last message ${lastSaid(chat.lastAt)}` : "No messages yet";
}

/** An address of this person, also after the user gave it its own chat. */
type Place = {
  identity: Identity;
  /** The person that has the address now, after a split. */
  apart?: string;
};

/** The addresses. A split and its way back move no row. */
function usePlaces(identities: Identity[], next: string) {
  const [cut, setCut] = useState<Record<string, { identity: Identity; split: string; personId: string }>>({});
  // The address that gets the next message is the first one.
  const nextFirst = identities.toSorted((a, b) => Number(b.id === next) - Number(a.id === next));
  const [kept, keep] = useState<string[]>();
  const order = kept ?? nextFirst.map((i) => i.id);
  const at = (i: Identity) => (order.includes(i.id) ? order.indexOf(i.id) : order.length);
  const gone = Object.values(cut).filter((c) => !identities.some((i) => i.id === c.identity.id));
  const places = [...identities, ...gone.map((c) => c.identity)]
    .toSorted((a, b) => at(a) - at(b))
    .map((identity): Place => ({ identity, apart: gone.find((c) => c.split === identity.id)?.personId }));
  const split = async (identity: Identity, from: string) => {
    // The hub decides who keeps this page, so each address can be the one that leaves.
    // The row that the user pressed tells it.
    const mark = (personId: string) => {
      const all = identities.map((i) => [i.id, { identity: i, split: identity.id, personId }]);
      setCut((now) => ({ ...now, ...Object.fromEntries(all) }));
    };
    keep(order);
    // The news of the split can arrive before its answer, and the row stays.
    mark("");
    const { personId } = await api.splitPerson({ personId: from, identityId: identity.id });
    mark(personId);
  };
  return { places, split };
}

function Addresses(props: { person: Person; data: GetPersonChatResponse; networks: Network[] }) {
  const { person, data } = props;
  const { run, error, busy } = useAction();
  const next = data.defaultIdentityId;
  const { places, split } = usePlaces(person.identities, next);
  return (
    <Section title="Networks" note={addressNote(places.length)}>
      <ErrorText text={error} />
      <Card strong>
        {places.map(({ identity: i, apart }) => {
          const label = props.networks.find((n) => n.id === i.network)?.label ?? i.network;
          const button = (word: string, change: () => Promise<unknown>) => (
            <Button
              kind="quiet"
              label={word}
              hint={`${word} ${label}, ${placeName(i)}`}
              space="tight"
              // A disabled button loses the focus, and the same button has the way back.
              onPress={() => {
                if (!busy) void run(change);
              }}
            />
          );
          return (
            <ListRow
              key={i.id}
              height={56}
              left={<Net network={i.network} />}
              title={label}
              subtitle={
                apart !== undefined ? "Its own chat now" : (i.blocked ? "Blocked. " : "") + placeName(i)
              }
              right={
                apart !== undefined ? (
                  button("Join again", () =>
                    api.mergePersons({ keepPersonId: person.id, mergePersonId: apart }),
                  )
                ) : i.id === next ? (
                  <NextMark />
                ) : (
                  person.identities.length > 1 &&
                  person.identities.includes(i) &&
                  button("Split", () => split(i, person.id))
                )
              }
            />
          );
        })}
      </Card>
    </Section>
  );
}
