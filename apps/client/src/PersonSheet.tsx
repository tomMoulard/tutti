import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type GetPersonChatResponse, type Network, type Topic } from "./gen/tutti/v1/tutti_pb";
import { networkColor, useTheme } from "./theme";
import { Button, ErrorText, Field, Row, Section, Sheet, T } from "./ui";

export function PersonSheet(props: {
  chat: GetPersonChatResponse;
  networks: Network[];
  topics: Topic[];
  onClose: () => void;
}) {
  const t = useTheme();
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
  return (
    <Sheet title={person.name} onClose={props.onClose}>
      <Section title="Topic for each network">
        <T size={14} muted>
          New and old messages of a network get its topic. You can change the topic of one message in the
          chat.
        </T>
        {props.networks
          .filter((n) => person.identities.some((i) => i.network === n.id))
          .map((n) => {
            const rule = chat.topicRules.find((r) => r.network === n.id)?.topicId ?? "";
            const set = (topicId: string) =>
              void run(() => api.setTopicRule({ personId: person.id, network: n.id, topicId }));
            return (
              <View key={n.id} role="group" aria-label={`Topic for ${n.label}`}>
                <Row>
                  <T bold color={networkColor(t, n.id)}>
                    {n.label}
                  </T>
                  <Button label="None" selected={rule === ""} onPress={() => set("")} />
                  {props.topics.map((x) => (
                    <Button key={x.id} label={x.name} selected={rule === x.id} onPress={() => set(x.id)} />
                  ))}
                </Row>
              </View>
            );
          })}
        <Row>
          <Field label="New topic" hideLabel placeholder="New topic" value={name} onChangeText={setName} />
          <Button
            label="Add topic"
            disabled={!name.trim()}
            onPress={() => void run(() => api.createTopic({ name })).then((ok) => ok && setName(""))}
          />
        </Row>
      </Section>
      <Section title="Addresses">
        {person.identities.map((i) => (
          <T key={i.id} size={14}>
            {props.networks.find((n) => n.id === i.network)?.label}: {i.address} ({i.displayName})
          </T>
        ))}
      </Section>
      <Section title="Same person as">
        <Field
          label="Find a person"
          hideLabel
          placeholder="Find a person"
          value={search}
          onChangeText={setSearch}
        />
        {found.slice(0, 5).map((c) => (
          <Row key={c.target.value}>
            <T>{c.title}</T>
            <Button
              label="Merge"
              hint={`Merge ${c.title} into ${person.name}`}
              onPress={() =>
                void run(() =>
                  api.mergePersons({ keepPersonId: person.id, mergePersonId: c.target.value ?? "" }),
                ).then((ok) => ok && setSearch(""))
              }
            />
          </Row>
        ))}
        {merges?.merges
          .filter((m) => m.keptPersonId === person.id)
          .map((m) => (
            <Row key={m.id}>
              <T size={14} muted>
                Merged with {m.mergedName}
              </T>
              <Button label="Undo merge" onPress={() => void run(() => api.undoMerge({ mergeId: m.id }))} />
            </Row>
          ))}
      </Section>
      <ErrorText text={error} />
    </Sheet>
  );
}
