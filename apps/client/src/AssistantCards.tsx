import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { addToDraft } from "./drafts";
import {
  type AssistantMessage,
  type Batch,
  type BatchMessage,
  BatchState,
  type Chat,
  type ChatInShort,
  type ChatsInShort,
  DeliveryStatus,
  type Network,
} from "./gen/tutti/v1/tutti_pb";
import { Next } from "./icons";
import { Avatar, Button, CheckBox, ErrorText, fullSentence, Input, Net, T, Tap } from "./kit";
import { accountName, targetId } from "./targets";
import { corners, useTheme } from "./theme";
import { idOf } from "./WhichChats";

type Known = { chats: Chat[]; networks: Network[] };

const chatOf = (chats: Chat[], id: string) => chats.find((c) => idOf(c) === id);

const count = (n: number, one: string) => `${n} ${n === 1 ? one : `${one}s`}`;

/** A card about many chats, in the conversation with the assistant. */
function ManyChats(props: { label: string; children: ReactNode }) {
  const t = useTheme();
  return (
    <View
      role="region"
      aria-label={props.label}
      style={{
        width: "100%",
        maxWidth: 560,
        borderWidth: 1,
        borderColor: t.line,
        borderRadius: t.radius,
        backgroundColor: t.surface,
      }}
    >
      {props.children}
    </View>
  );
}

function CardHead(props: { title: string; note: string; status?: boolean }) {
  return (
    <View style={{ paddingHorizontal: 16, paddingTop: 14 }}>
      <View role={props.status ? "status" : undefined}>
        <T bold heading={!props.status}>
          {props.title}
        </T>
      </View>
      <T size={14} muted>
        {props.note}
      </T>
    </View>
  );
}

const ChatPhoto = (props: { chat?: Chat; size: number }) => (
  <Avatar
    name={props.chat?.title ?? ""}
    of={props.chat?.target}
    group={props.chat?.target.case === "teamId"}
    size={props.size}
  />
);

/** What some chats say, and the ones that wait for an answer first. */
export function Summary(
  props: Known & {
    of: ChatsInShort;
    busy: boolean;
    onOpen: (target: Chat["target"]) => void;
    /** Asks for one draft for each of these chats. */
    onDraft: (chatIds: string[]) => void;
  },
) {
  const { unread, chats: lines } = props.of;
  const waits = lines.filter((c) => c.waits);
  const rest = lines.filter((c) => !c.waits);
  const title = unread
    ? lines.length === 1
      ? "1 chat has new messages"
      : `${lines.length} chats have new messages`
    : `${count(lines.length, "chat")}, in short`;
  const group = (name: string, list: ChatInShort[]) =>
    list.length > 0 && (
      <>
        <T size={13} bold muted heading style={{ paddingHorizontal: 16, paddingTop: 12, paddingBottom: 2 }}>
          {name}
        </T>
        {list.map((c) => (
          <SummaryRow key={c.chatId} of={c} chat={chatOf(props.chats, c.chatId)} onOpen={props.onOpen} />
        ))}
      </>
    );
  return (
    <ManyChats label="Summary">
      <CardHead
        title={title}
        note={`${unread ? "Unread messages only." : "The last messages of each chat."} Hidden chats are not in here.`}
      />
      <View style={{ paddingBottom: 8 }}>
        {group("Waits for you", waits)}
        {group("Good to know", rest)}
        {waits.length > 0 && (
          <View style={{ alignItems: "flex-start", paddingTop: 10, paddingHorizontal: 16, paddingBottom: 8 }}>
            <Button
              flat
              space="roomy"
              kind="solid"
              label={`Draft ${waits.length === 1 ? "1 reply" : `${waits.length} replies`}`}
              disabled={props.busy}
              onPress={() => props.onDraft(waits.map((c) => c.chatId))}
            />
          </View>
        )}
      </View>
    </ManyChats>
  );
}

function SummaryRow(props: { of: ChatInShort; chat?: Chat; onOpen: (target: Chat["target"]) => void }) {
  const t = useTheme();
  const { chat } = props;
  const name = chat?.title ?? "";
  return (
    <Tap
      role="link"
      label={`Open the chat: ${name}`}
      onPress={() => chat && props.onOpen(chat.target)}
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
        gap: 12,
        paddingHorizontal: 16,
        paddingVertical: 8,
      }}
    >
      <ChatPhoto chat={chat} size={36} />
      <View style={{ flex: 1, minWidth: 0 }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
          <T bold lines={1} style={{ flexShrink: 1 }}>
            {name}
          </T>
          <Net network={props.of.network} />
        </View>
        <T>{props.of.text}</T>
      </View>
      <View style={{ paddingTop: 8 }}>
        <Next size={16} color={t.muted} />
      </View>
    </Tap>
  );
}

const isSent = (m: BatchMessage) => m.status === DeliveryStatus.SENT;
const hasFailed = (m: BatchMessage) => m.status === DeliveryStatus.FAILED;

/** What happened with all the messages, and a line that explains it. */
function batchHead(b: Batch): { title: string; note: string } {
  const chosen = b.messages.filter((m) => m.selected);
  switch (b.state) {
    case BatchState.DROPPED:
      return { title: "Not sent", note: "Nothing left Tutti." };
    case BatchState.KEPT:
      return {
        title: `${count(chosen.length, "draft")} kept`,
        note: "Each one waits in its chat. Nothing left Tutti.",
      };
    case BatchState.SENT: {
      const sent = chosen.filter(isSent).length;
      const failed = chosen.filter(hasFailed).length;
      const title =
        sent + failed < chosen.length
          ? "Sending, one by one"
          : `${sent} sent${failed > 0 ? `, ${failed} not sent` : ""}`;
      return { title, note: separate };
    }
  }
  return { title: `${count(b.messages.length, "message")} to check`, note: separate };
}

const separate = "Separate messages. Each one goes to its own chat only.";

/** What happened with one message, in one word or a few. */
function wordOf(b: Batch, m: BatchMessage): string {
  if (b.state === BatchState.KEPT) return m.selected ? "Draft" : "No draft";
  if (b.state === BatchState.DROPPED || !m.selected) return "Not sent, you said no";
  return isSent(m) ? "Sent" : hasFailed(m) ? "Not sent" : "Sending";
}

/** One message for each chat. Nothing leaves before the user says it. */
export function MessagesToCheck(props: Known & { message: AssistantMessage; batch: Batch }) {
  const { batch, message } = props;
  const ready = batch.state === BatchState.UNSPECIFIED;
  const [texts, setTexts] = useState<Record<string, string>>({});
  const [out, setOut] = useState<Set<string>>(new Set());
  const { run, error, busy } = useAction();
  const messages = ready
    ? batch.messages.map((m) => ({
        ...m,
        body: texts[m.id] ?? m.body,
        selected: !out.has(m.id),
      }))
    : batch.messages;
  const chosen = messages.filter((m) => m.selected);
  const decide = async (state: BatchState) => {
    await api.decideBatch({ assistantMessageId: message.id, state, messages });
    if (state !== BatchState.KEPT) return;
    for (const m of chosen) {
      const network = props.networks.find((n) => n.id === m.network);
      addToDraft(m.chatId, m.body, targetId(network, m.accountId));
    }
  };
  const flip = (id: string) =>
    setOut((now) => {
      const next = new Set(now);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  const choice = (label: string, state: BatchState) => (
    <Button flat space="roomy" label={label} disabled={busy} onPress={() => void run(() => decide(state))} />
  );
  return (
    <ManyChats label="Messages to check">
      <CardHead status {...batchHead(batch)} />
      <View style={{ height: 10 }} />
      {messages.map((m) => {
        const chat = chatOf(props.chats, m.chatId);
        return ready ? (
          <ToCheck
            key={m.id}
            of={m}
            chat={chat}
            networks={props.networks}
            onFlip={() => flip(m.id)}
            onText={(text) => setTexts((now) => ({ ...now, [m.id]: text }))}
          />
        ) : (
          <Decided
            key={m.id}
            of={m}
            chat={chat}
            networks={props.networks}
            word={wordOf(batch, m)}
            messageId={message.id}
          />
        );
      })}
      {ready && (
        <BatchRow>
          <ErrorText text={error} />
          <View style={{ flexDirection: "row", flexWrap: "wrap", justifyContent: "flex-end", gap: 8 }}>
            {choice("Do not send", BatchState.DROPPED)}
            {choice("Keep as drafts", BatchState.KEPT)}
            <Button
              flat
              space="roomy"
              kind="solid"
              waits
              label={`Send ${count(chosen.length, "message")}`}
              disabled={busy || chosen.length === 0 || chosen.some((m) => !m.body.trim())}
              onPress={() => void run(() => decide(BatchState.SENT))}
            />
          </View>
        </BatchRow>
      )}
    </ManyChats>
  );
}

function BatchRow(props: { children: ReactNode }) {
  const t = useTheme();
  return (
    <View
      style={{ gap: 8, paddingHorizontal: 16, paddingVertical: 12, borderTopWidth: 1, borderColor: t.line }}
    >
      {props.children}
    </View>
  );
}

function Who(props: { chat?: Chat; children: ReactNode; left?: ReactNode }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
      {props.left}
      <ChatPhoto chat={props.chat} size={32} />
      <T bold lines={1} style={{ flex: 1 }}>
        {props.chat?.title ?? ""}
      </T>
      {props.children}
    </View>
  );
}

/** The account that sends the message, when you have many on this network. A team selects its own. */
function accountOf(networks: Network[], m: BatchMessage): string {
  const network = networks.find((n) => n.id === m.network);
  return m.accountId ? accountName(network, m.accountId) : "";
}

function ToCheck(props: {
  of: BatchMessage;
  chat?: Chat;
  networks: Network[];
  onFlip: () => void;
  onText: (text: string) => void;
}) {
  const t = useTheme();
  const { of: m, chat } = props;
  const name = chat?.title ?? "";
  const network = props.networks.find((n) => n.id === m.network)?.label ?? m.network;
  return (
    <BatchRow>
      <Who
        chat={chat}
        left={
          <Tap
            role="checkbox"
            label={`Send to ${name}`}
            aria-checked={m.selected}
            kind="bare"
            onPress={props.onFlip}
            style={{
              width: 44,
              height: 44,
              marginVertical: -6,
              marginLeft: -11,
              marginRight: -10,
              alignItems: "center",
              justifyContent: "center",
            }}
          >
            <CheckBox look="card" on={m.selected} />
          </Tap>
        }
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: m.selected ? 8 : 4 }}>
          <Net network={m.network} next={m.selected} />
          <T size={13} muted>
            {[network, accountOf(props.networks, m)].filter(Boolean).join(", ")}
          </T>
        </View>
      </Who>
      <Input
        label={`Message to ${name}`}
        multiline
        numberOfLines={2}
        value={m.body}
        onChangeText={props.onText}
        style={{
          borderWidth: 1,
          borderColor: t.edge,
          borderRadius: corners.control,
          paddingHorizontal: 12,
          paddingVertical: 9,
          lineHeight: 22 * t.scale,
          minHeight: 44 * t.scale + 20,
          opacity: m.selected ? 1 : 0.5,
        }}
      />
    </BatchRow>
  );
}

function Decided(props: {
  of: BatchMessage;
  chat?: Chat;
  networks: Network[];
  word: string;
  messageId: string;
}) {
  const { of: m, chat } = props;
  const { run, error, busy } = useAction();
  const failed = m.selected && hasFailed(m);
  return (
    <BatchRow>
      <Who chat={chat}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
          <Net network={m.network} />
          <T size={14} muted danger={failed}>
            {[props.word, accountOf(props.networks, m)].filter(Boolean).join(", ")}
          </T>
        </View>
      </Who>
      <T>{m.body}</T>
      {failed && (
        <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
          <View style={{ flex: 1 }}>
            <T size={14} danger>
              {fullSentence(error || m.error)}
            </T>
          </View>
          <Button
            flat
            space="roomy"
            label="Retry"
            hint={`Retry the message to ${chat?.title ?? ""}`}
            disabled={busy}
            onPress={() =>
              void run(() =>
                api.retryBatchMessage({ assistantMessageId: props.messageId, batchMessageId: m.id }),
              )
            }
          />
        </View>
      )}
    </BatchRow>
  );
}
