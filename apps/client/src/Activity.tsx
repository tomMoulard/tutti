import { create } from "@bufbuild/protobuf";
import { type ReactNode, useEffect, useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";
import { useWorkflows, type Waits, waitingRuns } from "./Approval";
import { api, inOrder, useAction, useLive } from "./api";
import {
  type Activity,
  ActivityKind,
  type ActivityTab,
  ActivityTabSchema,
  ChangeKind,
  type Chat,
  type Network,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import {
  At,
  Check,
  Clock,
  Close,
  Down,
  type Icon,
  Pencil,
  Phone,
  Plus,
  Search,
  Settings as SettingsIcon,
  Sms,
  Star,
  Thread,
} from "./icons";
import { useTheme } from "./theme";
import { howLong, whenShort } from "./time";
import {
  Avatar,
  Badge,
  Button,
  CheckBox,
  Chip,
  ErrorText,
  Field,
  Header,
  IconButton,
  MenuRow,
  Net,
  Popover,
  type Press,
  Row,
  Section,
  Sheet,
  SwitchRow,
  T,
  useAnchor,
} from "./ui";

type Tab = { label: string; icon?: Icon; kinds: ActivityKind[]; own?: ActivityTab };

const tabs: Tab[] = [
  { label: "All", kinds: [] },
  { label: "People", icon: Sms, kinds: [ActivityKind.MESSAGE, ActivityKind.CALL, ActivityKind.REACTION] },
  { label: "Mentions", icon: At, kinds: [ActivityKind.MENTION] },
  { label: "Threads", icon: Thread, kinds: [ActivityKind.THREAD] },
  { label: "Not sent", icon: Close, kinds: [ActivityKind.FAILED] },
  { label: "Reminders", icon: Clock, kinds: [ActivityKind.REMINDER] },
];

export const kindNames: { label: string; kind: ActivityKind }[] = [
  { label: "Messages", kind: ActivityKind.MESSAGE },
  { label: "Mentions", kind: ActivityKind.MENTION },
  { label: "Threads", kind: ActivityKind.THREAD },
  { label: "Reactions", kind: ActivityKind.REACTION },
  { label: "Not sent", kind: ActivityKind.FAILED },
  { label: "Missed calls", kind: ActivityKind.CALL },
  { label: "Reminders", kind: ActivityKind.REMINDER },
];

const icons: Partial<Record<ActivityKind, Icon>> = {
  [ActivityKind.MESSAGE]: Sms,
  [ActivityKind.MENTION]: At,
  [ActivityKind.THREAD]: Thread,
  [ActivityKind.FAILED]: Close,
  [ActivityKind.CALL]: Phone,
  [ActivityKind.REMINDER]: Clock,
};

function text(a: Activity): string {
  if (a.kind === ActivityKind.FAILED) return `Not sent: ${a.body}`;
  if (a.kind === ActivityKind.REACTION) return `Reacted to: ${a.body}`;
  if (a.kind === ActivityKind.REMINDER) return `Reminder: ${a.body || "a file"}`;
  if (a.kind === ActivityKind.CALL) return `Missed call, ${howLong(a.rangSeconds)}`;
  return a.body;
}

/** Adds the value to the list, or removes it. */
const flip = <V,>(list: V[], value: V) =>
  list.includes(value) ? list.filter((x) => x !== value) : [...list, value];

/** What happened since the last visit, for all the chats. */
export function ActivityPage(props: {
  networks: Network[];
  settings: Settings;
  large?: boolean;
  /** The thread that is open beside the list. */
  thread?: string;
  onOpen: (chat: Chat["target"], threadId: string) => void;
  onAssistant: () => void;
  onSettings: () => void;
  onStarred: () => void;
}) {
  const t = useTheme();
  const wide = useWindowDimensions().width >= 820;
  const [at, setAt] = useState(0);
  const [edit, setEdit] = useState<number>();
  const [onlyUnread, setOnlyUnread] = useState(false);
  const [networks, setNetworks] = useState<string[]>([]);
  const [search, setSearch] = useState<string>();
  const [text, setText] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  useEffect(() => {
    const later = setTimeout(() => setText(search ?? ""), 200);
    return () => clearTimeout(later);
  }, [search]);
  const own = props.settings.activityTabs;
  const all: Tab[] = [...tabs, ...own.map((x) => ({ label: x.name, kinds: x.kinds, own: x }))];
  const tab = all[at] ?? tabs[0];
  const query = {
    kinds: tab?.kinds,
    onlyUnread: onlyUnread || Boolean(tab?.own?.onlyUnread),
    // The networks of the button win over those of the tab.
    networks: networks.length > 0 ? networks : (tab?.own?.networks ?? []),
    text,
  };
  const { data, error } = useLive(
    `activity-page/${JSON.stringify(query)}`,
    [ChangeKind.ACTIVITY, ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.listActivity(query),
  );
  const { data: workflows } = useWorkflows();
  const { run, error: readError } = useAction();
  // The dot goes away while the user looks. The lines stay new.
  const dot = !props.settings.activityDotByLine && (data?.dot ?? 0) > 0;
  useEffect(() => {
    if (dot) void api.markActivityRead({ onlyDot: true }).catch(() => undefined);
  }, [dot]);
  const items = data?.items ?? [];
  // A message that waits for the user is new until the user decides.
  const waits =
    at === 0
      ? waitingRuns(workflows).filter(
          (w) =>
            (query.networks.length === 0 || query.networks.includes(w.network)) &&
            `${w.name} ${w.to ?? ""} ${w.run.body}`.toLowerCase().includes(text.trim().toLowerCase()),
        )
      : [];
  const ids = items.filter((a) => picked.includes(a.id)).map((a) => a.id);
  const go = (to: number) => {
    setAt(to);
    setPicked([]);
  };
  const mark = (unread: boolean) =>
    void run(() => api.markActivityRead({ ids, unread })).then((ok) => ok && setPicked([]));
  const save = (change: (old: ActivityTab[]) => ActivityTab[]) =>
    run(() =>
      inOrder(async () => {
        const now = (await api.getSettings({})).settings ?? props.settings;
        await api.updateSettings({ settings: { ...now, activityTabs: change(now.activityTabs) } });
      }),
    );
  return (
    <View style={{ flex: 1 }}>
      <Header large={props.large} title="Activity">
        <IconButton
          label="Mark all as read"
          icon={Check}
          disabled={!data?.unread}
          onPress={() => void run(() => api.markActivityRead({}))}
        />
        <IconButton label="Starred messages" icon={Star} onPress={props.onStarred} />
        <IconButton label="Activity settings" icon={SettingsIcon} onPress={props.onSettings} />
      </Header>
      <ScrollView
        horizontal
        showsHorizontalScrollIndicator={false}
        style={{ flexGrow: 0, flexShrink: 0, borderBottomWidth: 1, borderColor: t.line }}
        contentContainerStyle={{ paddingHorizontal: 18, alignItems: "stretch" }}
      >
        {all.map((x, i) => (
          <TabButton
            // Two tabs can have the same name.
            key={`${i}/${x.label}`}
            label={x.label}
            icon={x.icon}
            selected={x === tab}
            onPress={() => go(i)}
          />
        ))}
        <IconButton label="Add a tab" icon={Plus} onPress={() => setEdit(own.length)} />
      </ScrollView>
      <View
        style={{
          flexDirection: "row",
          flexWrap: "wrap",
          alignItems: "center",
          gap: 8,
          paddingHorizontal: 18,
          paddingVertical: 10,
          borderBottomWidth: 1,
          borderColor: t.line,
        }}
      >
        <Pressable
          role="checkbox"
          aria-label="Select all"
          aria-checked={ids.length > 0 && ids.length === items.length}
          disabled={items.length === 0}
          onPress={() => setPicked(ids.length === items.length ? [] : items.map((a) => a.id))}
          style={({ hovered }: Press) => ({
            width: 44,
            height: 44,
            alignItems: "center",
            justifyContent: "center",
            borderRadius: 12,
            borderWidth: 1,
            borderColor: t.edge,
            backgroundColor: hovered ? t.soft : t.surface,
          })}
        >
          <CheckBox on={ids.length > 0 && ids.length === items.length} />
        </Pressable>
        {ids.length > 0 ? (
          <>
            <T weight="medium" size={14}>
              {ids.length} selected
            </T>
            <Button label="Mark as read" onPress={() => mark(false)} />
            <Button label="Mark as unread" onPress={() => mark(true)} />
            <IconButton label="Select nothing" icon={Close} onPress={() => setPicked([])} />
          </>
        ) : (
          <>
            <BarButton label="Unread" on={onlyUnread} onPress={() => setOnlyUnread(!onlyUnread)} />
            <NetworkMenu networks={props.networks} value={networks} onChange={setNetworks} />
            {tab?.own && (
              <IconButton
                label={`Change the tab ${tab.label}`}
                icon={Pencil}
                onPress={() => setEdit(at - tabs.length)}
              />
            )}
            <View style={{ flexGrow: 1, flexDirection: "row", justifyContent: "flex-end" }}>
              {search === undefined ? (
                <IconButton label="Search activity" icon={Search} onPress={() => setSearch("")} />
              ) : (
                <Field
                  label="Search the activity"
                  hideLabel
                  autoFocus
                  icon={Search}
                  placeholder="Search the activity"
                  value={search}
                  onChangeText={setSearch}
                  right={
                    <IconButton label="Close the search" icon={Close} onPress={() => setSearch(undefined)} />
                  }
                />
              )}
            </View>
          </>
        )}
      </View>
      <ScrollView style={{ flex: 1 }}>
        {(error ?? readError) && (
          <View style={{ padding: 16 }}>
            <ErrorText text={error ?? readError} />
          </View>
        )}
        <View role="list" aria-label="Activity">
          {waits.map((w) => (
            <WaitItem key={w.run.id} waits={w} wide={wide} onPress={props.onAssistant} />
          ))}
          {items.map((a) => (
            <Item
              key={a.id}
              item={a}
              wide={wide}
              open={a.threadId !== "" && a.threadId === props.thread}
              picked={ids.includes(a.id)}
              picks={ids.length > 0}
              onPick={() => setPicked(flip(ids, a.id))}
              onPress={() => {
                if (a.unread) void run(() => api.markActivityRead({ ids: [a.id] }));
                props.onOpen(a.chat as Chat["target"], a.threadId);
              }}
            />
          ))}
        </View>
        {data && items.length + waits.length === 0 && (
          <T muted style={{ textAlign: "center", padding: 24 }}>
            Nothing here.
          </T>
        )}
      </ScrollView>
      {edit !== undefined && (
        <TabSheet
          old={own[edit]}
          networks={props.networks}
          error={readError}
          onClose={() => setEdit(undefined)}
          onSave={(value) =>
            void save((old) => old.toSpliced(edit, 1, ...(value ? [value] : []))).then((ok) => {
              if (!ok) return;
              setEdit(undefined);
              go(value ? tabs.length + edit : 0);
            })
          }
        />
      )}
    </View>
  );
}

/** A tab with a line under it. */
function TabButton(props: { label: string; icon?: Icon; selected: boolean; onPress: () => void }) {
  const t = useTheme();
  const { icon: Mark, selected } = props;
  const color = selected ? t.ink : t.muted;
  return (
    <Pressable
      role="button"
      aria-label={props.label}
      aria-pressed={selected}
      onPress={props.onPress}
      style={({ hovered }: Press) => ({
        minHeight: 46,
        flexDirection: "row",
        alignItems: "center",
        gap: 7,
        paddingHorizontal: 12,
        borderBottomWidth: 2,
        borderColor: selected ? t.ink : "transparent",
        backgroundColor: hovered ? t.soft : "transparent",
      })}
    >
      {Mark && <Mark size={16} color={color} />}
      <T size={14} bold={selected} weight="medium" color={color}>
        {props.label}
      </T>
    </Pressable>
  );
}

function BarButton(props: { label: string; on: boolean; onPress: () => void }) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={props.label}
      aria-pressed={props.on}
      onPress={props.onPress}
      style={({ hovered }: Press) => ({
        height: 44,
        justifyContent: "center",
        paddingHorizontal: 16,
        borderRadius: 12,
        borderWidth: 1,
        borderColor: props.on ? t.ink : t.edge,
        backgroundColor: props.on ? t.ink : hovered ? t.soft : t.surface,
      })}
    >
      <T size={14} weight="medium" color={props.on ? t.onInk : t.ink}>
        {props.label}
      </T>
    </Pressable>
  );
}

/** Selects some networks. The menu stays open for the next one. */
function NetworkMenu(props: { networks: Network[]; value: string[]; onChange: (v: string[]) => void }) {
  const t = useTheme();
  const { ref, anchor, open, close } = useAnchor();
  const names = props.networks.filter((n) => props.value.includes(n.id)).map((n) => n.label);
  return (
    <>
      <Pressable
        ref={ref}
        role="button"
        aria-label={names.length > 0 ? `Networks: ${names.join(", ")}` : "Networks"}
        aria-haspopup="menu"
        onPress={open}
        style={({ hovered }: Press) => ({
          height: 44,
          flexDirection: "row",
          alignItems: "center",
          gap: 6,
          paddingLeft: 16,
          paddingRight: 10,
          borderRadius: 12,
          borderWidth: 1,
          borderColor: names.length > 0 ? t.ink : t.edge,
          backgroundColor: hovered ? t.soft : t.surface,
        })}
      >
        <T size={14} weight="medium">
          {names.length > 1 ? `${names.length} networks` : (names[0] ?? "Networks")}
        </T>
        <Down size={16} color={t.ink} />
      </Pressable>
      {anchor && (
        <Popover anchor={anchor} label="Networks" width={240} onClose={close}>
          <MenuRow
            label="All networks"
            selected={names.length === 0}
            onPress={() => {
              props.onChange([]);
              close();
            }}
          />
          {props.networks.map((n) => (
            <MenuRow
              key={n.id}
              label={n.label}
              left={<Net network={n.id} />}
              selected={props.value.includes(n.id)}
              onPress={() => props.onChange(flip(props.value, n.id))}
            />
          ))}
        </Popover>
      )}
    </>
  );
}

/** A tab of the user. onSave without a value removes it. */
function TabSheet(props: {
  old?: ActivityTab;
  networks: Network[];
  error?: string;
  onSave: (tab?: ActivityTab) => void;
  onClose: () => void;
}) {
  const { old } = props;
  const [tab, setTab] = useState(() => old ?? create(ActivityTabSchema));
  const name = tab.name.trim();
  return (
    <Sheet title={old ? "Change the tab" : "New tab"} onClose={props.onClose}>
      <Field
        label="Name of the tab"
        placeholder="For example Clients"
        value={tab.name}
        onChangeText={(value) => setTab({ ...tab, name: value })}
      />
      <Section title="What it shows" note="Select nothing to show everything.">
        <Row gap={6}>
          {kindNames.map((k) => (
            <Chip
              key={k.kind}
              label={k.label}
              hint={`Show ${k.label}`}
              selected={tab.kinds.includes(k.kind)}
              onPress={() => setTab({ ...tab, kinds: flip(tab.kinds, k.kind) })}
            />
          ))}
        </Row>
        <Row gap={6}>
          {props.networks.map((n) => (
            <Chip
              key={n.id}
              label={n.label}
              hint={`Show ${n.label}`}
              network={n.id}
              selected={tab.networks.includes(n.id)}
              onPress={() => setTab({ ...tab, networks: flip(tab.networks, n.id) })}
            />
          ))}
        </Row>
      </Section>
      <SwitchRow
        title="Only what is new"
        on={tab.onlyUnread}
        onChange={(onlyUnread) => setTab({ ...tab, onlyUnread })}
      />
      <ErrorText text={props.error} />
      <Row>
        <Button
          kind="solid"
          label={old ? "Save the tab" : "Add the tab"}
          disabled={!name}
          onPress={() => props.onSave({ ...tab, name })}
        />
        {old && <Button kind="danger" label="Remove the tab" onPress={() => props.onSave()} />}
      </Row>
    </Sheet>
  );
}

/** One line of the list: who, what, and where. */
function Line(props: {
  label: string;
  name: string;
  avatar: ReactNode;
  mark: ReactNode;
  text: string;
  network: string;
  place: string;
  unread: boolean;
  wide: boolean;
  danger?: boolean;
  open?: boolean;
  onPress: () => void;
  onHold?: () => void;
}) {
  const t = useTheme();
  const { wide, unread } = props;
  const name = (
    <T
      size={wide ? undefined : 14}
      bold={unread}
      weight="medium"
      lines={1}
      style={wide ? { width: 130 } : undefined}
    >
      {props.name}
    </T>
  );
  return (
    <View
      role="listitem"
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
        borderBottomWidth: 1,
        borderColor: t.line,
        backgroundColor: props.open ? t.pressed : "transparent",
      }}
    >
      <View style={{ paddingLeft: 18, paddingTop: 11 }}>{props.avatar}</View>
      <Pressable
        role="button"
        aria-label={props.label}
        onPress={props.onPress}
        onLongPress={props.onHold}
        style={({ pressed, hovered }: Press) => ({
          flex: 1,
          minWidth: 0,
          minHeight: 72,
          flexDirection: "row",
          alignItems: "flex-start",
          gap: 10,
          paddingLeft: 10,
          paddingRight: 18,
          paddingVertical: 12,
          backgroundColor: pressed ? t.pressed : hovered && !props.open ? t.soft : "transparent",
        })}
      >
        {wide && name}
        <View style={{ width: 24, alignItems: "center", paddingTop: 1 }}>{props.mark}</View>
        <View style={{ flex: 1, minWidth: 0, gap: 4 }}>
          {!wide && name}
          <T bold={unread} danger={props.danger} lines={1}>
            {props.text}
          </T>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
            {props.network !== "" && <Net network={props.network} size={20} />}
            <T size={13} muted lines={1}>
              {props.place}
            </T>
          </View>
        </View>
        <Badge value={unread ? 1 : 0} />
      </Pressable>
    </View>
  );
}

/** A message of the assistant or of a workflow that needs an answer. */
function WaitItem(props: { waits: Waits; wide: boolean; onPress: () => void }) {
  const t = useTheme();
  const { run, name, to, network } = props.waits;
  const text = to ? `An answer to ${to} waits for you` : "A message waits for you";
  return (
    <Line
      label={`${name}, ${text}`}
      name={name}
      avatar={<Avatar name={name} short={name === "Assistant" ? "Ai" : undefined} size={32} group />}
      mark={<Check color={t.ink} />}
      text={text}
      network={network}
      place={whenShort(run.createdAt)}
      unread
      wide={props.wide}
      onPress={props.onPress}
    />
  );
}

function Item(props: {
  item: Activity;
  wide: boolean;
  open: boolean;
  picked: boolean;
  /** The user selects lines, so each line shows its box. */
  picks: boolean;
  onPick: () => void;
  onPress: () => void;
}) {
  const t = useTheme();
  const { item: a } = props;
  const [over, setOver] = useState(false);
  const boxed = props.picks || over;
  const failed = a.kind === ActivityKind.FAILED;
  // No other person did it, so the line has the name of the chat.
  const own = failed || a.kind === ActivityKind.REMINDER;
  const Kind = icons[a.kind];
  const name = own ? a.title : a.name || "You";
  const place = failed ? "Open to retry" : own || a.title === a.name ? "Direct chat" : a.title;
  const words = text(a);
  return (
    <Line
      label={`${name}, ${words}${a.unread ? ", new" : ""}`}
      name={name}
      avatar={
        <Pressable
          role="checkbox"
          aria-label={`Select ${name}, ${words}`}
          aria-checked={props.picked}
          onPress={props.onPick}
          onHoverIn={() => setOver(true)}
          onHoverOut={() => setOver(false)}
          hitSlop={8}
          style={{ width: 32, height: 32, alignItems: "center", justifyContent: "center" }}
        >
          {/* Both stay on the page. A click gets lost when its target goes away. */}
          <View style={{ position: "absolute", pointerEvents: "none", opacity: boxed ? 0 : 1 }}>
            <Avatar
              name={name}
              of={own ? a.chat : { case: "personId", value: a.senderId }}
              size={32}
              group={own && a.chat.case === "teamId"}
            />
          </View>
          <View style={{ pointerEvents: "none", opacity: boxed ? 1 : 0 }}>
            <CheckBox on={props.picked} />
          </View>
        </Pressable>
      }
      mark={a.emoji ? <T size={17}>{a.emoji}</T> : Kind && <Kind color={failed ? t.danger : t.ink} />}
      text={words}
      network={a.network}
      place={`${place}  ${whenShort(a.at)}`}
      unread={a.unread}
      danger={failed}
      wide={props.wide}
      open={props.open}
      onPress={props.picks ? props.onPick : props.onPress}
      onHold={props.onPick}
    />
  );
}
