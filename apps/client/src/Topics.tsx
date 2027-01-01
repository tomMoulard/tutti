import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Network, type Person, type Topic, type TopicRule } from "./gen/tutti/v1/tutti_pb";
import { Tag } from "./icons";
import { Button, Card, ErrorText, Field, ListRow, OptionRow, Section, Select, Sheet, T } from "./kit";
import { networksOf } from "./targets";
import { sizes, useTheme } from "./theme";

/** The filter for the messages that have no topic. It is not the ID of a topic. */
export const noTopic = "none";
export const noTopicName = "Everything else";

/** The filter of a chat by topic, for a request. */
export const topicFilter = (topicId: string) => (topicId === noTopic ? { withoutTopic: true } : { topicId });

/** The topics of two lists, each one time. */
export const topicsOf = (first: Topic[], more: Topic[]) => [
  ...first,
  ...more.filter((x) => !first.some((a) => a.id === x.id)),
];

export const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;
const count = (messages: number, files: number) =>
  plural(messages, "message") + (files > 0 ? `, ${plural(files, "file")}` : "");

const usePersonTopics = (personId: string) =>
  useLive(
    `topics/${personId}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.listPersonTopics({ personId }),
    (c) => c.kind !== ChangeKind.CHAT || c.personId === "" || c.personId === personId,
  );

/** The topics of a person. A topic opens its messages. */
export function TopicsOfPerson(props: {
  personId: string;
  onOpen: (topicId: string) => void;
  /** Opens the sheet that changes the topics. */
  onChange: () => void;
}) {
  const { personId, onOpen } = props;
  const { data, error } = usePersonTopics(personId);
  const { run, error: sortError } = useAction();
  const t = useTheme();
  const sorts = Boolean(data?.assistantSorts);
  // The messages from before the assistant, and those of the last minutes.
  useEffect(() => {
    if (sorts) void run(() => api.sortTopics({ personId }));
  }, [sorts, personId, run]);
  const change = (
    <T
      key="change"
      size={sizes.text.second}
      onPress={props.onChange}
      style={{ color: t.muted, textDecorationLine: "none" }}
    >
      rename or merge
    </T>
  );
  return (
    <Section
      title="Topics"
      note={
        !data || sorts
          ? ["The assistant sorts messages by topic. You can ", change, " them."]
          : ["The assistant does not sort this chat. You can ", change, " the topics."]
      }
    >
      <ErrorText text={error || sortError} />
      {data && (
        <Card strong>
          {data.topics.map((x) => (
            <ListRow
              key={x.topic?.id}
              opens
              height={56}
              title={x.topic?.name ?? ""}
              subtitle={count(x.messages, x.files)}
              hint={`Open the topic ${x.topic?.name}, ${count(x.messages, x.files)}`}
              onPress={() => onOpen(x.topic?.id ?? "")}
            />
          ))}
          <ListRow
            opens
            height={56}
            title={noTopicName}
            subtitle={count(data.otherMessages, data.otherFiles)}
            hint={`Open ${noTopicName}, ${count(data.otherMessages, data.otherFiles)}`}
            onPress={() => onOpen(noTopic)}
          />
        </Card>
      )}
    </Section>
  );
}

/** Changes the topics of a person: their names, and the topic of each network. */
export function TopicsSheet(props: {
  person: Person;
  rules: TopicRule[];
  networks: Network[];
  /** Also the topics that only other chats use. */
  all: Topic[];
  onClose: () => void;
}) {
  const { person, all } = props;
  const { data, error } = usePersonTopics(person.id);
  const own = data?.topics.flatMap((x) => x.topic ?? []) ?? [];
  const [change, setChange] = useState<Topic>();
  if (change)
    return (
      <TopicSheet
        personId={person.id}
        topic={change}
        others={topicsOf(own, all).filter((x) => x.id !== change.id)}
        onClose={() => setChange(undefined)}
      />
    );
  return (
    <Sheet title="Change the topics" onClose={props.onClose}>
      <ErrorText text={error} />
      {own.length > 0 && (
        <Section title="Rename or merge">
          <Card>
            {own.map((x) => (
              <ListRow
                key={x.id}
                opens
                title={x.name}
                hint={`Rename or merge ${x.name}`}
                onPress={() => setChange(x)}
              />
            ))}
          </Card>
        </Section>
      )}
      <TopicRules person={person} rules={props.rules} networks={props.networks} topics={all} />
    </Sheet>
  );
}

function TopicRules(props: { person: Person; rules: TopicRule[]; networks: Network[]; topics: Topic[] }) {
  const { person, rules, topics } = props;
  const [name, setName] = useState("");
  const { run, error } = useAction();
  return (
    <Section
      title="One topic for a network"
      note="All the messages of a network get its topic. You can change the topic of one message in the chat."
    >
      <ErrorText text={error} />
      <Card>
        {networksOf(props.networks, person).map((n) => (
          <OptionRow key={n.id} title={n.label} name={`Topic for ${n.label}`}>
            <Select
              label={`Topic for ${n.label}`}
              value={rules.find((r) => r.network === n.id)?.topicId ?? ""}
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

/** Renames a topic, or merges it into a different one. */
function TopicSheet(props: { personId: string; topic: Topic; others: Topic[]; onClose: () => void }) {
  const { personId, topic, onClose } = props;
  const [name, setName] = useState(topic.name);
  const { run, error } = useAction();
  const save = () =>
    void run(() => api.renameTopic({ topicId: topic.id, name })).then((ok) => ok && onClose());
  return (
    <Sheet title={topic.name} onClose={onClose}>
      <ErrorText text={error} />
      <View style={{ flexDirection: "row", alignItems: "flex-end", gap: 8 }}>
        <Field label="Name of the topic" value={name} onChangeText={setName} onSubmitEditing={save} />
        <Button
          kind="solid"
          label="Rename"
          disabled={!name.trim() || name.trim() === topic.name}
          onPress={save}
        />
      </View>
      <Section title="Merge into" note="Its messages with this person move to the other topic.">
        <Card>
          {[...props.others, { id: "", name: noTopicName }].map((x) => (
            <ListRow
              key={x.id}
              opens
              title={x.name}
              hint={`Merge into ${x.name}`}
              onPress={() =>
                void run(() => api.mergeTopics({ personId, topicId: topic.id, intoTopicId: x.id })).then(
                  (ok) => ok && onClose(),
                )
              }
            />
          ))}
        </Card>
      </Section>
    </Sheet>
  );
}
