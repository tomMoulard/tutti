import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { type Chat, type ChatView, ChatViewSchema } from "./gen/tutti/v1/tutti_pb";
import { Close, Up } from "./icons";
import { useSections } from "./Sections";
import { Button, Card, Chip, ErrorText, Field, IconButton, ListRow, Row, Sheet, T } from "./ui";
import { readView, viewHelp } from "./viewRule";

const examples = [
  { name: "Needs an answer", query: "waiting unread" },
  { name: "Work", query: "network:slack,teams not:muted" },
  { name: "This week", query: "since:7d" },
];

/** The saved filters above the chat list. */
export function ViewsSheet(props: {
  views: ChatView[];
  chats: Chat[];
  onChange: (views: ChatView[]) => void;
  onClose: () => void;
}) {
  const { views } = props;
  const { sections } = useSections();
  const [name, setName] = useState("");
  const [query, setQuery] = useState("");
  const now = readView(query);
  const count = (q: string) => {
    const n = props.chats.filter((c) => c.lastAt && readView(q).test(c, sections)).length;
    return n === 1 ? "1 chat" : `${n} chats`;
  };
  const ready = name.trim() !== "" && query.trim() !== "" && !now.error;
  const add = () => {
    props.onChange([...views, create(ChatViewSchema, { name: name.trim(), query: query.trim() })]);
    setName("");
    setQuery("");
  };
  return (
    <Sheet title="Filters" onClose={props.onClose}>
      <T size={14} muted>
        Each filter is a tab above the chat list.
      </T>
      {views.length > 0 && (
        <Card>
          {views.map((v, i) => (
            <ListRow
              // Two filters can have the same name.
              key={`${i}/${v.name}`}
              title={v.name}
              subtitle={`${v.query}. ${count(v.query)}`}
              right={
                <Row gap={0} wrap={false}>
                  <IconButton
                    label={`Move ${v.name} up`}
                    icon={Up}
                    size={38}
                    disabled={i === 0}
                    onPress={() => props.onChange(views.toSpliced(i, 1).toSpliced(i - 1, 0, v))}
                  />
                  <IconButton
                    label={`Remove ${v.name}`}
                    icon={Close}
                    size={38}
                    onPress={() => props.onChange(views.toSpliced(i, 1))}
                  />
                </Row>
              }
            />
          ))}
        </Card>
      )}
      <Row gap={6}>
        {examples
          .filter((e) => !views.some((v) => v.query === e.query))
          .map((e) => (
            <Chip
              key={e.name}
              label={e.name}
              hint={`Start with ${e.name}`}
              selected={false}
              onPress={() => {
                setName(e.name);
                setQuery(e.query);
              }}
            />
          ))}
      </Row>
      <Field label="Name of the filter" value={name} onChangeText={setName} />
      <Field
        label="Rule"
        placeholder="unread network:slack,teams"
        autoCapitalize="none"
        value={query}
        onChangeText={setQuery}
      />
      <ErrorText text={now.error} />
      {query.trim() !== "" && !now.error && <T size={14}>It shows {count(query)} now.</T>}
      <T size={13} muted>
        {viewHelp}
      </T>
      <Button kind="solid" label="Add the filter" disabled={!ready || views.length >= 20} onPress={add} />
    </Sheet>
  );
}
