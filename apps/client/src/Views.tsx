import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { type Chat, type ChatView, ChatViewSchema } from "./gen/tutti/v1/tutti_pb";
import { Up } from "./icons";
import { Button, Chip, ErrorText, Field, Row, Sheet, T } from "./kit";
import { useSections } from "./Sections";
import { readView, viewHelp } from "./viewRule";

const examples = [
  { name: "Needs an answer", query: "waiting unread" },
  { name: "Work", query: "network:slack,teams not:muted" },
  { name: "This week", query: "since:7d" },
];

/** Counts the chats of a filter. */
export function useViewCount(chats: Chat[]) {
  const { sections } = useSections();
  return (query: string) => chats.filter((c) => c.lastAt && readView(query).test(c, sections)).length;
}

/** One saved filter. A place after the last one makes a new filter. */
export function ViewSheet(props: {
  views: ChatView[];
  at: number;
  count: (query: string) => number;
  onChange: (views: ChatView[]) => void;
  onClose: () => void;
}) {
  const { views, at } = props;
  const old = views[at];
  const [name, setName] = useState(old?.name ?? "");
  const [query, setQuery] = useState(old?.query ?? "");
  const now = readView(query);
  const ready = name.trim() !== "" && query.trim() !== "" && !now.error;
  const n = now.error ? 0 : props.count(query);
  const value = create(ChatViewSchema, { name: name.trim(), query: query.trim() });
  return (
    <Sheet title={old ? "Edit the filter" : "New filter"} onClose={props.onClose}>
      {!old && (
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
      )}
      <Field label="Name of the filter" value={name} onChangeText={setName} />
      <Field
        label="Rule"
        placeholder="unread network:slack,teams"
        autoCapitalize="none"
        value={query}
        onChangeText={setQuery}
      />
      <ErrorText text={now.error} />
      {query.trim() !== "" && !now.error && (
        <T size={14}>It shows {n === 1 ? "1 chat" : `${n} chats`} now.</T>
      )}
      <T size={13} muted>
        {viewHelp}
      </T>
      <Row>
        <Button
          kind="solid"
          label={old ? "Save the filter" : "Add the filter"}
          disabled={!ready}
          onPress={() => props.onChange(views.toSpliced(at, 1, value))}
        />
        {old && at > 0 && (
          <Button
            icon={Up}
            label="Move up"
            hint={`Move ${old.name} up`}
            onPress={() => props.onChange(views.toSpliced(at, 1).toSpliced(at - 1, 0, old))}
          />
        )}
        {old && (
          <Button
            kind="danger"
            label="Remove"
            hint={`Remove ${old.name}`}
            onPress={() => props.onChange(views.toSpliced(at, 1))}
          />
        )}
      </Row>
    </Sheet>
  );
}
