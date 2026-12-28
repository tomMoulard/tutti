import * as Clipboard from "expo-clipboard";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { api, useAction } from "./api";
import {
  DeliveryStatus,
  type Message,
  MessageAction,
  type Network,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Clock, Copy, Quote, Tag } from "./icons";
import { usePrefs } from "./prefs";
import { Swipe } from "./Swipe";
import { networkColor, networkFill, useTheme } from "./theme";
import { day, when } from "./time";
import { Avatar, Button, Chip, ErrorText, Field, Glyph, IconButton, Row, T } from "./ui";

type Common = {
  networks: Network[];
  topics?: Topic[];
  /** The place of a message in a team chat, for example "WhatsApp: Climbing". */
  placeOf?: (m: Message) => string;
  showSender?: boolean;
  onQuote: (text: string) => void;
};

/** The readable width of a chat on a large screen. */
export const column = { width: "100%", maxWidth: 820, alignSelf: "center" } as const;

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
  const { messages } = props;
  const last = messages.at(-1)?.id;
  // a new last message moves the view.
  useEffect(() => {
    // Wait for the layout, or the view stops before the last message.
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [last, props.scheduled.length]);
  return (
    <ScrollView
      ref={scroll}
      style={{ flex: 1 }}
      contentContainerStyle={{ flexGrow: 1, justifyContent: "flex-end", padding: 16, paddingBottom: 8 }}
    >
      <View style={column}>
        {props.hasMore && (
          <View style={{ alignItems: "center", paddingBottom: 12 }}>
            <Button small label="Show older messages" onPress={props.onMore} />
          </View>
        )}
        <View role="log" aria-label="Messages">
          {messages.map((m, i) => {
            const before = messages[i - 1];
            const next = messages[i + 1];
            return (
              <View key={m.id}>
                {day(before?.sentAt) !== day(m.sentAt) && <Centered text={day(m.sentAt)} />}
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
        {messages.length === 0 && <Centered text="No messages here." />}
        {props.scheduled.length > 0 && (
          <View role="region" aria-label="Scheduled" style={{ gap: 8, paddingTop: 8 }}>
            <Centered text="Scheduled" />
            {props.scheduled.map((m) => (
              <Scheduled key={m.id} message={m} {...props} />
            ))}
          </View>
        )}
      </View>
    </ScrollView>
  );
}

function Centered(props: { text: string }) {
  return (
    <View style={{ alignItems: "center", paddingVertical: 14 }}>
      <T size={12} weight="medium" muted style={{ textAlign: "center" }}>
        {props.text}
      </T>
    </View>
  );
}

function label(networks: Network[], id: string): string {
  return networks.find((n) => n.id === id)?.label ?? id;
}

const statusText: Record<number, string> = {
  [DeliveryStatus.QUEUED]: "Waiting",
  [DeliveryStatus.SENDING]: "Sending",
  [DeliveryStatus.SENT]: "Sent",
};

const sides = {
  [MessageAction.QUOTE]: { label: "Quote", icon: Quote },
  [MessageAction.COPY]: { label: "Copy", icon: Copy },
  [MessageAction.TOPIC]: { label: "Topic", icon: Tag },
} as const;

function Bubble(props: Common & { message: Message; first: boolean; last: boolean }) {
  const t = useTheme();
  const { message: m, topics, first, last } = props;
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(false);
  const [copied, setCopied] = useState(false);
  const lastTap = useRef(0);
  const { compact, messageSwipe, doubleTap } = usePrefs();
  const { run, error } = useAction();
  const place = props.placeOf?.(m) ?? label(props.networks, m.network);
  const failed = m.deliveries.filter((d) => d.status === DeliveryStatus.FAILED);
  const waiting = m.deliveries.find(
    (d) => d.status !== DeliveryStatus.SENT && d.status !== DeliveryStatus.FAILED,
  );
  const status =
    failed.length === 0 && m.deliveries.length > 0
      ? statusText[(waiting ?? m.deliveries[0])?.status ?? 0]
      : "";
  const details = [
    place,
    topics?.find((x) => x.id === m.topicId)?.name ?? "",
    when(m.sentAt),
    m.edited ? "Edited" : "",
    m.automated ? "Written by a workflow" : "",
    m.fromMe ? status : "",
  ].filter(Boolean);
  if (m.notice) return <Centered text={m.body} />;

  const mine = m.fromMe;
  const pick = (change: { topicId?: string; useRule?: boolean }) =>
    void run(() => api.setMessageTopic({ messageId: m.id, ...change })).then(() => setOpen(false));
  const act = (action: MessageAction) => {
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
    else setActive(!active);
    lastTap.current = now;
  };
  const side = sides[messageSwipe as keyof typeof sides];
  const swipe = side && !m.deleted ? { ...side, run: () => act(messageSwipe) } : undefined;
  const tight = 6;
  const text = m.deleted ? t.muted : mine ? "#FFFFFF" : t.ink;
  return (
    <Swipe touchOnly right={swipe}>
      <View
        role="article"
        onPointerEnter={() => setActive(true)}
        onPointerLeave={() => setActive(false)}
        style={{ flexDirection: "row", gap: 8, paddingTop: first ? (compact ? 5 : 10) : 2 }}
      >
        {props.showSender && !mine && (
          <View style={{ width: 32, justifyContent: "flex-start", paddingTop: 20 }}>
            {first && <Avatar name={m.senderName} networks={[m.network]} size={32} />}
          </View>
        )}
        <View style={{ flex: 1, alignItems: mine ? "flex-end" : "flex-start", gap: 4 }}>
          {props.showSender && !mine && first && (
            <T size={13} weight="semibold">
              {m.senderName}
            </T>
          )}
          <View
            style={{
              flexDirection: mine ? "row-reverse" : "row",
              alignItems: "center",
              gap: 4,
              maxWidth: "88%",
            }}
          >
            <Pressable
              tabIndex={-1}
              onPress={onTap}
              style={{
                flexShrink: 1,
                paddingHorizontal: 14,
                paddingVertical: compact ? 5 : 9,
                borderRadius: 20,
                borderTopRightRadius: mine && !first ? tight : 20,
                borderBottomRightRadius: mine && !last ? tight : 20,
                borderTopLeftRadius: !mine && !first ? tight : 20,
                borderBottomLeftRadius: !mine && !last ? tight : 20,
                cursor: "auto",
                backgroundColor: m.deleted ? t.raised : mine ? networkFill(t, m.network) : t.surface,
              }}
            >
              <T color={text} style={{ userSelect: "text" }}>
                {m.deleted ? "This message was deleted." : m.body}
              </T>
            </Pressable>
            <View style={{ flexDirection: "row", opacity: active || open ? 1 : 0 }}>
              {!m.deleted && (
                <>
                  <IconButton label="Quote" icon={Quote} size={30} onPress={() => act(MessageAction.QUOTE)} />
                  <IconButton
                    label={copied ? "Copied" : "Copy"}
                    icon={copied ? Check : Copy}
                    size={30}
                    onPress={() => act(MessageAction.COPY)}
                  />
                </>
              )}
              {topics && (
                <IconButton label="Topic" icon={Tag} size={30} active={open} onPress={() => setOpen(!open)} />
              )}
            </View>
          </View>
          {(last || open) && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 5, paddingHorizontal: 6 }}>
              <Glyph network={m.network} size={12} />
              <T size={12} muted>
                {details.join(" · ")}
              </T>
            </View>
          )}
          {open && topics && (
            <Row gap={6}>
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
                <Button small kind="quiet" label="Use the rule" onPress={() => pick({ useRule: true })} />
              )}
            </Row>
          )}
          {failed.map((d) => (
            <Row key={d.id} end={mine}>
              <View role="alert" style={{ flexShrink: 1 }}>
                <T size={13} weight="medium" danger>
                  Not sent by {label(props.networks, d.network)}
                  {d.recipient ? ` to ${d.recipient}` : ""}: {d.error}
                </T>
              </View>
              <Button
                small
                label="Try again"
                hint={`Try again by ${label(props.networks, d.network)}`}
                onPress={() => void run(() => api.retryDelivery({ deliveryId: d.id }))}
              />
            </Row>
          ))}
          <ErrorText text={error} />
        </View>
      </View>
    </Swipe>
  );
}

function Scheduled(props: Common & { message: Message }) {
  const t = useTheme();
  const { message: m } = props;
  const [text, setText] = useState<string>();
  const { run, error, busy } = useAction();
  const place = props.placeOf?.(m) ?? label(props.networks, m.network);
  return (
    <View
      role="article"
      style={{
        alignSelf: "flex-end",
        maxWidth: "88%",
        minWidth: 280,
        gap: 8,
        borderWidth: 1.5,
        borderStyle: "dashed",
        borderColor: networkColor(t, m.network),
        borderRadius: 20,
        padding: 14,
      }}
    >
      {text === undefined ? (
        <T>{m.body}</T>
      ) : (
        <Field label="Scheduled text" hideLabel multiline value={text} onChangeText={setText} />
      )}
      <View style={{ flexDirection: "row", alignItems: "center", gap: 5 }}>
        <Clock size={12} color={networkColor(t, m.network)} strokeWidth={2.25} />
        <T size={12} muted>
          {place} · leaves {when(m.scheduledAt)}
        </T>
      </View>
      <Row gap={6}>
        {text === undefined ? (
          <Button small label="Edit" onPress={() => setText(m.body)} />
        ) : (
          <Button
            small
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
        <Button
          small
          label="Send now"
          disabled={busy}
          onPress={() => void run(() => api.updateScheduled({ messageId: m.id, sendNow: true }))}
        />
        <Button
          small
          kind="quiet"
          danger
          label="Cancel message"
          disabled={busy}
          onPress={() => void run(() => api.cancelScheduled({ messageId: m.id }))}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
