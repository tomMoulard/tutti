import { timestampDate } from "@bufbuild/protobuf/wkt";
import * as Clipboard from "expo-clipboard";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Platform, Pressable, ScrollView, useWindowDimensions, View, type ViewStyle } from "react-native";
import { api, useAction } from "./api";
import {
  type Delivery,
  DeliveryStatus,
  type Message,
  MessageAction,
  type Network,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Copy, Quote, Tag } from "./icons";
import { usePrefs } from "./prefs";
import { Swipe } from "./Swipe";
import { type Theme, useTheme } from "./theme";
import { day, time, whenLater } from "./time";
import { Button, Card, Chip, Count, ErrorText, Field, IconButton, ListRow, Net, Row, Sheet, T } from "./ui";

type Common = {
  networks: Network[];
  topics?: Topic[];
  /** The place of a message, when a team chat has more than one. */
  placeOf?: (m: Message) => string;
  showSender?: boolean;
  onQuote: (text: string) => void;
};

const groupSeconds = 300n;

/** Messages in one group have the same sender and place, and are close in time. */
function sameGroup(a: Message | undefined, b: Message | undefined): boolean {
  if (!a || !b || a.notice || b.notice || day(a.sentAt) !== day(b.sentAt)) return false;
  return (
    a.fromMe === b.fromMe &&
    a.senderName === b.senderName &&
    a.network === b.network &&
    a.teamId === b.teamId &&
    a.topicId === b.topicId &&
    a.automated === b.automated &&
    (b.sentAt?.seconds ?? 0n) - (a.sentAt?.seconds ?? 0n) < groupSeconds
  );
}

const state = (m: Message) => m.deliveries.find((d) => d.status !== DeliveryStatus.SENT)?.status;

export function MessageList(
  props: Common & { messages: Message[]; scheduled: Message[]; hasMore: boolean; onMore: () => void },
) {
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const phone = useWindowDimensions().width < 600;
  const { messages } = props;
  const last = messages.at(-1)?.id;
  // A new last message moves the view.
  useEffect(() => {
    // Wait for the layout, or the view stops before the last message.
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [last, props.scheduled.length]);
  return (
    <ScrollView
      ref={scroll}
      style={{ flex: 1 }}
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
            <View key={m.id}>
              {day(before?.sentAt) !== day(m.sentAt) && <Separator text={day(m.sentAt)} />}
              <Bubble
                message={m}
                first={!sameGroup(before, m)}
                // A message with its own state shows it, also inside a group.
                last={!sameGroup(m, next) || m.edited || state(m) !== (next && state(next))}
                {...props}
              />
            </View>
          );
        })}
      </View>
      {messages.length === 0 && (
        <T muted style={{ textAlign: "center", padding: 16 }}>
          No messages here.
        </T>
      )}
      {props.scheduled.length > 0 && (
        <View role="region" aria-label="Scheduled" style={{ gap: 14, paddingTop: 14 }}>
          {props.scheduled.map((m) => (
            <Scheduled key={m.id} message={m} {...props} />
          ))}
        </View>
      )}
    </ScrollView>
  );
}

function Separator(props: { text: string }) {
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
function progress(deliveries: Delivery[]): string {
  const sent = deliveries.filter((d) => d.status === DeliveryStatus.SENT).length;
  if (deliveries.length === 0) return "";
  if (sent === deliveries.length) return sent > 1 ? "everyone got it" : "sent";
  if (deliveries.some((d) => d.status === DeliveryStatus.FAILED)) {
    return deliveries.length > 1 ? `${sent} of ${deliveries.length} people` : "";
  }
  return deliveries.some((d) => d.status === DeliveryStatus.SENDING) ? "sending" : "waiting";
}

function bubble(t: Theme, m: Message): ViewStyle {
  const base: ViewStyle = { borderWidth: 1.5, borderColor: "transparent", backgroundColor: t.soft };
  if (m.deleted) return { ...base, borderColor: t.line, backgroundColor: "transparent" };
  if (!m.fromMe) return base;
  if (m.deliveries.some((d) => d.status === DeliveryStatus.FAILED)) {
    return { ...base, borderColor: t.danger, backgroundColor: t.surface };
  }
  if (state(m) !== undefined) return { ...base, borderColor: t.strong, backgroundColor: t.surface };
  return { ...base, backgroundColor: t.ink };
}

/** The place of a message: its network, or the number of people in a relay. */
function Mark(props: { message: Message }) {
  const { network, deliveries } = props.message;
  return network || deliveries.length === 0 ? <Net network={network} /> : <Count value={deliveries.length} />;
}

const sides = {
  [MessageAction.QUOTE]: { label: "Quote", icon: Quote },
  [MessageAction.COPY]: { label: "Copy", icon: Copy },
  [MessageAction.TOPIC]: { label: "Topic", icon: Tag },
} as const;

/** A device without a mouse has no toolbar. It opens the actions with a hold. */
const onlyTouch = () => Platform.OS !== "web" || matchMedia("(hover: none)").matches;

export function Bubble(props: Common & { message: Message; first: boolean; last: boolean }) {
  const t = useTheme();
  const { message: m, topics, first, last } = props;
  const [open, setOpen] = useState(false);
  const [sheet, setSheet] = useState(false);
  const [copied, setCopied] = useState(false);
  const lastTap = useRef(0);
  const { compact, messageSwipe, doubleTap } = usePrefs();
  const { run, error } = useAction();
  const mine = m.fromMe;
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
    time(m.sentAt),
    topics?.find((x) => x.id === m.topicId)?.name ?? "",
    m.edited ? "edited" : "",
    m.automated ? "by a workflow" : "",
    mine ? progress(m.deliveries) : "",
  ].filter(Boolean);

  const pick = (change: { topicId?: string; useRule?: boolean }) =>
    void run(() => api.setMessageTopic({ messageId: m.id, ...change })).then(() => setOpen(false));
  const act = (action: MessageAction) => {
    setSheet(false);
    if (m.deleted) return;
    if (action === MessageAction.QUOTE) props.onQuote(m.body);
    if (action === MessageAction.TOPIC && topics) setOpen(!open);
    if (action === MessageAction.COPY) {
      void run(() => Clipboard.setStringAsync(m.body)).then((ok) => {
        setCopied(ok);
        setTimeout(() => setCopied(false), 1500);
      });
    }
  };
  const onTap = () => {
    const now = Date.now();
    if (now - lastTap.current < 300) act(doubleTap);
    lastTap.current = now;
  };
  const side = sides[messageSwipe as keyof typeof sides];
  const swipe = side && !m.deleted ? { ...side, run: () => act(messageSwipe) } : undefined;
  const look = bubble(t, m);
  const color = m.deleted ? t.muted : look.backgroundColor === t.ink ? t.onInk : t.ink;
  return (
    <Swipe touchOnly right={swipe}>
      <View
        role="article"
        style={{
          alignSelf: mine ? "flex-end" : "flex-start",
          maxWidth: "94%",
          flexDirection: mine ? "row-reverse" : "row",
          gap: 8,
          paddingTop: first ? (compact ? 8 : 14) : 4,
        }}
      >
        <View
          style={{
            width: 25,
            alignItems: "center",
            paddingTop: props.showSender && !mine && first ? 33 : 12,
          }}
        >
          {first && <Mark message={m} />}
        </View>
        <View
          style={{
            flexShrink: 1,
            minWidth: 0,
            maxWidth: 560,
            gap: 4,
            alignItems: mine ? "flex-end" : "flex-start",
          }}
        >
          {props.showSender && !mine && first && (
            <T size={13} bold style={{ paddingHorizontal: 4 }}>
              {m.senderName}
            </T>
          )}
          <View style={{ maxWidth: "100%" }}>
            <Pressable
              tabIndex={-1}
              onPress={onTap}
              onLongPress={() => onlyTouch() && !m.deleted && setSheet(true)}
              style={{
                paddingHorizontal: 14,
                paddingVertical: compact ? 5 : 10,
                borderRadius: 16,
                cursor: "auto",
                ...look,
              }}
            >
              <T color={color} style={{ userSelect: "text" }}>
                {m.deleted ? (mine ? "You deleted this message" : "This message was deleted") : m.body}
              </T>
            </Pressable>
            {!m.deleted && (
              <View
                role="toolbar"
                aria-label="Message actions"
                style={{
                  position: "absolute",
                  top: -36,
                  [mine ? "right" : "left"]: 0,
                  flexDirection: "row",
                  padding: 2,
                  borderRadius: 14,
                  borderWidth: 1,
                  borderColor: t.edge,
                  backgroundColor: t.surface,
                  boxShadow: `0 6px 18px ${t.shadow}`,
                }}
              >
                <IconButton label="Quote" icon={Quote} size={38} onPress={() => act(MessageAction.QUOTE)} />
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
              </View>
            )}
          </View>
          {(last || open) && (
            <T size={13} muted style={{ paddingHorizontal: 4 }}>
              {copied ? "copied" : details.join(", ")}
            </T>
          )}
          {open && topics && (
            <Row gap={6} end={mine}>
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
          {failed.map((d) => {
            const by = label(props.networks, d.network);
            return (
              <View key={d.id} style={{ alignItems: mine ? "flex-end" : "flex-start", gap: 6 }}>
                <View role="alert">
                  <T size={13} danger style={{ paddingHorizontal: 4 }}>
                    Not sent by {by}
                    {d.recipient ? ` to ${d.recipient}` : ""}: {d.error}
                  </T>
                </View>
                <Button
                  kind="solid"
                  network={d.network}
                  label="Retry"
                  hint={`Retry by ${by}`}
                  onPress={() => void run(() => api.retryDelivery({ deliveryId: d.id }))}
                />
              </View>
            );
          })}
          <ErrorText text={error} />
        </View>
        {sheet && (
          <Sheet title="Message" onClose={() => setSheet(false)}>
            <View style={{ backgroundColor: t.panel, borderRadius: 16, padding: 14, gap: 4 }}>
              <Row>
                <Mark message={m} />
                <T size={13} muted>
                  {[mine ? "You" : m.senderName, time(m.sentAt)].join(", ")}
                </T>
              </Row>
              <T lines={4}>{m.body}</T>
            </View>
            <Card>
              <ListRow icon={Quote} title="Quote" onPress={() => act(MessageAction.QUOTE)} />
              <ListRow icon={Copy} title="Copy the text" onPress={() => act(MessageAction.COPY)} />
              {topics && <ListRow icon={Tag} title="Topic" onPress={() => act(MessageAction.TOPIC)} />}
            </Card>
          </Sheet>
        )}
      </View>
    </Swipe>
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
              borderRadius: 16,
              borderWidth: 1.5,
              borderStyle: "dashed",
              borderColor: t.strong,
            }}
          >
            <T>{m.body}</T>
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
