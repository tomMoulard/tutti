import { useEffect, useState } from "react";
import { ScrollView, type TextInputKeyPressEvent, View } from "react-native";
import { type ActionInfo, findAction, isSign, type Key, keyLabels, keysOf, keysOfEvent } from "./actions";
import { useLive } from "./api";
import { mainCall } from "./CallSheet";
import { deviceFont, fontStyle } from "./fonts";
import { type Chat, ChatAction, type Network, type Workflow } from "./gen/tutti/v1/tutti_pb";
import { Archive, Draft, type Icon, Next, Phone, Search, Workflow as WorkflowIcon } from "./icons";
import { Input, Net, T, Tap, TopDialog } from "./kit";
import { useDrafts } from "./Models";
import { ChatAvatar } from "./mail";
import { folded } from "./match";
import { chatKey, usePrefs } from "./prefs";
import { inWords, networksOf, offered, placeName, targetId, targetsOf } from "./targets";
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
          <T
            size={13 / t.scale}
            weight="medium"
            style={isSign(k) ? fontStyle(deviceFont, "medium") : undefined}
          >
            {k}
          </T>
        </View>
      ))}
    </View>
  );
}

/** The score of a text that has only the letters in the same order, for example "smr" for "Sam Rivera". */
const loose = 3;

/** A lower score is better. Undefined means that the text does not match. */
export function match(text: string, query: string): number | undefined {
  const a = folded(text);
  const b = folded(query).trim();
  if (!b) return 0;
  const at = a.indexOf(b);
  if (at === 0) return 0;
  if (at > 0) return a[at - 1] === " " ? 1 : 2;
  let i = 0;
  for (const c of a) if (c === b[i]) i++;
  return i === b.length ? loose : undefined;
}

type Item = {
  /** No other item has it, because the palette keeps the selected one. */
  id: string;
  label: string;
  detail?: string;
  /** The action whose keys the row shows. */
  action?: string;
  /** The keys that the row has only here. */
  keys?: string;
  icon?: Icon;
  network?: string;
  /** The next message goes to this network. */
  next?: boolean;
  chat?: Chat;
  run: () => void;
};
type Group = { title: string; items: Item[] };

const mostItems = 30;

/** The item matches with this score or a better one. */
const fits = (item: Item, query: string, worst: number) => (match(item.label, query) ?? Infinity) <= worst;

/** The items that match with this score or a better one, and the best score of them. */
function search(title: string, items: Item[], query: string, worst: number): Group & { score: number } {
  const found = items
    .flatMap((item) => {
      const score = match(item.label, query);
      return score === undefined || score > worst ? [] : [{ item, score }];
    })
    .sort((a, b) => a.score - b.score);
  return { title, items: found.slice(0, mostItems).map((x) => x.item), score: found[0]?.score ?? 9 };
}

type Does = {
  /** Opens a chat. The next message goes to `target`, and nothing leaves. */
  onChat: (c: Chat, target?: string) => void;
  onAction: (action: ChatAction, c: Chat) => void;
};

/** What the user can do with one person. Until the hub answers, the person has only their chat. */
function usePersonItems(chat: Chat | undefined, networks: Network[], does: Does): Item[] {
  const personId = chat?.target.case === "personId" ? chat.target.value : "";
  const { data } = useLive(`palette/${personId}`, [], async (hub) =>
    personId ? hub.getPersonChat({ personId, limit: 1 }) : undefined,
  );
  const canDraft = useDrafts();
  if (!chat || !data) return [];
  const addresses = data.person?.identities.filter((i) => !i.noReply) ?? [];
  const usual = targetId(
    networks.find((n) => n.id === data.defaultNetwork),
    data.defaultAccounts[data.defaultNetwork],
  );
  const reached = networksOf(networks, data.person).filter((n) => addresses.some((i) => i.network === n.id));
  const targets = targetsOf(offered(reached, [data.defaultNetwork]), (n) => ({
    detail: placeName(addresses.find((i) => i.network === n.id)),
  })).sort((a, b) => Number(b.id === usual) - Number(a.id === usual));
  const act = (action: ChatAction, id: string, label: string, icon: Icon): Item => ({
    id: `person/${id}`,
    label,
    icon,
    action: id,
    run: () => does.onAction(action, chat),
  });
  const call = mainCall(data.callOptions);
  return [
    ...targets.map((x, i) => ({
      id: `person/${x.id}`,
      label: `Send by ${inWords(x.label)}`,
      detail: [x.detail, x.from && `from ${x.from}`].filter(Boolean).join(", "),
      keys: i < 9 ? `mod+${i + 1}` : "",
      network: x.network,
      next: x.id === usual,
      run: () => does.onChat(chat, x.id),
    })),
    ...(call ? [act(ChatAction.CALL, "call", `Call by ${inWords(call.label)}`, Phone)] : []),
    ...(canDraft && targets.length > 0 ? [act(ChatAction.DRAFT, "draft", "Draft a reply", Draft)] : []),
    act(
      ChatAction.ARCHIVE,
      "archive",
      chat.flags?.archived ? "Unarchive this chat" : "Archive this chat",
      Archive,
    ),
  ];
}

/**
 * The commands that only their keys start. The filters have a number, and "send"
 * takes the text of the open chat, which a person who looks for a network does not expect.
 */
const onlyKeys = ["palette", "filter", "send"];

/** Opens a chat, or does something with its person, from the keyboard. */
export function Palette(
  props: Does & {
    chats: Chat[];
    networks: Network[];
    actions: ActionInfo[];
    /** The ones that need no message to start. */
    workflows: Workflow[];
    onRun: (w: Workflow) => void;
    onClose: () => void;
  },
) {
  const t = useTheme();
  const { shortcuts } = usePrefs();
  const [query, setQuery] = useState("");
  /** The ID of the item that the user moved to. Without one, the first item is selected. */
  const [at, setAt] = useState<string>();
  const { networks, actions } = props;
  // The dialog must not take its own actions into the list, so read them once.
  const [ready] = useState(() =>
    actions.flatMap(({ id, label, network }): Item[] => {
      const run = onlyKeys.includes(id) ? undefined : findAction(id)?.run;
      return run ? [{ id, label, network, action: id, run: () => run() }] : [];
    }),
  );
  const chats = props.chats.map((c) => ({
    id: chatKey(c),
    label: c.title,
    detail: c.networks.map((n) => networks.find((x) => x.id === n)?.label ?? n).join(", "),
    chat: c,
    run: () => props.onChat(c),
  }));
  const workflows = props.workflows.map((w) => ({
    id: w.id,
    label: `Run ${w.name} now`,
    icon: WorkflowIcon,
    of: w.target.value,
    run: () => props.onRun(w),
  }));
  const isFound = [...chats, ...ready, ...workflows].some((item) => fits(item, query, loose - 1));
  const worst = isFound ? loose - 1 : loose;
  const foundChats = search("Chats", chats, query, worst);
  const foundActions = search("Commands", ready, query, worst);
  const [best, ...others] = foundChats.items;
  const person = query.trim() && foundChats.score <= foundActions.score ? best?.chat : undefined;
  const does = usePersonItems(person, networks, props);
  const ofPerson = does.length > 0 ? person : undefined;
  const groups: Group[] = query.trim()
    ? [
        ...(ofPerson ? [{ title: ofPerson.title, items: does }] : []),
        ...[{ ...foundChats, items: ofPerson ? others : foundChats.items }, foundActions].sort(
          (a, b) => a.score - b.score,
        ),
        {
          title: "Workflows",
          items: workflows.filter(
            (w) => fits(w, query, worst) || (ofPerson && w.of === ofPerson.target.value),
          ),
        },
      ]
    : [
        { title: "Chats", items: chats.slice(0, 5) },
        { title: "Commands", items: ready },
        { title: "Workflows", items: workflows },
      ];
  const items = groups.flatMap((g) => g.items);
  // The actions of the person arrive late and go first, so a number is not enough.
  const selected = Math.max(
    items.findIndex((item) => item.id === at),
    0,
  );
  const keysFor = (item: Item) => {
    const info = actions.find((a) => a.id === item.action);
    return item.keys ?? (info ? keysOf(info, shortcuts) : "");
  };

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
    const keys = keysOfEvent(e.nativeEvent as unknown as Key);
    // The keys of a row of the person work here too. Without Ctrl or Command, a key is a part of the name.
    const pressed = keys.startsWith("mod+") && does.find((item) => keysFor(item) === keys);
    if (pressed) {
      e.preventDefault();
      return choose(pressed);
    }
    const move = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
    if (move) {
      e.preventDefault();
      setAt(items[(selected + move + items.length) % Math.max(items.length, 1)]?.id);
    }
    if (key === "Enter") {
      e.preventDefault();
      choose(items[selected]);
    }
  };
  return (
    <TopDialog title="Command palette" onClose={props.onClose}>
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
        <Search color={t.ink} />
        <Input
          autoFocus
          label="Find a person or an action"
          placeholder="Find a person or an action"
          value={query}
          onChangeText={(v) => {
            setQuery(v);
            setAt(undefined);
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
        {groups.map(
          (g) =>
            g.items.length > 0 && (
              <View key={g.title} role="group" aria-label={g.title}>
                <T size={13} muted style={{ paddingHorizontal: 12, paddingTop: 8, paddingBottom: 4 }}>
                  {g.title}
                </T>
                {g.items.map((item) => {
                  const i = items.indexOf(item);
                  return (
                    <ItemRow
                      key={item.id}
                      id={`palette-${i}`}
                      item={item}
                      keys={i === selected ? "enter" : keysFor(item)}
                      selected={i === selected}
                      onPress={() => choose(item)}
                    />
                  );
                })}
              </View>
            ),
        )}
        {items.length === 0 && (
          <View style={{ padding: 20, alignItems: "center" }}>
            <T muted>No person and no action has this name.</T>
          </View>
        )}
      </ScrollView>
    </TopDialog>
  );
}

function ItemRow(props: { id: string; item: Item; keys: string; selected: boolean; onPress: () => void }) {
  const t = useTheme();
  const { item } = props;
  const Mark = item.icon ?? Next;
  return (
    <Tap
      id={props.id}
      kind="list"
      corner="control"
      label={item.label}
      aria-current={props.selected ? "true" : undefined}
      onPress={props.onPress}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        minHeight: 52,
        paddingHorizontal: 12,
        paddingVertical: 6,
      }}
    >
      <View style={{ width: item.chat ? 32 : 22, alignItems: "center" }}>
        {item.chat ? (
          <ChatAvatar chat={item.chat} size={32} selected={props.selected} />
        ) : item.network ? (
          <Net network={item.network} next={item.next} />
        ) : (
          <Mark size={item.icon ? undefined : 16} color={item.icon ? t.ink : t.muted} />
        )}
      </View>
      <View style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "baseline", gap: 10 }}>
        <T weight="medium" lines={1} style={{ flexShrink: 1 }}>
          {item.label}
        </T>
        {item.detail && (
          <T size={14} muted lines={1} style={{ flexShrink: 1000 }}>
            {item.detail}
          </T>
        )}
      </View>
      <Keys keys={props.keys} />
    </Tap>
  );
}
