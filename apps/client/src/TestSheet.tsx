import type { MessageInitShape } from "@bufbuild/protobuf";
import { useEffect, useState } from "react";
import { api, useAction } from "./api";
import type { Message, WorkflowRun, WorkflowSchema } from "./gen/tutti/v1/tutti_pb";
import { Beside, BubbleText, Button, Card, ErrorText, ListRow, Net, Row, Sheet, T } from "./kit";
import { RunSource, RunSteps } from "./Runs";
import { placeName } from "./targets";
import { whenShort } from "./time";

/** Does the steps of a workflow for an old message, and shows what comes out. It sends nothing. */
export function TestSheet(props: { workflow: MessageInitShape<typeof WorkflowSchema>; onClose: () => void }) {
  const [workflow] = useState(props.workflow);
  const [messages, setMessages] = useState<Message[]>();
  const [result, setResult] = useState<WorkflowRun>();
  const { run, error, busy } = useAction();
  useEffect(() => {
    void run(async () => setMessages((await api.listTestMessages({ workflow })).messages));
  }, [run, workflow]);
  const test = (messageId: string) =>
    void run(async () => setResult((await api.testWorkflow({ workflow, messageId })).run));
  return (
    <Sheet title="Test with an old message" onClose={props.onClose}>
      <T size={14} muted>
        The test does the steps for one message. It sends nothing.
      </T>
      <ErrorText text={error} />
      {busy && <T muted>Please wait</T>}
      {messages?.length === 0 && <T>No old message can start this workflow.</T>}
      {!busy && result && <Result run={result} />}
      {!busy && result && (
        <Row>
          <Button label="Select a different message" onPress={() => setResult(undefined)} />
        </Row>
      )}
      {!busy && !result && messages && messages.length > 0 && (
        <Card>
          {messages.map((m) => (
            <ListRow
              key={m.id}
              left={<Net network={m.network} />}
              title={m.senderName}
              subtitle={m.body || "File"}
              hint={`Test with: ${m.body || "File"}`}
              right={
                <T size={13} muted>
                  {whenShort(m.sentAt)}
                </T>
              }
              onPress={() => test(m.id)}
            />
          ))}
        </Card>
      )}
    </Sheet>
  );
}

function Result({ run: r }: { run: WorkflowRun }) {
  const to = placeName(r.to);
  return (
    <>
      <RunSource run={r} />
      <RunSteps run={r} />
      {r.body !== "" && (
        <Beside right icon={<Net network={r.network} />} below={to ? `Not sent to ${to}` : "Not sent"}>
          <BubbleText kind="waits">{r.body}</BubbleText>
        </Beside>
      )}
    </>
  );
}
