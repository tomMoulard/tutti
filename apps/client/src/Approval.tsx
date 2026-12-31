import { useState } from "react";
import { View } from "react-native";
import { useActions } from "./actions";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type ListWorkflowsResponse,
  type Network,
  RunStatus,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { Beside, BubbleField, BubbleText, Button, ErrorText, Net, QuoteBox, Row, T } from "./kit";
import { placeName } from "./targets";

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
        // Each person can start a workflow, so the run has the name of the person.
        .map((run) => ({
          run,
          name: w.name,
          to: run.targetName,
          network: run.network,
          team: run.target.case === "teamId",
        })),
    ),
  ];
}

/** Shows a message of the LLM. You can change it before it leaves. */
export function Approval(props: {
  waits: Waits;
  networks: Network[];
  /** The message that it answers is above the card. */
  noSource?: boolean;
}) {
  const { run: r, name, to = "a chat", network, team } = props.waits;
  const [edited, setEdited] = useState<string>();
  const { run, error, busy } = useAction();
  const by = props.networks.find((n) => n.id === network)?.label ?? network;
  const body = edited ?? r.body;
  const canSend = !busy && body.trim() !== "";
  const send = () => void run(() => api.approveRun({ runId: r.id, body }));
  // A card that cannot send still counts, or the keys send the message of a different card.
  useActions([{ id: "approve", alone: true, run: () => canSend && send() }]);
  return (
    <View
      role="region"
      aria-label={`${name} waits`}
      style={{ paddingHorizontal: 16, paddingVertical: 14, gap: 10 }}
    >
      <View>
        <T bold>
          {name} wants to {r.source ? "answer" : "write to"} {to}
        </T>
        {/* The hub tells why it asks, for example because of a price. */}
        {r.error !== "" && (
          <T size={13} muted>
            {r.error}
          </T>
        )}
      </View>
      {r.source !== "" && !props.noSource && <QuoteBox name={to} body={r.source} />}
      <Beside right icon={<Net network={network} />} below={`To ${placeName(r.to) || to}, waiting for you`}>
        {edited === undefined ? (
          <BubbleText kind="waits">{body}</BubbleText>
        ) : (
          <BubbleField autoFocus label="Proposed message" value={body} onChangeText={setEdited} />
        )}
      </Beside>
      <Row end>
        <Button
          kind="quiet"
          label="Do not send"
          disabled={busy}
          onPress={() => void run(() => api.dismissRun({ runId: r.id }))}
        />
        {edited === undefined && <Button label="Edit" disabled={busy} onPress={() => setEdited(body)} />}
        <Button
          kind="solid"
          network={network}
          next
          label={team ? "Send to the team" : `Send by ${by}`}
          disabled={!canSend}
          onPress={send}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
