import { type ComponentRef, useContext, useEffect, useRef, useState } from "react";
import { type LayoutRectangle, useWindowDimensions, View, type ViewStyle } from "react-native";
import { api, useAction, useLive } from "./api";
import { useGrab } from "./drag";
import {
  ChangeKind,
  type Chat,
  type ChatOrder,
  type Section as ChatSection,
  type Network,
} from "./gen/tutti/v1/tutti_pb";
import {
  ArrowDown,
  Bell,
  Eye,
  Grip,
  Hide,
  More,
  Mute,
  Pencil,
  Pin,
  Plus,
  Search,
  Send,
  Trash,
} from "./icons";
import {
  Button,
  Card,
  CheckBox,
  ErrorText,
  Field,
  IconButton,
  ListRow,
  MenuRow,
  Net,
  OptionRow,
  Popover,
  Row,
  Section,
  Select,
  Sheet,
  SwitchRow,
  T,
  Tap,
  useAnchor,
} from "./kit";
import { ChatAvatar } from "./mail";
import { arrange, firstOnes, ownOrders, withSectionOrder } from "./order";
import { changeSettings, chatKey, PrefsContext, restoreFlags, toggleFlag, useKept } from "./prefs";
import { useSpaces } from "./Spaces";
import { useTheme } from "./theme";
import { offerUndo } from "./undo";

/** The pinned chats and the other chats are groups too, but nobody made them. */
export const pinned = "pinned";
export const others = "others";
/** This group is only there with a chat. */
export const hidden = "hidden";
/** The groups that always stay at the end, in this order. */
export const last = [others, hidden, "archived"];

export type Group = {
  id: string;
  title: string;
  emoji?: string;
  chats: Chat[];
  order: ChatOrder;
  /** The chats with a new message of a VIP. They show also below a closed section. */
  vips: Chat[];
};
/** A group before its chats are in the order of the user. */
type Loose = Omit<Group, "order" | "vips">;
/** The news that the open chat had when it opened. They stay, so that it does not move while the user reads. */
type Opened = { key: string; unread: number; vipUnread: boolean };
export type Sections = {
  sections: ChatSection[];
  pinnedAt: number;
  /** Chats without a message since this time are with the archived ones. */
  quietBefore?: number;
  /** The hidden chats that are open now have their own group. */
  hiddenApart?: boolean;
  /** The name of the chats without a section. */
  restName: string;
  chatOrder: ChatOrder;
  /** The sections with their own order. */
  sectionOrders: Record<string, ChatOrder>;
  noVipFirst: boolean;
  opened?: Opened;
};

const none = { sections: [], pinnedAt: 0 };

/** An open space shows a part of the chats, so they are not "everything". */
const useRestName = () => (useSpaces().open ? "Chats" : "Everything else");

export function useSections(): Sections {
  const { data = none } = useLive("sections", [ChangeKind.DIRECTORY], (hub) => hub.listSections({}));
  const {
    archiveAfterDays: days,
    hiddenApart,
    chatOrder,
    sectionOrders,
    noVipFirst,
  } = useContext(PrefsContext);
  const quietBefore = days ? Date.now() - days * 24 * 3600_000 : undefined;
  return { ...data, restName: useRestName(), hiddenApart, chatOrder, sectionOrders, noVipFirst, quietBefore };
}

function useOpened(chat?: Chat): Opened | undefined {
  const opened = useRef<Opened>(undefined);
  const key = chat && chatKey(chat);
  if (!key) opened.current = undefined;
  else if (key !== opened.current?.key)
    opened.current = { key, unread: chat.unread, vipUnread: chat.vipUnread };
  // A VIP can also write while the chat is open.
  else if (chat.vipUnread) opened.current = { ...opened.current, vipUnread: true };
  return opened.current;
}

/** The groups of the chat list. While `still` is true, the chats keep their order, and a new one goes first. */
export function useGroups(
  chats: Chat[],
  sections: Sections,
  open: Chat | undefined,
  still: boolean,
): Group[] {
  const last = useRef<Group[]>([]);
  const opened = useOpened(open);
  const groups = allGroups(chats, { ...sections, opened });
  if (still) {
    const at = new Map(last.current.flatMap((g) => g.chats).map((c, i) => [chatKey(c), i]));
    const orders = new Map(last.current.map((g) => [g.id, g.order]));
    // A new order of the user shows at once.
    for (const g of groups)
      if (orders.get(g.id) === g.order)
        g.chats.sort((a, b) => (at.get(chatKey(a)) ?? -1) - (at.get(chatKey(b)) ?? -1));
  }
  last.current = groups;
  return groups;
}

/** Puts the chats of a group in the order of the user. */
function ordered(g: Loose, now: Sections): Group {
  const { opened } = now;
  const was = (c: Chat) => (chatKey(c) === opened?.key ? opened : c);
  const byVip = (c: Chat) => !c.flags?.hidden && (c.vipUnread || was(c).vipUnread);
  const order = now.sectionOrders[g.id] ?? now.chatOrder;
  const chats = arrange(g.chats, order, (c) => was(c).unread > 0);
  return {
    ...g,
    chats: now.noVipFirst ? chats : firstOnes(chats, byVip),
    order,
    vips: chats.filter(byVip),
  };
}

/** All the groups in the order of the screen, also the empty ones. */
export function allGroups(all: Chat[], now: Sections): Group[] {
  const { sections, pinnedAt, quietBefore, hiddenApart } = now;
  const apart = hiddenApart ? all.filter((c) => c.flags?.hidden) : [];
  const chats = all.filter((c) => !apart.includes(c));
  const away = (c: Chat) =>
    c.flags?.archived ||
    // A chat that the user put in a place stays there.
    (quietBefore !== undefined &&
      !c.flags?.pinned &&
      !c.sectionByHand &&
      c.unread === 0 &&
      Number(c.lastAt?.seconds ?? 0n) * 1000 < quietBefore);
  const active = chats.filter((c) => c.lastAt && !away(c));
  const loose = active.filter((c) => !c.flags?.pinned);
  const known = new Set(sections.map((s) => s.id));
  const groups: Loose[] = sections.map((s) => ({
    id: s.id,
    title: s.name,
    emoji: s.emoji,
    chats: loose.filter((c) => c.sectionId === s.id),
  }));
  groups.splice(pinnedAt, 0, {
    id: pinned,
    title: "Pinned",
    emoji: "📌",
    chats: active.filter((c) => c.flags?.pinned),
  });
  return [
    ...groups,
    { id: others, title: now.restName, chats: loose.filter((c) => !known.has(c.sectionId)) },
    ...(apart.length > 0 ? [{ id: hidden, title: "Hidden", emoji: "🔒", chats: apart }] : []),
    { id: "archived", title: "Archived", chats: chats.filter((c) => c.lastAt && away(c)) },
  ].map((g) => ordered(g, now));
}

/** The IDs that the user can put in a different order. */
export const orderOf = (sections: Sections) =>
  allGroups([], sections)
    .map((g) => g.id)
    .filter((id) => !last.includes(id));

function moved(order: string[], from: number, to: number): string[] {
  const ids = [...order];
  ids.splice(to, 0, ...ids.splice(from, 1));
  return ids;
}

export const moveGroup = (sections: Sections, id: string, by: number) => {
  const order = orderOf(sections);
  const from = order.indexOf(id);
  return api.orderSections({ sectionIds: moved(order, from, from + by) });
};

const targetOf = (c: Chat) => c.target as { case: "personId"; value: string };

/** Puts a chat in a group, as a drag does. */
export async function putChat(chat: Chat, group: string) {
  if (group === pinned) {
    if (!chat.flags?.pinned) await toggleFlag(chat, "pinned");
    return;
  }
  const sectionId = group === others ? "" : group;
  if (chat.sectionId !== sectionId) await api.setChatSection({ target: targetOf(chat), sectionId });
  if (chat.flags?.pinned) await toggleFlag(chat, "pinned");
}

/** Lets the networks of the sections decide. */
const freeChat = (chat: Chat) => api.setChatSection({ target: targetOf(chat), automatic: true });

/** Puts a chat where this copy of it is. */
async function putBack(chat: Chat) {
  await (chat.sectionByHand
    ? api.setChatSection({ target: targetOf(chat), sectionId: chat.sectionId })
    : freeChat(chat));
  await restoreFlags(chat);
}

const words = (all: string[]) =>
  all.length < 2 ? all.join("") : `${all.slice(0, -1).join(", ")} and ${all.at(-1)}`;

/** Makes the sections of the chat list. */
export function SectionsSheet(props: {
  chats: Chat[];
  networks: Network[];
  /** The group to show first. */
  start?: string;
  onClose: () => void;
}) {
  const t = useTheme();
  const live = useSections();
  const { sections } = live;
  const [closed] = useKept<Record<string, boolean>>("closed-sections", {});
  const [name, setName] = useState("");
  const field = useRef<ComponentRef<typeof Field>>(null);
  const [picked, setPicked] = useState(props.start);
  const [renames, setRenames] = useState(false);
  const { run, error, busy } = useAction();
  const saved = orderOf(live);
  // The new order shows immediately. The list loads again a moment later.
  const [wanted, setWanted] = useState<string[]>();
  const savedKey = saved.join();
  useEffect(() => setWanted(undefined), [savedKey]);
  const order = wanted?.length === saved.length ? wanted : saved;
  const [heights, setHeights] = useState<Record<string, number>>({});
  const [drag, setDrag] = useState<{ from: number; to: number; dy: number }>();

  const all = allGroups(props.chats, live);
  const groups = order.flatMap((id) => all.find((g) => g.id === id) ?? []);
  const rest = all.find((g) => g.id === others);
  const now = groups.find((g) => g.id === picked);
  const section = sections.find((s) => s.id === picked);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const about = (g: Group) => {
    const s = sections.find((x) => x.id === g.id);
    const count = g.chats.length === 1 ? "1 chat" : `${g.chats.length} chats`;
    const more = [
      s && s.networks.length > 0 && `New ${words(s.networks.map(label))} chats go here.`,
      closed[g.id] && "Closed.",
      g.id === others && "Always last.",
    ].filter(Boolean);
    return more.length > 0 ? `${count}. ${more.join(" ")}` : count;
  };
  const options = useContext(PrefsContext);
  // The pinned chats are no saved section, so an option has their silence.
  const quietOf = (g: Group) =>
    g.id === pinned ? options.quietPinned : sections.find((s) => s.id === g.id)?.quiet;
  const setQuiet = (g: Group, quiet: boolean) => {
    const s = sections.find((x) => x.id === g.id);
    void run(() =>
      s ? api.saveSection({ section: { ...s, quiet } }) : changeSettings(() => ({ quietPinned: quiet })),
    );
  };
  const changeHides = (g: Group) =>
    void run(() =>
      changeSettings(({ emptySections: shown }) => ({
        emptySections: shown.includes(g.id) ? shown.filter((id) => id !== g.id) : [...shown, g.id],
      })),
    );
  const move = (from: number, to: number) => {
    if (from === to) return;
    const sectionIds = moved(order, from, to);
    setWanted(sectionIds);
    void run(() => api.orderSections({ sectionIds })).then((ok) => ok || setWanted(undefined));
  };
  const pick = (id: string) => {
    setPicked(id);
    setRenames(false);
  };
  const add = () => {
    let id = "";
    void run(async () => {
      id = (await api.saveSection({ section: { name: name.trim() } })).section?.id ?? "";
    }).then((ok) => {
      if (!ok) return;
      setName("");
      pick(id);
    });
  };
  /** The row where the dragged one goes, after a move of dy points. */
  const place = (from: number, dy: number) => {
    const height = (i: number) => heights[order[i] ?? ""] ?? 60;
    let to = from;
    let left = Math.abs(dy);
    const by = Math.sign(dy);
    while (order[to + by] && left > height(to + by) / 2) {
      to += by;
      left -= height(to);
    }
    return to;
  };
  /** How far a row goes to make space for the dragged one. */
  const shift = (i: number) => {
    if (!drag) return 0;
    const { from, to, dy } = drag;
    if (i === from) return dy;
    const height = heights[order[from] ?? ""] ?? 60;
    if (from < i && i <= to) return -height;
    return to <= i && i < from ? height : 0;
  };
  return (
    <Sheet page title="Sections" width={540} onClose={props.onClose}>
      <ErrorText text={error} />
      <T size={14} muted>
        Drag a section to move it. Drag a chat onto a section to put it there.
      </T>
      <View
        role="list"
        aria-label="Order of the sections"
        style={{ borderWidth: 1, borderColor: t.line, borderRadius: t.radius, backgroundColor: t.surface }}
      >
        {groups.map((g, i) => (
          <GroupRow
            key={g.id}
            group={g}
            about={about(g)}
            section={sections.find((s) => s.id === g.id)}
            picked={g.id === picked}
            lifted={drag?.from === i}
            shift={shift(i)}
            moves={drag !== undefined}
            busy={busy}
            first={i === 0}
            last={i === groups.length - 1}
            onSize={(r) => setHeights((old) => ({ ...old, [g.id]: r.height }))}
            onPick={() => pick(g.id)}
            onMove={(by) => move(i, i + by)}
            onRename={() => {
              setPicked(g.id);
              setRenames(true);
            }}
            onDelete={() => void run(() => api.deleteSection({ sectionId: g.id }))}
            quiet={quietOf(g)}
            onQuiet={() => setQuiet(g, !quietOf(g))}
            hides={!options.emptySections.includes(g.id)}
            onHides={() => changeHides(g)}
            onDrag={(dy) => setDrag({ from: i, to: place(i, dy), dy })}
            onDrop={(dy) => {
              setDrag(undefined);
              if (dy !== undefined) move(i, place(i, dy));
            }}
          />
        ))}
        {rest && (
          <View role="listitem" style={rowStyle}>
            <View style={{ flex: 1, paddingLeft: 68 }}>
              <T weight="medium">{rest.title}</T>
              <T size={13} muted>
                {about(rest)}
              </T>
            </View>
          </View>
        )}
      </View>
      <View style={{ flexDirection: "row", gap: 8 }}>
        <Field
          ref={field}
          label="Name of a new section"
          hideLabel
          low
          placeholder="Name a new section"
          value={name}
          onChangeText={setName}
          onSubmitEditing={() => name.trim() && add()}
        />
        <Button
          label="Add"
          icon={Plus}
          space="roomy"
          hint="Add the section"
          disabled={busy}
          onPress={() => (name.trim() ? add() : field.current?.focus())}
        />
      </View>
      {section && renames && (
        <Rename
          key={`rename-${section.id}`}
          section={section}
          run={run}
          busy={busy}
          onDone={() => setRenames(false)}
        />
      )}
      {now && (
        <Content
          key={now.id}
          group={now}
          section={section}
          chats={props.chats}
          networks={props.networks}
          quiet={quietOf(now)}
          onQuiet={(quiet) => setQuiet(now, quiet)}
          run={run}
        />
      )}
    </Sheet>
  );
}

const rowStyle: ViewStyle = {
  minHeight: 60,
  flexDirection: "row",
  alignItems: "center",
  gap: 10,
  paddingLeft: 10,
  paddingRight: 6,
  paddingVertical: 6,
};

function GroupRow(props: {
  group: Group;
  about: string;
  section?: ChatSection;
  picked: boolean;
  lifted: boolean;
  shift: number;
  /** True while the user drags a row. */
  moves: boolean;
  busy: boolean;
  first: boolean;
  last: boolean;
  onSize: (r: LayoutRectangle) => void;
  onPick: () => void;
  onMove: (by: number) => void;
  onRename: () => void;
  onDelete: () => void;
  quiet?: boolean;
  onQuiet: () => void;
  /** It is not in the chat list while it has no chat. */
  hides: boolean;
  onHides: () => void;
  onDrag: (dy: number) => void;
  onDrop: (dy?: number) => void;
}) {
  const t = useTheme();
  const { group: g, section: s } = props;
  const menu = useAnchor();
  const [from, setFrom] = useState(0);
  const grip = useGrab<ComponentRef<typeof View>>({
    onStart: (p) => setFrom(p.y),
    onMove: (at, start) => props.onDrag(at.y - start.y),
    onEnd: (at) => props.onDrop(at && at.y - from),
  });
  const act = (run: () => void) => () => {
    menu.close();
    run();
  };
  const strong = props.picked || props.lifted;
  // A phone has no place for the arrows, so they are in the menu.
  const phone = useWindowDimensions().width < 600;
  const canMove = phone && !(props.first && props.last);
  const menuLabel = s
    ? `Rename, mute or delete ${g.title}`
    : `${canMove ? "Move or mute" : "Mute"} ${g.title}`;
  return (
    <View
      role="listitem"
      onLayout={(e) => props.onSize(e.nativeEvent.layout)}
      style={[
        rowStyle,
        {
          borderBottomWidth: 1,
          borderColor: strong ? "transparent" : t.line,
          borderRadius: strong ? 14 : 0,
          zIndex: props.lifted ? 2 : strong ? 1 : 0,
          backgroundColor: strong ? t.surface : undefined,
          boxShadow: strong ? `0 0 0 2px ${t.ink}, 0 8px 24px ${t.shadow}` : undefined,
          transform: [{ translateY: props.shift }],
        },
        props.moves && !props.lifted && ({ transition: "transform 120ms" } as ViewStyle),
      ]}
    >
      <View
        ref={grip}
        aria-hidden
        style={
          { width: 24, height: 44, alignItems: "center", justifyContent: "center", ...grab } as ViewStyle
        }
      >
        <Grip color={t.muted} />
      </View>
      <Tap
        corner="inner"
        label={`Change ${g.title}`}
        aria-pressed={props.picked}
        onPress={props.onPick}
        style={{
          flex: 1,
          minWidth: 0,
          minHeight: 44,
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
        }}
      >
        <T size={18} style={{ width: 24, textAlign: "center" }}>
          {g.emoji || "•"}
        </T>
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="medium" lines={1}>
            {g.title}
          </T>
          <T size={13} muted>
            {props.about}
          </T>
        </View>
      </Tap>
      <Row gap={10} wrap={false}>
        {!phone && (
          <>
            <IconButton
              label={`Move ${g.title} up`}
              second
              icon={Send}
              disabled={props.busy || props.first}
              onPress={() => props.onMove(-1)}
            />
            <IconButton
              label={`Move ${g.title} down`}
              second
              icon={ArrowDown}
              disabled={props.busy || props.last}
              onPress={() => props.onMove(1)}
            />
          </>
        )}
        {/* Nobody can rename or delete the pinned chats. */}
        <View ref={menu.ref} style={{ width: 44 }}>
          <IconButton label={menuLabel} icon={More} disabled={!s && props.busy} onPress={menu.open} />
        </View>
      </Row>
      {menu.anchor && (
        <Popover low anchor={menu.anchor} label={g.title} width={260} onClose={menu.close}>
          {canMove && !props.first && (
            <MenuRow label="Move up" left={<Send color={t.ink} />} onPress={act(() => props.onMove(-1))} />
          )}
          {canMove && !props.last && (
            <MenuRow
              label="Move down"
              left={<ArrowDown color={t.ink} />}
              onPress={act(() => props.onMove(1))}
            />
          )}
          {s && <MenuRow label="Rename" left={<Pencil color={t.ink} />} onPress={act(props.onRename)} />}
          <MenuRow
            label={props.quiet ? "Unmute at night and on weekends" : "Mute at night and on weekends"}
            left={props.quiet ? <Bell color={t.ink} /> : <Mute color={t.ink} />}
            onPress={act(props.onQuiet)}
          />
          <MenuRow
            label={props.hides ? "Show when empty" : "Hide when empty"}
            left={props.hides ? <Eye color={t.ink} /> : <Hide color={t.ink} />}
            onPress={act(props.onHides)}
          />
          {s && (
            <MenuRow
              label="Delete section"
              detail="The chats stay in the list"
              left={<Trash color={t.danger} />}
              onPress={act(props.onDelete)}
            />
          )}
        </Popover>
      )}
    </View>
  );
}

// Without this, a finger on the handle scrolls the panel.
const grab = { cursor: "grab", touchAction: "none" };

type Run = (f: () => Promise<unknown>) => Promise<boolean>;

function Rename(props: { section: ChatSection; run: Run; busy: boolean; onDone: () => void }) {
  const { section: s } = props;
  const [name, setName] = useState(s.name);
  const [emoji, setEmoji] = useState(s.emoji);
  const save = () =>
    void props
      .run(() => api.saveSection({ section: { ...s, name: name.trim(), emoji: emoji.trim() } }))
      .then((ok) => ok && props.onDone());
  return (
    <View role="region" aria-label={`Rename ${s.name}`} style={{ gap: 12 }}>
      <View style={{ flexDirection: "row", gap: 8 }}>
        <View style={{ width: 130 }}>
          <Field label="Emoji" value={emoji} onChangeText={setEmoji} />
        </View>
        <Field
          label="Section name"
          autoFocus
          value={name}
          onChangeText={setName}
          onSubmitEditing={() => name.trim() && save()}
        />
      </View>
      <Row>
        <Button kind="solid" label="Save section" disabled={props.busy || !name.trim()} onPress={save} />
        <Button kind="quiet" label="Cancel" onPress={props.onDone} />
      </Row>
    </View>
  );
}

/** What goes in a group: the chats, the networks, and when it is silent. */
function Content(props: {
  group: Group;
  section?: ChatSection;
  chats: Chat[];
  networks: Network[];
  quiet?: boolean;
  onQuiet: (quiet: boolean) => void;
  run: Run;
}) {
  const { group: g, section: s, run } = props;
  const { sectionOrders } = useContext(PrefsContext);
  const [picks, setPicks] = useState(false);
  const menu = useAnchor();
  const byHand = props.chats.filter((c) => (s ? c.sectionByHand && c.sectionId === s.id : c.flags?.pinned));
  const save = (change: Partial<ChatSection>) =>
    s && void run(() => api.saveSection({ section: { ...s, ...change } }));
  return (
    <Section title={g.title} note="A chat you move by hand stays where you put it.">
      <Card>
        <OptionRow title="Chats you put here" subtitle={byHand.map((c) => c.title).join(", ") || "None"}>
          <Button
            kind="quiet"
            space="tight"
            label="Change"
            hint="Change the chats"
            onPress={() => setPicks(true)}
          />
        </OptionRow>
        {s && (
          <OptionRow title="New chats from">
            <Row gap={6}>
              {s.networks.map((n) => (
                <Net key={n} network={n} />
              ))}
              <View ref={menu.ref}>
                <IconButton label="Add a network" icon={Plus} onPress={menu.open} />
              </View>
            </Row>
          </OptionRow>
        )}
        <OptionRow title="Order of the chats">
          <Select
            label="Order of the chats"
            value={sectionOrders[g.id]}
            onChange={(order) => void run(() => changeSettings(withSectionOrder(g.id, order)))}
            options={ownOrders}
          />
        </OptionRow>
        <SwitchRow title="Mute at night and on weekends" on={props.quiet ?? false} onChange={props.onQuiet} />
      </Card>
      {menu.anchor && s && (
        <Popover anchor={menu.anchor} label="New chats from" width={240} onClose={menu.close}>
          {props.networks.map((n) => {
            const on = s.networks.includes(n.id);
            return (
              <MenuRow
                key={n.id}
                label={n.label}
                hint={`Chats from ${n.label}`}
                left={<Net network={n.id} />}
                selected={on}
                onPress={() =>
                  save({ networks: on ? s.networks.filter((x) => x !== n.id) : [...s.networks, n.id] })
                }
              />
            );
          })}
        </Popover>
      )}
      {picks && (
        <PickChats
          title={`Chats in ${g.title}`}
          chats={props.chats.filter((c) => c.lastAt)}
          picked={new Set(byHand.map(chatKey))}
          onClose={() => setPicks(false)}
          onPick={(c, on) =>
            run(() =>
              s
                ? api.setChatSection(
                    on ? { target: targetOf(c), sectionId: s.id } : { target: targetOf(c), automatic: true },
                  )
                : toggleFlag(c, "pinned"),
            )
          }
        />
      )}
    </Section>
  );
}

function PickChats(props: {
  title: string;
  chats: Chat[];
  picked: Set<string>;
  onPick: (c: Chat, on: boolean) => void;
  onClose: () => void;
}) {
  const [search, setSearch] = useState("");
  const text = search.trim().toLowerCase();
  return (
    <Sheet title={props.title} onClose={props.onClose}>
      <Field
        label="Find a chat for the section"
        hideLabel
        icon={Search}
        placeholder="Find a chat"
        value={search}
        onChangeText={setSearch}
      />
      <Card>
        {props.chats
          .filter((c) => c.title.toLowerCase().includes(text))
          .map((c) => {
            const on = props.picked.has(chatKey(c));
            return (
              <ListRow
                key={chatKey(c)}
                left={
                  <>
                    <CheckBox on={on} />
                    <ChatAvatar chat={c} size={36} selected={on} />
                  </>
                }
                title={c.title}
                hint={`Put ${c.title} here`}
                selected={on}
                onPress={() => props.onPick(c, !on)}
              />
            );
          })}
      </Card>
    </Sheet>
  );
}

/** The section that shows a chat, for example "💼 Work". */
export function sectionName(chat: Chat, { sections, restName }: Sections): string {
  const own = sections.find((s) => s.id === chat.sectionId);
  if (chat.flags?.pinned) return "Pinned";
  return own ? `${own.emoji} ${own.name}`.trim() : restName;
}

/** The section of one chat, and the menu that moves it. */
export function SectionRow(props: { chat: Chat; run: (f: () => Promise<unknown>) => unknown }) {
  const t = useTheme();
  const live = useSections();
  const { sections, restName } = live;
  const menu = useAnchor();
  const { chat, run } = props;
  const now = sections.find((s) => s.id === chat.sectionId);
  const name = sectionName(chat, live);
  const put = (group: string) => () => {
    menu.close();
    void run(async () => {
      await (group === "automatic" ? freeChat(chat) : putChat(chat, group));
      offerUndo({ text: `Changed for ${chat.title}`, always: true, run: () => putBack(chat) });
    });
  };
  return (
    <View ref={menu.ref}>
      <ListRow opens title="Section" subtitle={name} hint={`Section: ${name}`} onPress={menu.open} />
      {menu.anchor && (
        <Popover anchor={menu.anchor} label="Section" width={280} onClose={menu.close}>
          <MenuRow
            label="Pinned"
            left={<Pin color={t.ink} />}
            selected={chat.flags?.pinned ?? false}
            onPress={put(pinned)}
          />
          {sections.map((s) => (
            <MenuRow
              key={s.id}
              label={`${s.emoji} ${s.name}`.trim()}
              selected={!chat.flags?.pinned && s.id === now?.id}
              onPress={put(s.id)}
            />
          ))}
          <MenuRow label={restName} selected={!chat.flags?.pinned && !now} onPress={put(others)} />
          <MenuRow label="Let the network decide" onPress={put("automatic")} />
        </Popover>
      )}
    </View>
  );
}
