import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { api, useAction } from "./api";
import { DeliveryStatus, type Message, type Network, type Topic } from "./gen/tutti/v1/tutti_pb";
import { networkColor, useTheme } from "./theme";
import { when } from "./time";
import { Button, ErrorText, Field, Row, T } from "./ui";

type Common = {
  networks: Network[];
  topics?: Topic[];
  /** The place of a message in a team chat, for example "WhatsApp: Climbing". */
  placeOf?: (m: Message) => string;
  showSender?: boolean;
};

export function MessageList(
  props: Common & { messages: Message[]; scheduled: Message[]; hasMore: boolean; onMore: () => void },
) {
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const last = props.messages.at(-1)?.id;
  // a new last message moves the view.
  useEffect(() => {
    // Wait for the layout, or the view stops before the last message.
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [last, props.scheduled.length]);
  return (
    <ScrollView ref={scroll} style={{ flex: 1 }} contentContainerStyle={{ padding: 16, gap: 10 }}>
      {props.hasMore && <Button label="Show older messages" onPress={props.onMore} />}
      <View role="log" aria-label="Messages" style={{ gap: 10 }}>
        {props.messages.map((m) => (
          <Bubble key={m.id} message={m} {...props} />
        ))}
      </View>
      {props.messages.length === 0 && <T muted>No messages here.</T>}
      {props.scheduled.length > 0 && (
        <View role="region" aria-label="Scheduled" style={{ gap: 10 }}>
          <T bold size={13} muted>
            Scheduled
          </T>
          {props.scheduled.map((m) => (
            <Scheduled key={m.id} message={m} {...props} />
          ))}
        </View>
      )}
    </ScrollView>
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

function Bubble(props: Common & { message: Message }) {
  const t = useTheme();
  const { message: m, topics } = props;
  const [open, setOpen] = useState(false);
  const { run, error } = useAction();
  const color = networkColor(t, m.network);
  const place = props.placeOf?.(m) ?? label(props.networks, m.network);
  const failed = m.deliveries.filter((d) => d.status === DeliveryStatus.FAILED);
  const waiting = m.deliveries.find(
    (d) => d.status !== DeliveryStatus.SENT && d.status !== DeliveryStatus.FAILED,
  );
  const status =
    failed.length === 0 && m.deliveries.length > 0
      ? statusText[(waiting ?? m.deliveries[0])?.status ?? 0]
      : "";
  const topic = topics?.find((x) => x.id === m.topicId)?.name;
  const details = [
    props.showSender && !m.fromMe ? m.senderName : "",
    place,
    topic ?? "",
    when(m.sentAt),
    m.edited ? "Edited" : "",
    m.automated ? "Written by a workflow" : "",
    m.fromMe ? status : "",
  ].filter(Boolean);
  if (m.notice) {
    return (
      <View style={{ alignSelf: "center" }}>
        <T size={13} muted>
          {m.body}
        </T>
      </View>
    );
  }
  return (
    <View role="article" style={{ alignSelf: m.fromMe ? "flex-end" : "flex-start", maxWidth: "82%", gap: 3 }}>
      <View
        style={{
          paddingHorizontal: 12,
          paddingVertical: 8,
          borderRadius: 10,
          backgroundColor: m.fromMe ? `${color}26` : t.surface,
          borderLeftWidth: m.fromMe ? 0 : 4,
          borderRightWidth: m.fromMe ? 4 : 0,
          borderColor: color,
        }}
      >
        <T muted={m.deleted}>{m.deleted ? "This message was deleted." : m.body}</T>
      </View>
      <View
        style={{
          flexDirection: "row",
          gap: 8,
          alignSelf: m.fromMe ? "flex-end" : "flex-start",
          alignItems: "center",
        }}
      >
        <T size={12} color={color}>
          {details.join(" · ")}
        </T>
        {topics && (
          <Pressable role="button" aria-expanded={open} onPress={() => setOpen(!open)}>
            <T size={12} muted style={{ textDecorationLine: "underline" }}>
              Topic
            </T>
          </Pressable>
        )}
      </View>
      {open && topics && (
        <Row>
          {topics.map((x) => (
            <Button
              key={x.id}
              label={x.name}
              hint={`Move to ${x.name}`}
              selected={x.id === m.topicId}
              onPress={() =>
                void run(() => api.setMessageTopic({ messageId: m.id, topicId: x.id })).then(() =>
                  setOpen(false),
                )
              }
            />
          ))}
          <Button
            label="No topic"
            onPress={() =>
              void run(() => api.setMessageTopic({ messageId: m.id })).then(() => setOpen(false))
            }
          />
          {m.topicIsManual && (
            <Button
              label="Use the rule"
              onPress={() =>
                void run(() => api.setMessageTopic({ messageId: m.id, useRule: true })).then(() =>
                  setOpen(false),
                )
              }
            />
          )}
        </Row>
      )}
      {failed.map((d) => (
        <Row key={d.id}>
          <View role="alert" style={{ flexShrink: 1 }}>
            <T size={13} danger>
              Not sent by {label(props.networks, d.network)}
              {d.recipient ? ` to ${d.recipient}` : ""}: {d.error}
            </T>
          </View>
          <Button
            label="Try again"
            hint={`Try again by ${label(props.networks, d.network)}`}
            onPress={() => void run(() => api.retryDelivery({ deliveryId: d.id }))}
          />
        </Row>
      ))}
      <ErrorText text={error} />
    </View>
  );
}

function Scheduled(props: Common & { message: Message }) {
  const t = useTheme();
  const { message: m } = props;
  const [text, setText] = useState<string>();
  const { run, error, busy } = useAction();
  const color = networkColor(t, m.network);
  const place = props.placeOf?.(m) ?? label(props.networks, m.network);
  return (
    <View
      role="article"
      style={{
        alignSelf: "flex-end",
        maxWidth: "82%",
        gap: 6,
        borderWidth: 1,
        borderStyle: "dashed",
        borderColor: color,
        borderRadius: 10,
        padding: 10,
      }}
    >
      {text === undefined ? (
        <T>{m.body}</T>
      ) : (
        <Field label="Scheduled text" hideLabel multiline value={text} onChangeText={setText} />
      )}
      <T size={12} color={color}>
        {place} · leaves {when(m.scheduledAt)}
      </T>
      <Row>
        {text === undefined ? (
          <Button label="Edit" onPress={() => setText(m.body)} />
        ) : (
          <Button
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
          label="Send now"
          disabled={busy}
          onPress={() => void run(() => api.updateScheduled({ messageId: m.id, sendNow: true }))}
        />
        <Button
          label="Cancel message"
          disabled={busy}
          onPress={() => void run(() => api.cancelScheduled({ messageId: m.id }))}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
