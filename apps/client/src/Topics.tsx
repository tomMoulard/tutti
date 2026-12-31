import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type PersonTopic, type Topic } from "./gen/tutti/v1/tutti_pb";
import { More } from "./icons";
import { Button, Card, ErrorText, Field, IconButton, ListRow, Section, Sheet } from "./kit";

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

/** The topics of a person. A topic opens its messages. */
export function TopicsOfPerson(props: {
  personId: string;
  /** Also the topics that only other chats use. */
  all: Topic[];
  onOpen: (topicId: string) => void;
}) {
  const { personId, onOpen } = props;
  const { data, error } = useLive(
    `topics/${personId}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.listPersonTopics({ personId }),
    (c) => c.kind !== ChangeKind.CHAT || c.personId === "" || c.personId === personId,
  );
  const { run, error: sortError } = useAction();
  const [change, setChange] = useState<PersonTopic>();
  const sorts = Boolean(data?.assistantSorts);
  // The messages from before the assistant, and those of the last minutes.
  useEffect(() => {
    if (sorts) void run(() => api.sortTopics({ personId }));
  }, [sorts, personId, run]);
  const topics = data?.topics ?? [];
  const own = topics.flatMap((x) => x.topic ?? []);
  return (
    <Section
      title="Topics"
      note={
        !data || sorts
          ? "The assistant sorts messages by topic. You can rename or merge them."
          : "The assistant does not sort this chat. You can rename or merge the topics."
      }
    >
      <ErrorText text={error || sortError} />
      {data && (
        <Card>
          {topics.map((x) => (
            <View key={x.topic?.id} style={{ flexDirection: "row", alignItems: "center" }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <ListRow
                  opens
                  title={x.topic?.name ?? ""}
                  subtitle={count(x.messages, x.files)}
                  hint={`Open the topic ${x.topic?.name}, ${count(x.messages, x.files)}`}
                  onPress={() => onOpen(x.topic?.id ?? "")}
                />
              </View>
              <View style={{ paddingRight: 8 }}>
                <IconButton
                  icon={More}
                  label={`Rename or merge ${x.topic?.name}`}
                  onPress={() => setChange(x)}
                />
              </View>
            </View>
          ))}
          <ListRow
            opens
            title={noTopicName}
            subtitle={count(data.otherMessages, data.otherFiles)}
            hint={`Open ${noTopicName}, ${count(data.otherMessages, data.otherFiles)}`}
            onPress={() => onOpen(noTopic)}
          />
        </Card>
      )}
      {change?.topic && (
        <TopicSheet
          personId={personId}
          topic={change.topic}
          others={topicsOf(own, props.all).filter((x) => x.id !== change.topic?.id)}
          onClose={() => setChange(undefined)}
        />
      )}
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
