import { type ReactNode, useEffect, useState } from "react";
import { Linking, View } from "react-native";
import { useActions } from "./actions";
import { api, useAction, useLive } from "./api";
import { startCall } from "./CallSheet";
import { FileLine } from "./files";
import {
  type CallOption,
  ChangeKind,
  type ListWorkflowsResponse,
  type Network,
  RunStatus,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { Beside, BubbleField, BubbleText, Button, ErrorText, MediaCard, Net, Row, T } from "./kit";
import { useKept } from "./prefs";
import { inWords, placeName } from "./targets";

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

/** The number of failed runs that this device did not show. `looks` is true while it shows the workflows. */
export function useNewFailures(data: ListWorkflowsResponse | undefined, looks: boolean): number {
  const [seen, setSeen] = useKept<string[]>("workflows-seen", []);
  const failed = (data?.workflows ?? [])
    .flatMap((w) => w.recentRuns)
    .filter((r) => r.status === RunStatus.FAILED)
    .map((r) => r.id);
  useEffect(() => {
    // A run that the user tries again leaves the list, so its next failure is new.
    if (looks && data && failed.join() !== seen.join()) setSeen(failed);
  }, [looks, data, failed, seen, setSeen]);
  return failed.filter((id) => !seen.includes(id)).length;
}

/** Shows a message of the LLM. You can change it before it leaves. */
export function Approval(props: { waits: Waits; networks: Network[] }) {
  return props.waits.run.call ? <CallApproval {...props} /> : <MessageApproval {...props} />;
}

/** What waits: its title, its content, and the buttons. */
function WaitingCard(props: {
  waits: Waits;
  title: string;
  error: string;
  content: ReactNode;
  children: ReactNode;
}) {
  const { waits } = props;
  return (
    <View
      role="region"
      aria-label={`${waits.name} waits`}
      style={{ paddingHorizontal: 16, paddingVertical: 14, gap: 10 }}
    >
      <View>
        <T bold>
          {waits.name} wants to {props.title} {waits.to ?? "a chat"}
        </T>
        {/* The hub tells why it asks, for example because of a price. */}
        {waits.run.error !== "" && (
          <T size={13} muted>
            {waits.run.error}
          </T>
        )}
      </View>
      {props.content}
      <Row end>{props.children}</Row>
      <ErrorText text={props.error} />
    </View>
  );
}

/** A call starts only with this button. After it, the workflow continues. */
function CallApproval({ waits }: { waits: Waits }) {
  const { run: r } = waits;
  const { run, error, busy } = useAction();
  const call = r.call as CallOption;
  const start = async () => {
    if (call.inApp) await startCall(r.target.value ?? "", call);
    else await Linking.openURL(call.handoffUrl);
    await api.approveRun({ runId: r.id, body: r.body });
  };
  const canCall = !busy && (call.inApp || call.handoffUrl !== "");
  useActions([{ id: "approve", alone: true, run: () => canCall && void run(start) }]);
  return (
    <WaitingCard waits={waits} title="call" error={error} content={<T>{r.body}</T>}>
      <Button
        space="roomy"
        kind="quiet"
        label="Do not call"
        disabled={busy}
        onPress={() => void run(() => api.dismissRun({ runId: r.id }))}
      />
      <Button
        space="roomy"
        kind="solid"
        network={call.label === "Phone" ? "phone" : call.network}
        next
        label={`Call by ${inWords(call.label || "Phone")}`}
        disabled={!canCall}
        onPress={() => void run(start)}
      />
    </WaitingCard>
  );
}

function MessageApproval(props: { waits: Waits; networks: Network[] }) {
  const { run: r, to = "a chat", network, team } = props.waits;
  const [edited, setEdited] = useState<string>();
  const { run, error, busy } = useAction();
  const by = props.networks.find((n) => n.id === network)?.label ?? network;
  const body = edited ?? r.body;
  // A file needs no text. A text that the user removed comes back, so it cannot leave as empty.
  const canSend = !busy && (body.trim() !== "" || (r.file !== undefined && edited === undefined));
  const send = () => void run(() => api.approveRun({ runId: r.id, body }));
  const cancel = () => setEdited(undefined);
  // A card that cannot send still counts, or the keys send the message of a different card.
  useActions([{ id: "approve", alone: true, run: () => canSend && send() }]);
  const content = (
    <Beside right icon={<Net network={network} />} below={`To ${placeName(r.to) || to}, waiting for you`}>
      {r.file && (
        <MediaCard size="fit">
          <FileLine file={r.file} />
        </MediaCard>
      )}
      {edited !== undefined ? (
        <BubbleField
          autoFocus
          label="Proposed message"
          value={body}
          onChangeText={setEdited}
          onEscape={cancel}
        />
      ) : (
        body !== "" && <BubbleText kind="waits">{body}</BubbleText>
      )}
    </Beside>
  );
  return (
    <WaitingCard waits={props.waits} title={r.source ? "answer" : "write to"} error={error} content={content}>
      <Button
        space="roomy"
        kind="quiet"
        label="Do not send"
        disabled={busy}
        onPress={() => void run(() => api.dismissRun({ runId: r.id }))}
      />
      {edited === undefined && !r.file?.voice && (
        <Button space="roomy" label="Edit" disabled={busy} onPress={() => setEdited(body)} />
      )}
      {edited !== undefined && <Button label="Cancel" disabled={busy} onPress={cancel} />}
      <Button
        space="roomy"
        kind="solid"
        network={network}
        next
        label={team ? "Send to the team" : `Send by ${inWords(by)}`}
        disabled={!canSend}
        onPress={send}
      />
    </WaitingCard>
  );
}
