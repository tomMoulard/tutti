import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { ScrollView, View } from "react-native";
import { useLive } from "./api";
import { type Chat, type ChatView, ChatViewSchema } from "./gen/tutti/v1/tutti_pb";
import { Up } from "./icons";
import { Button, Chip, ErrorText, Field, Row, Sheet, T } from "./kit";
import { useKept, usePrefs } from "./prefs";
import { useSections } from "./Sections";
import { readView, viewHelp } from "./viewRule";

const examples = [
  { name: "Needs an answer", query: "unread or asks:me" },
  { name: "Work", query: "network:slack,teams not:muted" },
  { name: "Files from this month", query: "has:file since:1st" },
];

/** Counts the chats of a filter. */
export function useViewCount(chats: Chat[]) {
  const { sections } = useSections();
  const { data } = useLive("chats-files", [], (hub) => hub.listChats({ files: true }));
  return (query: string) =>
    (data?.chats ?? chats).filter((c) => c.lastAt && readView(query).test(c, sections)).length;
}

/** The filter that the chat list uses now. This device keeps it. */
export function useView(): [ChatView | undefined, (v?: ChatView) => void] {
  const { views } = usePrefs();
  const [name, setName] = useKept("view", "");
  return [views.find((v) => v.name === name), (v) => setName(v?.name ?? "")];
}

/** The filters as buttons. A second press on one shows all the chats again. */
export function ViewChips(props: { view?: ChatView; onView: (v?: ChatView) => void }) {
  const { views } = usePrefs();
  const { view, onView } = props;
  return (
    <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ flexGrow: 0 }}>
      <View role="group" aria-label="Filters" style={{ flexDirection: "row", gap: 6 }}>
        <Chip label="All" selected={!view} onPress={() => onView()} />
        {views.map((v, i) => (
          <Chip
            // Two filters can have the same name.
            key={`${i}/${v.name}`}
            label={v.name}
            selected={v === view}
            onPress={() => onView(v === view ? undefined : v)}
          />
        ))}
      </View>
    </ScrollView>
  );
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
