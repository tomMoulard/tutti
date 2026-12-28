import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type GetPersonChatResponse, type Network, type Topic } from "./gen/tutti/v1/tutti_pb";
import { Search, Tag } from "./icons";
import { Avatar, Button, Card, Chip, ErrorText, Field, Glyph, ListRow, Row, Section, Sheet, T } from "./ui";

export function PersonSheet(props: {
  chat: GetPersonChatResponse;
  networks: Network[];
  topics: Topic[];
  onClose: () => void;
}) {
  const { chat } = props;
  const person = chat.person;
  const [name, setName] = useState("");
  const [search, setSearch] = useState("");
  const { run, error } = useAction();
  const { data: merges } = useLive("merges", [ChangeKind.DIRECTORY], () => api.listMerges({}));
  const { data: chats } = useLive("chats", [ChangeKind.DIRECTORY], () => api.listChats({}));
  if (!person) return null;
  const found = search.trim()
    ? (chats?.chats ?? []).filter(
        (c) =>
          c.target.case === "personId" &&
          c.target.value !== person.id &&
          c.title.toLowerCase().includes(search.trim().toLowerCase()),
      )
    : [];
  const mine = props.networks.filter((n) => person.identities.some((i) => i.network === n.id));
  return (
    <Sheet title={person.name} onClose={props.onClose}>
      <View style={{ alignItems: "center" }}>
        <Avatar name={person.name} networks={mine.map((n) => n.id)} size={84} />
      </View>
      <Section
        title="Topic for each network"
        note="New and old messages of a network get its topic. You can change the topic of one message in the chat."
      >
        <Card>
          {mine.map((n) => {
            const rule = chat.topicRules.find((r) => r.network === n.id)?.topicId ?? "";
            const set = (topicId: string) =>
              void run(() => api.setTopicRule({ personId: person.id, network: n.id, topicId }));
            return (
              <View
                key={n.id}
                role="group"
                aria-label={`Topic for ${n.label}`}
                style={{ padding: 14, gap: 10 }}
              >
                <Row gap={8}>
                  <Glyph network={n.id} size={16} />
                  <T weight="medium">{n.label}</T>
                </Row>
                <Row gap={6}>
                  <Chip label="None" selected={rule === ""} onPress={() => set("")} />
                  {props.topics.map((x) => (
                    <Chip key={x.id} label={x.name} selected={rule === x.id} onPress={() => set(x.id)} />
                  ))}
                </Row>
              </View>
            );
          })}
          <View style={{ padding: 14 }}>
            <Row>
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
            </Row>
          </View>
        </Card>
      </Section>
      <Section title="Addresses">
        <Card>
          {person.identities.map((i) => (
            <ListRow
              key={i.id}
              left={<Glyph network={i.network} size={18} />}
              title={i.address}
              subtitle={`${props.networks.find((n) => n.id === i.network)?.label}, ${i.displayName}`}
            />
          ))}
        </Card>
      </Section>
      <Section
        title="Same person as"
        note="Merge two entries of one person to get one chat. You can undo it."
      >
        <Card>
          <View style={{ padding: 14 }}>
            <Field
              label="Find a person"
              hideLabel
              icon={Search}
              placeholder="Find a person"
              value={search}
              onChangeText={setSearch}
            />
          </View>
          {found.slice(0, 5).map((c) => (
            <ListRow
              key={c.target.value}
              left={<Avatar name={c.title} networks={c.networks} size={36} />}
              title={c.title}
              right={
                <Button
                  small
                  label="Merge"
                  hint={`Merge ${c.title} into ${person.name}`}
                  onPress={() =>
                    void run(() =>
                      api.mergePersons({ keepPersonId: person.id, mergePersonId: c.target.value ?? "" }),
                    ).then((ok) => ok && setSearch(""))
                  }
                />
              }
            />
          ))}
          {merges?.merges
            .filter((m) => m.keptPersonId === person.id)
            .map((m) => (
              <ListRow
                key={m.id}
                title={m.mergedName}
                subtitle="Merged"
                right={
                  <Button
                    small
                    label="Undo merge"
                    onPress={() => void run(() => api.undoMerge({ mergeId: m.id }))}
                  />
                }
              />
            ))}
        </Card>
      </Section>
      <ErrorText text={error} />
    </Sheet>
  );
}
