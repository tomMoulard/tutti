import { type DescMessage, equals, type MessageShape } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate, timestampMs } from "@bufbuild/protobuf/wkt";
import * as Clipboard from "expo-clipboard";
import {
  type ComponentRef,
  memo,
  type ReactNode,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { type GestureResponderEvent, ScrollView, useWindowDimensions, View } from "react-native";
import { Album } from "./Album";
import { api, useAction } from "./api";
import { goBack } from "./back";
import { saveEvent } from "./cards";
import { CodeButton, EditSheet, EmojiSheet, summary, useOldCode } from "./change";
import { DeleteSheet, goneText, Refused, refusals, StillThere, someHaveIt } from "./Deletion";
import {
  failedOf,
  missedOf,
  moves,
  nobody,
  progress,
  StatusLine,
  stepOf,
  type Thing,
  waitsFor,
  waitWords,
} from "./delivery";
import { ignoreLift, onlyTouch, onRightClick, textSelect } from "./device";
import { EmojiMenu } from "./Emoji";
import { Failed, Missed, MoreWays } from "./Failed";
import { Attachments, aboutMessage, useShowsWords } from "./files";
import {
  type Chat,
  DeliveryStatus,
  type Message,
  MessageAction,
  MessageSchema,
  type Network,
  NetworkSchema,
  type Team,
  type TeamMember,
  TeamSchema,
  type Topic,
  TopicSchema,
} from "./gen/tutti/v1/tutti_pb";
import { messageEvent } from "./gestures";
import { NewMessages, ThreadOptions } from "./InPlace";
import {
  AddToCalendar,
  Back,
  Check,
  Clock,
  Copy,
  Emoji,
  File,
  Forward,
  Globe,
  Hide,
  Lock,
  More,
  Next,
  Pencil,
  Pin,
  Reply,
  Star,
  Tag,
  Thread,
  Trash,
} from "./icons";
import {
  ActionBar,
  Avatar,
  Badge,
  type BubbleKind,
  Button,
  Card,
  Chip,
  EmojiButton,
  ErrorText,
  IconButton,
  ListRow,
  MenuRow,
  MessageBox,
  Popover,
  QuoteBox,
  Reaction,
  Row,
  SelectableRow,
  Separator,
  Sheet,
  T,
  Tap,
  Toolbar,
  useAnchor,
  useBubble,
  useBubbleColors,
} from "./kit";
import { LinkCard, useLinkPreview, withoutLink } from "./LinkCard";
import { useUser } from "./Login";
import { Backdrop, Written } from "./look";
import { MentionCard } from "./MentionCard";
import { AddedLine, whoGot } from "./mail";
import { Markdown } from "./markdown";
import { NamePress, type PressedName, ShowNames, takeNames } from "./mentions";
import { firstName, senderOf, writerOf } from "./names";
import { atOnce, margin, Near, NearList, waits } from "./near";
import { numberText } from "./numbers";
import { MissingLanguage } from "./onDevice";
import type { Kept } from "./outbox";
import { PlaceCard, runs } from "./PlaceCard";
import { spaced } from "./phone";
import { usePrefs, vibrate } from "./prefs";
import { RemindSheet } from "./Remind";
import { RichCard } from "./RichCard";
import type { Selection } from "./Selection";
import {
  Mark,
  markWidth,
  networkLabel,
  placesOf,
  SenderMark,
  sharedFirstNames,
  useHasPhotos,
} from "./Sender";
import { Suggestions, tellsAlarm } from "./Suggestions";
import { Swipe } from "./Swipe";
import { TimeLeft, useOver } from "./Timers";
import { TranslationLine, TranslationOffer, TranslationSheet } from "./Translation";
import { useTheme } from "./theme";
import { day, dayAt, dayKey, dayTime, onDate, time, timeInside, tomorrowMorning, whenLater } from "./time";
import { type Translated, useTranslation } from "./translate";
import { translateHere } from "./translateHere";
import { offerUndo } from "./undo";
import { LateCard, Outbox } from "./Waiting";

export type Common = {
  networks: Network[];
  topics?: Topic[];
  /** The place of a message, when a team chat has more than one. */
  placeOf?: (m: Message) => string;
  showSender?: boolean;
  /** True when the network of the message has reactions. */
  canReact?: (m: Message) => boolean;
  /** False when the person reads no answer. */
  canReply?: (m: Message) => boolean;
  /** The text goes in the message field. */
  onReply?: (m: Message, text?: string) => void;
  /** Sends an emoji as a reply, where the network has no reactions. */
  onEmoji?: (m: Message, emoji: string, clientId: string) => Promise<unknown>;
  /** Where this emoji goes: all the networks, and the number of people of a relay team. */
  emojiTo?: (m: Message) => { networks: string[]; people?: number };
  /** True when an answer opens a thread. */
  threads?: (m: Message) => boolean;
  onUnread?: (m: Message) => void;
  /** Starts the selection of many messages. */
  onSelect?: (m: Message) => void;
  onForward?: (m: Message) => void;
  /** Explains a message that Tutti keeps after its author deleted it. */
  onKept?: (m: Message) => void;
  onThread?: (id: string) => void;
  /** Gets a message that did not leave, because the user stopped it. */
  onUndo?: (m: Message) => void;
  /** The networks that can send a failed message in place of its own. */
  others?: (m: Message) => Network[];
  /** True in the thread itself, where a link to the thread has no use. */
  inThread?: boolean;
  /** The email with many people that this chat shows. */
  mail?: Team;
  /** Who sees the live location of the user: the first name of the person, or "The group". */
  to?: string;
  /** Shares the live location of the user, on the network of this message. */
  onShareLive?: (m: Message) => void;
  /** Puts a name with its "@" in the message field. */
  onWriteName?: (name: string) => void;
  /** Opens a different chat. */
  onChat?: (target: Chat["target"]) => void;
};

// What the user does with a message. A bubble calls them, and never shows them.
const handlers = [
  "onReply",
  "onEmoji",
  "onUnread",
  "onSelect",
  "onForward",
  "onKept",
  "onThread",
  "onUndo",
  "onChat",
  "onShareLive",
  "onWriteName",
] as const;
type Handler = (typeof handlers)[number];

/**
 * Gives each function of the chat one form that never changes, and that calls
 * what the chat has now. So a bubble does not draw again for a new function.
 */
function useFixed(props: Common): Common {
  const now = useRef(props);
  now.current = props;
  const fixed = useRef<Partial<Record<Handler, (...all: never[]) => unknown>>>({}).current;
  const out: Common = {
    networks: props.networks,
    topics: props.topics,
    placeOf: props.placeOf,
    showSender: props.showSender,
    canReact: props.canReact,
    canReply: props.canReply,
    emojiTo: props.emojiTo,
    threads: props.threads,
    others: props.others,
    inThread: props.inThread,
    mail: props.mail,
    to: props.to,
  };
  for (const name of handlers) {
    if (!props[name]) continue;
    fixed[name] ??= (...all: never[]) =>
      (now.current[name] as ((...x: never[]) => unknown) | undefined)?.(...all);
    (out as Record<Handler, unknown>)[name] = fixed[name];
  }
  return out;
}

function sameList<S extends DescMessage>(schema: S, a?: MessageShape<S>[], b?: MessageShape<S>[]) {
  if (a === b) return true;
  return (
    a?.length === b?.length && (a ?? []).every((x, i) => b?.[i] !== undefined && equals(schema, x, b[i]))
  );
}

/**
 * True when a bubble shows the same as before. The chat loads again after each
 * event, and all its messages are new objects that say the same. What the chat
 * permits for a message can change with no change of the message.
 */
function sameBubble(a: BubbleProps, b: BubbleProps): boolean {
  const { message: m } = a;
  const { message: n } = b;
  const to = [a.emojiTo?.(m), b.emojiTo?.(n)];
  return (
    a.first === b.first &&
    a.last === b.last &&
    !a.flat === !b.flat &&
    !a.noMark === !b.noMark &&
    !a.found === !b.found &&
    !a.fullName === !b.fullName &&
    !a.root === !b.root &&
    !a.textOnly === !b.textOnly &&
    a.toldBelow?.join() === b.toldBelow?.join() &&
    a.today === b.today &&
    samePosition(a.ownLive, b.ownLive) &&
    a.showSender === b.showSender &&
    a.inThread === b.inThread &&
    handlers.every((name) => a[name] === b[name]) &&
    (m === n || equals(MessageSchema, m, n)) &&
    sameList(NetworkSchema, a.networks, b.networks) &&
    sameList(TopicSchema, a.topics, b.topics) &&
    sameList(TeamSchema, a.mail && [a.mail], b.mail && [b.mail]) &&
    a.placeOf?.(m) === b.placeOf?.(n) &&
    a.canReact?.(m) === b.canReact?.(n) &&
    a.canReply?.(m) === b.canReply?.(n) &&
    a.threads?.(m) === b.threads?.(n) &&
    to[0]?.people === to[1]?.people &&
    to[0]?.networks.join() === to[1]?.networks.join() &&
    a
      .others?.(m)
      .map((x) => x.id)
      .join() ===
      b
        .others?.(n)
        .map((x) => x.id)
        .join()
  );
}

/** True when the two show the user at the same point of the map. */
const samePosition = (a?: Message, b?: Message) =>
  a?.id === b?.id && a?.place?.latitude === b?.place?.latitude && a?.place?.longitude === b?.place?.longitude;

/** Tells if a person was in the email when this message left. */
const wasThere = (who: TeamMember, m: Message) =>
  !who.joinedAt || (m.sentAt !== undefined && timestampMs(who.joinedAt) <= timestampMs(m.sentAt));

/** Messages in one group have the same sender and place, and are close in time. */
function sameGroup(a: Message | undefined, b: Message | undefined, minutes: number): boolean {
  if (!a || !b || a.notice || b.notice || day(a.sentAt) !== day(b.sentAt)) return false;
  return (
    a.fromMe === b.fromMe &&
    a.senderName === b.senderName &&
    a.senderPersonId === b.senderPersonId &&
    a.network === b.network &&
    a.accountId === b.accountId &&
    a.teamId === b.teamId &&
    a.onlyPersonId === b.onlyPersonId &&
    !a.onlySome &&
    !b.onlySome &&
    a.authorDeleted === b.authorDeleted &&
    a.deleted === b.deleted &&
    a.topicId === b.topicId &&
    a.automated === b.automated &&
    a.workflowName === b.workflowName &&
    !a.forwardedFrom === !b.forwardedFrom &&
    !a.thread &&
    (b.sentAt?.seconds ?? 0n) - (a.sentAt?.seconds ?? 0n) < BigInt(minutes) * 60n
  );
}

/** About the height of a message that is not drawn yet. */
function heightOf(m: Message): number {
  const lines = m.body.split("\n").reduce((n, line) => n + Math.max(1, Math.ceil(line.length / 60)), 0);
  return 24 + 22 * Math.min(lines, 40) + 240 * (m.attachments.length + (m.place || m.card ? 1 : 0));
}

/** The place of the last message that can be new. The user can make each message up to it unread. */
export const lastOfOthers = (messages: Message[]) =>
  messages.findLastIndex((m) => !m.fromMe && !m.notice && !m.deleted);

const state = (m: Message) => m.deliveries.find((d) => d.status !== DeliveryStatus.SENT)?.status;

/** The hub gives no more messages of one chat than this. */
export const maxMessages = 5000;

export function MessageList(
  props: Common & {
    messages: Message[];
    scheduled: Message[];
    hasMore: boolean;
    /** Asks for older messages. With `far`, for many, because a message far away must show. */
    onMore: (far?: boolean) => void;
    /** The messages that only the networks have. */
    older: { has: boolean; busy: boolean; load: () => void; fill: () => Promise<void> };
    /** Shows this message in place of the last one. A new object shows it again. */
    jump?: { id: string };
    /** The messages that wait on this device. */
    outbox: Kept[];
    /** The people who write now, below the last message. */
    writers?: ReactNode;
    /** Gets the last message that the user saw. */
    onSeen?: (id: string) => void;
    /** The user made this message unread again. */
    newFrom?: string;
    selection?: Selection;
  },
) {
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const phone = useWindowDimensions().width < 600;
  const { messages, jump, hasMore, onMore } = props;
  const common = useFixed(props);
  // The times of a message name the day, so a new day draws them again.
  const today = dayKey();
  const { groupMinutes, networkOnChange, newLineStays, pauseImport } = usePrefs();
  const last = messages.at(-1)?.id;
  // The hub marks the messages as read immediately, but the line must stay.
  const [firstNew] = useState(() => messages.find((m) => m.unread)?.id);
  const missed = useMemo(() => missedOf(messages), [messages]);
  const shared = useMemo(() => sharedFirstNames(messages), [messages]);
  const newLine = props.newFrom ?? firstNew;
  // The line stays until the user answers, or leaves the chat.
  const lastMine = messages.findLast((m) => m.fromMe)?.id;
  const [line, setLine] = useState({ id: newLine, mine: lastMine });
  if (line.id !== newLine) setLine({ id: newLine, mine: lastMine });
  const newAt = messages.findIndex((m) => m.id === newLine);
  const answered =
    !newLineStays && lastMine !== line.mine && messages.findIndex((m) => m.id === lastMine) > newAt;
  const theirs = lastOfOthers(messages);
  const news = newAt < 0 || answered ? [] : messages.slice(newAt).filter((m) => !m.fromMe && !m.notice);
  const isFirstNew = (i: number) => i === newAt && news.length > 0;
  /** The message does not belong to the one above it. */
  const startsGroup = (i: number) => isFirstNew(i) || !sameGroup(messages[i - 1], messages[i], groupMinutes);
  // The bar tells about the line above the view, until the user reaches it.
  const [reached, setReached] = useState<string>();
  const [above, setAbove] = useState(false);
  const [found, setFound] = useState<{ id: string }>();
  // The message of a file, after the viewer.
  const [shownHere, setShownHere] = useState<string>();
  const showHere = (id: string) => {
    document.getElementById(`message-${id}`)?.scrollIntoView({ block: "center" });
    setShownHere(id);
  };
  useEffect(() => setShownHere(undefined), [jump]);
  const isFound = (m: Message) => m.id === (shownHere ?? found?.id);
  const jumpTo = found === jump ? undefined : jump?.id;
  // A change of the layout must not move the view, unless it is at the end.
  const atEnd = useRef(true);
  const height = useRef(0);
  const [away, setAway] = useState(false);
  const started = useRef(false);
  const mine = messages.at(-1)?.fromMe;
  const waiting = props.scheduled.length + props.outbox.length;
  const unread = messages.filter((m) => m.unread);
  // After a jump, the messages between the first new one and the view are not seen.
  const jumped = useRef(false);
  const askedWith = useRef<Message[]>(undefined);
  const findLine = () => {
    const view = (scroll.current?.getScrollableNode() as HTMLElement | undefined)?.getBoundingClientRect();
    const at = newLine ? document.getElementById(`message-${newLine}`)?.getBoundingClientRect() : undefined;
    if (!started.current || !view || !at) return;
    setAbove(at.top < view.top - 4);
    if (at.top >= view.top - 4 && at.top < view.bottom) setReached(newLine);
  };
  const look = useRef(() => {});
  look.current = () => {
    if (typeof document !== "undefined") findLine();
    if (!props.onSeen || !started.current || typeof document === "undefined" || !document.hasFocus()) return;
    const view = (scroll.current?.getScrollableNode() as HTMLElement | undefined)?.getBoundingClientRect();
    if (!view) return;
    let seen: string | undefined;
    for (const m of unread) {
      const part = document.getElementById(`message-${m.id}`);
      const place = part?.getBoundingClientRect();
      if (!place || place.bottom > view.bottom + 4) break;
      // The place of the message is in the view, but its text is not there yet.
      if (waits(part) && place.bottom > view.top) break;
      if (!seen && jumped.current && place.bottom < view.top && !atEnd.current) return;
      seen = m.id;
    }
    if (!seen) return;
    jumped.current = false;
    props.onSeen(seen);
  };
  useEffect(() => look.current(), [messages]);
  useEffect(() => {
    if (typeof window === "undefined" || !window.addEventListener) return;
    const focus = () => look.current();
    window.addEventListener("focus", focus);
    return () => window.removeEventListener("focus", focus);
  }, []);
  useEffect(() => {
    // Wait for the layout, or the view stops before the last message.
    const timer = setTimeout(() => {
      const line =
        !started.current && firstNew && typeof document !== "undefined"
          ? document.getElementById(`message-${firstNew}`)
          : undefined;
      if (jumpTo) {
        started.current = true;
        return;
      }
      if (line) {
        // The view starts at the first new message. It is at the end when all of them fit.
        atEnd.current = false;
        line.scrollIntoView({ block: "start" });
        // Without a move there is no scroll event.
        const view = scroll.current?.getScrollableNode() as HTMLElement | undefined;
        if (view) atEnd.current = view.scrollHeight - view.scrollTop - view.clientHeight < 40;
        setAway(!atEnd.current);
      } else if (!started.current || atEnd.current || mine || waiting > 0) {
        scroll.current?.scrollToEnd({ animated: false });
      }
      started.current = true;
      look.current();
    }, 0);
    return () => clearTimeout(timer);
  }, [last, waiting]);
  useEffect(() => {
    if (!jumpTo || typeof document === "undefined") return;
    if (messages.some((m) => m.id === jumpTo)) {
      jumped.current = true;
      const show = () => document.getElementById(`message-${jumpTo}`)?.scrollIntoView({ block: "center" });
      show();
      // A smooth scroll that still moves adds one more step to the next frame.
      requestAnimationFrame(() => requestAnimationFrame(show));
      // The list can grow before the scroll event, and it must not go to its end then.
      const view = scroll.current?.getScrollableNode() as HTMLElement | undefined;
      if (view) atEnd.current = view.scrollHeight - view.scrollTop - view.clientHeight < 40;
      setFound(jump);
    } else if (hasMore && messages.length < maxMessages && askedWith.current !== messages) {
      // One step for each answer of the hub. The messages stay on the screen in between.
      askedWith.current = messages;
      onMore(true);
    }
  }, [jump, jumpTo, messages, hasMore, onMore]);
  // The first frame is already at the end, or the list draws its oldest messages for nothing.
  // Not before a jump: the messages at the end would count as seen.
  useLayoutEffect(() => {
    const view = scroll.current?.getScrollableNode() as HTMLElement | undefined;
    if (view && !jumpTo && typeof document !== "undefined") view.scrollTop = view.scrollHeight;
  }, []);
  // Older messages arrive above the first one. The view must stay where it is.
  const top = useRef<{ id: string; at: number }>(undefined);
  const place = (id: string | undefined) =>
    typeof document === "undefined" || !id
      ? undefined
      : document.getElementById(`message-${id}`)?.getBoundingClientRect().top;
  const first = messages[0]?.id;
  const keepTop = useRef(() => {});
  keepTop.current = () => {
    const at = place(first);
    top.current = first !== undefined && at !== undefined ? { id: first, at } : undefined;
  };
  useLayoutEffect(() => {
    const view = scroll.current?.getScrollableNode() as HTMLElement | undefined;
    const old = top.current;
    const now = place(old?.id);
    if (view && old && now !== undefined && old.id !== first && started.current && !jumpTo)
      view.scrollTop += now - old.at;
    keepTop.current();
  }, [first, jumpTo]);
  // A chat that leaves a part of the view empty gets older messages by itself, one time for each
  // first message. The button is for a longer chat, for a network that gives nothing, and for a
  // user who paused the import.
  const [fills, setFills] = useState<boolean>();
  const measure = () => {
    const view = scroll.current?.getScrollableNode() as HTMLElement | undefined;
    if (view) setFills(view.scrollHeight > view.clientHeight);
  };
  const filling = useRef(false);
  const [filledFrom, setFilledFrom] = useState<string>();
  const { has: networkHasMore, fill } = props.older;
  const leavesToUser = fills || pauseImport || filledFrom === first;
  const mustFill = fills === false && networkHasMore && !hasMore && !leavesToUser;
  useEffect(() => {
    if (!mustFill || !first || filling.current) return;
    filling.current = true;
    void fill().then(() => {
      filling.current = false;
      setFilledFrom(first);
    });
  }, [mustFill, first, fill]);
  const canAsk = hasMore || (networkHasMore && leavesToUser);
  const held = props.scheduled.filter((m) => m.held);
  const ownLive = messages.findLast((m) => m.fromMe && runs(m));
  // The view opens at the last message, at the first new one, or at the one of a jump.
  const starts = [newLine, jumpTo].map((id) => (id ? messages.findIndex((m) => m.id === id) : -1));
  const atStart = (i: number) =>
    i >= messages.length - atOnce || starts.some((at) => at >= 0 && Math.abs(i - at) < atOnce);
  const scheduled = props.scheduled.filter((m) => !m.held);
  return (
    <Backdrop>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        scrollEventThrottle={50}
        // The view gets smaller when a bar opens above it. The last message must stay visible.
        onLayout={() => {
          measure();
          if (started.current && atEnd.current) scroll.current?.scrollToEnd({ animated: false });
        }}
        onScroll={({ nativeEvent: e }) => {
          // The list can grow before this event, and onContentSizeChange moves the view only after it.
          const bottom = e.contentOffset.y + e.layoutMeasurement.height;
          atEnd.current = [height.current, e.contentSize.height].some((end) => Math.abs(end - bottom) < 40);
          setAway(!atEnd.current);
          keepTop.current();
          look.current();
        }}
        onContentSizeChange={(_, now) => {
          height.current = now;
          measure();
          keepTop.current();
          // A link preview makes the list longer. The last message must stay visible.
          if (atEnd.current && !jumpTo && (started.current || !firstNew))
            scroll.current?.scrollToEnd({ animated: false });
          look.current();
        }}
        contentContainerStyle={{
          flexGrow: 1,
          justifyContent: "flex-end",
          padding: phone ? 16 : 28,
          // The send bar of an email is wider, and nearer.
          paddingBottom: phone || props.mail ? 16 : 28,
        }}
      >
        {canAsk && (
          <View style={{ alignItems: "center", paddingBottom: 12 }}>
            {messages.length < maxMessages ? (
              <Button
                label={props.older.busy ? "Loading" : "Show older messages"}
                disabled={props.older.busy}
                onPress={props.hasMore ? () => props.onMore() : props.older.load}
              />
            ) : (
              <T size={13} muted>
                Tutti shows the newest {numberText(maxMessages)} messages of a chat.
              </T>
            )}
          </View>
        )}
        <Album messages={[...messages, ...held]} onShow={(m) => showHere(m.id)}>
          <View role="log" aria-label="Messages">
            <NearList scroll={scroll} onDraw={() => look.current()}>
              {messages.map((m, i) => {
                const before = messages[i - 1];
                const next = messages[i + 1];
                const picks = props.selection && !m.deleted && !m.notice;
                const first = startsGroup(i);
                const newDay = day(before?.sentAt) === day(m.sentAt) ? undefined : day(m.sentAt);
                const bubble = (
                  <Bubble
                    message={m}
                    first={first}
                    flat={picks}
                    noMark={networkOnChange && before?.network === m.network && !before.notice}
                    // A message with its own state shows it, also inside a group.
                    last={
                      startsGroup(i + 1) ||
                      stepOf(m) !== (next && stepOf(next)) ||
                      m.edited ||
                      state(m) !== (next && state(next))
                    }
                    found={isFound(m)}
                    fullName={shared.has(firstName(m.senderName))}
                    toldBelow={missed.filter((x) => x.message === m).map((x) => x.delivery.id)}
                    after={next?.fromMe ? next.body : undefined}
                    today={today}
                    ownLive={m.live && !m.fromMe ? ownLive : undefined}
                    {...common}
                    onUnread={i <= theirs ? common.onUnread : undefined}
                  />
                );
                return (
                  <Near key={m.id} id={`message-${m.id}`} now={atStart(i)} height={heightOf(m)}>
                    {isFirstNew(i) ? (
                      <NewMessages count={news.length} day={newDay} />
                    ) : (
                      newDay && <Separator text={newDay} />
                    )}
                    {props.selection && picks ? (
                      <Selectable message={m} first={first} selection={props.selection}>
                        {bubble}
                      </Selectable>
                    ) : (
                      bubble
                    )}
                  </Near>
                );
              })}
            </NearList>
            {held.map((m) => (
              <View key={m.id} id={`message-${m.id}`}>
                <Bubble
                  message={m}
                  first
                  last
                  found={isFound(m)}
                  today={today}
                  {...common}
                  onUnread={undefined}
                />
              </View>
            ))}
            <Outbox list={props.outbox} />
          </View>
        </Album>
        <Missed missed={missed} networks={props.networks} />
        {props.writers}
        {messages.length + held.length + props.outbox.length === 0 && (
          <T muted style={{ textAlign: "center", padding: 16 }}>
            No messages here.
          </T>
        )}
        {scheduled.length > 0 && (
          <View role="region" aria-label="Scheduled" style={{ gap: 14, paddingTop: 14 }}>
            {scheduled.map((m) => (
              <Scheduled key={m.id} message={m} {...props} />
            ))}
          </View>
        )}
      </ScrollView>
      {news.length > 0 && above && reached !== newLine && (
        <View style={{ position: "absolute", left: phone ? 8 : 16, right: phone ? 8 : 16, top: 8 }}>
          <ActionBar
            strong
            text={`${news.length} new since ${timeInside(news[0]?.sentAt)}`}
            action="Go to the first"
            hint="Go to the first new message"
            onPress={() => {
              atEnd.current = false;
              document.getElementById(`message-${newLine}`)?.scrollIntoView({ block: "start" });
            }}
          />
        </View>
      )}
      {away && (
        <View style={{ position: "absolute", right: 16, bottom: 12 }}>
          <Button
            label={unread.length > 0 ? `Last message, ${unread.length} new` : "Last message"}
            hint="Go to the last message"
            onPress={() => {
              // A long way passes messages that are not drawn yet, and they would stop the move.
              const view = scroll.current?.getScrollableNode() as HTMLElement | undefined;
              const way = view ? view.scrollHeight - view.scrollTop - view.clientHeight : 0;
              scroll.current?.scrollToEnd({ animated: way < margin });
            }}
          />
        </View>
      )}
    </Backdrop>
  );
}

function Selectable(props: { message: Message; first: boolean; selection: Selection; children: ReactNode }) {
  const { message: m, selection } = props;
  return (
    <SelectableRow
      label={`Select ${summary(m)}`}
      on={selection.has(m)}
      first={props.first}
      onPress={() => selection.toggle(m)}
    >
      {props.children}
    </SelectableRow>
  );
}

/** Your first email of a discussion with one person, from Tutti. */
const startsMail = (m: Message) =>
  m.fromMe && m.network === "email" && !m.teamId && !m.threadId && !m.onlyPersonId && m.deliveries.length > 0;

/** The subject that the user wrote for a new email. Without one, it is the start of the text. */
const subjectOfNew = (m: Message) =>
  startsMail(m) && !m.deleted && !m.body.startsWith(m.subject.replace(/\.\.\.$/, "")) ? m.subject : "";

function kindOf(m: Message): BubbleKind {
  if (m.deleted) return "deleted";
  if (m.authorDeleted) return "kept";
  if (!m.fromMe) return "theirs";
  if (waitsFor(m).length > 0) return "later";
  if (nobody(m)) return "failed";
  if (m.onlyPersonId || m.onlySome) return "private";
  return moves(m) ? "waits" : "mine";
}

const sides = {
  [MessageAction.QUOTE]: { label: "Reply", icon: Reply },
  [MessageAction.COPY]: { label: "Copy", icon: Copy },
  [MessageAction.TOPIC]: { label: "Topic", icon: Tag },
  [MessageAction.FORWARD]: { label: "Forward", icon: Forward },
  [MessageAction.REMIND]: { label: "Remind me", icon: Clock },
  [MessageAction.LIKE]: { label: "My top emoji", icon: Emoji },
  [MessageAction.MENU]: { label: "All actions", icon: More },
  [MessageAction.PIN]: { label: "Pin", icon: Pin },
  [MessageAction.STAR]: { label: "Star", icon: Star },
  [MessageAction.EDIT]: { label: "Edit", icon: Pencil },
  [MessageAction.DELETE]: { label: "Delete", icon: Trash },
  [MessageAction.UNREAD]: { label: "Mark as unread", icon: Hide },
  [MessageAction.SELECT]: { label: "Select", icon: Check },
  [MessageAction.BACK]: { label: "Back", icon: Back },
} as const;

/** What the user or the author changed on a message, and how to undo it. */
function thingsOf(m: Message, run: (action: () => Promise<unknown>) => unknown): Thing[] {
  const things: Thing[] = [];
  if (m.edited)
    things.push({
      word: time(m.editedAt) === time(m.sentAt) ? "edited" : `edited ${time(m.editedAt)}`,
      title: "Edited",
      value: dayTime(m.editedAt),
    });
  if (m.pinned)
    things.push({
      word: "pinned",
      title: "Pinned",
      value: "For you",
      undo: { label: "Unpin", run: () => run(() => api.pinMessage({ messageId: m.id })) },
    });
  if (m.starred)
    things.push({
      word: "starred",
      title: "Starred",
      value: "For you",
      undo: { label: "Remove", run: () => run(() => api.starMessage({ messageId: m.id })) },
    });
  if (m.remindAt) {
    things.push({
      word: tellsAlarm(m) ? undefined : "reminder",
      title: "Reminder",
      value: dayTime(m.remindAt),
      undo: { label: "Cancel", run: () => run(() => api.setReminder({ messageId: m.id })) },
    });
  }
  return things;
}

type BubbleProps = Common & {
  message: Message;
  first: boolean;
  last: boolean;
  /** The place around it gives the space above it. */
  flat?: boolean;
  /** The user does not want to see the network, or not again below the same one. */
  noMark?: boolean;
  /** The result of a search. */
  found?: boolean;
  /** An example in the settings. It tells nothing about its way, and "bare" has no time below it. */
  sample?: "timed" | "bare";
  /** An other person of the chat has the same first name. */
  fullName?: boolean;
  /** The deliveries that failed, and that the end of the chat tells, see Missed. */
  toldBelow?: string[];
  /** The first message of a thread. Its chat has its reactions, and tells who did not get it. */
  root?: boolean;
  /** Without its files, in a list that shows only the text. */
  textOnly?: boolean;
  /** The next text of the user. Some networks get the words of a recording as a second message. */
  after?: string;
  /** Your live location in the same chat, when this is the one of the other person. */
  ownLive?: Message;
  /** The day of the device. A different day shows other times. */
  today?: string;
};

const noTap = Number.NEGATIVE_INFINITY;

/** The reactions that "Add a reaction" offers. All the other ones are in the sheet of the message. */
const usualReactions = ["👍", "❤️", "😂", "🎉", "🙏", "😮"];

/** Tells for a moment what an action did. */
const say = (text: string) => offerUndo({ text, always: true, seconds: 4 });

export const Bubble = memo(function Bubble(props: BubbleProps) {
  const t = useTheme();
  const { message: m, topics, first, last } = props;
  const [open, setOpen] = useState(false);
  const [sheet, setSheet] = useState(false);
  // The look of the details stays until they close, also when they lose a line.
  const [told, setTold] = useState<"few" | "many">();
  // What a button of the toolbar opened at the message.
  const [menu, setMenu] = useState<"react" | "more">();
  const at = useAnchor();
  const openMenu = (next: typeof menu) => {
    setMenu(next);
    at.open();
  };
  const closeMenu = () => {
    setMenu(undefined);
    at.close();
  };
  const [dialog, setDialog] = useState<"remind" | "edit" | "delete">();
  const [emoji, setEmoji] = useState("");
  const link = useLinkPreview(m);
  const oldCode = useOldCode(m);
  const over = useOver(m);
  // An edit makes the translation of the user wrong.
  const [chosen, setChosen] = useState<Translated & { of: string }>();
  const [original, setOriginal] = useState(false);
  const [translates, setTranslates] = useState(false);
  const article = useRef<ComponentRef<typeof View>>(null);
  // The name in the text that the user opened.
  const [name, setName] = useState<PressedName>();
  const [needs, setNeeds] = useState<{ language: string; into: string }>();
  const automatic = useTranslation({ id: m.id, into: m.translateInto, text: m.body }, article);
  const translation = m.deleted
    ? undefined
    : chosen?.body && chosen.of === m.body
      ? chosen
      : m.translation?.body
        ? m.translation
        : automatic.translation;
  const shown = translation && !original ? translation : undefined;
  // The browser gives the time of each tap. The clock at the call of this code is later
  // when the page is busy, and a double tap then looks too slow.
  const lastTap = useRef(noTap);
  const {
    compact,
    onMessage,
    times,
    languages,
    translateInto,
    translateOnDevice,
    lines,
    oneLine,
    lineWidth,
    networkNames,
    fullSenderNames,
    plainText,
    quickReactions,
    quotesInChat,
    topEmoji,
  } = usePrefs();
  const { run, error, busy } = useAction();
  const user = useUser()?.name ?? "";
  const photos = useHasPhotos(m.teamId !== "");
  const onAct = useRef((_?: MessageAction) => {});
  const onDoubleClick = useRef((_: number) => {});
  useEffect(() => {
    const node = article.current as unknown as HTMLElement | null;
    const go = (e: Event) => onAct.current((e as CustomEvent<MessageAction | undefined>).detail);
    // A double click has the time of its call, so the time comes from its second click.
    let clicked = 0;
    const click = (e: Event) => {
      clicked = e.timeStamp;
    };
    const double = () => onDoubleClick.current(clicked);
    node?.addEventListener?.(messageEvent, go);
    node?.addEventListener?.("click", click);
    node?.addEventListener?.("dblclick", double);
    return () => {
      node?.removeEventListener?.(messageEvent, go);
      node?.removeEventListener?.("click", click);
      node?.removeEventListener?.("dblclick", double);
    };
  }, []);
  useEffect(() => {
    const node = article.current as unknown as HTMLElement | null;
    return node?.addEventListener && onRightClick(node, () => onAct.current(MessageAction.MENU));
  }, []);
  const mine = m.fromMe;
  // The style with lines has all the messages on the left, below their names.
  const right = mine && !lines;
  const named = oneLine || (first && (lines || (props.showSender && !mine)));
  const said = m.fromMe ? m.body || (props.after ?? "") : "";
  const showsWords = useShowsWords(m.attachments, said) && !m.deleted;
  // The hub deletes it a moment later. Without a connection, the device must not show it.
  if (over && !m.keepsCopy) return null;
  const added = m.notice && /^(.+?) added (.+)$/.exec(m.body);
  if (added) return <AddedLine by={added[1] ?? ""} who={added[2] ?? ""} />;
  if (m.notice) {
    return (
      <T size={13} muted style={{ textAlign: "center", paddingVertical: 14, paddingHorizontal: 24 }}>
        {m.body}
      </T>
    );
  }
  const newSubject = subjectOfNew(m);
  // The first email of a discussion starts with its subject. One from Tutti has it apart.
  const withSubject =
    m.subject !== "" &&
    !m.deleted &&
    !startsMail(m) &&
    (m.body === m.subject || m.body.startsWith(`${m.subject}\n\n`));
  // The first message of a topic shows its name. The other ones are in its thread, and a private
  // answer names its email below it.
  const startsTopic = m.network !== "email" && !m.threadId && !m.onlyPersonId;
  const topic = startsTopic && !withSubject && !m.deleted ? m.subject : "";
  const body = shown?.body ?? m.body;
  // A translation keeps the empty line below the subject, or it has no subject.
  const end = shown ? body.indexOf("\n\n") : m.subject.length;
  const subject = withSubject && end > 0 ? body.slice(0, end) : newSubject;
  const text = withoutLink(withSubject && subject ? body.slice(end).trim() : body, link.preview);
  // The names have their places in the original only.
  const mentions = shown ? [] : m.mentions;
  const onlyName = firstName(m.receivers[0]?.name ?? "");
  const gotIt = state(m) === undefined && !m.held && !m.scheduledAt;
  const unseen = (props.mail?.members ?? [])
    .filter((x) => x.personId !== m.onlyPersonId && wasThere(x, m))
    .map((x) => firstName(x.name));
  const writer = mine ? undefined : props.mail?.members.find((x) => x.address === m.senderAddress);
  const stranger = writer?.new;
  const waiting = m.deleted ? [] : waitsFor(m);
  // It waited too long, or the user wrote after it, so it asks. Each other failure tells its reason.
  const late = waiting.filter((d) => d.status === DeliveryStatus.FAILED);
  const failed = failedOf(m);
  const stop = () =>
    void run(() => api.dropWaiting({ messageId: m.id })).then(
      // The people who have it already keep it, so its text does not come back.
      (ok) => ok && waiting.length === m.deliveries.length && props.onUndo?.(m),
    );
  // An answer or a reaction would tell the author that the message is still here.
  const onReply = m.authorDeleted || props.canReply?.(m) === false ? undefined : props.onReply;
  const refused = refusals(m).length > 0;
  const when = props.inThread ? dayTime(m.sentAt) : time(m.sentAt);
  // With lines, the time is beside the name.
  const timeAbove = lines && named;
  // The style "Lines" has the name above the text, and both are near each other.
  const nameAbove = lines && !oneLine;
  const leading = nameAbove ? 1.4 : undefined;
  const by = m.workflowName && `by the workflow ${m.workflowName}`;
  const linkEnd = m.attachments[0]?.linkEndsAt;
  const about = (shown: string) =>
    [
      props.placeOf?.(m) ?? "",
      networkNames && props.sample !== "bare" && m.network ? networkLabel(props.networks, m.network) : "",
      [shown, by].filter(Boolean).join(" "),
      showsWords ? "text by the assistant" : "",
      m.loginCode?.validUntil && oldCode ? "code expired" : "",
      topics?.find((x) => x.id === m.topicId)?.name ?? "",
      m.automated && !m.workflowName ? "by a workflow" : "",
      linkEnd ? `link works until ${onDate(timestampDate(linkEnd))}` : "",
    ].filter(Boolean);
  const context = about(when);
  const things = thingsOf(m, run);
  if (translation)
    things.push({
      title: shown ? "Translated" : "Original",
      value: translation.from && `From ${translation.from}`,
      undo: { label: shown ? "Show original" : "Translate", run: () => setOriginal(!original) },
    });
  const words = things.flatMap((x) => x.word ?? []);
  const step = props.sample ? undefined : stepOf(m);
  const note = mine && !props.sample ? progress(m) : "";
  // The mark of the step is one more thing beside the time.
  const many =
    told === "many" || (!m.deleted && !moves(m) && !nobody(m) && things.length + (step ? 1 : 0) > 2);
  // A message on its way tells only this, unless there is more to tell than its time.
  const plain = moves(m) && context.length === 1 && words.length === 0 && failed.length === 0;
  const timeBelow = timeAbove || props.sample === "bare" ? "" : when;
  const details = (
    m.deleted
      ? [timeBelow]
      : plain
        ? [waitWords(m) || "Sending"]
        : [...about(timeBelow), ...(many ? [] : words), note]
  ).filter(Boolean);
  // The reason of the failure takes the place of the time.
  const onlyTime = (refused || (failed.length > 0 && nobody(m))) && details.every((x) => x === when);
  const usual = !many && !m.expiresAt && !m.authorDeleted && !someHaveIt(m) && m.onlyPersonId === "";
  const nothingToTell = usual && details.length === 0;
  const untold = nothingToTell && !step;
  const noLine = untold || (onlyTime && m.onlyPersonId === "");
  // The mark of a message that left needs no line of its own.
  const besideName =
    nameAbove && named && (nothingToTell || (usual && plain)) && !translation && !automatic.offer;
  const gap = compact || lines ? 3 : 5;
  const places = placesOf(m);
  const canReact = !m.deleted && !m.authorDeleted && !m.held && props.canReact?.(m);
  // An email with one emoji helps nobody, and a private answer stays private.
  const emojiTo = props.emojiTo?.(m) ?? { networks: [] };
  const canEmoji =
    onReply && emojiTo.networks.length > 0 && !emojiTo.networks.includes("email") && !m.onlyPersonId;
  const canPick = canReact || (!m.deleted && !m.held && canEmoji);
  const react = (emoji: string) => {
    setSheet(false);
    closeMenu();
    if (!canReact) return setEmoji(emoji);
    const remove = m.reactions.some((r) => r.mine && r.emoji === emoji);
    void run(() => api.setReaction({ messageId: m.id, emoji, remove }));
  };

  const pick = (change: { topicId?: string; useRule?: boolean }) =>
    void run(() => api.setMessageTopic({ messageId: m.id, ...change })).then(() => setOpen(false));
  const translate = async (into: string) => {
    setTranslates(true);
    await run(async () => {
      try {
        const answer = translateOnDevice
          ? await translateHere(m.body, into)
          : await api.translateMessage({ messageId: m.id, language: into });
        setChosen({ ...answer, of: m.body });
      } catch (e) {
        if (!(e instanceof MissingLanguage)) throw e;
        setNeeds({ language: e.language, into });
      }
    });
    setOriginal(false);
    setTranslates(false);
  };
  const act = (action: MessageAction) => {
    setSheet(false);
    closeMenu();
    if (action === MessageAction.BACK) goBack();
    if (m.deleted) return;
    if (action === MessageAction.QUOTE) onReply?.(m);
    if (action === MessageAction.TOPIC && topics) setOpen(!open);
    if (action === MessageAction.FORWARD) forward?.();
    if (action === MessageAction.REMIND && !m.held) setDialog("remind");
    if (action === MessageAction.EDIT && m.canEdit) setDialog("edit");
    if (action === MessageAction.DELETE && !m.held) setDialog("delete");
    if (action === MessageAction.STAR && !m.held)
      void run(() => api.starMessage({ messageId: m.id, starred: !m.starred }));
    if (action === MessageAction.LIKE && canPick) react(topEmoji);
    if (action === MessageAction.PIN && !m.held)
      void run(() => api.pinMessage({ messageId: m.id, pinned: !m.pinned })).then(
        (ok) => ok && say(m.pinned ? "Not pinned any more" : "Pinned in this chat"),
      );
    if (action === MessageAction.UNREAD && props.onUnread) {
      props.onUnread(m);
      say("Marked as unread");
    }
    if (action === MessageAction.SELECT && !m.held) props.onSelect?.(m);
    if (action === MessageAction.MENU) setSheet(true);
    if (action === MessageAction.COPY) {
      void run(() => Clipboard.setStringAsync(body)).then((ok) => ok && say("Copied"));
    }
  };
  onAct.current = (action) => act(action ?? onMessage.twoFingers);
  // A reminder that is there opens its page, so a second press never moves it.
  const remindTomorrow = () => {
    if (m.remindAt) return setDialog("remind");
    const date = tomorrowMorning();
    void run(() => api.setReminder({ messageId: m.id, at: timestampFromDate(date) })).then(
      (ok) => ok && say(`Tutti reminds you ${dayAt(timestampFromDate(date))}`),
    );
  };
  const onTap = (e: GestureResponderEvent) => {
    const now = (e.nativeEvent as unknown as Event).timeStamp;
    if (now - lastTap.current < times.tap) {
      lastTap.current = noTap;
      act(onMessage.double);
    } else lastTap.current = now;
  };
  // The second click of a mouse selects a word, and the library then ends the press without a
  // tap. The first tap still waits for this one.
  onDoubleClick.current = (clicked) => {
    if (clicked - lastTap.current >= times.tap) return;
    lastTap.current = noTap;
    act(onMessage.double);
  };
  const forward =
    props.onForward && !m.held && !m.deleted && !m.live
      ? () => {
          setSheet(false);
          props.onForward?.(m);
        }
      : undefined;
  const translatable = m.body !== "" && !m.authorDeleted;
  const rareActions = () => (
    <Card>
      <ListRow
        icon={Star}
        title={m.starred ? "Remove the star" : "Star"}
        onPress={() => act(MessageAction.STAR)}
      />
      {props.onSelect && <ListRow icon={Check} title="Select" onPress={() => act(MessageAction.SELECT)} />}
      {topics && <ListRow icon={Tag} title="Topic" onPress={() => act(MessageAction.TOPIC)} />}
      {translatable &&
        [...new Set([translateInto, ...languages])].map((language) => (
          <ListRow
            key={language}
            icon={Globe}
            title={`Translate into ${language}`}
            subtitle="Only the text of this message, and not the chat"
            onPress={() => {
              setSheet(false);
              void translate(language);
            }}
          />
        ))}
    </Card>
  );
  /** Closes the card of a name, and the sheet below it, before an action of the card. */
  const closing = <V,>(act?: (value: V) => void) =>
    act &&
    ((value: V) => {
      setName(undefined);
      setSheet(false);
      act(value);
    });
  const explain = m.authorDeleted && props.onKept ? () => props.onKept?.(m) : undefined;
  const swipe = (action: MessageAction) => {
    const side = sides[action as keyof typeof sides];
    const always = action === MessageAction.BACK;
    if (action === MessageAction.EDIT && !m.canEdit) return;
    if (action === MessageAction.QUOTE && !onReply) return;
    return side && (always || (!m.deleted && !m.held)) ? { ...side, run: () => act(action) } : undefined;
  };
  const reply = props.threads?.(m)
    ? { label: "Reply in a thread", icon: Thread }
    : { label: "Reply", icon: Reply };
  // The replies of an email with many people are in the chat already.
  const thread =
    m.thread && !(m.thread.fromQuotes && quotesInChat) && !props.inThread && props.onThread !== undefined;
  const deletes =
    waiting.length > late.length
      ? { label: "Do not send", run: stop }
      : { label: "Delete", run: () => act(MessageAction.DELETE) };
  const row = { height: 44, size: 14, weight: "medium" } as const;
  const kind = kindOf(m);
  const colors = useBubbleColors(kind);
  // An outline still tells that a message did not leave.
  const bare = lines && (kind === "mine" || kind === "theirs");
  const noFile = m.attachments.length === 0;
  const { color, back } = bare ? { color: t.ink, back: t.surface } : colors;
  const map = !m.deleted && Boolean(m.place || m.live);
  const card = !m.deleted && m.card !== undefined;
  const event = card ? m.card?.event : undefined;
  const ways = { message: m, networks: props.networks, others: props.others?.(m) ?? [], run };
  const title = named && (
    <T
      size={lines ? undefined : 13}
      bold
      leading={leading}
      style={{ paddingHorizontal: oneLine ? 0 : lines ? 3 : 4 }}
    >
      {mine
        ? "You"
        : fullSenderNames || props.fullName || writer?.outside
          ? spaced(m.senderName)
          : firstName(m.senderName)}
      {timeAbove && !oneLine && (
        <T size={13} muted>
          {" "}
          {when}
        </T>
      )}
      {stranger && (
        <T size={13} muted>
          {" "}
          {m.senderAddress}, new here
        </T>
      )}
    </T>
  );
  const status = (told ||
    translation ||
    automatic.offer ||
    (!noLine &&
      (last ||
        open ||
        m.authorDeleted ||
        m.expiresAt ||
        m.remindAt ||
        m.pinned ||
        m.reactions.length > 0 ||
        failed.length > 0))) && (
    <StatusLine
      message={m}
      networks={props.networks}
      step={step}
      things={things}
      many={many}
      right={right}
      open={told !== undefined}
      error={error}
      onOpen={(open) => setTold(open ? (many ? "many" : "few") : undefined)}
    >
      {!nothingToTell && (
        <T size={13} muted style={{ flexShrink: 1 }}>
          {details.join(", ")}
          {m.authorDeleted && (
            <T size={13} onPress={explain} style={{ color: t.muted, textDecorationLine: "none" }}>
              {`. Kept in Tutti. ${firstName(m.senderName)} deleted it on ${networkLabel(props.networks, m.network)}.`}
            </T>
          )}
          {over && `. Kept in Tutti. Gone from ${networkLabel(props.networks, places[0] ?? "")}.`}
          {m.onlyPersonId !== "" && !m.deleted && !moves(m) && !(props.mail && m.onlySome) && (
            <>
              .{" "}
              {props.mail
                ? `${unseen.length === 1 ? `${unseen[0]} does` : "The others do"} not see it. `
                : "From "}
              <T
                size={13}
                onPress={() =>
                  props.onChat?.(
                    props.mail
                      ? { case: "personId", value: m.onlyPersonId }
                      : { case: "teamId", value: m.teamId },
                  )
                }
              >
                {props.mail ? `Also in your chat with ${onlyName}` : m.subject}
              </T>
            </>
          )}
        </T>
      )}
      {translation && !many && (
        <TranslationLine
          translation={translation}
          teamId={m.teamId}
          shown={!original}
          onPress={() => setOriginal(!original)}
          onInto={translate}
          run={run}
        />
      )}
      {automatic.offer && !translation && (
        <TranslationOffer language={automatic.offer} into={m.translateInto} />
      )}
      {someHaveIt(m) && <StillThere message={m} networks={props.networks} />}
      {m.expiresAt && !over && !m.deleted && <TimeLeft message={m} networks={props.networks} />}
    </StatusLine>
  );
  // On one line, the words are at the middle of the photo.
  const lineTop = oneLine && photos && first && !mine ? 7 : 0;
  return (
    <Swipe
      touchOnly
      right={swipe(onMessage.right)}
      longRight={swipe(onMessage.longRight)}
      left={swipe(onMessage.left)}
      longLeft={swipe(onMessage.longLeft)}
    >
      <View
        ref={article}
        role="article"
        aria-label={
          mine && !m.deleted
            ? `You, ${[...context, ...words, note, step].filter(Boolean).join(", ")}`
            : undefined
        }
        style={{
          alignSelf: right ? "flex-end" : "flex-start",
          maxWidth: lines ? "100%" : "94%",
          flexDirection: right ? "row-reverse" : "row",
          flexWrap: oneLine ? "wrap" : "nowrap",
          columnGap: 8,
          paddingTop: props.flat ? 0 : oneLine ? 8 : first ? (compact ? 8 : 14) : gap,
          borderRadius: t.radius,
          backgroundColor: props.found ? t.selected : "transparent",
        }}
      >
        {oneLine && (
          <T size={13} muted style={{ paddingTop: lineTop + 1 }}>
            {when}
          </T>
        )}
        <SenderMark
          person={mine ? undefined : { id: m.senderPersonId, name: m.senderName }}
          places={places}
          networks={props.networks}
          team={m.teamId !== ""}
          first={first}
          noMark={props.noMark}
        />
        {oneLine && <View style={{ paddingTop: lineTop }}>{title}</View>}
        <View
          ref={at.ref}
          style={{
            flexShrink: 1,
            minWidth: 0,
            maxWidth: lineWidth,
            gap,
            paddingTop: lineTop,
            alignItems: right ? "flex-end" : "flex-start",
            // The marks of a short message are on its line too.
            ...(oneLine && { flexDirection: "row", flexWrap: "wrap", marginLeft: -8 }),
          }}
        >
          {!oneLine && named && (
            <View style={{ flexDirection: "row", flexWrap: "wrap", marginBottom: bare && noFile ? -gap : 0 }}>
              {title}
              {besideName && status}
            </View>
          )}
          {(m.onlyPersonId !== "" || m.onlySome) && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 5, paddingHorizontal: 4 }}>
              <Lock size={16} color={t.ink} />
              <T size={13} bold>
                {m.onlySome ? whoGot(m) : `Only ${onlyName}`} {gotIt ? "got" : m.onlySome ? "get" : "gets"}{" "}
                this
              </T>
            </View>
          )}
          {m.forwardedFrom !== "" && !m.deleted && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 4 }}>
              <Forward size={14} color={t.muted} />
              <T size={13} muted>
                Written by {m.forwardedFrom}
              </T>
            </View>
          )}
          <View style={{ maxWidth: "100%", gap, alignItems: right ? "flex-end" : "flex-start" }}>
            {!m.deleted && !props.textOnly && m.attachments.length > 0 && (
              <Attachments
                messageId={m.id}
                list={m.attachments}
                said={said}
                kept={m.authorDeleted}
                words={m.body !== ""}
                translateInto={translateOnDevice ? m.translateInto : ""}
                viewer={{
                  ...aboutMessage(m),
                  onForward: forward,
                  onReply: onReply && !m.held ? (text) => onReply(m, text) : undefined,
                }}
              />
            )}
            <LinkCard {...link} />
            {(m.body !== "" || m.deleted || m.attachments.length === 0) && (
              <MessageBox
                kind={kind}
                look={map || card ? "frame" : bare ? "bare" : undefined}
                onPress={explain ?? onTap}
                delayLongPress={times.hold}
                onLongPress={() => {
                  if (!onlyTouch()) return;
                  vibrate();
                  ignoreLift();
                  act(onMessage.hold);
                }}
              >
                {m.replyTo && !m.deleted && !props.inThread && !props.mail && (
                  <QuoteBox
                    name={m.replyTo.deleted ? "" : senderOf(m.replyTo)}
                    body={
                      m.replyTo.deleted
                        ? "Deleted message"
                        : m.replyTo.body || (m.replyTo.place ? "Location" : "")
                    }
                    color={color}
                    on={back}
                    short={!m.replyTo.messageId}
                    onPress={props.onThread && m.replyTo.messageId ? () => props.onThread?.(m.id) : undefined}
                  />
                )}
                {topic !== "" && (
                  <T size={13} color={color} weight="medium">
                    {topic}
                  </T>
                )}
                <Written email={m.network === "email"}>
                  {subject !== "" && (
                    <T color={color} bold style={{ userSelect: textSelect() }}>
                      {subject}
                    </T>
                  )}
                </Written>
                {map && (
                  <PlaceCard
                    message={m}
                    network={m.network && networkLabel(props.networks, m.network)}
                    to={props.to}
                    own={props.ownLive}
                    onShare={props.onShareLive && (() => props.onShareLive?.(m))}
                  />
                )}
                {card && <RichCard message={m} />}
                <Written email={m.network === "email"}>
                  <NamePress value={setName}>
                    <View aria-busy={translates || automatic.busy || undefined}>
                      {m.deleted || plainText ? (
                        <T color={color} leading={leading} style={{ userSelect: textSelect() }}>
                          {m.deleted ? (
                            goneText(m)
                          ) : (
                            <ShowNames {...takeNames(text, mentions)} color={color} />
                          )}
                        </T>
                      ) : (
                        text !== "" && (
                          <Markdown
                            body={text}
                            color={color}
                            leading={leading}
                            mentions={mentions}
                            code={oldCode ? undefined : m.loginCode?.text}
                          />
                        )
                      )}
                    </View>
                  </NamePress>
                </Written>
              </MessageBox>
            )}
            {!oldCode && <CodeButton message={m} />}
          </View>
          {!m.deleted && !m.held && (
            <Toolbar label="Message actions" right={right} stays={menu !== undefined}>
              {canPick && (
                <>
                  {quickReactions.slice(0, 3).map((e) => (
                    <EmojiButton
                      key={e}
                      look="bar"
                      width={38}
                      emoji={e}
                      label={`React with ${e}`}
                      onPress={() => react(e)}
                    />
                  ))}
                  <IconButton
                    label="Add a reaction"
                    icon={Emoji}
                    size={38}
                    onPress={() => openMenu("react")}
                  />
                </>
              )}
              {onReply && !nobody(m) && (m.teamId !== "" || !props.threads?.(m)) && (
                <IconButton {...reply} size={38} onPress={() => act(MessageAction.QUOTE)} />
              )}
              {forward && !nobody(m) && (
                <IconButton label="Forward" icon={Forward} size={38} onPress={forward} />
              )}
              <IconButton label="Remind me" icon={Clock} size={38} onPress={remindTomorrow} />
              <IconButton label="More actions" icon={More} size={38} onPress={() => openMenu("more")} />
            </Toolbar>
          )}
          {at.anchor && menu === "react" && (
            <Popover
              over
              gap={8}
              end={right}
              anchor={at.anchor}
              label="Add a reaction"
              width={6 * 44 + 5 * 2 + 10}
              padding={4}
              radius={16}
              onClose={closeMenu}
            >
              <View style={{ flexDirection: "row", gap: 2 }}>
                {usualReactions.map((e) => (
                  <EmojiButton key={e} look="strip" width={44} emoji={e} label={e} onPress={() => react(e)} />
                ))}
              </View>
            </Popover>
          )}
          {at.anchor && menu === "more" && (
            <Popover
              over
              gap={8}
              end={right}
              anchor={at.anchor}
              label="More actions"
              width={200}
              radius={16}
              onClose={closeMenu}
            >
              <MenuRow {...row} label={m.pinned ? "Unpin" : "Pin"} onPress={() => act(MessageAction.PIN)} />
              {m.body !== "" && (
                <MenuRow {...row} label="Copy the text" onPress={() => act(MessageAction.COPY)} />
              )}
              {props.onUnread && (
                <MenuRow {...row} label="Mark as unread" onPress={() => act(MessageAction.UNREAD)} />
              )}
              <MenuRow
                {...row}
                danger
                label={deletes.label}
                onPress={() => {
                  closeMenu();
                  deletes.run();
                }}
              />
            </Popover>
          )}
          {automatic.error && !translation && (
            <T size={12} muted>
              No translation: {automatic.error}
            </T>
          )}
          {m.reactions.length > 0 && !m.deleted && !props.root && (
            <View
              style={{
                flexDirection: "row",
                flexWrap: "wrap",
                gap: 4,
                paddingHorizontal: 8,
                marginTop: lines ? 0 : -5 - gap,
              }}
            >
              {m.reactions.map((r) => (
                <Reaction
                  key={r.emoji}
                  emoji={r.emoji}
                  all={m.reactions}
                  user={user}
                  network={
                    places.length === 1 ? networkLabel(props.networks, places[0] ?? "") : "The network"
                  }
                  onToggle={canReact ? () => react(r.emoji) : undefined}
                />
              ))}
            </View>
          )}
          {!mine && !m.deleted && <Suggestions message={m} />}
          {thread && !props.mail && <ThreadLink message={m} onPress={() => props.onThread?.(m.id)} />}
          {!besideName && status}
          {open && topics && (
            <Row gap={6} end={right}>
              {topics.map((x) => (
                <Chip
                  key={x.id}
                  label={x.name}
                  hint={`Move to ${x.name}`}
                  selected={x.id === m.topicId}
                  onPress={() => pick({ topicId: x.id })}
                />
              ))}
              <Chip label="No topic" selected={!m.topicId} onPress={() => pick({})} />
              {m.topicIsManual && (
                <Button kind="quiet" label="Use the rule" onPress={() => pick({ useRule: true })} />
              )}
            </Row>
          )}
          {m.held && (
            <Button
              space="roomy"
              label="Undo"
              hint="Undo the message"
              onPress={() =>
                void run(() => api.cancelScheduled({ messageId: m.id })).then((ok) => ok && props.onUndo?.(m))
              }
            />
          )}
          {late[0]?.waitsSince && (
            <LateCard
              text={summary(m)}
              why={late[0].error}
              goes={late
                .map(
                  (d) =>
                    `${d.recipient && `to ${d.recipient} `}by ${networkLabel(props.networks, d.network)}`,
                )
                .join(", ")}
              busy={busy}
              onSend={() =>
                void run(() => Promise.all(late.map((d) => api.retryDelivery({ deliveryId: d.id }))))
              }
              onStop={stop}
            />
          )}
          {refused && <Refused message={m} right={right} />}
          {failed
            .filter((d) => !props.toldBelow?.includes(d.id) && (!props.root || nobody(m)))
            .map((d) => (
              <Failed key={d.id} {...ways} delivery={d} right={right} />
            ))}
          {/* The open details tell it, because they can cover the message. */}
          {!told && <ErrorText text={error} />}
        </View>
        {sheet && (
          <Sheet page title="Message" more={rareActions()} onClose={() => setSheet(false)}>
            <View
              style={{
                backgroundColor: t.panel,
                borderRadius: t.radius,
                paddingVertical: 12,
                paddingHorizontal: 14,
                gap: 4,
              }}
            >
              <Row gap={7}>
                <Mark places={placesOf(m)} networks={props.networks} />
                <T size={13} muted>
                  {writerOf(m)}, {timeInside(m.sentAt)}
                </T>
              </Row>
              <T lines={4}>
                {m.body ? (
                  <NamePress value={setName}>
                    <ShowNames {...takeNames(m.body, m.mentions)} color={t.ink} />
                  </NamePress>
                ) : (
                  summary(m)
                )}
              </T>
            </View>
            {canPick && (
              <View style={{ flexDirection: "row", gap: 8 }}>
                {quickReactions.map((e) => (
                  <View key={e} style={{ flex: 1 }}>
                    <EmojiButton look="large" emoji={e} label={`React with ${e}`} onPress={() => react(e)} />
                  </View>
                ))}
                <View style={{ flex: 1 }}>
                  <EmojiMenu onPick={react}>
                    {(pick) => <EmojiButton look="large" label="Add a reaction" onPress={pick} />}
                  </EmojiMenu>
                </View>
              </View>
            )}
            {failed.length > 0 && <MoreWays {...ways} failed={failed} onDone={() => setSheet(false)} />}
            <Card>
              {onReply && (
                <ListRow icon={reply.icon} title={reply.label} onPress={() => act(MessageAction.QUOTE)} />
              )}
              {forward && <ListRow icon={Forward} title="Forward" onPress={forward} />}
              {thread && (
                <ThreadOptions message={m} opens={!props.mail} run={run} onDone={() => setSheet(false)} />
              )}
              <ListRow
                icon={Clock}
                title={m.remindAt ? "Change the reminder" : "Remind me"}
                onPress={() => act(MessageAction.REMIND)}
              />
              <ListRow icon={Pin} title={m.pinned ? "Unpin" : "Pin"} onPress={() => act(MessageAction.PIN)} />
              {event && (
                <ListRow
                  icon={AddToCalendar}
                  title="Add to calendar"
                  onPress={() => {
                    setSheet(false);
                    void run(() => saveEvent(m.id, event));
                  }}
                />
              )}
              {m.canEdit && <ListRow icon={Pencil} title="Edit" onPress={() => act(MessageAction.EDIT)} />}
              {m.body !== "" && (
                <ListRow icon={File} title="Copy the text" onPress={() => act(MessageAction.COPY)} />
              )}
              {props.onUnread && (
                <ListRow icon={Hide} title="Mark as unread" onPress={() => act(MessageAction.UNREAD)} />
              )}
              <ListRow
                deletes
                icon={Trash}
                title={deletes.label}
                onPress={() => {
                  setSheet(false);
                  deletes.run();
                }}
              />
            </Card>
          </Sheet>
        )}
        {name && (
          <MentionCard
            {...name}
            message={m}
            networks={props.networks}
            onChat={closing(props.onChat)}
            onWriteName={closing(props.onWriteName)}
            onClose={() => setName(undefined)}
          />
        )}
        {needs && (
          <TranslationSheet
            {...needs}
            onClose={() => setNeeds(undefined)}
            onDone={() => void translate(needs.into)}
          />
        )}
        {dialog === "remind" && <RemindSheet message={m} onClose={() => setDialog(undefined)} />}
        {dialog === "edit" && <EditSheet message={m} onClose={() => setDialog(undefined)} />}
        {dialog === "delete" && (
          <DeleteSheet message={m} networks={props.networks} onClose={() => setDialog(undefined)} />
        )}
        {emoji !== "" && props.onEmoji && (
          <EmojiSheet
            emoji={emoji}
            networks={props.networks.filter((n) => emojiTo.networks.includes(n.id))}
            people={emojiTo.people}
            onSend={(clientId) => props.onEmoji?.(m, emoji, clientId) ?? Promise.resolve()}
            onClose={() => setEmoji("")}
          />
        )}
      </View>
    </Swipe>
  );
}, sameBubble);

const replies = (n: number) => (n === 1 ? "1 reply" : `${n} replies`);

/** The line of a thread with a reply that did not leave. */
export const threadFailed = "Not sent. Open to retry.";

/** Opens the thread below its first message. */
function ThreadLink(props: { message: Message; onPress: () => void }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const s = props.message.thread;
  if (!s) return null;
  const short = phone && s.names.length > 1;
  return (
    <Tap
      kind="card"
      corner="control"
      label={`${replies(s.replies)}${s.unread ? `, ${s.unread} new` : ""}${s.failed ? ", not sent" : ""}`}
      onPress={props.onPress}
      style={{
        width: props.message.teamId ? 380 : 300,
        maxWidth: "100%",
        minHeight: 44,
        flexDirection: "row",
        alignItems: "center",
        gap: 8,
        paddingHorizontal: 8,
        paddingVertical: 6,
      }}
    >
      <View style={{ flexDirection: "row", gap: 4 }}>
        {s.names.slice(0, phone ? 2 : 3).map((n, i) => (
          <Avatar key={n} name={n} of={{ case: "personId", value: s.personIds[i] ?? "" }} size={26} />
        ))}
      </View>
      <T size={14} bold lines={1}>
        {replies(s.replies)}
      </T>
      <T size={14} muted={!s.failed} danger={s.failed} lines={1} style={{ flex: 1, minWidth: 0 }}>
        {s.failed ? threadFailed : `Last ${short ? "" : "reply at "}${time(s.lastAt)}`}
      </T>
      <Badge value={s.unread} />
      <Next size={16} color={t.ink} />
    </Tap>
  );
}

function Scheduled(props: Common & { message: Message }) {
  const bubble = useBubble("later");
  const { message: m } = props;
  const { run, error, busy } = useAction();
  const place = props.placeOf?.(m);
  const goes = m.scheduledAt ? whenLater(timestampDate(m.scheduledAt)) : "";
  return (
    <View
      role="article"
      style={{ alignSelf: "flex-end", maxWidth: "94%", flexDirection: "row-reverse", gap: 8 }}
    >
      <View style={{ width: markWidth(placesOf(m)), alignItems: "center", paddingTop: 12 }}>
        <Mark places={placesOf(m)} networks={props.networks} />
      </View>
      <View style={{ flexShrink: 1, maxWidth: 560, minWidth: 220, gap: 5, alignItems: "flex-end" }}>
        <View style={bubble}>
          <T>{summary(m)}</T>
          {m.body !== "" && m.attachments.length > 0 && (
            <T size={13} muted>
              With {m.attachments.map((a) => a.name).join(", ")}
            </T>
          )}
        </View>
        <T size={13} muted style={{ paddingHorizontal: 4 }}>
          {place ? `${place}, goes ${goes}` : `Goes ${goes}`}
        </T>
        <Row end>
          <Button
            space="roomy"
            label="Send now"
            network={m.network || undefined}
            disabled={busy}
            onPress={() => void run(() => api.updateScheduled({ messageId: m.id, sendNow: true }))}
          />
          <Button
            space="roomy"
            kind="quiet"
            label="Cancel"
            hint="Cancel the message"
            disabled={busy}
            // The text returns to the field, where the user can change it.
            onPress={() =>
              void run(() => api.cancelScheduled({ messageId: m.id })).then((ok) => ok && props.onUndo?.(m))
            }
          />
        </Row>
        <ErrorText text={error} />
      </View>
    </View>
  );
}
