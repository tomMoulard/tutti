import { equals } from "@bufbuild/protobuf";
import {
  type ComponentRef,
  memo,
  type ReactNode,
  type RefObject,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { ScrollView, View, type ViewStyle } from "react-native";
import { keyLabels, useActions } from "./actions";
import { refresh, useAction } from "./api";
import { ignoreLift, onlyTouch } from "./device";
import { useHasDraft } from "./drafts";
import { type Grab, idBelow, useGrab } from "./drag";
import {
  type Chat,
  ChatAction,
  ChatSchema,
  type Network,
  type NetworkImport,
  PullAction,
} from "./gen/tutti/v1/tutti_pb";
import { chatActions, rowPrefix } from "./gestures";
import { lockNow, openTime } from "./Hidden";
import { ComingChats, hasImportCard, ImportCard, isComing } from "./Import";
import {
  Analysis,
  Archive,
  Bell,
  Bot,
  Calls,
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
  Pin,
  Plus,
  Search,
  Settings,
  Thread,
  Unlock,
  Workflow,
} from "./icons";
import {
  ActionBar,
  Avatar,
  Badge,
  Button,
  ErrorText,
  FailedMark,
  Field,
  IconButton,
  MenuRow,
  NavItem,
  Net,
  PlaceRow,
  Popover,
  Row,
  Sheet,
  T,
  Tap,
  useAnchor,
} from "./kit";
import { LiveRow } from "./live";
import { MergeSheet, SamePerson } from "./Merge";
import { ChatAvatar, peopleTitle } from "./mail";
import { folded } from "./match";
import { isNumber } from "./NewChat";
import { firstName } from "./names";
import { atOnce, Near, NearList } from "./near";
import { Keys } from "./Palette";
import { spaced } from "./phone";
import { chatKey, flagOf, isMuted, PrefsContext, useKept, usePrefs, vibrate } from "./prefs";
import { SectionMenu } from "./SectionMenu";
import { type Group, moveGroup, orderOf, others, putChat, type Sections, SectionsSheet } from "./Sections";
import {
  LockedSpace,
  NotSentElsewhere,
  SpaceButton,
  SpaceQuestion,
  SpaceTitle,
  SwitchBar,
  useSpaces,
} from "./Spaces";
import { justSwiped, Swipe, type SwipeSide } from "./Swipe";
import { plural } from "./Topics";
import { corners, spaces, type Theme, textFont, useTheme } from "./theme";
import { dayKey, whenShort } from "./time";
import { LastOrTyping } from "./typing";
import { useView, ViewChips } from "./Views";
import { isVip, VipMark } from "./Vip";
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
  | "search"
  | "team"
  | "new"
  | "contact"
  | "import";

const places: { id: Place; label: string; icon: Icon }[] = [
  { id: "chats", label: "Chats", icon: Chats },
  { id: "activity", label: "Activity", icon: Bell },
  { id: "workflows", label: "Workflows", icon: Workflow },
  { id: "analysis", label: "Analysis", icon: Analysis },
  { id: "settings", label: "Settings", icon: Settings },
];

type Nav = {
  place: Place;
  /** The new lines since the last visit of the activity. */
  news: number;
  onPlace: (p: Place) => void;
};

const inChats: Place[] = ["chats", "search", "team", "new", "assistant", "threads", "calls", "import"];

/** The navigation below the chat list. A folded list shows it as a column. */
export function NavBar(props: Nav & { column?: boolean; phone?: boolean }) {
  const t = useTheme();
  // A phone opens the activity from its row above the chats.
  const shown = props.phone ? places.filter((p) => p.id !== "activity") : places;
  const inList = (p: Place) => inChats.includes(p) || (props.phone === true && p === "activity");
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
      {shown.map((p) => {
        const on = p.id === props.place || (p.id === "chats" && inList(props.place));
        return (
          <NavItem
            key={p.id}
            label={p.label}
            icon={p.icon}
            on={on}
            dot={p.id === "activity" && props.news > 0 ? p.id : undefined}
            column={props.column}
            onPress={() => props.onPlace(p.id)}
          />
        );
      })}
    </View>
  );
}

type ListProps = Nav & {
  /** The messages that wait for an approval. */
  waiting: number;
  /** Runs a gesture on a chat. */
  onAction: (action: ChatAction, chat: Chat) => void;
  /** Puts files in the message field of a chat. Nothing leaves. */
  onFiles: (chat: Chat, files: File[]) => void;
  /** Starts a new team with these people. */
  onTeam: (people: Chat[]) => void;
  chats: Chat[];
  /** The same chats in their groups, in the order of the screen. */
  groups: Group[];
  sections: Sections;
  /** The threads with new replies. */
  newThreads: number;
  /** All the new lines of the activity. */
  newLines: number;
  /** The missed calls that are new. */
  newCalls: number;
  /** Opens the page that searches in the messages and the files. */
  onSearch: (text: string) => void;
  /** The user wants to write to a phone number. */
  onNumber: (phone: string) => void;
  networks: Network[];
  /** The old messages of each network. */
  imports: NetworkImport[];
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
  /** True when the list opens with the menu of the spaces. */
  spaceMenu: RefObject<boolean>;
  /** Opens the folded list with the menu of the spaces. */
  onSpaceMenu: () => void;
  onPalette: () => void;
  paletteKeys: string;
  /** The user looks at the list now, so it must not move. */
  onLook?: (looks: boolean) => void;
};

function LockButton(props: Pick<ListProps, "lock" | "onUnlock">) {
  if (props.lock === "open")
    return <IconButton solid label="Lock hidden chats" icon={Unlock} onPress={lockNow} />;
  return props.lock && <IconButton label="Show hidden chats" icon={Lock} onPress={props.onUnlock} />;
}

/** For example "Priya Raman, Theo Okafor and 4 more: Moving day on Friday". */
const railName = (c: Chat) =>
  [c.people.length > 0 ? peopleTitle(c.people) : spaced(c.title), c.subject].filter(Boolean).join(": ");

/** One place of the folded list. It has no text, so the mouse shows its label. */
function RailItem(props: {
  label: string;
  on: boolean;
  height?: number;
  onPress: () => void;
  children: ReactNode;
}) {
  return (
    <Tap
      kind="list"
      corner="bar"
      label={props.label}
      tip={props.label}
      aria-current={props.on ? "true" : undefined}
      onPress={props.onPress}
      style={{
        minWidth: 52,
        height: props.height ?? 52,
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      {props.children}
    </Tap>
  );
}

/** The folded list: one column of people. */
export function ChatRail(props: ListProps) {
  const t = useTheme();
  const { hideFoldedChats, foldedNames } = useContext(PrefsContext);
  const { notSent } = useSpaces();
  const groups = props.groups.filter((g) => g.chats.length > 0 && g.id !== "archived");
  const label = props.waiting === 1 ? "1 message waits" : `${props.waiting} messages wait`;
  const more = (value: number) => (value > 0 ? `, ${value} new` : "");
  const row = (c: Chat) => (
    <View key={chatKey(c)} role="listitem">
      <RailItem
        label={`${railName(c)}${c.failed ? ", not sent" : isMuted(c) ? "" : more(c.unread)}`}
        on={props.selected === chatKey(c)}
        height={foldedNames ? 64 : undefined}
        onPress={() => props.onSelect(c)}
      >
        <ChatAvatar chat={c} size={40} selected={props.selected === chatKey(c)} />
        {foldedNames && (
          <T size={12} lines={1} style={{ maxWidth: 66 }}>
            {firstName(c.title)}
          </T>
        )}
        <RailBadge value={isMuted(c) ? 0 : c.unread} failed={c.failed} />
      </RailItem>
    </View>
  );
  return (
    <View style={{ width: 72, borderRightWidth: 1, borderColor: t.line, backgroundColor: t.panel }}>
      <View style={{ alignItems: "center", paddingTop: 12, paddingBottom: 4 }}>
        <IconButton label="Open the chat list" icon={Fold} onPress={() => props.onFold?.()} />
        <View>
          <SpaceButton onPress={props.onSpaceMenu} />
          <RailBadge value={0} failed={notSent.length > 0} />
        </View>
        <LockButton {...props} />
      </View>
      <ScrollView
        showsVerticalScrollIndicator={false}
        contentContainerStyle={{ alignItems: "center", gap: 2 }}
      >
        <RailItem
          label={props.waiting > 0 ? `Assistant, ${label}` : "Assistant"}
          on={props.place === "assistant"}
          onPress={() => props.onPlace("assistant")}
        >
          <Avatar name="Assistant" short="Ai" group size={40} selected={props.place === "assistant"} />
          <RailBadge value={props.waiting} />
        </RailItem>
        <RailItem
          label={`Threads${more(props.newThreads)}`}
          on={props.place === "threads"}
          height={44}
          onPress={() => props.onPlace("threads")}
        >
          <Thread color={t.ink} />
          <RailBadge value={props.newThreads} />
        </RailItem>
        <RailItem
          label={`Activity${more(props.newLines)}`}
          on={props.place === "activity"}
          height={44}
          onPress={() => props.onPlace("activity")}
        >
          <Bell color={t.ink} />
          <RailBadge value={props.newLines} />
        </RailItem>
        <RailItem
          label={props.newCalls > 0 ? `Calls, ${props.newCalls} missed` : "Calls"}
          on={props.place === "calls"}
          height={44}
          onPress={() => props.onPlace("calls")}
        >
          <Calls color={t.ink} />
          <RailBadge value={props.newCalls} />
        </RailItem>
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
      {props.failed ? <FailedMark /> : <Badge small value={props.value} />}
    </View>
  );
}

/** Tells if the text of the search field and the keys have a place side by side. */
function keysFit(keys: string, listWidth: number, t: Theme): boolean {
  const caps = keyLabels(keys).reduce((sum, k) => sum + Math.max(30, 20 + 7 * k.length), 0);
  // The letters of a different font can be wider.
  const text = (t.font === textFont ? 204 : 236) * t.scale;
  return listWidth - 92 - caps >= text;
}

export function ChatList(props: ListProps & { wide: boolean; error?: string }) {
  const t = useTheme();
  const { views, findHidden } = usePrefs();
  const { listWidth, emptySections } = useContext(PrefsContext);
  const [view, setView] = useView();
  // True while the focus is on the search or on one of the filters below it.
  const [finds, setFinds] = useState(false);
  const [search, setSearch] = useState("");
  const [closed, setClosed] = useKept<Record<string, boolean>>("closed-sections", { archived: true });
  const field = useRef<ComponentRef<typeof Field>>(null);
  const { run, error } = useAction();
  // A phone has a button for the search in place of the field.
  useActions([
    ...(props.wide ? [{ id: "search", run: () => field.current?.focus() }] : []),
    {
      id: "filter",
      run: (number) => {
        const to = views[Number(number) - 1];
        if (to) setView(to === view ? undefined : to);
      },
    },
  ]);
  const keys = props.paletteKeys;
  const text = props.wide ? search.trim().toLowerCase() : "";
  const byNumber = isNumber(text) && props.networks.some((n) => n.canFindNumbers);
  const add = useAnchor();
  /** The page has the words, so the list shows all its chats again. */
  const openSearch = () => {
    props.onSearch(search.trim());
    setSearch("");
  };
  const startNew = (to: Place) => {
    add.close();
    props.onPlace(to);
  };
  // A person without messages is not a chat yet, but a search finds them.
  const found = text
    ? props.chats.filter((c) => folded(named(c)).includes(folded(text)) && (findHidden || !c.flags?.hidden))
    : [];
  const test = view && readView(view.query).test;
  const { onDragChat, dropFiles, askOnDrop, onChat, pullDown } = usePrefs();
  const [drag, setDrag] = useState<{ chat: Chat; from: string; over?: string; merge?: Chat }>();
  const [merge, setMerge] = useState<{ from: Chat; into: Chat }>();
  // The mouse waits above a chat before a merge, because each place of a section has a chat.
  const waits = useRef<{ key?: string; timer?: ReturnType<typeof setTimeout>; into?: Chat }>({});
  // The files that fell on a chat, before the user tells what to do.
  const [dropped, setDropped] = useState<{ chat: Chat; files: File[] }>();
  const [filesOver, setFilesOver] = useState<string>();
  const [organise, setOrganise] = useState<string>();
  const [barsHeight, setBarsHeight] = useState(0);
  const ghost = useRef<ComponentRef<typeof View>>(null);
  const whole = useRef<ComponentRef<typeof View>>(null);
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const top = useRef(0);
  const doors = { props, onChat, dropFiles, askOnDrop, pullDown };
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
      if (chat && latest.current.askOnDrop) setDropped({ chat, files });
      else if (chat) latest.current.props.onFiles(chat, files);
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
      if (latest.current.pullDown === PullAction.REFRESH) refresh();
      else if (latest.current.pullDown === PullAction.QUICK_ACCESS) latest.current.props.onPalette();
      else if (field.current) field.current.focus();
      else latest.current.props.onSearch("");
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
  const inView = (c: Chat) => !test || test(c, props.sections.sections);
  const groups = props.groups
    .map((g) => ({ ...g, chats: g.chats.filter(inView), vips: g.vips.filter(inView) }))
    // An empty section shows its title while a chat looks for a place, or when the user wants it.
    .filter(
      (g) => g.chats.length > 0 || (g.id !== "archived" && (drag || (!test && emptySections.includes(g.id)))),
    );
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
            onDragChat && people && other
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
      if (at && into && onDragChat === "team") props.onTeam([chat, into]);
      else if (at && into) setMerge({ from: chat, into });
      else if (to && to !== from) void run(() => putChat(chat, to));
    },
  });
  const order = orderOf(props.sections);
  const moreCome = isComing(props.imports) && !text && !view;
  const { open, isLocked, switched } = useSpaces();
  // A row draws again only when its chat changes. So its functions stay the
  // same for ever, and call what the list has now.
  const now = useRef({ grabOf, onSelect: props.onSelect, onAction: props.onAction });
  now.current = { grabOf, onSelect: props.onSelect, onAction: props.onAction };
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
  const today = dayKey();
  const height = rowHeight(usePrefs());
  const rows = (chats: Chat[], from?: string) =>
    chats.map((c, i) => (
      <Near key={chatKey(c)} now={i < atOnce} height={height}>
        <ChatRow
          chat={c}
          selected={props.selected === chatKey(c)}
          networks={props.networks}
          section={from}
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
    return (
      <View
        key={g.id}
        id={g.id === "archived" || g.id === "hidden" ? undefined : `${dropPrefix}${g.id}`}
        style={{ gap: 2 }}
      >
        {title && (
          <SectionHead
            group={g}
            closed={closed[g.id] ?? false}
            target={drag?.over === g.id && drag.from !== g.id}
            onPress={() => setClosed({ ...closed, [g.id]: !closed[g.id] })}
            onUp={at > 0 ? () => void run(() => moveGroup(props.sections, g.id, -1)) : undefined}
            onDown={
              at >= 0 && at < order.length - 1
                ? () => void run(() => moveGroup(props.sections, g.id, 1))
                : undefined
            }
            onOrganise={() => setOrganise(g.id)}
            run={run}
          />
        )}
        {rows(closed[g.id] ? g.vips : g.chats, g.id)}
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
          paddingRight: props.wide ? 12 : 8,
          paddingTop: props.wide ? 14 : 18,
          paddingBottom: props.wide ? 6 : 4,
        }}
      >
        <SpaceTitle asked={props.spaceMenu} onSettings={props.onSpaces} />
        <LockButton {...props} />
        {!props.wide && <IconButton label="Search" icon={Search} onPress={() => props.onSearch("")} />}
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
      <View
        style={{ paddingHorizontal: 16, paddingBottom: props.wide || view ? 10 : 0, gap: 8 }}
        onFocus={() => setFinds(true)}
        onBlur={(e) => {
          const { currentTarget, relatedTarget } = e as unknown as FocusEvent;
          setFinds((currentTarget as Node).contains(relatedTarget as Node | null));
        }}
      >
        {props.wide && (
          <Field
            ref={field}
            label="Find a chat"
            hideLabel
            pale
            icon={Search}
            placeholder="Search people and messages"
            value={search}
            onChangeText={setSearch}
            onSubmitEditing={() => text && openSearch()}
            right={
              // The user can remove the shortcut.
              keys &&
              keysFit(keys, listWidth || 344, t) && (
                <Tap kind="bare" label="Command palette" onPress={props.onPalette} hitSlop={8}>
                  <Keys keys={keys} />
                </Tap>
              )
            }
          />
        )}
        {views.length > 0 && !text && (view || (props.wide && finds)) && (
          <ViewChips view={view} onView={setView} />
        )}
        <ErrorText text={props.error ?? error} />
      </View>
      {hasImportCard(props.imports) && props.place !== "import" && !text && (
        <ImportCard imports={props.imports} onPress={() => props.onPlace("import")} />
      )}
      <View style={{ flex: 1, minHeight: 0 }}>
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
          contentContainerStyle={{ paddingHorizontal: 8, paddingBottom: 16 + barsHeight, gap: 2 }}
        >
          {!text && (
            <>
              <PlaceRow
                label="Assistant"
                icon={Bot}
                on={props.place === "assistant"}
                count={props.waiting}
                onPress={() => props.onPlace("assistant")}
              />
              <PlaceRow
                label="Threads"
                icon={Thread}
                on={props.place === "threads"}
                count={props.newThreads}
                onPress={() => props.onPlace("threads")}
              />
              <PlaceRow
                label="Activity"
                icon={Bell}
                on={props.place === "activity"}
                count={props.newLines}
                onPress={() => props.onPlace("activity")}
              />
              <PlaceRow
                label="Calls"
                icon={Calls}
                on={props.place === "calls"}
                count={props.newCalls}
                onPress={() => props.onPlace("calls")}
              />
              <LiveRow />
              <SamePerson networks={props.networks} />
              <View
                style={{
                  height: 1,
                  marginTop: 8,
                  marginBottom: 2,
                  marginHorizontal: spaces.near,
                  backgroundColor: t.line,
                }}
              />
            </>
          )}
          {text !== "" && <PlaceRow label="Search messages and files" icon={Search} onPress={openSearch} />}
          <NearList scroll={scroll}>
            <View role="list" aria-label="Chats" style={{ gap: 2 }}>
              {text ? (
                rows(found)
              ) : (
                <>
                  {/* One section alone does not need a title. */}
                  {groups.map((g) => group(g, g.id !== others || groups[0] !== g))}
                </>
              )}
            </View>
          </NearList>
          {byNumber && (
            <PlaceRow label={`Write to ${text}`} icon={Plus} onPress={() => props.onNumber(text)} />
          )}
          {isLocked(open) ? (
            <LockedSpace />
          ) : moreCome ? (
            <ComingChats />
          ) : (
            !byNumber &&
            (text ? found : groups).length === 0 && (
              <T muted style={{ padding: 12 }}>
                {text
                  ? "No chat matches this search."
                  : view
                    ? "No chat matches this filter."
                    : "No chats yet."}
              </T>
            )
          )}
        </ScrollView>
        {/* The list continues behind the bars, and its end comes above them. */}
        <View
          onLayout={(e) => setBarsHeight(e.nativeEvent.layout.height)}
          style={{ position: "absolute", left: 0, right: 0, bottom: 0, pointerEvents: "box-none" }}
        >
          {switched && (
            <View style={{ marginHorizontal: 12, marginBottom: 16 }}>
              <SwitchBar />
            </View>
          )}
          {props.lock === "open" && (
            <View style={{ marginHorizontal: 8, marginBottom: 12 }}>
              <ActionBar
                text={`Hidden chats are visible ${openTime(props.minutes)}`}
                action="Lock now"
                onPress={lockNow}
              />
            </View>
          )}
        </View>
      </View>
      <SpaceQuestion />
      <NotSentElsewhere />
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
            {drag.merge ? `${dragWords[onDragChat || "merge"]} ${drag.merge.title}` : drag.chat.title}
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
      {dropped && (
        <Sheet
          title={`${plural(dropped.files.length, "file")} for ${dropped.chat.title}`}
          width={420}
          onClose={() => setDropped(undefined)}
          footer={
            <Row>
              <Button
                kind="solid"
                label="Attach, do not send"
                onPress={() => {
                  setDropped(undefined);
                  props.onFiles(dropped.chat, dropped.files);
                }}
              />
              <Button kind="quiet" label="Cancel" onPress={() => setDropped(undefined)} />
            </Row>
          }
        >
          <T muted>{dropped.files.map((f) => f.name).join(", ")}</T>
          <T>The files go in the field of the chat. You send them from there.</T>
        </Sheet>
      )}
      {organise && (
        <SectionsSheet
          chats={props.chats}
          networks={props.networks}
          start={organise}
          onClose={() => setOrganise(undefined)}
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

function SectionHead(props: {
  group: Group;
  closed: boolean;
  /** The mouse holds a chat above it. */
  target: boolean;
  onPress: () => void;
  /** Absent when the section cannot move there. */
  onUp?: () => void;
  onDown?: () => void;
  onOrganise: () => void;
  run: (f: () => Promise<unknown>) => unknown;
}) {
  const t = useTheme();
  const { group: g, closed } = props;
  const menu = useAnchor();
  const Arrow = closed ? Next : Down;
  const quiet = g.id === "archived"; // The user put these chats away.
  const unread = quiet ? 0 : g.chats.reduce((n, c) => n + (isMuted(c) ? 0 : c.unread), 0);
  const failed = !quiet && g.chats.some((c) => c.failed);
  const news = `${failed ? ", not sent" : ""}${unread > 0 ? `, ${unread} unread` : ""}`;
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        marginTop: 4,
        borderRadius: corners.inner,
        ...(props.target && { backgroundColor: t.hover, boxShadow: `0 0 0 2px ${t.ink}` }),
      }}
    >
      <Tap
        kind="list"
        corner="inner"
        label={`${/\bchats$/i.test(g.title) ? g.title : `${g.title} chats`}${closed ? news : ""}`}
        aria-expanded={!closed}
        onPress={props.onPress}
        style={{
          flex: 1,
          minWidth: 0,
          minHeight: 36,
          flexDirection: "row",
          alignItems: "center",
          gap: 7,
          paddingLeft: 10,
          paddingRight: 6,
        }}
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
      </Tap>
      {!quiet && (
        <View ref={menu.ref} {...{ dataSet: { reveal: "" } }}>
          <IconButton quiet label={`Menu of ${g.title}`} icon={More} size={36} onPress={menu.open} />
        </View>
      )}
      {menu.anchor && <SectionMenu {...props} anchor={menu.anchor} onClose={menu.close} />}
    </View>
  );
}

const rowStyle = {
  flexDirection: "row",
  alignItems: "center",
  gap: 12,
  paddingHorizontal: 12,
  paddingVertical: 8,
} as const;

/** All the names of a chat, for the search. */
export const named = (c: Chat) => [c.title, ...c.people, c.subject].join(" ").toLowerCase();

// A finger needs more place than a mouse.
const rowHeight = (p: { compact: boolean; roomy: boolean }) =>
  p.compact ? (onlyTouch() ? 44 : 36) : p.roomy ? 82 : 66;

const dragWords = { merge: "Merge with", team: "Make a team with" };

type RowProps = {
  chat: Chat;
  selected: boolean;
  networks: Network[];
  /** Undefined in the results of a search. */
  section?: string;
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
  a.section === b.section &&
  a.from === b.from &&
  a.today === b.today &&
  !a.lifted === !b.lifted &&
  !a.below === !b.below &&
  (a.chat === b.chat || equals(ChatSchema, a.chat, b.chat));

/** For example "Inès: See you there", or "Inès sent a GIF". */
function lastOf(c: Chat): string {
  if (c.lastIsGif) return `${firstName(c.lastSender || c.title)} sent a GIF`;
  return `${c.lastSender && `${firstName(c.lastSender)}: `}${c.lastBody}`;
}

const ChatRow = memo(function ChatRow(props: RowProps) {
  const t = useTheme();
  const { chat: c } = props;
  const onAction = (action: ChatAction) => props.onAction(action, c);
  const grab = useGrab<ComponentRef<typeof View>>(props.from ? props.grabOf(c, props.from) : undefined);
  const labels = c.networks.map((n) => props.networks.find((x) => x.id === n)?.label ?? n);
  const { compact, roomy, hidePreviews, longPreviews, showDrafts } = usePrefs();
  const { onChat, times, trackpad, hoverActions } = usePrefs();
  const [over, setOver] = useState(false);
  const [down, setDown] = useState(false);
  const corner = compact ? "inner" : "bar";
  const acts = over && hoverActions && !props.lifted;
  const hasDraft = useHasDraft(c.target.value ?? "") && showDrafts;
  const preview = hidePreviews ? "" : c.subject || lastOf(c);
  // A message to many people has no network of its own.
  const lastNetwork = c.subject ? "email" : c.lastNetwork;
  const network = c.failed ? c.failedNetwork : lastNetwork;
  const nameOf = (action: ChatAction) => {
    const look = chatActions[action];
    const flag = flagOf[action];
    return (flag && c.flags?.[flag] ? look?.on : undefined) ?? look?.label ?? "";
  };
  // The title of the section tells it already.
  const isMarked = (flag: "pinned" | "archived") => c.flags?.[flag] && props.section !== flag;
  const side = (action: ChatAction): SwipeSide | undefined => {
    const look = chatActions[action];
    return look && { label: nameOf(action), icon: look.icon, run: () => onAction(action) };
  };
  const marks = (
    <>
      {isMarked("pinned") && <Pin size={15} color={t.muted} />}
      {isMarked("archived") && <Archive size={15} color={t.muted} />}
      {isMuted(c) && <Mute size={15} color={t.muted} />}
      {c.flags?.hidden && <Lock size={15} color={t.muted} />}
      {isVip(c) && <VipMark size={14} />}
      {hasDraft && <Draft size={15} color={t.muted} />}
    </>
  );
  // A message that was not sent tells more than a person who writes.
  const typingIn = c.failed ? "" : (c.target.value ?? "");
  return (
    <View
      ref={grab}
      id={`${rowPrefix}${chatKey(c)}`}
      role="listitem"
      onPointerEnter={(e) => setOver(e.nativeEvent.pointerType === "mouse")}
      onPointerLeave={() => setOver(false)}
      style={{
        opacity: props.lifted ? 0.4 : 1,
        borderRadius: corners[corner],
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
        <Tap
          kind="list"
          corner={corner}
          label={`${spaced(c.title)}${c.subject && `: ${c.subject}`}, ${labels.join(" and ")}${c.unread > 0 ? `, ${c.unread} unread` : ""}${c.flags?.hidden ? ", hidden" : ""}${isVip(c) ? ", VIP" : ""}`}
          aria-current={props.selected ? "true" : undefined}
          onPress={() => !justSwiped() && props.onPress(c)}
          onPressIn={() => setDown(true)}
          onPressOut={() => setDown(false)}
          delayLongPress={times.hold}
          onLongPress={() => {
            // The mouse moves a chat with a long press.
            if (!onlyTouch()) return;
            vibrate();
            ignoreLift();
            onAction(onChat.hold);
          }}
          style={{
            ...rowStyle,
            minHeight: rowHeight({ compact, roomy }),
            paddingVertical: compact ? 2 : 8,
            gap: compact ? 10 : 12,
          }}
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
              <LastOrTyping chat={typingIn}>
                <T size={14} muted={!c.failed} danger={c.failed} lines={1} style={{ flex: 1 }}>
                  {c.failed ? "Not sent. Open to retry." : preview}
                </T>
              </LastOrTyping>
              {marks}
              <T size={13} muted>
                {whenShort(c.lastAt)}
              </T>
            </>
          ) : (
            <>
              <ChatAvatar chat={c} size={46} selected={props.selected} />
              <View style={{ flex: 1, minWidth: 0 }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                  <T weight={c.unread > 0 ? "semibold" : "medium"} lines={1} style={{ flex: 1 }}>
                    {c.title}
                  </T>
                  <View style={{ flexDirection: "row", alignItems: "center", gap: 5 }}>
                    {marks}
                    <T size={13} muted>
                      {whenShort(c.lastAt)}
                    </T>
                  </View>
                </View>
                {/* The lines of a text have space around them, and the two lines stay near each other. */}
                <View style={{ flexDirection: "row", alignItems: "center", gap: 7, marginTop: -2 }}>
                  <LastOrTyping withNetwork chat={typingIn}>
                    {(c.failed || preview !== "" ? [network] : c.networks).map((n) => (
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
                  </LastOrTyping>
                  {/* Each text ends at the same place, also without a number. */}
                  <View style={{ minWidth: 24, alignItems: "flex-end" }}>
                    <Badge value={c.unread} />
                  </View>
                </View>
              </View>
            </>
          )}
        </Tap>
        {acts && (
          <View
            style={{
              position: "absolute",
              top: 0,
              bottom: 0,
              right: 0,
              paddingRight: 6,
              borderTopRightRadius: corners[corner],
              borderBottomRightRadius: corners[corner],
              flexDirection: "row",
              alignItems: "center",
              backgroundColor: down ? t.pressed : props.selected ? t.selected : t.hover,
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
