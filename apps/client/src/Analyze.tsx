import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import type { Focus } from "./ChatScreen";
import {
  type AnalyzeChatResponse,
  ChangeKind,
  type Chat,
  ChatAction,
  type DigestItem,
  DigestPeriod,
  type Network,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import {
  Avatar,
  Button,
  Card,
  Chip,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  Page,
  Row,
  Section,
  Segments,
  Select,
  Sheet,
  T,
} from "./kit";
import { useModels } from "./Models";
import { firstName } from "./names";
import { chatKey } from "./prefs";
import { targetOf } from "./targets";
import { dayTime, dueDay, time } from "./time";

const questions = [
  { label: "Summary", text: "Write a short summary." },
  { label: "What I must do", text: "What must I do, and before which date?" },
  { label: "What I promised", text: "What did I promise, to whom, and for when?" },
  { label: "Open questions", text: "Which questions did nobody answer?" },
];

type Ask = {
  /** The active filters, or an empty text for the complete chat. */
  scope: string;
  ask: (question: string) => Promise<AnalyzeChatResponse>;
};

const NoModel = () => <T muted>To use this, add a model in Settings, Assistant.</T>;

function Question(props: Ask) {
  const { known, inUse } = useModels();
  const [question, setQuestion] = useState("");
  const [result, setResult] = useState<AnalyzeChatResponse>();
  const { run, error, busy } = useAction();
  if (known && !inUse) return <NoModel />;
  return (
    <>
      <Row gap={6}>
        {questions.map((q) => (
          <Chip
            key={q.label}
            label={q.label}
            selected={question === q.text}
            onPress={() => setQuestion(question === q.text ? "" : q.text)}
          />
        ))}
      </Row>
      <Field
        label="Question"
        multiline
        value={question}
        onChangeText={setQuestion}
        placeholder="Summary, decisions, and what I must do"
      />
      <Button
        kind="solid"
        wide
        label={busy ? "Please wait" : "Analyze"}
        disabled={busy || !inUse}
        onPress={() => void run(async () => setResult(await props.ask(question)))}
      />
      <T size={13} muted>
        Tutti sends the messages of {props.scope || "the complete chat"} (200 at most) to {inUse?.name}. It
        sends nothing to the person.
      </T>
      {result && (
        <Card padded>
          <T style={{ userSelect: "text" }}>{result.answer}</T>
          <T size={13} muted>
            From {result.messageCount} messages
          </T>
        </Card>
      )}
      <ErrorText text={error} />
    </>
  );
}

export function AnalyzeSheet(props: Ask & { onClose: () => void }) {
  return (
    <Sheet title="Analyze with AI" onClose={props.onClose}>
      <Question {...props} />
    </Sheet>
  );
}

const periods = [
  { label: "Today", value: DigestPeriod.UNSPECIFIED, nothing: "Nothing is new today." },
  { label: "7 days", value: DigestPeriod.WEEK, nothing: "Nothing is new in these 7 days." },
  { label: "30 days", value: DigestPeriod.MONTH, nothing: "Nothing is new in these 30 days." },
];

const count = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

/** For example "today at 18:00", "Friday 2 January", or "no date". */
function dueText(x: DigestItem): string {
  if (!x.due) return "no date";
  return x.dueAllDay ? dueDay(x.due) : `${dueDay(x.due)} at ${time(x.due)}`;
}

type Opens = {
  /** Opens the chat of a line, at its message. */
  onOpen: (target: Chat["target"], at: Focus) => void;
  /** Opens the chat with a draft, or with the choice of the way to call. */
  onAnswer: (action: ChatAction.DRAFT | ChatAction.CALL, target: Chat["target"], at: Focus) => void;
};

/** What the assistant wrote about all the chats that it can read. */
function Digest(props: Opens & { period: DigestPeriod; networks: Network[]; topics: Topic[] }) {
  // On a phone, the row is the button.
  const phone = useWindowDimensions().width < 600;
  // Each new message must not start a new question to the model. The page asks
  // when it opens, when the period changes, and when the hidden chats lock.
  const { data, error, reload } = useLive(`digest/${props.period}`, [], (hub) =>
    hub.getDigest({ period: props.period }),
  );
  if (!data)
    return error ? (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        <ErrorText text={error} />
        <Button label="Try again" onPress={() => void reload()} />
      </View>
    ) : (
      <T muted>The assistant reads your chats.</T>
    );
  if (data.noChats)
    return <T muted>The assistant can read no chat. To change this, open Settings, Assistant.</T>;
  const place = (x: DigestItem) =>
    x.target.case === "teamId" ? x.title : props.topics.find((p) => p.id === x.message?.topicId)?.name;
  return (
    <>
      <Section title="What changed">
        <Card padded style={{ gap: 8 }}>
          <T style={{ userSelect: "text" }}>
            {data.changed || periods.find((p) => p.value === props.period)?.nothing}
          </T>
          {data.messageCount > 0 && (
            <Row gap={4}>
              {data.networks.map((n) => (
                <Net key={n} network={n} />
              ))}
              <T size={13} muted style={{ marginLeft: 4 }}>
                From {count(data.messageCount, "message")} in {count(data.chatCount, "chat")}
              </T>
            </Row>
          )}
          {data.partial && (
            <T size={13} muted>
              The assistant read only the last messages of the busy chats.
            </T>
          )}
        </Card>
      </Section>
      <Section title="Waiting for your answer">
        {data.waiting.length === 0 ? (
          <T muted>Nobody waits for your answer.</T>
        ) : (
          <Card>
            {data.waiting.map((x) => {
              const label = x.call ? "Call" : "Draft a reply";
              const act = () =>
                props.onAnswer(x.call ? ChatAction.CALL : ChatAction.DRAFT, x.target as Chat["target"], {
                  // The first message of a thread is in the chat, and its replies are not.
                  messageId: x.message?.threadId || x.message?.id,
                  // The draft leaves on the network of the question, and in its thread.
                  target: x.message && (x.message.teamId || targetOf(props.networks, x.message)),
                  reply: x.message?.threadId ? x.message : undefined,
                  question: x.message?.id,
                });
              const hint = `${label}: ${x.text}`;
              const where = place(x);
              return (
                <ListRow
                  key={`${x.message?.id}/${x.text}`}
                  left={
                    <Avatar
                      name={x.message?.senderName ?? ""}
                      of={{ case: "personId", value: x.senderPersonId }}
                      size={40}
                    />
                  }
                  title={x.text}
                  subtitle={`${dayTime(x.message?.sentAt)}${where ? ` in ${where}` : ""}`}
                  hint={hint}
                  onPress={phone ? act : undefined}
                  right={
                    <Row gap={12} wrap={false}>
                      <Net network={x.message?.network ?? ""} />
                      {!phone && <Button label={label} hint={hint} space="roomy" onPress={act} />}
                    </Row>
                  }
                />
              );
            })}
          </Card>
        )}
      </Section>
      <Section title="You promised">
        {data.promised.length === 0 ? (
          <T muted>No promise of yours is open.</T>
        ) : (
          <Card>
            {data.promised.map((x) => (
              <ListRow
                key={`${x.message?.id}/${x.text}`}
                title={x.text}
                subtitle={`To ${x.target.case === "personId" ? firstName(x.title) : x.title}, ${dueText(x)}`}
                hint={`Open the message: ${x.text}`}
                // A message to a team on many networks has no network.
                right={x.message?.network ? <Net network={x.message.network} /> : undefined}
                onPress={() =>
                  props.onOpen(x.target as Chat["target"], {
                    messageId: x.message?.id,
                    // The chat does not show each reply, but its thread does.
                    threadId: x.message?.threadId || undefined,
                  })
                }
              />
            ))}
          </Card>
        )}
      </Section>
    </>
  );
}

/** A digest of all the chats, and below it a question about one of them. */
export function AnalysisPage(props: Opens & { networks: Network[]; topics: Topic[]; large: boolean }) {
  const { known, inUse } = useModels();
  const [period, setPeriod] = useState<DigestPeriod>(DigestPeriod.UNSPECIFIED);
  const select = (
    <View role="group" aria-label="Period">
      <Segments
        fill={props.large}
        side={props.large ? undefined : 13}
        high="button"
        options={periods}
        value={period}
        onChange={setPeriod}
      />
    </View>
  );
  return (
    <View style={{ flex: 1 }}>
      <Header
        large={props.large}
        title="Analysis"
        subtitle={
          props.large
            ? "Read by the assistant. Nothing is sent."
            : "The assistant reads your chats and writes this. It sends nothing."
        }
      >
        {!props.large && select}
      </Header>
      <Page max={820}>
        <Column gap={props.large ? 18 : undefined}>
          {props.large && select}
          {inUse ? <Digest {...props} period={period} /> : known && <NoModel />}
          {inUse && <OneChat networks={props.networks} />}
        </Column>
      </Page>
    </View>
  );
}

/** The question of the sheet, for any chat. */
function OneChat(props: { networks: Network[] }) {
  const { data } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
  const [key, setKey] = useState<string>();
  const [only, setOnly] = useState<string[]>([]);
  const chats = (data?.chats ?? []).filter((c) => c.lastAt);
  const chat = chats.find((c) => chatKey(c) === key);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  return (
    <>
      <Section title="Ask about one chat">
        <Row>
          <Select
            label="Chat"
            value={key}
            onChange={(k) => {
              setKey(k);
              setOnly([]);
            }}
            options={[
              ...(chat ? [] : [{ label: "Select a chat", value: undefined }]),
              ...chats.map((c) => ({ label: c.title, value: chatKey(c) as string | undefined })),
            ]}
          />
          {chat?.target.case === "personId" &&
            chat.networks.length > 1 &&
            chat.networks.map((n) => (
              <Chip
                key={n}
                label={label(n)}
                hint={`Read only ${label(n)}`}
                network={n}
                selected={only.includes(n)}
                onPress={() => setOnly(only.includes(n) ? only.filter((x) => x !== n) : [...only, n])}
              />
            ))}
        </Row>
      </Section>
      {chat && (
        // A new chat or a new filter must not show the old answer.
        <View key={`${key}/${only.join()}`} style={{ gap: 14 }}>
          <Question
            scope={only.map(label).join(", ")}
            ask={(question) =>
              api.analyzeChat({
                target: chat.target as { case: "personId"; value: string },
                networks: only,
                question,
              })
            }
          />
        </View>
      )}
    </>
  );
}
