import { useEffect, useState } from "react";
import { api, useAction } from "./api";
import type { AnalyzeChatResponse } from "./gen/tutti/v1/tutti_pb";
import { Analyze as Sparkles } from "./icons";
import { Button, Card, ErrorText, Field, Sheet, T } from "./ui";

export function AnalyzeSheet(props: {
  /** The active filters, or an empty text for the complete chat. */
  scope: string;
  ask: (question: string) => Promise<AnalyzeChatResponse>;
  onClose: () => void;
}) {
  const [endpoint, setEndpoint] = useState<string>();
  const [question, setQuestion] = useState("");
  const [result, setResult] = useState<AnalyzeChatResponse>();
  const { run, error, busy } = useAction();
  useEffect(() => void run(async () => setEndpoint((await api.getLlmSettings({})).baseUrl)), [run]);
  return (
    <Sheet title="Analyze with AI" onClose={props.onClose}>
      {endpoint === "" ? (
        <T>Enter an LLM endpoint in the settings first.</T>
      ) : (
        <Card padded>
          <T size={14} muted>
            Tutti sends the messages of {props.scope || "the complete chat"} (200 at most) to {endpoint}.
          </T>
          <Field
            label="Question"
            multiline
            value={question}
            onChangeText={setQuestion}
            placeholder="Summary, decisions, and what I must do"
          />
          <Button
            kind="solid"
            icon={Sparkles}
            label={busy ? "Please wait" : "Analyze"}
            disabled={busy || !endpoint}
            onPress={() => void run(async () => setResult(await props.ask(question)))}
          />
        </Card>
      )}
      {result && (
        <Card padded>
          <T>{result.answer}</T>
          <T size={13} muted>
            Based on {result.messageCount} messages.
          </T>
        </Card>
      )}
      <ErrorText text={error} />
    </Sheet>
  );
}
