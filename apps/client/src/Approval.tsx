import { type ReactNode, useState } from "react";
import { TextInput, View, type ViewStyle } from "react-native";
import { api, useAction, useLive } from "./api";
import { fontStyle } from "./fonts";
import {
  ChangeKind,
  type ListWorkflowsResponse,
  type Network,
  RunStatus,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { QuoteBox } from "./Messages";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";
import { Button, ErrorText, Net, Row, T } from "./ui";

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

/** The shape of a bubble of a chat, for a text that is not a message of a chat. */
export function useBubble(kind: "mine" | "theirs" | "waits"): ViewStyle {
  const t = useTheme();
  const { compact } = usePrefs();
  return {
    paddingHorizontal: 14,
    paddingVertical: compact ? 5 : 10,
    borderRadius: t.radius,
    borderWidth: 1.5,
    borderColor: kind === "waits" ? t.strong : "transparent",
    backgroundColor: kind === "waits" ? t.surface : kind === "mine" ? t.mine : t.theirs,
  };
}

/** Puts an icon beside a bubble, and a line below it, as in a chat. */
export function Beside(props: { icon: ReactNode; right?: boolean; below?: string; children: ReactNode }) {
  const { lineWidth } = usePrefs();
  const { right } = props;
  return (
    <View
      style={{
        alignSelf: right ? "flex-end" : "flex-start",
        maxWidth: "94%",
        flexDirection: right ? "row-reverse" : "row",
        gap: 8,
      }}
    >
      <View style={{ paddingTop: 12 }}>{props.icon}</View>
      <View
        style={{
          flexShrink: 1,
          minWidth: 0,
          maxWidth: lineWidth,
          gap: 5,
          alignItems: right ? "flex-end" : "flex-start",
        }}
      >
        {props.children}
        {props.below ? (
          <T size={13} muted style={{ paddingHorizontal: 4 }}>
            {props.below}
          </T>
        ) : null}
      </View>
    </View>
  );
}

/** Shows a message of the LLM. You can change it before it leaves. */
export function Approval(props: {
  waits: Waits;
  networks: Network[];
  /** The message that it answers is above the card. */
  noSource?: boolean;
}) {
  const t = useTheme();
  const { run: r, name, to, network, team } = props.waits;
  const [body, setBody] = useState(r.body);
  const [focus, setFocus] = useState(false);
  const { run, error, busy } = useAction();
  const by = props.networks.find((n) => n.id === network)?.label ?? network;
  const bubble = useBubble("waits");
  return (
    <View
      role="region"
      aria-label={`${name} waits`}
      style={{ paddingHorizontal: 16, paddingVertical: 14, gap: 10 }}
    >
      <View>
        <T bold>
          {name} wants to write to {to ?? "a chat"}
        </T>
        {/* The hub tells why it asks, for example because of a price. */}
        {r.error !== "" && (
          <T size={13} muted>
            {r.error}
          </T>
        )}
      </View>
      {r.source !== "" && !props.noSource && <QuoteBox name={to ?? "The message"} body={r.source} />}
      <Beside right icon={<Net network={network} />} below={`To ${to ?? "a chat"}, waiting for you`}>
        <View
          style={{
            ...bubble,
            maxWidth: "100%",
            ...(focus && { borderColor: t.ink, boxShadow: `inset 0 0 0 0.5px ${t.ink}` }),
          }}
        >
          {/* The same text gives the field its size, also in a browser without "field-sizing". */}
          <View aria-hidden style={{ minWidth: 80, opacity: 0 }}>
            <T>{`${body}\u200B`}</T>
          </View>
          <TextInput
            aria-label="Proposed message"
            multiline
            value={body}
            onChangeText={setBody}
            onFocus={() => setFocus(true)}
            onBlur={() => setFocus(false)}
            style={{
              position: "absolute",
              inset: 0,
              width: "100%",
              height: "100%",
              paddingHorizontal: bubble.paddingHorizontal,
              paddingVertical: bubble.paddingVertical,
              color: t.ink,
              ...fontStyle(t.font),
              fontSize: 15 * t.scale,
              lineHeight: Math.round(15 * t.scale * 1.45),
            }}
          />
        </View>
      </Beside>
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
