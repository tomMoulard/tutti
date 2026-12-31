import { Fragment, useEffect, useMemo, useState } from "react";
import { ScrollView, type TextInputKeyPressEvent, View } from "react-native";
import { type ActionInfo, findAction, keyLabels, keysOf } from "./actions";
import type { Chat, Network } from "./gen/tutti/v1/tutti_pb";
import { Next, Search } from "./icons";
import { Avatar, Input, Net, T, Tap, TopDialog } from "./kit";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";

/** The keys of a shortcut, as small keyboard keys. */
export function Keys(props: { keys: string }) {
  const t = useTheme();
  return (
    <View style={{ flexDirection: "row", gap: 4 }}>
      {keyLabels(props.keys).map((k) => (
        <View
          key={k}
          style={{
            minWidth: 26,
            height: 26,
            paddingHorizontal: 7,
            borderRadius: 7,
            borderWidth: 1,
            borderColor: t.edge,
            backgroundColor: t.surface,
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          <T size={13 / t.scale} weight="medium">
            {k}
          </T>
        </View>
      ))}
    </View>
  );
}

/** A lower score is better. Undefined means that the text does not match. */
export function match(text: string, query: string): number | undefined {
  const a = text.toLowerCase();
  const b = query.toLowerCase().trim();
  if (!b) return 0;
  const at = a.indexOf(b);
  if (at === 0) return 0;
  if (at > 0) return a[at - 1] === " " ? 1 : 2;
  // The letters in the same order, for example "smr" for "Sam Rivera".
  let i = 0;
  for (const c of a) if (c === b[i]) i++;
  return i === b.length ? 3 : undefined;
}

type Item = { id: string; label: string; detail: string; chat?: Chat; action?: ActionInfo; run: () => void };

/** Opens a chat or runs an action from the keyboard. */
export function Palette(props: {
  chats: Chat[];
  networks: Network[];
  actions: ActionInfo[];
  onChat: (c: Chat) => void;
  onClose: () => void;
}) {
  const t = useTheme();
  const { shortcuts } = usePrefs();
  const [query, setQuery] = useState("");
  const [at, setAt] = useState(0);
  const { chats, networks, actions, onChat } = props;
  // The dialog must not take its own actions into the list, so read them once.
  const [ready] = useState(() =>
    actions.flatMap((info) => {
      const run = info.id === "palette" ? undefined : findAction(info.id)?.run;
      return run ? [{ info, run }] : [];
    }),
  );
  const items = useMemo(() => {
    const all: Item[] = [
      ...chats.map((c) => ({
        id: `${c.target.value}`,
        label: c.title,
        detail: c.networks.map((n) => networks.find((x) => x.id === n)?.label ?? n).join(", "),
        chat: c,
        run: () => onChat(c),
      })),
      ...ready.map(({ info, run }) => ({ id: info.id, label: info.label, detail: "", action: info, run })),
    ];
    if (!query.trim()) return [...all.filter((x) => x.chat).slice(0, 5), ...all.filter((x) => x.action)];
    return all
      .flatMap((item) => {
        const score = match(item.label, query);
        return score === undefined ? [] : [{ item, score }];
      })
      .sort((a, b) => a.score - b.score)
      .map((x) => x.item)
      .slice(0, 30);
  }, [chats, networks, ready, query, onChat]);
  const selected = Math.min(at, items.length - 1);

  useEffect(() => {
    if (typeof document === "undefined") return;
    document.getElementById(`palette-${selected}`)?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  const choose = (item: Item | undefined) => {
    if (!item) return;
    props.onClose();
    // Let the dialog close first, because the action can move the focus.
    setTimeout(item.run, 0);
  };
  const onKeyPress = (e: TextInputKeyPressEvent) => {
    const { key } = e.nativeEvent;
    const move = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
    if (move) {
      e.preventDefault();
      setAt((selected + move + items.length) % Math.max(items.length, 1));
    }
    if (key === "Enter") {
      e.preventDefault();
      choose(items[selected]);
    }
  };
  return (
    <TopDialog title="Quick access" onClose={props.onClose}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          minHeight: 60,
          paddingHorizontal: 20,
          borderBottomWidth: 1,
          borderColor: t.line,
        }}
      >
        <Search color={t.muted} />
        <Input
          autoFocus
          label="Find a person or an action"
          placeholder="Find a person or an action"
          value={query}
          onChangeText={(v) => {
            setQuery(v);
            setAt(0);
          }}
          onKeyPress={onKeyPress}
          style={{
            flex: 1,
            minWidth: 0,
            paddingVertical: 16,
            fontSize: 17 * t.scale,
          }}
        />
        <Keys keys="escape" />
      </View>
      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{ padding: 8 }}>
        {items.map((item, i) => (
          <Fragment key={item.id}>
            {/* The best match is first, so a search has no groups. */}
            {!query.trim() && Boolean(item.chat) !== Boolean(items[i - 1]?.chat) && (
              <T size={13} muted style={{ paddingHorizontal: 12, paddingTop: 8, paddingBottom: 4 }}>
                {item.chat ? "Chats" : "Actions"}
              </T>
            )}
            <Tap
              id={`palette-${i}`}
              kind="list"
              corner="control"
              label={item.label}
              aria-current={i === selected ? "true" : undefined}
              onPress={() => choose(item)}
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: 12,
                minHeight: 52,
                paddingHorizontal: 12,
                paddingVertical: 6,
              }}
            >
              <View style={{ width: 32, alignItems: "center" }}>
                {item.chat ? (
                  <Avatar
                    name={item.label}
                    of={item.chat.target}
                    group={item.chat.target.case === "teamId"}
                    size={32}
                  />
                ) : item.action?.network ? (
                  <Net network={item.action.network} />
                ) : (
                  <Next size={16} color={t.muted} />
                )}
              </View>
              <View style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "baseline", gap: 10 }}>
                <T weight="medium" lines={1} style={{ flexShrink: 1 }}>
                  {item.label}
                </T>
                {item.detail !== "" && (
                  <T size={14} muted lines={1} style={{ flexShrink: 1000 }}>
                    {item.detail}
                  </T>
                )}
              </View>
              {item.action && <Keys keys={keysOf(item.action, shortcuts)} />}
            </Tap>
          </Fragment>
        ))}
        {items.length === 0 && (
          <View style={{ padding: 20, alignItems: "center" }}>
            <T muted>No person and no action has this name.</T>
          </View>
        )}
      </ScrollView>
    </TopDialog>
  );
}
