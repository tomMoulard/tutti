import { type ReactNode, useState } from "react";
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
  type Merge,
  type Message,
  type Network,
  type Person,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Pencil, Plus } from "./icons";
import {
  Button,
  Card,
  ErrorText,
  ListRow,
  MenuRow,
  Net,
  Popover,
  Row,
  Section,
  Sheet,
  T,
  useAnchor,
} from "./kit";
import { split } from "./Merge";
import { BlockRow, BlockSheet, canChangeBlock } from "./Safety";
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
    /** Shows only the messages of a network. */
    onNetwork: (network: string) => void;
    onMerge: () => void;
    pinned: Message[];
  },
) {
  const { data, chat, networks, topics, onTopic, onNetwork, onMerge, ...ways } = props;
  const { person } = data;
  const { data: contacts } = useLive(`contact/${person?.id}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.listContacts({ personId: person?.id }),
  );
  const [edits, setEdits] = useState(false);
  const { data: allMerges } = useLive("merges", [ChangeKind.DIRECTORY], (hub) => hub.listMerges({}));
  const [sheet, setSheet] = useState<"photo" | "topics" | "merges">();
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
  const merges = allMerges?.merges.filter((m) => m.keptPersonId === person.id) ?? [];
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
            onPress={() => setEdits(true)}
          />
        )
      }
      topics={<TopicsOfPerson personId={person.id} onOpen={onTopic} />}
      moreWays={[
        <ListRow
          key="topics"
          opens
          height={52}
          title="Change the topics"
          onPress={() => setSheet("topics")}
        />,
        merges.length > 0 && (
          <ListRow key="merges" opens height={52} title="Merged chats" onPress={() => setSheet("merges")} />
        ),
      ]}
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
      {sheet === "merges" && <MergedChatsSheet merges={merges} onClose={closeSheet} />}
      {contact?.note && (
        <Section title="Note" note="Only you see it.">
          <Card padded>
            <T>{contact.note}</T>
          </Card>
        </Section>
      )}
      <Addresses person={person} data={data} networks={networks} onNetwork={onNetwork} onMerge={onMerge} />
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

function Addresses(props: {
  person: Person;
  data: GetPersonChatResponse;
  networks: Network[];
  onNetwork: (network: string) => void;
  onMerge: () => void;
}) {
  const { person, data } = props;
  const { run, error, busy } = useAction();
  const next = data.defaultIdentityId;
  // The address that gets the next message is the first one.
  const identities = person.identities.toSorted((a, b) => Number(b.id === next) - Number(a.id === next));
  const many = new Set(identities.map((i) => i.network)).size > 1;
  return (
    <Section title="Networks" note={addressNote(identities.length)}>
      <ErrorText text={error} />
      <Card>
        {identities.map((i) => {
          const network = props.networks.find((n) => n.id === i.network);
          const label = network?.label ?? i.network;
          return (
            <AddressRow
              key={i.id}
              name={person.name}
              identity={i}
              network={network}
              onOnly={many ? () => props.onNetwork(i.network) : undefined}
            >
              {i.id === next ? (
                <NextMark />
              ) : (
                identities.length > 1 && (
                  <Button
                    kind="quiet"
                    label="Split"
                    hint={`Split ${label}, ${placeName(i)}`}
                    disabled={busy}
                    onPress={() => void run(() => split(person.id, i, label))}
                  />
                )
              )}
            </AddressRow>
          );
        })}
      </Card>
      <Row>
        <Button label="Merge a chat" onPress={props.onMerge} />
      </Row>
    </Section>
  );
}

/** One address of a person. It opens a menu when there is something to do with its network. */
function AddressRow(props: {
  name: string;
  identity: Identity;
  network?: Network;
  /** Shows only the messages of this network. */
  onOnly?: () => void;
  children: ReactNode;
}) {
  const { identity: i, network, onOnly } = props;
  const menu = useAnchor();
  const [blocks, setBlocks] = useState(false);
  const label = network?.label ?? i.network;
  const canBlock = network !== undefined && canChangeBlock(i, network);
  return (
    <View ref={menu.ref}>
      <ListRow
        left={<Net network={i.network} />}
        title={label}
        subtitle={(i.blocked ? "Blocked. " : "") + placeName(i)}
        hint={`Options of ${label}, ${placeName(i)}`}
        beside={props.children}
        onPress={canBlock || onOnly ? menu.open : undefined}
      />
      {menu.anchor && (
        <Popover anchor={menu.anchor} label={`Options of ${label}`} width={280} onClose={menu.close}>
          {onOnly && <MenuRow label={`Show only ${label}`} onPress={onOnly} />}
          {canBlock && (
            <BlockRow
              name={props.name}
              identity={i}
              network={network}
              onBlock={() => {
                menu.close();
                setBlocks(true);
              }}
              onDone={menu.close}
            />
          )}
        </Popover>
      )}
      {blocks && network && (
        <BlockSheet name={props.name} identity={i} network={network} onClose={() => setBlocks(false)} />
      )}
    </View>
  );
}

function MergedChatsSheet(props: { merges: Merge[]; onClose: () => void }) {
  const { run, error } = useAction();
  return (
    <Sheet title="Merged chats" onClose={props.onClose}>
      <T muted>Two entries of one person become one chat. You can undo it.</T>
      <ErrorText text={error} />
      {props.merges.length > 0 ? (
        <Card>
          {props.merges.map((m) => (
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
      ) : (
        <T muted>This chat has no merge.</T>
      )}
    </Sheet>
  );
}
