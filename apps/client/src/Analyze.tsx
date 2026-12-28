import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { type AnalyzeChatResponse, ChangeKind, type Network } from "./gen/tutti/v1/tutti_pb";
import { chatKey } from "./prefs";
import {
  Button,
  Card,
  Chip,
  Column,
  ErrorText,
  Field,
  Header,
  Page,
  Row,
  Section,
  Select,
  Sheet,
  T,
} from "./ui";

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

function Question(props: Ask) {
  const [endpoint, setEndpoint] = useState<string>();
  const [question, setQuestion] = useState("");
  const [result, setResult] = useState<AnalyzeChatResponse>();
  const { run, error, busy } = useAction();
  useEffect(() => void run(async () => setEndpoint((await api.getLlmSettings({})).baseUrl)), [run]);
  if (endpoint === "") {
    return <T muted>To use this, enter an LLM endpoint in Settings, Assistant.</T>;
  }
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
        disabled={busy || !endpoint}
        onPress={() => void run(async () => setResult(await props.ask(question)))}
      />
      <T size={13} muted>
        Tutti sends the messages of {props.scope || "the complete chat"} (200 at most) to {endpoint}. It sends
        nothing to the person.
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

/** The same question for any chat. */
export function AnalysisPage(props: { networks: Network[]; large: boolean }) {
  const { data } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () => api.listChats({}));
  const [key, setKey] = useState<string>();
  const [only, setOnly] = useState<string[]>([]);
  const chats = (data?.chats ?? []).filter((c) => c.lastAt);
  const chat = chats.find((c) => chatKey(c) === key);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  return (
    <View style={{ flex: 1 }}>
      <Header
        large={props.large}
        title="Analysis"
        subtitle="Your LLM reads one chat and answers. It sends no message."
      />
      <Page max={640}>
        <Column>
          <Section title="Chat">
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
        </Column>
      </Page>
    </View>
  );
}
