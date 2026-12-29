import { timestampDate } from "@bufbuild/protobuf/wkt";
import * as Clipboard from "expo-clipboard";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import {
  type GestureResponderEvent,
  Pressable,
  ScrollView,
  useWindowDimensions,
  View,
  type ViewStyle,
} from "react-native";
import { api, useAction } from "./api";
import { goBack } from "./back";
import { ignoreLift, onlyTouch, textSelect } from "./device";
import { EmojiMenu } from "./Emoji";
import { Attachments } from "./files";
import {
  DeliveryStatus,
  type Message,
  MessageAction,
  type Network,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Back, Check, Clock, Copy, Emoji, Forward, Globe, More, Next, Reply, Tag } from "./icons";
import { LinkCard } from "./LinkCard";
import { Backdrop } from "./look";
import { Markdown } from "./markdown";
import { usePrefs, vibrate } from "./prefs";
import { RemindSheet } from "./Remind";
import { Swipe } from "./Swipe";
import { type Theme, useTheme } from "./theme";
import { day, time, whenLater } from "./time";
import { type Translated, useTranslation } from "./translate";
import {
  Avatar,
  Badge,
  Button,
  Card,
  Chip,
  Count,
  ErrorText,
  Field,
  IconButton,
  ListRow,
  Net,
  type Press,
  Row,
  Sheet,
  T,
} from "./ui";

export type Common = {
  networks: Network[];
  topics?: Topic[];
  /** The place of a message, when a team chat has more than one. */
  placeOf?: (m: Message) => string;
  showSender?: boolean;
  /** True when the network of the message has reactions. */
  canReact?: (m: Message) => boolean;
  onReply?: (m: Message) => void;
  onForward?: (m: Message) => void;
  onThread?: (id: string) => void;
  /** Gets a message that did not leave, because the user stopped it. */
  onUndo?: (m: Message) => void;
  /** The networks that can send a failed message in place of its own. */
  others?: (m: Message) => Network[];
  /** True in the thread itself, where a link to the thread has no use. */
  inThread?: boolean;
};

/** Messages in one group have the same sender and place, and are close in time. */
function sameGroup(a: Message | undefined, b: Message | undefined, minutes: number): boolean {
  if (!a || !b || a.notice || b.notice || day(a.sentAt) !== day(b.sentAt)) return false;
  return (
    a.fromMe === b.fromMe &&
    a.senderName === b.senderName &&
    a.network === b.network &&
    a.teamId === b.teamId &&
    a.topicId === b.topicId &&
    a.automated === b.automated &&
    !a.forwardedFrom === !b.forwardedFrom &&
    !a.thread &&
    (b.sentAt?.seconds ?? 0n) - (a.sentAt?.seconds ?? 0n) < BigInt(minutes) * 60n
  );
}

const state = (m: Message) => m.deliveries.find((d) => d.status !== DeliveryStatus.SENT)?.status;

export function MessageList(
  props: Common & {
    messages: Message[];
    scheduled: Message[];
    hasMore: boolean;
    onMore: () => void;
    /** Shows this message in place of the last one. */
    jump?: string;
  },
) {
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const phone = useWindowDimensions().width < 600;
  const { messages, jump, hasMore, onMore } = props;
  const { groupMinutes, networkOnChange } = usePrefs();
  const last = messages.at(-1)?.id;
  // The hub marks the messages as read immediately, but the line must stay.
  const [firstNew] = useState(() => messages.find((m) => m.unread)?.id);
  const [found, setFound] = useState<string>();
  const jumpTo = found === jump ? undefined : jump;
  // A change of the layout must not move the view, unless it is at the end.
  const atEnd = useRef(true);
  const [away, setAway] = useState(false);
  const started = useRef(false);
  const mine = messages.at(-1)?.fromMe;
  const waiting = props.scheduled.length;
  useEffect(() => {
    // Wait for the layout, or the view stops before the last message.
    const timer = setTimeout(() => {
      const line =
        !started.current && firstNew && typeof document !== "undefined"
          ? document.getElementById(`message-${firstNew}`)
          : undefined;
      if (jumpTo) return;
      if (line) {
        // The view starts at the first new message. It is at the end when all of them fit.
        atEnd.current = false;
        line.scrollIntoView({ block: "start" });
      } else if (!started.current || atEnd.current || mine || waiting > 0) {
        scroll.current?.scrollToEnd({ animated: false });
      }
      started.current = true;
    }, 0);
    return () => clearTimeout(timer);
  }, [last, waiting]);
  useEffect(() => {
    if (!jumpTo || typeof document === "undefined") return;
    if (messages.some((m) => m.id === jumpTo)) {
      document.getElementById(`message-${jumpTo}`)?.scrollIntoView({ block: "center" });
      setFound(jumpTo);
    } else if (hasMore && messages.length < 5000) onMore();
  }, [jumpTo, messages, hasMore, onMore]);
  const held = props.scheduled.filter((m) => m.held);
  const scheduled = props.scheduled.filter((m) => !m.held);
  return (
    <Backdrop>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        scrollEventThrottle={50}
        onScroll={({ nativeEvent: e }) => {
          atEnd.current = e.contentSize.height - e.contentOffset.y - e.layoutMeasurement.height < 40;
          setAway(!atEnd.current);
        }}
        onContentSizeChange={() => {
          // A link preview makes the list longer. The last message must stay visible.
          if (atEnd.current && !jump && (started.current || !firstNew))
            scroll.current?.scrollToEnd({ animated: false });
        }}
        contentContainerStyle={{ flexGrow: 1, justifyContent: "flex-end", padding: phone ? 16 : 28 }}
      >
        {props.hasMore && (
          <View style={{ alignItems: "center", paddingBottom: 12 }}>
            <Button label="Show older messages" onPress={props.onMore} />
          </View>
        )}
        <View role="log" aria-label="Messages">
          {messages.map((m, i) => {
            const before = messages[i - 1];
            const next = messages[i + 1];
            return (
              <View key={m.id} id={`message-${m.id}`}>
                {day(before?.sentAt) !== day(m.sentAt) && <Separator text={day(m.sentAt)} />}
                {m.id === firstNew && i > 0 && <Separator text="New" />}
                <Bubble
                  message={m}
                  first={!sameGroup(before, m, groupMinutes)}
                  noMark={networkOnChange && before?.network === m.network && !before.notice}
                  // A message with its own state shows it, also inside a group.
                  last={
                    !sameGroup(m, next, groupMinutes) ||
                    !m.readAt !== !next?.readAt ||
                    m.edited ||
                    state(m) !== (next && state(next))
                  }
                  found={m.id === found}
                  {...props}
                />
              </View>
            );
          })}
          {held.map((m) => (
            <Bubble key={m.id} message={m} first last {...props} />
          ))}
        </View>
        {messages.length + held.length === 0 && (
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
      {away && (
        <View style={{ position: "absolute", right: 16, bottom: 12 }}>
          <Button
            label="Last message"
            hint="Go to the last message"
            onPress={() => scroll.current?.scrollToEnd({ animated: true })}
          />
        </View>
      )}
    </Backdrop>
  );
}

export function Separator(props: { text: string }) {
  const t = useTheme();
  const line = <View style={{ flex: 1, height: 1, backgroundColor: t.line }} />;
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 14, paddingVertical: 8 }}>
      {line}
      <T size={13} muted>
        {props.text}
      </T>
      {line}
    </View>
  );
}

function label(networks: Network[], id: string): string {
  return networks.find((n) => n.id === id)?.label ?? id;
}

/** What happened to the copies of a message that you wrote. */
function progress(m: Message): string {
  const { deliveries } = m;
  if (m.readAt) return deliveries.length > 1 ? "everyone read it" : `read ${time(m.readAt)}`;
  const read = deliveries.filter((d) => d.readAt).length;
  if (read > 0) return `${read} of ${deliveries.length} people read it`;
  const sent = deliveries.filter((d) => d.status === DeliveryStatus.SENT).length;
  if (deliveries.length === 0) return "";
  if (sent === deliveries.length) return sent > 1 ? "everyone got it" : "sent";
  if (deliveries.some((d) => d.status === DeliveryStatus.FAILED)) {
    return deliveries.length > 1 ? `${sent} of ${deliveries.length} people` : "";
  }
  return deliveries.some((d) => d.status === DeliveryStatus.SENDING) ? "sending" : "waiting";
}

function bubble(t: Theme, m: Message): ViewStyle {
  const base: ViewStyle = { borderWidth: 1.5, borderColor: "transparent", backgroundColor: t.theirs };
  if (m.deleted)
    return { ...base, borderColor: t.line, backgroundColor: t.picture ? t.surface : "transparent" };
  if (!m.fromMe) return base;
  if (m.held) return { ...base, borderColor: t.strong, backgroundColor: t.surface };
  if (m.deliveries.some((d) => d.status === DeliveryStatus.FAILED)) {
    return { ...base, borderColor: t.danger, backgroundColor: t.surface };
  }
  if (state(m) !== undefined) return { ...base, borderColor: t.strong, backgroundColor: t.surface };
  return { ...base, backgroundColor: t.mine };
}

/** The place of a message: its network, or the number of people in a relay. */
function Mark(props: { message: Message }) {
  const { network, deliveries } = props.message;
  return network || deliveries.length === 0 ? <Net network={network} /> : <Count value={deliveries.length} />;
}

const sides = {
  [MessageAction.QUOTE]: { label: "Reply", icon: Reply },
  [MessageAction.COPY]: { label: "Copy", icon: Copy },
  [MessageAction.TOPIC]: { label: "Topic", icon: Tag },
  [MessageAction.FORWARD]: { label: "Forward", icon: Forward },
  [MessageAction.REMIND]: { label: "Remind me", icon: Clock },
  [MessageAction.LIKE]: { label: "React 👍", icon: Emoji },
  [MessageAction.MENU]: { label: "All actions", icon: More },
  [MessageAction.BACK]: { label: "Back", icon: Back },
} as const;

/** A device without a mouse has no toolbar. It opens the actions with a hold. */

const quickEmoji = ["👍", "❤️", "😂"];

export function Bubble(
  props: Common & {
    message: Message;
    first: boolean;
    last: boolean;
    /** The network is the same as above, and the user does not want to see it again. */
    noMark?: boolean;
    /** The result of a search. */
    found?: boolean;
  },
) {
  const t = useTheme();
  const { message: m, topics, first, last } = props;
  const [open, setOpen] = useState(false);
  const [sheet, setSheet] = useState(false);
  const [copied, setCopied] = useState(false);
  const [remind, setRemind] = useState(false);
  const [chosen, setChosen] = useState<Translated>();
  const [translates, setTranslates] = useState(false);
  const article = useRef<ComponentRef<typeof View>>(null);
  const automatic = useTranslation(m, article);
  const translation = chosen ?? automatic.translation;
  const lastTap = useRef(0);
  const { compact, onMessage, times, languages, lines, lineWidth, networkNames, plainText } = usePrefs();
  const { run, error } = useAction();
  const mine = m.fromMe;
  // The style with lines has all the messages on the left, below their names.
  const right = mine && !lines;
  const named = first && (lines || (props.showSender && !mine));
  if (m.notice) {
    return (
      <T size={13} muted style={{ textAlign: "center", paddingVertical: 14, paddingHorizontal: 24 }}>
        {m.body}
      </T>
    );
  }
  const failed = m.deliveries.filter((d) => d.status === DeliveryStatus.FAILED);
  const details = [
    props.placeOf?.(m) ?? "",
    networkNames && m.network ? label(props.networks, m.network) : "",
    time(m.sentAt),
    topics?.find((x) => x.id === m.topicId)?.name ?? "",
    m.edited ? "edited" : "",
    m.automated ? "by a workflow" : "",
    m.remindAt ? `reminder ${whenLater(timestampDate(m.remindAt))}` : "",
    m.held ? "sending" : mine ? progress(m) : "",
  ].filter(Boolean);
  const canReact = !m.deleted && !m.held && props.canReact?.(m);
  const react = (emoji: string) => {
    setSheet(false);
    const remove = m.reactions.some((r) => r.mine && r.emoji === emoji);
    void run(() => api.setReaction({ messageId: m.id, emoji, remove }));
  };

  const pick = (change: { topicId?: string; useRule?: boolean }) =>
    void run(() => api.setMessageTopic({ messageId: m.id, ...change })).then(() => setOpen(false));
  const act = (action: MessageAction) => {
    setSheet(false);
    if (action === MessageAction.BACK) goBack();
    if (m.deleted) return;
    if (action === MessageAction.QUOTE) props.onReply?.(m);
    if (action === MessageAction.TOPIC && topics) setOpen(!open);
    if (action === MessageAction.FORWARD) forward?.();
    if (action === MessageAction.REMIND && !m.held) setRemind(true);
    if (action === MessageAction.LIKE && canReact) react("👍");
    if (action === MessageAction.MENU) setSheet(true);
    if (action === MessageAction.COPY) {
      void run(() => Clipboard.setStringAsync(m.body)).then((ok) => {
        setCopied(ok);
        setTimeout(() => setCopied(false), 1500);
      });
    }
  };
  const onTap = (e: GestureResponderEvent) => {
    const now = Date.now();
    // Two clicks of a mouse select a word, and the other person sees a thumb.
    const mouse = (e.nativeEvent as unknown as { pointerType?: string }).pointerType === "mouse";
    if (now - lastTap.current < times.tap && !(mouse && onMessage.double === MessageAction.LIKE)) {
      act(onMessage.double);
    }
    lastTap.current = now;
  };
  const forward =
    props.onForward && !m.held && !m.deleted
      ? () => {
          setSheet(false);
          props.onForward?.(m);
        }
      : undefined;
  const swipe = (action: MessageAction) => {
    const side = sides[action as keyof typeof sides];
    const always = action === MessageAction.BACK;
    return side && (always || (!m.deleted && !m.held)) ? { ...side, run: () => act(action) } : undefined;
  };
  const shape = bubble(t, m);
  // An outline still tells that a message did not leave.
  const bare = lines && shape.borderColor === "transparent";
  const look = bare ? { ...shape, backgroundColor: "transparent" } : shape;
  const color = m.deleted
    ? t.muted
    : lines
      ? t.ink
      : !mine
        ? t.onTheirs
        : look.backgroundColor === t.mine
          ? t.onMine
          : t.ink;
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
        style={{
          alignSelf: right ? "flex-end" : "flex-start",
          maxWidth: "94%",
          flexDirection: right ? "row-reverse" : "row",
          gap: 8,
          paddingTop: first ? (compact ? 8 : 14) : 4,
          borderRadius: t.radius,
          backgroundColor: props.found ? t.selected : "transparent",
        }}
      >
        <View
          style={{
            width: 25,
            alignItems: "center",
            paddingTop: named && !lines ? 33 : lines ? 0 : 12,
          }}
        >
          {first && !props.noMark && <Mark message={m} />}
        </View>
        <View
          style={{
            flexShrink: 1,
            minWidth: 0,
            maxWidth: lineWidth,
            gap: lines ? 1 : 4,
            alignItems: right ? "flex-end" : "flex-start",
          }}
        >
          {named && (
            <T size={13} bold style={{ paddingHorizontal: 4 }}>
              {mine ? "You" : m.senderName}
            </T>
          )}
          {m.forwardedFrom !== "" && !m.deleted && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 4 }}>
              <Forward size={14} color={t.muted} />
              <T size={13} muted>
                Written by {m.forwardedFrom}
              </T>
            </View>
          )}
          {/* The toolbar covers the files too. */}
          <View style={{ maxWidth: "100%", gap: 4, alignItems: right ? "flex-end" : "flex-start" }}>
            {!m.deleted && m.attachments.length > 0 && (
              <Attachments
                list={m.attachments}
                viewer={{
                  from: [mine ? "You" : m.senderName, `${day(m.sentAt)} ${time(m.sentAt)}`].join(", "),
                  onForward: forward,
                  onReply: props.onReply && !m.held ? () => props.onReply?.(m) : undefined,
                }}
              />
            )}
            {(m.body !== "" || m.deleted || m.attachments.length === 0) && (
              <Pressable
                tabIndex={-1}
                onPress={onTap}
                delayLongPress={times.hold}
                onLongPress={() => {
                  if (!onlyTouch()) return;
                  vibrate();
                  ignoreLift();
                  act(onMessage.hold);
                }}
                style={{
                  paddingHorizontal: bare ? 3 : 14,
                  paddingVertical: bare ? 0 : compact ? 5 : 10,
                  borderRadius: t.radius,
                  cursor: "auto",
                  ...look,
                }}
              >
                {m.replyTo && !m.deleted && !props.inThread && (
                  <QuoteBox
                    name={m.replyTo.fromMe ? "You" : m.replyTo.senderName}
                    body={m.replyTo.body}
                    color={color}
                  />
                )}
                <View aria-busy={translates || automatic.busy || undefined}>
                  {m.deleted || plainText ? (
                    <T color={color} style={{ userSelect: textSelect() }}>
                      {m.deleted ? (mine ? "You deleted this message" : "This message was deleted") : m.body}
                    </T>
                  ) : (
                    <Markdown body={m.body} color={color} />
                  )}
                </View>
              </Pressable>
            )}
            {!m.deleted && !m.held && <LinkCard message={m} />}
            {!m.deleted && !m.held && (
              <View
                role="toolbar"
                aria-label="Message actions"
                style={{
                  position: "absolute",
                  top: -36,
                  [right ? "right" : "left"]: 0,
                  flexDirection: "row",
                  padding: 2,
                  borderRadius: 14,
                  borderWidth: 1,
                  borderColor: t.edge,
                  backgroundColor: t.surface,
                  boxShadow: `0 6px 18px ${t.shadow}`,
                }}
              >
                {canReact && (
                  <>
                    {quickEmoji.map((e) => (
                      <EmojiButton key={e} emoji={e} onPress={() => react(e)} />
                    ))}
                    <EmojiMenu label="Other reaction" size={38} onPick={react} />
                  </>
                )}
                {props.onReply && (
                  <IconButton label="Reply" icon={Reply} size={38} onPress={() => act(MessageAction.QUOTE)} />
                )}
                {forward && <IconButton label="Forward" icon={Forward} size={38} onPress={forward} />}
                <IconButton
                  label={copied ? "Copied" : "Copy"}
                  icon={copied ? Check : Copy}
                  size={38}
                  onPress={() => act(MessageAction.COPY)}
                />
                {topics && (
                  <IconButton
                    label="Topic"
                    icon={Tag}
                    size={38}
                    active={open}
                    onPress={() => act(MessageAction.TOPIC)}
                  />
                )}
                <IconButton label="More actions" icon={More} size={38} onPress={() => setSheet(true)} />
              </View>
            )}
          </View>
          {automatic.error && !translation && (
            <T size={12} muted>
              No translation: {automatic.error}
            </T>
          )}
          {translation && !m.deleted && (
            <View
              role="region"
              aria-label="Translation"
              style={{ gap: 2, padding: 12, borderRadius: t.radius, borderWidth: 1, borderColor: t.line }}
            >
              <T size={13} muted>
                In {translation.language}, automatic translation
              </T>
              <T style={{ userSelect: textSelect() }}>{translation.body}</T>
            </View>
          )}
          {m.reactions.length > 0 && !m.deleted && (
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 4, paddingHorizontal: 8 }}>
              {m.reactions.map((r) => {
                const names = [...(r.mine ? ["You"] : []), ...r.names];
                return (
                  <Pressable
                    key={r.emoji}
                    role="button"
                    aria-label={`${r.emoji} from ${names.join(", ")}`}
                    aria-pressed={r.mine}
                    disabled={!canReact}
                    onPress={() => react(r.emoji)}
                    style={({ hovered }: Press) => ({
                      flexDirection: "row",
                      alignItems: "center",
                      gap: 4,
                      minHeight: 26,
                      paddingHorizontal: 9,
                      borderRadius: 13,
                      borderWidth: 1,
                      borderColor: r.mine ? t.ink : t.surface,
                      backgroundColor: hovered && canReact ? t.pressed : t.tile,
                    })}
                  >
                    <T size={13}>{r.emoji}</T>
                    <T size={12} weight="medium">
                      {names.length}
                    </T>
                  </Pressable>
                );
              })}
            </View>
          )}
          {m.thread && !props.inThread && props.onThread && (
            <ThreadLink message={m} onPress={() => props.onThread?.(m.id)} />
          )}
          {(last || open || m.remindAt || m.reactions.length > 0) && (
            <T size={13} muted style={{ paddingHorizontal: 4 }}>
              {copied ? "copied" : details.join(", ")}
            </T>
          )}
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
              label="Undo"
              hint="Undo the message"
              onPress={() =>
                void run(() => api.cancelScheduled({ messageId: m.id })).then((ok) => ok && props.onUndo?.(m))
              }
            />
          )}
          {failed.map((d) => {
            const by = label(props.networks, d.network);
            return (
              <View key={d.id} style={{ alignItems: right ? "flex-end" : "flex-start", gap: 6 }}>
                <View role="alert">
                  <T size={13} danger style={{ paddingHorizontal: 4 }}>
                    Not sent by {by}
                    {d.recipient ? ` to ${d.recipient}` : ""}: {d.error}
                  </T>
                </View>
                <Row end={right}>
                  <Button
                    kind="solid"
                    network={d.network}
                    label="Retry"
                    hint={`Retry by ${by}`}
                    onPress={() => void run(() => api.retryDelivery({ deliveryId: d.id }))}
                  />
                  {props.others?.(m).map((n) => (
                    <Button
                      key={n.id}
                      network={n.id}
                      label="Send"
                      hint={`Send by ${n.label} instead`}
                      onPress={() => void run(() => api.resendDelivery({ deliveryId: d.id, network: n.id }))}
                    />
                  ))}
                </Row>
              </View>
            );
          })}
          <ErrorText text={error} />
        </View>
        {sheet && (
          <Sheet title="Message" onClose={() => setSheet(false)}>
            <View style={{ backgroundColor: t.panel, borderRadius: t.radius, padding: 14, gap: 4 }}>
              <Row>
                <Mark message={m} />
                <T size={13} muted>
                  {[mine ? "You" : m.senderName, time(m.sentAt)].join(", ")}
                </T>
              </Row>
              <T lines={4}>{m.body || m.attachments.map((a) => a.name).join(", ")}</T>
            </View>
            {canReact && (
              <Row>
                {quickEmoji.map((e) => (
                  <EmojiButton key={e} emoji={e} onPress={() => react(e)} />
                ))}
                <EmojiMenu label="Other reaction" onPick={react} />
              </Row>
            )}
            <Card>
              {props.onReply && (
                <ListRow icon={Reply} title="Reply" onPress={() => act(MessageAction.QUOTE)} />
              )}
              {forward && <ListRow icon={Forward} title="Forward" onPress={forward} />}
              <ListRow icon={Copy} title="Copy the text" onPress={() => act(MessageAction.COPY)} />
              {topics && <ListRow icon={Tag} title="Topic" onPress={() => act(MessageAction.TOPIC)} />}
              {m.body !== "" &&
                languages.map((language) => (
                  <ListRow
                    key={language}
                    icon={Globe}
                    title={`Translate into ${language}`}
                    subtitle="Only the text of this message, and not the chat"
                    onPress={() => {
                      setSheet(false);
                      setTranslates(true);
                      void run(async () =>
                        setChosen(await api.translateMessage({ messageId: m.id, language })),
                      ).then(() => setTranslates(false));
                    }}
                  />
                ))}
              <ListRow
                icon={Clock}
                title={m.remindAt ? "Change the reminder" : "Remind me"}
                onPress={() => {
                  setSheet(false);
                  setRemind(true);
                }}
              />
            </Card>
          </Sheet>
        )}
        {remind && <RemindSheet message={m} onClose={() => setRemind(false)} />}
      </View>
    </Swipe>
  );
}

/** The text that a message answers. */
export function QuoteBox(props: { name: string; body: string; color?: string }) {
  return (
    <View
      style={{
        borderLeftWidth: 2,
        borderColor: props.color,
        paddingLeft: 9,
        marginVertical: 3,
        opacity: 0.8,
      }}
    >
      <T size={13} weight="medium" color={props.color} lines={1}>
        {props.name}
      </T>
      <T size={13} color={props.color} lines={2}>
        {props.body || "File"}
      </T>
    </View>
  );
}

function EmojiButton(props: { emoji: string; onPress: () => void }) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={`React with ${props.emoji}`}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        width: 38,
        height: 38,
        borderRadius: 12,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
      })}
    >
      <T size={18 / t.scale}>{props.emoji}</T>
    </Pressable>
  );
}

const replies = (n: number) => (n === 1 ? "1 reply" : `${n} replies`);

/** Opens the thread below its first message. */
function ThreadLink(props: { message: Message; onPress: () => void }) {
  const t = useTheme();
  const s = props.message.thread;
  if (!s) return null;
  return (
    <Pressable
      role="button"
      aria-label={`${replies(s.replies)}${s.unread ? `, ${s.unread} new` : ""}`}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        maxWidth: "100%",
        minHeight: 40,
        flexDirection: "row",
        alignItems: "center",
        gap: 8,
        paddingHorizontal: 9,
        borderRadius: 12,
        borderWidth: 1,
        borderColor: t.edge,
        backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.surface,
      })}
    >
      <View style={{ flexDirection: "row", gap: 2 }}>
        {s.names.slice(0, 3).map((n) => (
          <Avatar key={n} name={n} size={24} />
        ))}
      </View>
      <T size={14} weight="medium">
        {replies(s.replies)}
      </T>
      <T size={13} muted lines={1} style={{ flexShrink: 1 }}>
        Last reply at {time(s.lastAt)}
      </T>
      <Badge value={s.unread} />
      <Next size={16} color={t.ink} />
    </Pressable>
  );
}

function Scheduled(props: Common & { message: Message }) {
  const t = useTheme();
  const { message: m } = props;
  const [text, setText] = useState<string>();
  const { run, error, busy } = useAction();
  const place = props.placeOf?.(m);
  const goes = m.scheduledAt ? whenLater(timestampDate(m.scheduledAt)) : "";
  return (
    <View
      role="article"
      style={{ alignSelf: "flex-end", maxWidth: "94%", flexDirection: "row-reverse", gap: 8 }}
    >
      <View style={{ width: 25, alignItems: "center", paddingTop: 12 }}>
        <Mark message={m} />
      </View>
      <View style={{ flexShrink: 1, maxWidth: 560, minWidth: 220, gap: 6, alignItems: "flex-end" }}>
        {text === undefined ? (
          <View
            style={{
              paddingHorizontal: 14,
              paddingVertical: 10,
              borderRadius: t.radius,
              borderWidth: 1.5,
              borderStyle: "dashed",
              borderColor: t.strong,
            }}
          >
            <T>{m.body || m.attachments.map((a) => a.name).join(", ")}</T>
            {m.body !== "" && m.attachments.length > 0 && (
              <T size={13} muted>
                With {m.attachments.map((a) => a.name).join(", ")}
              </T>
            )}
          </View>
        ) : (
          <View style={{ width: "100%" }}>
            <Field label="Scheduled text" hideLabel multiline autoFocus value={text} onChangeText={setText} />
          </View>
        )}
        <T size={13} muted style={{ paddingHorizontal: 4 }}>
          {place ? `${place}, goes ${goes}` : `Goes ${goes}`}
        </T>
        <Row end>
          <Button
            kind="quiet"
            label="Cancel"
            hint={text === undefined ? "Cancel the message" : "Cancel the change"}
            disabled={busy}
            onPress={() =>
              text === undefined
                ? void run(() => api.cancelScheduled({ messageId: m.id }))
                : setText(undefined)
            }
          />
          {text === undefined ? (
            <>
              <Button label="Edit" onPress={() => setText(m.body)} />
              <Button
                label="Send now"
                disabled={busy}
                onPress={() => void run(() => api.updateScheduled({ messageId: m.id, sendNow: true }))}
              />
            </>
          ) : (
            <Button
              kind="solid"
              label="Save"
              disabled={busy || text.trim() === ""}
              onPress={() =>
                void run(() => api.updateScheduled({ messageId: m.id, body: text.trim() })).then(
                  (ok) => ok && setText(undefined),
                )
              }
            />
          )}
        </Row>
        <ErrorText text={error} />
      </View>
    </View>
  );
}
