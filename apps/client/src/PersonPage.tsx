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
  type Network,
  type Person,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Pencil, Plus, Tag } from "./icons";
import { Button, Card, ErrorText, Field, ListRow, Net, OptionRow, Row, Section, Select, T } from "./kit";
import { split } from "./Merge";
import { BlockButton } from "./Safety";
import { TopicsOfPerson } from "./Topics";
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

type OfPerson = { person: Person; data: GetPersonChatResponse; networks: Network[] };

/** The page about the chat with one person: the addresses, the merges, and the topics. */
export function PersonPage(
  props: Ways & {
    data: GetPersonChatResponse;
    chat?: Chat;
    networks: Network[];
    topics: Topic[];
    /** Shows only the messages of a topic. */
    onTopic: (topicId: string) => void;
    /** Shows only the messages of a network. */
    onNetwork: (network: string) => void;
    onMerge: () => void;
  },
) {
  const { data, chat, networks, topics, onTopic, onNetwork, onMerge, ...ways } = props;
  const { person } = data;
  const { data: contacts } = useLive(`contact/${person?.id}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.listContacts({ personId: person?.id }),
  );
  const [edits, setEdits] = useState(false);
  const [photo, setPhoto] = useState(false);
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
  const about = { person, data, networks };
  return (
    <AboutPage
      {...ways}
      id={{ personId: person.id }}
      chat={chat}
      networks={networks}
      name={person.name}
      line={lineOf(person, chat, networks)}
      avatar={<PhotoButton plain name={person.name} personId={person.id} onPress={() => setPhoto(true)} />}
      buttons={
        contacts && (
          <Button
            kind="quiet"
            icon={contact ? Pencil : Plus}
            label={contact ? "Edit" : "Add to contacts"}
            hint={contact ? "Edit contact" : undefined}
            onPress={() => setEdits(true)}
          />
        )
      }
      topics={
        <>
          <TopicsOfPerson personId={person.id} all={topics} onOpen={onTopic} />
          <TopicRules {...about} topics={topics} />
        </>
      }
    >
      {photo && <ContactPhoto person={person} onClose={() => setPhoto(false)} />}
      {contact?.note && (
        <Section title="Note" note="Only you see it.">
          <Card padded>
            <T>{contact.note}</T>
          </Card>
        </Section>
      )}
      <Addresses
        {...about}
        onNetwork={onNetwork}
        onMerge={onMerge}
        onAdd={contacts && (() => setEdits(true))}
      />
      <MergedChats personId={person.id} />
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

function Addresses(
  props: OfPerson & { onNetwork: (network: string) => void; onMerge: () => void; onAdd?: () => void },
) {
  const { person, data, onAdd } = props;
  const { run, error, busy } = useAction();
  const network = (id: string) => props.networks.find((n) => n.id === id);
  const label = (id: string) => network(id)?.label ?? id;
  const many = new Set(person.identities.map((i) => i.network)).size > 1;
  return (
    <Section title="Networks" note={addressNote(person.identities.length)}>
      <ErrorText text={error} />
      <Card>
        {person.identities.map((i) => (
          <ListRow
            key={i.id}
            left={<Net network={i.network} />}
            title={label(i.network)}
            subtitle={(i.blocked ? "Blocked. " : "") + placeName(i)}
            hint={`Show only ${label(i.network)}, ${placeName(i)}`}
            onPress={many ? () => props.onNetwork(i.network) : undefined}
            beside={
              <Row gap={6} end>
                <BlockButton name={person.name} identity={i} network={network(i.network)} />
                {i.id === data.defaultIdentityId ? (
                  <NextMark />
                ) : (
                  person.identities.length > 1 && (
                    <Button
                      kind="quiet"
                      label="Split"
                      hint={`Split ${label(i.network)}, ${placeName(i)}`}
                      disabled={busy}
                      onPress={() => void run(() => split(person.id, i, label(i.network)))}
                    />
                  )
                )}
              </Row>
            }
          />
        ))}
      </Card>
      <Row>
        <Button label="Merge a chat" onPress={props.onMerge} />
        {onAdd && <Button kind="quiet" label="Add an address" onPress={onAdd} />}
      </Row>
    </Section>
  );
}

function MergedChats(props: { personId: string }) {
  const { data } = useLive("merges", [ChangeKind.DIRECTORY], (hub) => hub.listMerges({}));
  const { run, error } = useAction();
  const merged = data?.merges.filter((m) => m.keptPersonId === props.personId) ?? [];
  if (merged.length === 0) return null;
  return (
    <Section title="Merged chats" note="Two entries of one person become one chat. You can undo it.">
      <ErrorText text={error} />
      <Card>
        {merged.map((m) => (
          <ListRow
            key={m.id}
            title={m.mergedName}
            subtitle="Merged into this chat"
            right={
              <Button
                kind="quiet"
                label="Split"
                hint={`Undo the merge of ${m.mergedName}`}
                onPress={() => void run(() => api.undoMerge({ mergeId: m.id }))}
              />
            }
          />
        ))}
      </Card>
    </Section>
  );
}

function TopicRules(props: OfPerson & { topics: Topic[] }) {
  const { person, data, topics } = props;
  const [name, setName] = useState("");
  const { run, error } = useAction();
  const mine = props.networks.filter((n) => person.identities.some((i) => i.network === n.id));
  return (
    <Section
      title="One topic for a network"
      note="All the messages of a network get its topic. You can change the topic of one message in the chat."
    >
      <ErrorText text={error} />
      <Card>
        {mine.map((n) => (
          <OptionRow key={n.id} title={n.label} name={`Topic for ${n.label}`}>
            <Select
              label={`Topic for ${n.label}`}
              value={data.topicRules.find((r) => r.network === n.id)?.topicId ?? ""}
              onChange={(topicId) =>
                void run(() => api.setTopicRule({ personId: person.id, network: n.id, topicId }))
              }
              options={[
                { label: "No topic", value: "" },
                ...topics.map((x) => ({ label: x.name, value: x.id })),
              ]}
            />
          </OptionRow>
        ))}
        <View style={{ flexDirection: "row", gap: 8, padding: 12 }}>
          <Field
            label="New topic"
            hideLabel
            icon={Tag}
            placeholder="New topic"
            value={name}
            onChangeText={setName}
          />
          <Button
            label="Add topic"
            disabled={!name.trim()}
            onPress={() => void run(() => api.createTopic({ name })).then((ok) => ok && setName(""))}
          />
        </View>
      </Card>
    </Section>
  );
}
