import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type ListWorkflowsResponse,
  type Network,
  RunStatus,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { QuoteBox } from "./Messages";
import { when } from "./time";
import { Button, ErrorText, Field, Row, T } from "./ui";

export const useWorkflows = () =>
  useLive("workflows", [ChangeKind.WORKFLOW, ChangeKind.DIRECTORY], (hub) => hub.listWorkflows({}));

/** A message of the LLM, with all that a card needs. */
export type Waits = { run: WorkflowRun; name: string; to?: string; network: string; team: boolean };

/** The messages that leave only after your answer, from all the workflows and the assistant. */
export function waitingRuns(data: ListWorkflowsResponse | undefined): Waits[] {
  return [
    ...(data?.waiting ?? []).map((run) => ({
      run,
      name: "Assistant",
      to: run.targetName,
      network: run.network,
      team: run.target.case === "teamId",
    })),
    ...(data?.workflows ?? []).flatMap((w) =>
      w.recentRuns
        .filter((r) => r.status === RunStatus.WAITING)
        .map((run) => ({ run, name: w.name, network: w.network, team: w.target.case === "teamId" })),
    ),
  ];
}

/** Shows a message of the LLM. You can change it before it leaves. */
export function Approval(props: { waits: Waits; networks: Network[] }) {
  const { run: r, name, to, network, team } = props.waits;
  const [body, setBody] = useState(r.body);
  const { run, error, busy } = useAction();
  const by = props.networks.find((n) => n.id === network)?.label ?? network;
  return (
    <View role="region" aria-label={`${name} waits`} style={{ padding: 16, gap: 12 }}>
      <View>
        <T bold>
          {name} wants to write to {to ?? "a chat"}
        </T>
        <T size={13} muted>
          {when(r.createdAt)}
          {/* The hub tells why it asks, for example because of a price. */}
          {r.error && `. ${r.error}`}
        </T>
      </View>
      {r.source !== "" && <QuoteBox name={to ?? "The message"} body={r.source} />}
      <Field label="Proposed message" hideLabel multiline value={body} onChangeText={setBody} />
      <Row end>
        <Button
          kind="quiet"
          label="Do not send"
          disabled={busy}
          onPress={() => void run(() => api.dismissRun({ runId: r.id }))}
        />
        <Button
          kind="solid"
          network={network}
          next
          label={team ? "Send to the team" : `Send by ${by}`}
          disabled={busy || !body.trim()}
          onPress={() => void run(() => api.approveRun({ runId: r.id, body }))}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
