import { equals } from "@bufbuild/protobuf";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, memo, type ReactNode, useContext, useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, type TextInput, View, type ViewStyle } from "react-native";
import { keyLabels, useActions } from "./actions";
import { api, useAction, useLive } from "./api";
import { ignoreLift, onlyTouch } from "./device";
import { useHasDraft } from "./drafts";
import { type Grab, idBelow, useGrab } from "./drag";
import {
  type Chat,
  ChatAction,
  ChatSchema,
  Font,
  type FoundMessage,
  type Network,
  PullAction,
} from "./gen/tutti/v1/tutti_pb";
import { chatActions, rowPrefix } from "./gestures";
import { lockNow } from "./Hidden";
import {
  Analysis,
  ArrowDown,
  Bell,
  Chats,
  Down,
  Draft,
  Fold,
  type Icon,
  Lock,
  More,
  Mute,
  Next,
  Group as People,
  Person,
  Phone,
  Plus,
  Search,
  Send,
  Settings,
  Thread,
  Unlock,
  Workflow,
} from "./icons";
import { MergeCard, MergeSheet } from "./Merge";
import { PeopleAvatar } from "./mail";
import { isNumber } from "./NewChat";
import { atOnce, Near, NearList } from "./near";
import { Keys } from "./Palette";
import { chatKey, flagOf, PrefsContext, useKept, usePrefs, vibrate } from "./prefs";
import {
  allGroups,
  type Group,
  groupChats,
  moveGroup,
  orderOf,
  others,
  putChat,
  type Sections,
  SectionsSheet,
} from "./Sections";
import { everything, LockedSpace, NotSentElsewhere, SpaceQuestion, SpaceTitle, useSpaces } from "./Spaces";
import { justSwiped, Swipe, type SwipeSide } from "./Swipe";
import { type Theme, useTheme } from "./theme";
import { whenShort } from "./time";
import {
  Avatar,
  Badge,
  Chip,
  Count,
  ErrorText,
  Field,
  IconButton,
  MenuRow,
  Net,
  Popover,
  type Press,
  T,
  useAnchor,
} from "./ui";
import { readView } from "./viewRule";

export type Place =
  | "chats"
  | "assistant"
  | "threads"
  | "activity"
  | "calls"
  | "workflows"
  | "analysis"
  | "settings"
  | "team"
  | "new"
  | "contact";

const places: { id: Place; label: string; icon: Icon }[] = [
  { id: "chats", label: "Chats", icon: Chats },
  { id: "activity", label: "Activity", icon: Bell },
  { id: "workflows", label: "Workflows", icon: Workflow },
  { id: "analysis", label: "Analysis", icon: Analysis },
  { id: "settings", label: "Settings", icon: Settings },
];

type Nav = {
  place: Place;
  /** The messages that wait for an approval. */
  waiting: number;
  /** The new lines in the activity. */
  news: number;
  onPlace: (p: Place) => void;
};

const inChats = (p: Place) => ["chats", "team", "new", "assistant", "threads", "calls"].includes(p);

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
        const on = p.id === props.place || (p.id === "chats" && inChats(props.place));
        const dot = (p.id === "workflows" && props.waiting > 0) || (p.id === "activity" && props.news > 0);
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
              {dot && (
                <View
                  {...{ dataSet: { dot: p.id } }}
                  style={{
                    position: "absolute",
                    top: -2,
                    right: -5,
                    width: 12,
                    height: 12,
                    borderRadius: 6,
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
  /** Runs a gesture on a chat. */
  onAction: (action: ChatAction, chat: Chat) => void;
  /** Puts files in the message field of a chat. Nothing leaves. */
  onFiles: (chat: Chat, files: File[]) => void;
  chats: Chat[];
  sections: Sections;
  /** The threads with new replies. */
  newThreads: number;
  /** The missed calls that are new. */
  newCalls: number;
  /** The time of the newest message that waits for an approval. */
  waitsAt?: Timestamp;
  onMessage: (m: FoundMessage) => void;
  /** The user wants to write to a phone number. */
  onNumber: (phone: string) => void;
  networks: Network[];
  selected?: string;
  /** Undefined when the user has no passphrase. */
  lock?: "open" | "closed";
  /** The hidden chats lock again after this time. */
  minutes: number;
  onSelect: (c: Chat) => void;
  onFold?: () => void;
  onUnlock: () => void;
  /** Opens the page of the spaces. */
  onSpaces: () => void;
  onPalette: () => void;
  /** The user looks at the list now, so it must not move. */
  onLook?: (looks: boolean) => void;
};

function LockButton(props: Pick<ListProps, "lock" | "onUnlock">) {
  if (props.lock === "open")
    return <IconButton solid label="Lock hidden chats" icon={Unlock} onPress={lockNow} />;
  return props.lock && <IconButton label="Show hidden chats" icon={Lock} onPress={props.onUnlock} />;
}

/** The folded list: one column of people. */
export function ChatRail(props: ListProps) {
  const t = useTheme();
  const { hideFoldedChats } = useContext(PrefsContext);
  const { notSent } = useSpaces();
  const groups = groupChats(props.chats, props.sections).filter((g) => g.id !== "archived");
  const label = props.waiting === 1 ? "1 message waits" : `${props.waiting} messages wait`;
  const item = (name: string, on: boolean, onPress: () => void, content: ReactNode, height = 52) => (
    <Pressable
      key={name}
      role="button"
      aria-label={name}
      onPress={onPress}
      style={({ pressed, hovered }: Press) => ({
        width: 52,
        height,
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
        <>
          <ChatAvatar chat={c} size={40} selected={props.selected === chatKey(c)} />
          <RailBadge value={c.flags?.muted ? 0 : c.unread} failed={c.failed} />
        </>,
      )}
    </View>
  );
  const more = (value: number) => (value > 0 ? `, ${value} new` : "");
  return (
    <View style={{ width: 72, borderRightWidth: 1, borderColor: t.line, backgroundColor: t.panel }}>
      <View style={{ alignItems: "center", paddingTop: 12, paddingBottom: 4 }}>
        <IconButton label="Open the chat list" icon={Fold} onPress={() => props.onFold?.()} />
        <View>
          <SpaceTitle folded onSettings={props.onSpaces} />
          <RailBadge value={0} failed={notSent.length > 0} />
        </View>
        <LockButton {...props} />
      </View>
      <ScrollView
        showsVerticalScrollIndicator={false}
        contentContainerStyle={{ alignItems: "center", gap: 2 }}
      >
        {item(
          props.waiting > 0 ? `Assistant, ${label}` : "Assistant",
          props.place === "assistant",
          () => props.onPlace("assistant"),
          <>
            <Avatar name="Assistant" short="Ai" group size={40} selected={props.place === "assistant"} />
            <RailBadge value={props.waiting} />
          </>,
        )}
        {item(
          `Threads${more(props.newThreads)}`,
          props.place === "threads",
          () => props.onPlace("threads"),
          <>
            <Thread color={t.ink} />
            <RailBadge value={props.newThreads} />
          </>,
          44,
        )}
        {item(
          `Activity${more(props.news)}`,
          props.place === "activity",
          () => props.onPlace("activity"),
          <>
            <Bell color={t.ink} />
            <RailBadge value={props.news} />
          </>,
          44,
        )}
        {item(
          props.newCalls > 0 ? `Calls, ${props.newCalls} missed` : "Calls",
          props.place === "calls",
          () => props.onPlace("calls"),
          <>
            <Phone color={t.ink} />
            <RailBadge value={props.newCalls} />
          </>,
          44,
        )}
        <View role="list" aria-label="Chats" style={{ gap: 2, alignItems: "center" }}>
          {groups.map((g) => (
            <View key={g.id} style={{ gap: 2, alignItems: "center" }}>
              {!hideFoldedChats && (
                <View style={{ width: 28, height: 1, marginVertical: 5, backgroundColor: t.edge }} />
              )}
              {!hideFoldedChats && g.chats.map(row)}
            </View>
          ))}
        </View>
      </ScrollView>
      <NavBar column {...props} />
    </View>
  );
}

/** The mark on a folded chat. It is smaller than a badge of the list. */
function RailBadge(props: { value: number; failed?: boolean }) {
  const t = useTheme();
  if (props.value === 0 && !props.failed) return null;
  return (
    <View
      style={{
        position: "absolute",
        top: 2,
        right: 2,
        borderRadius: 9,
        // The ring keeps the mark apart from a photo.
        boxShadow: `0 0 0 2px ${t.panel}`,
      }}
    >
      {props.failed ? (
        <FailedMark />
      ) : (
        <View
          style={{
            minWidth: 18,
            height: 18,
            paddingHorizontal: 5,
            borderRadius: 9,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: t.ink,
          }}
        >
          <T size={11 / t.scale} bold color={t.onInk} style={{ lineHeight: 18 }}>
            {props.value > 99 ? "99+" : props.value}
          </T>
        </View>
      )}
    </View>
  );
}

/** The icon of a search field. */
const SearchMark: Icon = (props) => (
  <View style={{ marginRight: 2 }}>
    <Search {...props} size={18} />
  </View>
);

/** Tells if the text of the search field and the keys have a place side by side. */
function keysFit(keys: string, listWidth: number, t: Theme): boolean {
  const caps = keyLabels(keys).reduce((sum, k) => sum + Math.max(30, 20 + 7 * k.length), 0);
  // The letters of the monospace font are wider.
  const text = (t.font === Font.MONO ? 236 : 204) * t.scale;
  return listWidth - 92 - caps >= text;
}

export function ChatList(props: ListProps & { wide: boolean; error?: string }) {
  const t = useTheme();
  const { shortcuts, views, findHidden } = usePrefs();
  const { listWidth } = useContext(PrefsContext);
  const [viewName, setViewName] = useKept("view", "");
  const view = views.find((v) => v.name === viewName);
  const [search, setSearch] = useState("");
  const [closed, setClosed] = useKept<Record<string, boolean>>("closed-sections", { archived: true });
  const field = useRef<ComponentRef<typeof TextInput>>(null);
  const { run, error } = useAction();
  useActions([{ id: "search", run: () => field.current?.focus() }]);
  const keys = shortcuts.palette ?? "mod+k";
  const text = search.trim().toLowerCase();
  const byNumber = isNumber(text) && props.networks.some((n) => n.canFindNumbers);
  const add = useAnchor();
  const startNew = (to: Place) => {
    add.close();
    props.onPlace(to);
  };
  // A person without messages is not a chat yet, but a search finds them.
  const found = text
    ? props.chats.filter((c) => named(c).includes(text) && (findHidden || !c.flags?.hidden))
    : [];
  const test = view && readView(view.query).test;
  const { dragMerges, dropFiles, onChat, pullDown } = usePrefs();
  const [drag, setDrag] = useState<{ chat: Chat; from: string; over?: string; merge?: Chat }>();
  const [merge, setMerge] = useState<{ from: Chat; into: Chat }>();
  // The mouse waits above a chat before a merge, because each place of a section has a chat.
  const waits = useRef<{ key?: string; timer?: ReturnType<typeof setTimeout>; into?: Chat }>({});
  const [filesOver, setFilesOver] = useState<string>();
  const [organize, setOrganize] = useState<string>();
  const ghost = useRef<ComponentRef<typeof View>>(null);
  const whole = useRef<ComponentRef<typeof View>>(null);
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const top = useRef(0);
  const doors = { props, onChat, dropFiles, pullDown };
  const latest = useRef(doors);
  latest.current = doors;
  useEffect(() => {
    const el = whole.current as unknown as HTMLElement | null;
    if (typeof el?.addEventListener !== "function") return;
    const chatAt = (x: number, y: number) => {
      const key = idBelow({ x, y }, rowPrefix);
      return latest.current.props.chats.find((c) => chatKey(c) === key);
    };
    const onDown = (e: MouseEvent) => {
      // The browser scrolls with the middle button.
      if (e.button === 1 && chatAt(e.clientX, e.clientY)) e.preventDefault();
    };
    const onMiddle = (e: MouseEvent) => {
      const chat = e.button === 1 ? chatAt(e.clientX, e.clientY) : undefined;
      if (!chat) return;
      e.preventDefault();
      latest.current.props.onAction(latest.current.onChat.middle, chat);
    };
    const onOver = (e: DragEvent) => {
      if (!latest.current.dropFiles || !e.dataTransfer?.types.includes("Files")) return;
      e.preventDefault();
      const chat = chatAt(e.clientX, e.clientY);
      setFilesOver(chat && chatKey(chat));
    };
    const onLeave = () => setFilesOver(undefined);
    const onDrop = (e: DragEvent) => {
      setFilesOver(undefined);
      const files = [...(e.dataTransfer?.files ?? [])];
      if (!latest.current.dropFiles || files.length === 0) return;
      e.preventDefault();
      const chat = chatAt(e.clientX, e.clientY);
      if (chat) latest.current.props.onFiles(chat, files);
    };
    let from: Touch | undefined;
    const onStart = (e: TouchEvent) => {
      from = e.touches.length === 1 && top.current <= 0 ? e.touches[0] : undefined;
    };
    const onEnd = (e: TouchEvent) => {
      const to = e.changedTouches[0];
      if (!from || !to || e.touches.length > 0) return;
      const down = to.clientY - from.clientY;
      const pulled = down > 90 && down > 2 * Math.abs(to.clientX - from.clientX);
      from = undefined;
      if (!pulled || latest.current.pullDown === PullAction.NONE) return;
      if (latest.current.pullDown === PullAction.QUICK_ACCESS) latest.current.props.onPalette();
      else field.current?.focus();
    };
    const all = Object.entries({
      mousedown: onDown,
      auxclick: onMiddle,
      dragover: onOver,
      dragleave: onLeave,
      drop: onDrop,
      touchstart: onStart,
      touchend: onEnd,
    }) as [string, EventListener][];
    for (const [name, f] of all) el.addEventListener(name, f);
    return () => {
      for (const [name, f] of all) el.removeEventListener(name, f);
    };
  }, []);
  const { onLook } = props;
  const tell = useRef(onLook);
  tell.current = onLook;
  const away = useRef(false); // On a phone, the list is not at its top.
  useEffect(() => {
    const el = whole.current as unknown as HTMLElement | null;
    if (typeof el?.addEventListener !== "function") return;
    const start = () => tell.current?.(true);
    const end = () => tell.current?.(away.current);
    el.addEventListener("mouseenter", start);
    el.addEventListener("mouseleave", end);
    return () => {
      el.removeEventListener("mouseenter", start);
      el.removeEventListener("mouseleave", end);
      tell.current?.(false);
    };
  }, []);
  const groups = allGroups(
    test ? props.chats.filter((c) => test(c, props.sections.sections)) : props.chats,
    props.sections,
    // An empty section shows its title while a chat looks for a place.
  ).filter((g) => g.chats.length > 0 || (drag && g.id !== "archived"));
  const grabOf = (chat: Chat, from: string): Grab => ({
    row: true,
    onStart: () => setDrag({ chat, from }),
    onMove: (at) => {
      moveTo(ghost.current, at);
      const over = idBelow(at, dropPrefix);
      const key = idBelow(at, rowPrefix);
      if (waits.current.key !== key) {
        clearTimeout(waits.current.timer);
        const into = props.chats.find((c) => chatKey(c) === key);
        const people = chat.target.case === "personId" && into?.target.case === "personId";
        const other = into && chatKey(into) !== chatKey(chat);
        setDrag((now) => now && { ...now, merge: undefined });
        waits.current = {
          key,
          timer:
            dragMerges && people && other
              ? setTimeout(() => {
                  waits.current.into = into;
                  setDrag((now) => now && { ...now, merge: into });
                }, 600)
              : undefined,
        };
      }
      setDrag((now) => (now && now.over !== over ? { ...now, over } : now));
    },
    onEnd: (at) => {
      const to = at && idBelow(at, dropPrefix);
      const { timer, into } = waits.current;
      clearTimeout(timer);
      waits.current = {};
      setDrag(undefined);
      if (at && into) setMerge({ from: chat, into });
      else if (to && to !== from) void run(() => putChat(chat, to));
    },
  });
  const order = orderOf(props.sections);
  const { open, spaces, isLocked, go } = useSpaces();
  // A search is in the open space, until the user asks for all of them.
  const [everywhere, setEverywhere] = useState(false);
  if (everywhere && !text) setEverywhere(false);
  const messages = useSearch(text, everywhere);
  const elsewhere = useOtherChats(everywhere, props.chats).filter((c) => named(c).includes(text));
  const openChat = (c: Chat) => {
    if (elsewhere.includes(c)) go(everything, () => props.onSelect(c));
    else props.onSelect(c);
  };
  const openMessage = (m: FoundMessage) => {
    const account = m.message?.accountId ?? "";
    if (!everywhere || !open || open.accountIds.includes(account)) return props.onMessage(m);
    const space = spaces.find((s) => s.accountIds.includes(account));
    go(space?.id ?? everything, () => props.onMessage(m));
  };
  // A row draws again only when its chat changes. So its functions stay the
  // same for ever, and call what the list has now.
  const now = useRef({ grabOf, onSelect: openChat, onAction: props.onAction });
  now.current = { grabOf, onSelect: openChat, onAction: props.onAction };
  const fixed = useRef<Pick<RowProps, "grabOf" | "onPress" | "onAction">>({
    grabOf: (chat, from) => ({
      row: true,
      onStart: (at) => now.current.grabOf(chat, from).onStart(at),
      onMove: (at, first) => now.current.grabOf(chat, from).onMove(at, first),
      onEnd: (at) => now.current.grabOf(chat, from).onEnd(at),
    }),
    onPress: (chat) => now.current.onSelect(chat),
    onAction: (action, chat) => now.current.onAction(action, chat),
  }).current;
  const today = new Date().toDateString();
  const height = rowHeight(usePrefs());
  const rows = (chats: Chat[], from?: string) =>
    chats.map((c, i) => (
      <Near key={chatKey(c)} now={i < atOnce} height={height}>
        <ChatRow
          chat={c}
          selected={props.selected === chatKey(c)}
          networks={props.networks}
          from={from && from !== "archived" && from !== "hidden" ? from : undefined}
          lifted={drag !== undefined && chatKey(drag.chat) === chatKey(c)}
          below={(drag?.merge && chatKey(drag.merge) === chatKey(c)) || filesOver === chatKey(c)}
          today={today}
          {...fixed}
        />
      </Near>
    ));
  const group = (g: Group, title: boolean) => {
    const at = order.indexOf(g.id);
    const over = drag && drag.over === g.id && drag.from !== g.id;
    return (
      <View
        key={g.id}
        id={g.id === "archived" || g.id === "hidden" ? undefined : `${dropPrefix}${g.id}`}
        style={{ gap: 2, borderRadius: 14, boxShadow: over ? `inset 0 0 0 2px ${t.ink}` : undefined }}
      >
        {title && (
          <SectionHead
            group={g}
            closed={closed[g.id] ?? false}
            onPress={() => setClosed({ ...closed, [g.id]: !closed[g.id] })}
            onUp={at > 0 ? () => void run(() => moveGroup(props.sections, g.id, -1)) : undefined}
            onDown={
              at >= 0 && at < order.length - 1
                ? () => void run(() => moveGroup(props.sections, g.id, 1))
                : undefined
            }
            onOrganize={() => setOrganize(g.id)}
          />
        )}
        {!closed[g.id] && rows(g.chats, g.id)}
      </View>
    );
  };
  return (
    <View ref={whole} style={{ flex: 1, minHeight: 0, backgroundColor: props.wide ? t.panel : t.surface }}>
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
        <SpaceTitle onSettings={props.onSpaces} />
        <LockButton {...props} />
        <View ref={add.ref}>
          <IconButton label="New" icon={Plus} onPress={add.open} />
        </View>
        {add.anchor && (
          <Popover anchor={add.anchor} label="New" width={220} onClose={add.close}>
            <MenuRow label="New chat" left={<Chats color={t.ink} />} onPress={() => startNew("new")} />
            <MenuRow
              label="New contact"
              left={<Person color={t.ink} />}
              onPress={() => startNew("contact")}
            />
            <MenuRow label="New team" left={<People color={t.ink} />} onPress={() => startNew("team")} />
          </Popover>
        )}
        {props.onFold && <IconButton label="Fold the chat list" icon={Fold} onPress={props.onFold} />}
      </View>
      <View style={{ paddingHorizontal: 16, paddingBottom: 10, gap: 8 }}>
        <Field
          ref={field}
          label="Find a chat"
          hideLabel
          icon={SearchMark}
          placeholder="Search people and messages"
          value={search}
          onChangeText={setSearch}
          right={
            <Pressable role="button" aria-label="Quick access" onPress={props.onPalette} hitSlop={8}>
              {/* A phone has no keyboard, and the user can remove the shortcut. */}
              {props.wide && keys && keysFit(keys, listWidth || 344, t) ? (
                <Keys keys={keys} />
              ) : (
                <More color={t.muted} />
              )}
            </Pressable>
          }
        />
        {views.length > 0 && !text && (
          <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ flexGrow: 0 }}>
            <View role="group" aria-label="Filters" style={{ flexDirection: "row", gap: 6 }}>
              <Chip label="All" selected={!view} onPress={() => setViewName("")} />
              {views.map((v, i) => (
                <Chip
                  // Two filters can have the same name.
                  key={`${i}/${v.name}`}
                  label={v.name}
                  selected={v === view}
                  onPress={() => setViewName(v === view ? "" : v.name)}
                />
              ))}
            </View>
          </ScrollView>
        )}
        <ErrorText text={props.error ?? error} />
      </View>
      <ScrollView
        ref={scroll}
        scrollEventThrottle={100}
        // The page must not load again when the user pulls the list.
        style={{ overscrollBehavior: "contain" } as ViewStyle}
        onScroll={({ nativeEvent: e }) => {
          top.current = e.contentOffset.y;
          away.current = !props.wide && e.contentOffset.y > 40;
          if (!props.wide) onLook?.(away.current);
        }}
        contentContainerStyle={{ paddingHorizontal: 8, paddingBottom: 16, gap: 2 }}
      >
        {!text && (
          <>
            <PlaceRow
              label="Assistant"
              tall
              time={props.waiting > 0 ? whenShort(props.waitsAt) : ""}
              on={props.place === "assistant"}
              left={<Avatar name="Assistant" short="Ai" group selected={props.place === "assistant"} />}
              onPress={() => props.onPlace("assistant")}
            >
              {props.waiting > 0 && (
                <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
                  <Count value={props.waiting} />
                  <T size={14} muted lines={1} style={{ flex: 1 }}>
                    {props.waiting === 1
                      ? "message waits for your approval"
                      : "messages wait for your approval"}
                  </T>
                  <View style={{ width: 24 }} />
                </View>
              )}
            </PlaceRow>
            <PlaceRow
              label="Threads"
              on={props.place === "threads"}
              left={<Thread color={t.ink} />}
              badge={props.newThreads}
              onPress={() => props.onPlace("threads")}
            />
            <PlaceRow
              label="Activity"
              on={props.place === "activity"}
              left={<Bell color={t.ink} />}
              badge={props.news}
              onPress={() => props.onPlace("activity")}
            />
            <PlaceRow
              label="Calls"
              on={props.place === "calls"}
              left={<Phone color={t.ink} />}
              badge={props.newCalls}
              onPress={() => props.onPlace("calls")}
            />
          </>
        )}
        <NearList scroll={scroll}>
          <View role="list" aria-label="Chats" style={{ gap: 2 }}>
            {text ? (
              rows([...found, ...elsewhere])
            ) : (
              <>
                {/* One section alone does not need a title. */}
                {groups.map((g) => group(g, g.id !== others || groups[0] !== g))}
              </>
            )}
          </View>
        </NearList>
        {byNumber && (
          <PlaceRow
            label={`Write to ${text}`}
            on={false}
            left={<Plus color={t.ink} />}
            onPress={() => props.onNumber(text)}
          />
        )}
        {messages.length > 0 && (
          <View role="list" aria-label="Found messages" style={{ gap: 2 }}>
            <T size={13} weight="medium" muted style={{ paddingHorizontal: 12, paddingVertical: 8 }}>
              Messages
            </T>
            {messages.map((m) => (
              <FoundRow key={m.message?.id} found={m} onPress={() => openMessage(m)} />
            ))}
          </View>
        )}
        {text !== "" && open && !everywhere && (
          <PlaceRow
            label={spaces.length === 2 ? "Search both spaces" : "Search all the spaces"}
            on={false}
            left={<Search color={t.ink} />}
            onPress={() => setEverywhere(true)}
          />
        )}
        {isLocked(open) ? (
          <LockedSpace />
        ) : (
          !byNumber &&
          (text ? [...found, ...elsewhere, ...messages] : groups).length === 0 && (
            <T muted style={{ padding: 12 }}>
              {text
                ? "Nothing matches this search."
                : view
                  ? "No chat matches this filter."
                  : "No chats yet."}
            </T>
          )
        )}
      </ScrollView>
      <SpaceQuestion />
      <NotSentElsewhere />
      {!text && <MergeCard networks={props.networks} />}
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
            borderRadius: t.radius,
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
      {drag && (
        <View
          ref={ghost}
          aria-hidden
          style={
            {
              position: "fixed",
              top: 0,
              left: 0,
              zIndex: 10,
              pointerEvents: "none",
              flexDirection: "row",
              alignItems: "center",
              gap: 8,
              maxWidth: 260,
              padding: 6,
              paddingRight: 14,
              borderRadius: 14,
              backgroundColor: t.surface,
              boxShadow: `0 0 0 2px ${t.ink}, 0 8px 24px ${t.shadow}`,
              opacity: 0, // Until the first move gives its place.
            } as unknown as ViewStyle
          }
        >
          <Avatar
            name={drag.chat.title}
            of={drag.chat.target}
            group={drag.chat.target.case === "teamId"}
            size={32}
          />
          <T size={14} weight="medium" lines={1} style={{ flexShrink: 1 }}>
            {drag.merge ? `Merge with ${drag.merge.title}` : drag.chat.title}
          </T>
        </View>
      )}
      {merge && (
        <MergeSheet
          person={{ id: merge.into.target.value ?? "", name: merge.into.title }}
          with={[merge.from.target.value ?? ""]}
          networks={props.networks}
          onClose={() => setMerge(undefined)}
        />
      )}
      {organize && (
        <SectionsSheet
          chats={props.chats}
          networks={props.networks}
          start={organize}
          onClose={() => setOrganize(undefined)}
        />
      )}
    </View>
  );
}

const dropPrefix = "chats-of-";

/** Moves the label of a dragged chat without a new render of the list. */
function moveTo(view: unknown, at: { x: number; y: number }) {
  const style = (view as HTMLElement | null)?.style;
  if (!style) return;
  style.transform = `translate(${at.x + 12}px, ${at.y - 22}px)`;
  style.opacity = "1";
}

/** A page above the chats. */
function PlaceRow(props: {
  label: string;
  on: boolean;
  left: ReactNode;
  badge?: number;
  /** As high as a chat, with a time and a second line. */
  tall?: boolean;
  time?: string;
  onPress: () => void;
  children?: ReactNode;
}) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={props.label}
      aria-current={props.on ? "page" : undefined}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        ...rowStyle,
        minHeight: props.tall ? 66 : 52,
        paddingVertical: props.tall ? 8 : 4,
        backgroundColor: pressed ? t.pressed : props.on ? t.selected : hovered ? t.hover : "transparent",
      })}
    >
      <View style={{ width: 46, alignItems: "center" }}>{props.left}</View>
      <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
          <T weight={props.tall ? "medium" : "semibold"} lines={1} style={{ flex: 1 }}>
            {props.label}
          </T>
          {props.time ? (
            <T size={13} muted>
              {props.time}
            </T>
          ) : null}
        </View>
        {props.children}
      </View>
      <Badge value={props.badge ?? 0} />
    </Pressable>
  );
}

/** Finds the text in all the messages, a moment after the last key. */
function useSearch(text: string, allSpaces: boolean): FoundMessage[] {
  const [found, setFound] = useState<{ text: string; messages: FoundMessage[] }>();
  useEffect(() => {
    if (text.length < 2) return;
    let current = true;
    const timer = setTimeout(() => {
      api.searchMessages({ query: text, allSpaces }).then(
        (r) => current && setFound({ text, messages: r.messages }),
        () => undefined, // The hub is not there. The list says it.
      );
    }, 200);
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [text, allSpaces]);
  return text.length > 1 && found ? found.messages : [];
}

/** The chats that the open space does not show, when the user asks for them. */
function useOtherChats(wanted: boolean, chats: Chat[]): Chat[] {
  const { data } = useLive(`chats-of-all/${wanted}`, [], async (hub) =>
    wanted ? hub.listChats({ allSpaces: true }) : undefined,
  );
  const here = new Set(chats.map(chatKey));
  return (data?.chats ?? []).filter((c) => !here.has(chatKey(c)));
}

function FoundRow(props: { found: FoundMessage; onPress: () => void }) {
  const t = useTheme();
  const { message: m, title } = props.found;
  if (!m) return null;
  const files = m.attachments.map((a) => a.name).join(", ");
  return (
    <View role="listitem">
      <Pressable
        role="button"
        aria-label={`${title}: ${m.body || files}`}
        onPress={props.onPress}
        style={({ pressed, hovered }: Press) => ({
          gap: 2,
          paddingHorizontal: 12,
          paddingVertical: 8,
          borderRadius: 14,
          backgroundColor: pressed ? t.pressed : hovered ? t.hover : "transparent",
        })}
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
          {m.network !== "" && <Net network={m.network} size={18} />}
          <T size={14} weight="medium" lines={1} style={{ flex: 1 }}>
            {title}
          </T>
          <T size={13} muted>
            {whenShort(m.sentAt)}
          </T>
        </View>
        <T size={14} muted lines={2}>
          {m.fromMe ? "You: " : ""}
          {m.body || files}
        </T>
      </Pressable>
    </View>
  );
}

function SectionHead(props: {
  group: Group;
  closed: boolean;
  onPress: () => void;
  /** Absent when the section cannot move there. */
  onUp?: () => void;
  onDown?: () => void;
  onOrganize: () => void;
}) {
  const t = useTheme();
  const { group: g, closed } = props;
  const menu = useAnchor();
  const Arrow = closed ? Next : Down;
  const quiet = g.id === "archived"; // The user put these chats away.
  const unread = quiet ? 0 : g.chats.reduce((n, c) => n + (c.flags?.muted ? 0 : c.unread), 0);
  const failed = !quiet && g.chats.some((c) => c.failed);
  const news = `${failed ? ", not sent" : ""}${unread > 0 ? `, ${unread} unread` : ""}`;
  const act = (run: () => void) => () => {
    menu.close();
    run();
  };
  return (
    <View style={{ flexDirection: "row", alignItems: "center", marginTop: 4 }}>
      <Pressable
        role="button"
        aria-label={`${g.title} chats${closed ? news : ""}`}
        aria-expanded={!closed}
        onPress={props.onPress}
        style={({ pressed, hovered }: Press) => ({
          flex: 1,
          minWidth: 0,
          minHeight: 36,
          flexDirection: "row",
          alignItems: "center",
          gap: 7,
          paddingLeft: 10,
          paddingRight: 6,
          borderRadius: 10,
          backgroundColor: pressed ? t.pressed : hovered ? t.hover : "transparent",
        })}
      >
        <Arrow size={14} color={t.muted} />
        {g.emoji ? <T size={13}>{g.emoji}</T> : null}
        <T size={13} weight="medium" muted lines={1} style={{ flex: 1 }}>
          {g.title}
        </T>
        {closed && failed && <FailedMark />}
        {closed && <Badge value={unread} />}
        {closed && !failed && unread === 0 && (
          <T size={13} muted>
            {g.chats.length}
          </T>
        )}
      </Pressable>
      {!quiet && (
        <View ref={menu.ref} {...{ dataSet: { reveal: "" } }}>
          <IconButton quiet label={`Menu of ${g.title}`} icon={More} size={36} onPress={menu.open} />
        </View>
      )}
      {menu.anchor && (
        <Popover anchor={menu.anchor} label={g.title} width={230} onClose={menu.close}>
          {props.onUp && <MenuRow label="Move up" left={<Send color={t.ink} />} onPress={act(props.onUp)} />}
          {props.onDown && (
            <MenuRow label="Move down" left={<ArrowDown color={t.ink} />} onPress={act(props.onDown)} />
          )}
          <MenuRow
            label="Organize sections"
            left={<Settings color={t.ink} />}
            onPress={act(props.onOrganize)}
          />
        </Popover>
      )}
    </View>
  );
}

/** A message of the closed section was not sent. */
function FailedMark() {
  const t = useTheme();
  return (
    <View
      style={{
        width: 18,
        height: 18,
        borderRadius: 9,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: t.dangerFill,
      }}
    >
      <T size={12 / t.scale} bold color="#FFFFFF" style={{ lineHeight: 18 }}>
        !
      </T>
    </View>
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

/** All the names of a chat, for the search. */
const named = (c: Chat) => [c.title, ...c.people, c.subject].join(" ").toLowerCase();

function ChatAvatar(props: { chat: Chat; size: number; selected: boolean }) {
  const { chat: c, ...look } = props;
  return c.people.length > 1 ? (
    <PeopleAvatar names={c.people} ids={c.peopleIds} {...look} />
  ) : (
    <Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} {...look} />
  );
}

// A finger needs more place than a mouse.
const rowHeight = (p: { compact: boolean; roomy: boolean }) =>
  p.compact ? (onlyTouch() ? 44 : 36) : p.roomy ? 82 : 66;

type RowProps = {
  chat: Chat;
  selected: boolean;
  networks: Network[];
  /** The section of the chat, when the mouse can take the chat to a different one. */
  from?: string;
  grabOf: (chat: Chat, from: string) => Grab;
  /** True while the mouse has the chat. */
  lifted?: boolean;
  onPress: (chat: Chat) => void;
  /** The mouse holds another chat above this one, or files. */
  below?: boolean;
  onAction: (action: ChatAction, chat: Chat) => void;
  /** The day of the device. A different day shows other times. */
  today: string;
};

/** The functions of a row never change, so only what the row shows counts. */
const sameRow = (a: RowProps, b: RowProps) =>
  a.selected === b.selected &&
  a.networks === b.networks &&
  a.from === b.from &&
  a.today === b.today &&
  !a.lifted === !b.lifted &&
  !a.below === !b.below &&
  (a.chat === b.chat || equals(ChatSchema, a.chat, b.chat));

const ChatRow = memo(function ChatRow(props: RowProps) {
  const t = useTheme();
  const { chat: c } = props;
  const onAction = (action: ChatAction) => props.onAction(action, c);
  const grab = useGrab<ComponentRef<typeof View>>(props.from ? props.grabOf(c, props.from) : undefined);
  const labels = c.networks.map((n) => props.networks.find((x) => x.id === n)?.label ?? n);
  const { compact, roomy, hidePreviews, longPreviews, showDrafts } = usePrefs();
  const { onChat, times, trackpad, hoverActions } = usePrefs();
  const [over, setOver] = useState(false);
  const acts = over && hoverActions && !props.lifted;
  const hasDraft = useHasDraft(c.target.value ?? "") && showDrafts;
  const preview = hidePreviews ? "" : c.subject || `${c.lastSender && `${c.lastSender}: `}${c.lastBody}`;
  // A message to many people has no network of its own.
  const network = c.subject ? "email" : c.lastNetwork;
  const nameOf = (action: ChatAction) => {
    const look = chatActions[action];
    const flag = flagOf[action];
    return (flag && c.flags?.[flag] ? look?.on : undefined) ?? look?.label ?? "";
  };
  const side = (action: ChatAction): SwipeSide | undefined => {
    const look = chatActions[action];
    return look && { label: nameOf(action), icon: look.icon, run: () => onAction(action) };
  };
  return (
    <View
      ref={grab}
      id={`${rowPrefix}${chatKey(c)}`}
      role="listitem"
      onPointerEnter={(e) => setOver(e.nativeEvent.pointerType === "mouse")}
      onPointerLeave={() => setOver(false)}
      style={{
        opacity: props.lifted ? 0.4 : 1,
        borderRadius: compact ? 9 : 14,
        boxShadow: props.below ? `inset 0 0 0 2px ${t.ink}` : undefined,
      }}
    >
      <Swipe
        trackpad={trackpad}
        right={side(onChat.right)}
        longRight={side(onChat.longRight)}
        left={side(onChat.left)}
        longLeft={side(onChat.longLeft)}
      >
        <Pressable
          role="button"
          aria-label={`${c.title}${c.subject && `: ${c.subject}`}, ${labels.join(" and ")}${c.unread > 0 ? `, ${c.unread} unread` : ""}${c.flags?.hidden ? ", hidden" : ""}`}
          aria-current={props.selected ? "true" : undefined}
          onPress={() => !justSwiped() && props.onPress(c)}
          delayLongPress={times.hold}
          onLongPress={() => {
            // The mouse moves a chat with a long press.
            if (!onlyTouch()) return;
            vibrate();
            ignoreLift();
            onAction(onChat.hold);
          }}
          style={({ pressed, hovered }: Press) => ({
            ...rowStyle,
            minHeight: rowHeight({ compact, roomy }),
            paddingVertical: compact ? 2 : 8,
            gap: compact ? 10 : 12,
            borderRadius: compact ? 9 : 14,
            backgroundColor: pressed
              ? t.pressed
              : props.selected
                ? t.selected
                : hovered
                  ? t.hover
                  : "transparent",
          })}
        >
          {compact ? (
            <>
              <Net network={network || c.networks[0] || ""} />
              <T
                size={14}
                weight={c.unread > 0 ? "semibold" : "medium"}
                lines={1}
                style={{ maxWidth: "60%" }}
              >
                {c.title}
              </T>
              <T size={14} muted={!c.failed} danger={c.failed} lines={1} style={{ flex: 1 }}>
                {c.failed ? "Not sent. Open to retry." : preview}
              </T>
              {hasDraft && <Draft size={15} color={t.muted} />}
              {c.flags?.muted && <Mute size={15} color={t.muted} />}
              {c.flags?.hidden && <Lock size={15} color={t.muted} />}
              <Badge value={c.unread} />
              <T size={13} muted>
                {whenShort(c.lastAt)}
              </T>
            </>
          ) : (
            <>
              <ChatAvatar chat={c} size={46} selected={props.selected} />
              <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                  <T weight={c.unread > 0 ? "semibold" : "medium"} lines={1} style={{ flex: 1 }}>
                    {c.title}
                  </T>
                  <View style={{ flexDirection: "row", alignItems: "center", gap: 5 }}>
                    {c.flags?.muted && <Mute size={15} color={t.muted} />}
                    {c.flags?.hidden && <Lock size={15} color={t.muted} />}
                    {hasDraft && <Draft size={15} color={t.muted} />}
                    <T size={13} muted>
                      {whenShort(c.lastAt)}
                    </T>
                  </View>
                </View>
                <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
                  {(preview !== "" ? [network] : c.networks).map((n) => (
                    <Net key={n} network={n} />
                  ))}
                  <T
                    size={14}
                    muted={c.unread === 0}
                    danger={c.failed}
                    lines={longPreviews ? 2 : 1}
                    // The text ends before the buttons of the mouse. Two lines keep their
                    // width, because a narrow text can need one more line, and the row then moves the list.
                    style={{ flex: 1, marginRight: acts && !longPreviews ? 66 : 0 }}
                  >
                    {c.failed ? "Not sent. Open to retry." : preview || labels.join(", ")}
                  </T>
                  {/* Each text ends at the same place, also without a number. */}
                  <View style={{ minWidth: 24, alignItems: "flex-end" }}>
                    <Badge value={c.unread} />
                  </View>
                </View>
              </View>
            </>
          )}
        </Pressable>
        {acts && (
          <View
            style={{
              position: "absolute",
              top: 0,
              bottom: 0,
              right: 0,
              paddingRight: 6,
              borderTopRightRadius: compact ? 9 : 14,
              borderBottomRightRadius: compact ? 9 : 14,
              flexDirection: "row",
              alignItems: "center",
              backgroundColor: props.selected ? t.selected : t.hover,
            }}
          >
            {[ChatAction.ARCHIVE, ChatAction.PIN, ChatAction.DRAFT].map((action) => {
              const look = chatActions[action];
              return (
                look && (
                  <IconButton
                    key={action}
                    size={34}
                    label={`${nameOf(action)}: ${c.title}`}
                    icon={look.icon}
                    onPress={() => onAction(action)}
                  />
                )
              );
            })}
          </View>
        )}
      </Swipe>
    </View>
  );
}, sameRow);
