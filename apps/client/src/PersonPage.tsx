import { useState } from "react";
import { Pressable, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ContactPage } from "./ContactPage";
import { ContactPhoto } from "./ContactPhoto";
import { FilesAndLinks } from "./FilesAndLinks";
import {
  ChangeKind,
  type GetPersonChatResponse,
  type Message,
  type Network,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Plus, Search, Tag } from "./icons";
import { dayAt } from "./time";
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
  OptionRow,
  Page,
  type Press,
  Row,
  Section,
  Select,
  T,
} from "./ui";

/** The topics, the addresses, and the merges of one person. */
export function PersonPage(props: {
  chat: GetPersonChatResponse;
  networks: Network[];
  topics: Topic[];
  /** Answers a message in the chat, with a text for the message field. */
  onReply: (m: Message, text?: string) => void;
  onBack: () => void;
}) {
  const { chat } = props;
  const person = chat.person;
  const [name, setName] = useState("");
  const [search, setSearch] = useState("");
  const { run, error } = useAction();
  const { data: merges } = useLive("merges", [ChangeKind.DIRECTORY], (hub) => hub.listMerges({}));
  const { data: contacts } = useLive(`contact/${person?.id}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.listContacts({ personId: person?.id }),
  );
  const [edits, setEdits] = useState(false);
  const [finds, setFinds] = useState(false);
  const [photo, setPhoto] = useState(false);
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
  const found = search.trim()
    ? (chats?.chats ?? []).filter(
        (c) =>
          c.target.case === "personId" &&
          c.target.value !== person.id &&
          c.title.toLowerCase().includes(search.trim().toLowerCase()),
      )
    : [];
  const mine = props.networks.filter((n) => person.identities.some((i) => i.network === n.id));
  const lastAt = chats?.chats.find((c) => c.target.value === person.id)?.lastAt;
  const merged = (merges?.merges ?? []).filter((m) => m.keptPersonId === person.id);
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
      <Page>
        <View style={{ width: "100%", flexDirection: "row", alignItems: "center", gap: 18 }}>
          <Pressable
            role="button"
            aria-label="Change contact photo"
            onPress={() => setPhoto(true)}
            style={({ pressed, hovered }: Press) => ({ opacity: pressed || hovered ? 0.8 : 1 })}
          >
            <Avatar name={person.name} of={{ case: "personId", value: person.id }} size={84} />
          </Pressable>
          <View style={{ flex: 1, minWidth: 0, gap: 6 }}>
            <T bold size={26} heading lines={2}>
              {person.name}
            </T>
            {lastAt && <T muted>Last message {dayAt(lastAt).replace("today ", "")}</T>}
          </View>
        </View>
        {photo && <ContactPhoto person={person} onClose={() => setPhoto(false)} />}
        {error !== "" && (
          <View style={{ width: "100%" }}>
            <ErrorText text={error} />
          </View>
        )}
        <Column>
          <Section
            title="Topics"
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
        <Column>
          <Section title="Networks" note="The next message goes to the yellow one, if no filter is on.">
            <Card>
              {person.identities.map((i) => (
                <ListRow
                  key={i.id}
                  left={<Net network={i.network} next={i.network === chat.defaultNetwork} />}
                  title={props.networks.find((n) => n.id === i.network)?.label ?? i.network}
                  subtitle={
                    i.displayName && i.displayName !== i.address
                      ? `${i.address}, ${i.displayName}`
                      : i.address
                  }
                />
              ))}
            </Card>
            <Row>
              <Button
                icon={Plus}
                label="Merge a chat"
                onPress={() => {
                  setFinds(!finds);
                  setSearch(""); // Without the field, there are no results.
                }}
              />
              {contacts && <Button kind="quiet" label="Add an address" onPress={() => setEdits(true)} />}
            </Row>
          </Section>
          {(finds || merged.length > 0) && (
            <Section title="Merged chats" note="Two entries of one person become one chat. You can undo it.">
              <Card>
                {finds && (
                  <View style={{ padding: 12 }}>
                    <Field
                      label="Find a person"
                      hideLabel
                      icon={Search}
                      placeholder="Find a person"
                      value={search}
                      onChangeText={setSearch}
                    />
                  </View>
                )}
                {found.slice(0, 5).map((c) => (
                  <ListRow
                    key={c.target.value}
                    left={<Avatar name={c.title} of={c.target} size={40} />}
                    title={c.title}
                    right={
                      <Button
                        label="Merge"
                        hint={`Merge ${c.title} into ${person.name}`}
                        onPress={() =>
                          void run(() =>
                            api.mergePersons({
                              keepPersonId: person.id,
                              mergePersonId: c.target.value ?? "",
                            }),
                          ).then((ok) => ok && setSearch(""))
                        }
                      />
                    }
                  />
                ))}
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
        <FilesAndLinks personId={person.id} networks={props.networks} onReply={props.onReply} />
      </Page>
    </View>
  );
}
