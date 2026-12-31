import { useContext, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ContactPage } from "./ContactPage";
import { ContactPhoto, PhotoButton } from "./ContactPhoto";
import { FilesAndLinks } from "./FilesAndLinks";
import {
  ChangeKind,
  type GetPersonChatResponse,
  type Message,
  type Network,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Plus, Tag } from "./icons";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  OptionRow,
  Page,
  Row,
  Section,
  Select,
  SwitchRow,
  T,
} from "./kit";
import { MergeSheet, split } from "./Merge";
import { changeChat, PrefsContext } from "./prefs";
import { BlockButton } from "./Safety";
import { hasRollChoice, savesPhotos } from "./saving";
import { TopicsOfPerson } from "./Topics";
import { placeName, whoThere } from "./targets";
import { useTheme } from "./theme";
import { dayAt } from "./time";
import { isVip, VipCard } from "./Vip";

const numbers = ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"];
const count = (n: number) => `${numbers[n] ?? n} ${n === 1 ? "address" : "addresses"}`;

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

/** The topics, the addresses, and the merges of one person. */
export function PersonPage(props: {
  chat: GetPersonChatResponse;
  networks: Network[];
  topics: Topic[];
  /** Answers a message in the chat, with a text for the message field. */
  onReply: (m: Message, text?: string) => void;
  /** Shows only the messages of a topic. */
  onTopic: (topicId: string) => void;
  onBack: () => void;
}) {
  const { chat } = props;
  const person = chat.person;
  const [name, setName] = useState("");
  const { run, error, busy } = useAction();
  const { data: undone } = useLive("merges", [ChangeKind.DIRECTORY], (hub) => hub.listMerges({}));
  const { data: contacts } = useLive(`contact/${person?.id}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.listContacts({ personId: person?.id }),
  );
  const [edits, setEdits] = useState(false);
  const [merges, setMerges] = useState(false);
  const [photo, setPhoto] = useState(false);
  const settings = useContext(PrefsContext);
  const gap = useWindowDimensions().width < 600 ? 22 : 28;
  const { data: chats } = useLive("chats", [ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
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
  const mine = props.networks.filter((n) => person.identities.some((i) => i.network === n.id));
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const own = chats?.chats.find((c) => c.target.value === person.id);
  const lastAt = own?.lastAt;
  const saves = own !== undefined && savesPhotos(settings, own);
  const merged = (undone?.merges ?? []).filter((m) => m.keptPersonId === person.id);
  return (
    <View style={{ flex: 1 }}>
      <Header title="Person and topics" onBack={props.onBack}>
        {contacts && (
          <Button
            label={contact ? "Edit" : "Add to contacts"}
            hint={contact ? "Edit contact" : undefined}
            onPress={() => setEdits(true)}
          />
        )}
      </Header>
      <Page max={880} gap={gap}>
        <View style={{ width: "100%", flexDirection: "row", alignItems: "center", gap: 18 }}>
          <PhotoButton name={person.name} personId={person.id} onPress={() => setPhoto(true)} />
          <View style={{ flex: 1, minWidth: 0, gap: 6 }}>
            <T bold size={26} heading lines={2}>
              {person.name}
            </T>
            {lastAt && (
              <T size={14} muted>
                Last message {dayAt(lastAt).replace("today ", "")}
              </T>
            )}
          </View>
        </View>
        {photo && <ContactPhoto person={person} onClose={() => setPhoto(false)} />}
        {error !== "" && (
          <View style={{ width: "100%" }}>
            <ErrorText text={error} />
          </View>
        )}
        <Column gap={gap}>
          {own && <VipCard on={isVip(own)} onChange={(vip) => void run(() => changeChat(own, { vip }))} />}
          {contact?.note && (
            <Section title="Note" note="Only you see it.">
              <Card padded>
                <T>{contact.note}</T>
              </Card>
            </Section>
          )}
          <TopicsOfPerson personId={person.id} all={props.topics} onOpen={props.onTopic} />
          <Section
            title="One topic for a network"
            note="All the messages of a network get its topic. You can change the topic of one message in the chat."
          >
            <Card>
              {mine.map((n) => (
                <OptionRow key={n.id} title={n.label} name={`Topic for ${n.label}`}>
                  <Select
                    label={`Topic for ${n.label}`}
                    value={chat.topicRules.find((r) => r.network === n.id)?.topicId ?? ""}
                    onChange={(topicId) =>
                      void run(() => api.setTopicRule({ personId: person.id, network: n.id, topicId }))
                    }
                    options={[
                      { label: "No topic", value: "" },
                      ...props.topics.map((x) => ({ label: x.name, value: x.id })),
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
        </Column>
        <Column gap={gap}>
          <Section title="Networks" note={`One person, ${count(person.identities.length)}.`}>
            <Card>
              {person.identities.map((i) => (
                <ListRow
                  key={i.id}
                  left={<Net network={i.network} />}
                  title={label(i.network)}
                  subtitle={(i.blocked ? "Blocked. " : "") + whoThere(i)}
                  right={
                    <Row gap={6} end>
                      <BlockButton
                        name={person.name}
                        identity={i}
                        network={props.networks.find((n) => n.id === i.network)}
                      />
                      {i.id === chat.defaultIdentityId ? (
                        <NextMark />
                      ) : (
                        person.identities.length > 1 && (
                          <Button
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
              <Button icon={Plus} label="Merge a chat" onPress={() => setMerges(true)} />
              {contacts && <Button kind="quiet" label="Add an address" onPress={() => setEdits(true)} />}
            </Row>
          </Section>
          {merged.length > 0 && (
            <Section title="Merged chats" note="Two entries of one person become one chat. You can undo it.">
              <Card>
                {merged.map((m) => (
                  <ListRow
                    key={m.id}
                    title={m.mergedName}
                    subtitle="Merged into this chat"
                    right={
                      <Button
                        label="Split"
                        hint={`Undo the merge of ${m.mergedName}`}
                        onPress={() => void run(() => api.undoMerge({ mergeId: m.id }))}
                      />
                    }
                  />
                ))}
              </Card>
            </Section>
          )}
        </Column>
        {merges && <MergeSheet person={person} networks={props.networks} onClose={() => setMerges(false)} />}
        <FilesAndLinks personId={person.id} networks={props.networks} onReply={props.onReply} />
        {own && hasRollChoice(settings, own, mine) && (
          <View style={{ width: "100%" }}>
            <Card>
              <SwitchRow
                title="Save photos to your camera roll"
                subtitle={
                  saves ? "On: the Android app puts new ones on the phone" : "Off: they stay in Tutti"
                }
                on={saves}
                onChange={(cameraRoll) => void run(() => changeChat(own, { cameraRoll }))}
              />
            </Card>
          </View>
        )}
      </Page>
    </View>
  );
}
