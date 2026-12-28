import { type ComponentRef, type ReactNode, useRef, useState } from "react";
import { Pressable, ScrollView, type TextInput, View } from "react-native";
import { useActions } from "./actions";
import { useAction } from "./api";
import { type Chat, ChatAction, type Network } from "./gen/tutti/v1/tutti_pb";
import { lockNow } from "./Hidden";
import {
  Analysis,
  Archive,
  Chats,
  Down,
  Fold,
  Hide,
  type Icon,
  Lock,
  More,
  Next,
  Pin,
  Plus,
  Search,
  Settings,
  Unlock,
  Workflow,
} from "./icons";
import { Keys } from "./Palette";
import { chatKey, flagOf, toggleFlag, useKept, usePrefs } from "./prefs";
import { justSwiped, Swipe, type SwipeSide } from "./Swipe";
import { useTheme } from "./theme";
import { whenShort } from "./time";
import { Avatar, Count, ErrorText, Field, IconButton, Net, type Press, T } from "./ui";

export type Place = "chats" | "workflows" | "analysis" | "settings" | "team";

const places: { id: Place; label: string; icon: Icon }[] = [
  { id: "chats", label: "Chats", icon: Chats },
  { id: "workflows", label: "Workflows", icon: Workflow },
  { id: "analysis", label: "Analysis", icon: Analysis },
  { id: "settings", label: "Settings", icon: Settings },
];

type Nav = { place: Place; waiting: number; onPlace: (p: Place) => void };

/** The navigation below the chat list. A folded list shows it as a column. */
export function NavBar(props: Nav & { column?: boolean }) {
  const t = useTheme();
  return (
    <View
      role="navigation"
      aria-label="Main"
      style={{
        flexDirection: props.column ? "column" : "row",
        alignItems: props.column ? "center" : "stretch",
        paddingVertical: 6,
        paddingHorizontal: 4,
        borderTopWidth: 1,
        borderColor: t.line,
        backgroundColor: t.panel,
      }}
    >
      {places.map((p) => {
        const on = p.id === props.place || (p.id === "chats" && props.place === "team");
        const color = on ? t.ink : t.muted;
        return (
          <Pressable
            key={p.id}
            role="button"
            aria-label={p.label}
            aria-current={on ? "page" : undefined}
            onPress={() => props.onPlace(p.id)}
            style={({ pressed, hovered }: Press) => ({
              flex: props.column ? undefined : 1,
              width: props.column ? 52 : undefined,
              minHeight: props.column ? 44 : 50,
              alignItems: "center",
              justifyContent: "center",
              gap: 2,
              borderRadius: props.column ? 14 : 10,
              backgroundColor: pressed
                ? t.pressed
                : props.column && on
                  ? t.selected
                  : hovered
                    ? t.hover
                    : "transparent",
            })}
          >
            <View>
              <p.icon color={props.column ? t.ink : color} />
              {p.id === "workflows" && props.waiting > 0 && (
                <View
                  style={{
                    position: "absolute",
                    top: -3,
                    right: -5,
                    width: 10,
                    height: 10,
                    borderRadius: 5,
                    borderWidth: 2,
                    borderColor: t.panel,
                    backgroundColor: t.ink,
                  }}
                />
              )}
            </View>
            {!props.column && (
              <T size={12} bold={on} color={color}>
                {p.label}
              </T>
            )}
          </Pressable>
        );
      })}
    </View>
  );
}

type ListProps = Nav & {
  chats: Chat[];
  networks: Network[];
  selected?: string;
  /** Undefined when the user has no passphrase. */
  lock?: "open" | "closed";
  /** The hidden chats lock again after this time. */
  minutes: number;
  onSelect: (c: Chat) => void;
  onFold?: () => void;
  onUnlock: () => void;
  onPalette: () => void;
};

function LockButton(props: Pick<ListProps, "lock" | "onUnlock">) {
  if (props.lock === "open")
    return <IconButton solid label="Lock hidden chats" icon={Unlock} onPress={lockNow} />;
  return props.lock && <IconButton label="Show hidden chats" icon={Lock} onPress={props.onUnlock} />;
}

/** The chats in the order of the screen, without the archive. */
function sections(chats: Chat[]) {
  const active = chats.filter((c) => c.lastAt && !c.flags?.archived);
  return {
    pinned: active.filter((c) => c.flags?.pinned),
    others: active.filter((c) => !c.flags?.pinned),
    archived: chats.filter((c) => c.lastAt && c.flags?.archived),
  };
}

/** The folded list: one column of people. */
export function ChatRail(props: ListProps) {
  const t = useTheme();
  const { pinned, others } = sections(props.chats);
  const label = props.waiting === 1 ? "1 message waits" : `${props.waiting} messages wait`;
  const item = (name: string, on: boolean, onPress: () => void, content: ReactNode) => (
    <Pressable
      key={name}
      role="button"
      aria-label={name}
      onPress={onPress}
      style={({ pressed, hovered }: Press) => ({
        width: 52,
        height: 52,
        borderRadius: 14,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: pressed ? t.pressed : on ? t.selected : hovered ? t.hover : "transparent",
      })}
    >
      {content}
    </Pressable>
  );
  const row = (c: Chat) => (
    <View key={chatKey(c)} role="listitem">
      {item(
        c.title,
        props.selected === chatKey(c),
        () => props.onSelect(c),
        <Avatar
          name={c.title}
          group={c.target.case === "teamId"}
          size={40}
          selected={props.selected === chatKey(c)}
        />,
      )}
    </View>
  );
  return (
    <View style={{ width: 72, borderRightWidth: 1, borderColor: t.line, backgroundColor: t.panel }}>
      <View style={{ alignItems: "center", paddingTop: 12, paddingBottom: 4 }}>
        <IconButton label="Open the chat list" icon={Fold} onPress={() => props.onFold?.()} />
        <LockButton {...props} />
      </View>
      <ScrollView
        showsVerticalScrollIndicator={false}
        contentContainerStyle={{ alignItems: "center", gap: 2 }}
      >
        {props.waiting > 0 &&
          item(
            `Assistant, ${label}`,
            false,
            () => props.onPlace("workflows"),
            <Avatar name="A I" group size={40} />,
          )}
        <View role="list" aria-label="Chats" style={{ gap: 2, alignItems: "center" }}>
          {pinned.map(row)}
          {pinned.length > 0 && others.length > 0 && (
            <View style={{ width: 28, height: 1, marginVertical: 5, backgroundColor: t.edge }} />
          )}
          {others.map(row)}
        </View>
      </ScrollView>
      <NavBar column {...props} />
    </View>
  );
}

export function ChatList(props: ListProps & { wide: boolean; error?: string }) {
  const t = useTheme();
  const { shortcuts } = usePrefs();
  const [search, setSearch] = useState("");
  const [closed, setClosed] = useKept<Record<string, boolean>>("closed-sections", { archived: true });
  const field = useRef<ComponentRef<typeof TextInput>>(null);
  const { run, error } = useAction();
  useActions([{ id: "search", run: () => field.current?.focus() }]);
  const keys = shortcuts.palette ?? "mod+k";
  const text = search.trim().toLowerCase();
  // A person without messages is not a chat yet, but a search finds them.
  const found = text ? props.chats.filter((c) => c.title.toLowerCase().includes(text)) : [];
  const { pinned, others, archived } = sections(props.chats);
  const rows = (chats: Chat[]) =>
    chats.map((c) => (
      <ChatRow
        key={chatKey(c)}
        chat={c}
        selected={props.selected === chatKey(c)}
        networks={props.networks}
        onPress={() => props.onSelect(c)}
        onFlag={(flag) => void run(() => toggleFlag(c, flag))}
      />
    ));
  const section = (id: string, title: string, chats: Chat[], emoji?: string) =>
    chats.length > 0 && (
      <>
        <SectionHead
          title={title}
          emoji={emoji}
          count={chats.length}
          closed={closed[id] ?? false}
          onPress={() => setClosed({ ...closed, [id]: !closed[id] })}
        />
        {!closed[id] && rows(chats)}
      </>
    );
  return (
    <View style={{ flex: 1, minHeight: 0, backgroundColor: props.wide ? t.panel : t.surface }}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          paddingLeft: 20,
          paddingRight: 12,
          paddingTop: props.wide ? 14 : 18,
          paddingBottom: 6,
        }}
      >
        <View style={{ flex: 1 }}>
          <T bold size={props.wide ? 20 : 26} heading>
            Tutti
          </T>
        </View>
        <LockButton {...props} />
        <IconButton label="New team" icon={Plus} onPress={() => props.onPlace("team")} />
        {props.onFold && <IconButton label="Fold the chat list" icon={Fold} onPress={props.onFold} />}
      </View>
      <View style={{ paddingHorizontal: 16, paddingBottom: 10, gap: 8 }}>
        <Field
          ref={field}
          label="Find a chat"
          hideLabel
          icon={Search}
          placeholder="Search people and teams"
          value={search}
          onChangeText={setSearch}
          right={
            <Pressable role="button" aria-label="Quick access" onPress={props.onPalette} hitSlop={8}>
              {/* A phone has no keyboard, and the user can remove the shortcut. */}
              {props.wide && keys ? <Keys keys={keys} /> : <More color={t.muted} />}
            </Pressable>
          }
        />
        <ErrorText text={props.error ?? error} />
      </View>
      <ScrollView contentContainerStyle={{ paddingHorizontal: 8, paddingBottom: 16, gap: 2 }}>
        {props.waiting > 0 && !text && (
          <Pressable
            role="button"
            aria-label="Assistant"
            onPress={() => props.onPlace("workflows")}
            style={({ hovered }: Press) => ({
              ...rowStyle,
              backgroundColor: hovered ? t.hover : "transparent",
            })}
          >
            <Avatar name="A I" group />
            <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
              <T weight="medium">Assistant</T>
              <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
                <Count value={props.waiting} />
                <T size={14} muted lines={1} style={{ flex: 1 }}>
                  {props.waiting === 1
                    ? "message waits for your approval"
                    : "messages wait for your approval"}
                </T>
              </View>
            </View>
          </Pressable>
        )}
        <View role="list" aria-label="Chats" style={{ gap: 2 }}>
          {text ? (
            rows(found)
          ) : (
            <>
              {section("pinned", "Pinned", pinned, "📌")}
              {/* One section alone does not need a title. */}
              {pinned.length > 0 ? section("others", "Everything else", others) : rows(others)}
              {section("archived", "Archived", archived)}
            </>
          )}
        </View>
        {(text ? found : [...pinned, ...others, ...archived]).length === 0 && (
          <T muted style={{ padding: 12 }}>
            {text ? "No one matches this search." : "No chats yet."}
          </T>
        )}
      </ScrollView>
      {props.lock === "open" && (
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 12,
            margin: 8,
            paddingLeft: 16,
            paddingRight: 8,
            minHeight: 52,
            borderRadius: 16,
            backgroundColor: t.ink,
          }}
        >
          <T size={14} color={t.onInk} style={{ flex: 1 }}>
            Hidden chats are visible for {props.minutes} min
          </T>
          <Pressable
            role="button"
            aria-label="Lock now"
            onPress={lockNow}
            style={{ minHeight: 44, justifyContent: "center", paddingHorizontal: 10 }}
          >
            <T size={14} bold color={t.onInk} style={{ textDecorationLine: "underline" }}>
              Lock now
            </T>
          </Pressable>
        </View>
      )}
    </View>
  );
}

function SectionHead(props: {
  title: string;
  emoji?: string;
  count: number;
  closed: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const Arrow = props.closed ? Next : Down;
  return (
    <Pressable
      role="button"
      aria-label={`${props.title} chats`}
      aria-expanded={!props.closed}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: 36,
        flexDirection: "row",
        alignItems: "center",
        gap: 7,
        marginTop: 4,
        paddingHorizontal: 10,
        borderRadius: 10,
        backgroundColor: pressed ? t.pressed : hovered ? t.hover : "transparent",
      })}
    >
      <Arrow size={14} color={t.muted} />
      {props.emoji && <T size={13}>{props.emoji}</T>}
      <T size={13} weight="medium" muted style={{ flex: 1 }}>
        {props.title}
      </T>
      {props.closed && (
        <T size={13} muted>
          {props.count}
        </T>
      )}
    </Pressable>
  );
}

const rowStyle = {
  flexDirection: "row",
  alignItems: "center",
  gap: 12,
  minHeight: 66,
  paddingHorizontal: 12,
  paddingVertical: 8,
  borderRadius: 14,
} as const;

const swipes = {
  [ChatAction.PIN]: { on: "Unpin", off: "Pin", icon: Pin },
  [ChatAction.ARCHIVE]: { on: "Unarchive", off: "Archive", icon: Archive },
  [ChatAction.HIDE]: { on: "Show", off: "Hide", icon: Hide },
} as const;

function ChatRow(props: {
  chat: Chat;
  selected: boolean;
  networks: Network[];
  onPress: () => void;
  onFlag: (flag: "pinned" | "archived" | "hidden") => void;
}) {
  const t = useTheme();
  const { chat: c } = props;
  const labels = c.networks.map((n) => props.networks.find((x) => x.id === n)?.label ?? n);
  const { compact, hidePreviews, swipeRight, swipeLeft } = usePrefs();
  const preview = hidePreviews ? "" : c.lastBody;
  const side = (action: ChatAction): SwipeSide | undefined => {
    const flag = flagOf[action];
    const look = swipes[action as keyof typeof swipes];
    if (!flag || !look) return undefined;
    return { label: c.flags?.[flag] ? look.on : look.off, icon: look.icon, run: () => props.onFlag(flag) };
  };
  return (
    <View role="listitem">
      <Swipe right={side(swipeRight)} left={side(swipeLeft)}>
        <Pressable
          role="button"
          aria-label={`${c.title}, ${labels.join(" and ")}`}
          aria-current={props.selected ? "true" : undefined}
          onPress={() => !justSwiped() && props.onPress()}
          style={({ pressed, hovered }: Press) => ({
            ...rowStyle,
            minHeight: compact ? 48 : 66,
            paddingVertical: compact ? 4 : 8,
            backgroundColor: pressed
              ? t.pressed
              : props.selected
                ? t.selected
                : hovered
                  ? t.hover
                  : "transparent",
          })}
        >
          <Avatar
            name={c.title}
            group={c.target.case === "teamId"}
            size={compact ? 34 : 46}
            selected={props.selected}
          />
          <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
              <T weight="medium" lines={1} style={{ flex: 1 }}>
                {c.title}
              </T>
              <T size={13} muted>
                {whenShort(c.lastAt)}
              </T>
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
              {(preview !== "" ? [c.lastNetwork] : c.networks).map((n) => (
                <Net key={n} network={n} size={compact ? 18 : 21} />
              ))}
              <T size={14} muted lines={1} style={{ flex: 1 }}>
                {preview || labels.join(", ")}
              </T>
            </View>
          </View>
        </Pressable>
      </Swipe>
    </View>
  );
}
