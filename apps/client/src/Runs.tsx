import { useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { Approval } from "./Approval";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Network, RunStatus, StepStatus, type WorkflowRun } from "./gen/tutti/v1/tutti_pb";
import { Check, Clock, Close, Stop } from "./icons";
import { QuoteBox } from "./Messages";
import { useTheme } from "./theme";
import { when, whenShort } from "./time";
import { Button, Card, ErrorText, Header, type Press, T } from "./ui";

export const runText: Record<number, string> = {
  [RunStatus.WAITING]: "Waits for you",
  [RunStatus.SENT]: "Sent",
  [RunStatus.DISMISSED]: "Not sent, because you refused it",
  [RunStatus.SKIPPED]: "Nothing to say",
  [RunStatus.FAILED]: "Failed",
};

/** Each run of each workflow, with its steps. */
export function RunsPage(props: { networks: Network[]; onBack: () => void }) {
  const t = useTheme();
  const { data, error } = useLive("runs", [ChangeKind.WORKFLOW, ChangeKind.DIRECTORY], (hub) =>
    hub.listRuns({}),
  );
  const { run, error: stopError, busy } = useAction();
  const [selected, setSelected] = useState<string>();
  const [width, setWidth] = useState(0);
  const wide = width >= 700;
  const runs = data?.runs ?? [];
  const now = runs.find((r) => r.id === selected) ?? (wide ? runs[0] : undefined);
  const list = (
    <ScrollView
      style={
        wide
          ? { flexGrow: 0, width: 280, borderRightWidth: 1, borderColor: t.line, backgroundColor: t.panel }
          : { flex: 1 }
      }
      contentContainerStyle={{ padding: 8, gap: 2 }}
    >
      <View role="list" aria-label="Runs">
        {runs.map((r) => (
          <View key={r.id} role="listitem">
            <Pressable
              role="button"
              aria-label={`${r.workflowName}, ${runText[r.status]}`}
              aria-current={now?.id === r.id ? "true" : undefined}
              onPress={() => setSelected(r.id)}
              style={({ pressed, hovered }: Press) => ({
                minHeight: 56,
                justifyContent: "center",
                paddingHorizontal: 12,
                paddingVertical: 6,
                borderRadius: 12,
                backgroundColor: pressed
                  ? t.pressed
                  : now?.id === r.id
                    ? t.selected
                    : hovered
                      ? t.hover
                      : "transparent",
              })}
            >
              <View style={{ flexDirection: "row", gap: 8 }}>
                <T size={14} weight="medium" lines={1} style={{ flex: 1 }}>
                  {r.workflowName}
                </T>
                <T size={13} muted>
                  {whenShort(r.createdAt)}
                </T>
              </View>
              <T
                size={13}
                muted={r.status !== RunStatus.FAILED}
                danger={r.status === RunStatus.FAILED}
                lines={1}
              >
                {r.status === RunStatus.FAILED && r.error ? `Failed: ${r.error}` : runText[r.status]}
              </T>
            </Pressable>
          </View>
        ))}
      </View>
      {data && runs.length === 0 && (
        <T muted style={{ padding: 12 }}>
          No workflow ran until now.
        </T>
      )}
    </ScrollView>
  );
  const back = !wide && now ? () => setSelected(undefined) : props.onBack;
  return (
    <View style={{ flex: 1 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      <Header title="Run log" subtitle="Each step, and each message that the LLM wrote" onBack={back}>
        <Button
          icon={Stop}
          label="Stop all workflows"
          disabled={busy}
          onPress={() => void run(() => api.stopWorkflows({}))}
        />
      </Header>
      <ErrorText text={error || stopError} />
      <View style={{ flex: 1, flexDirection: "row" }}>
        {(wide || !now) && list}
        {now && (
          <ScrollView style={{ flex: 1 }} contentContainerStyle={{ padding: 20, alignItems: "center" }}>
            <Run key={now.id} run={now} networks={props.networks} />
          </ScrollView>
        )}
      </View>
    </View>
  );
}

function Run(props: { run: WorkflowRun; networks: Network[] }) {
  const t = useTheme();
  const { run: r, networks } = props;
  const waits = r.status === RunStatus.WAITING;
  const by = networks.find((n) => n.id === r.network)?.label;
  return (
    <View
      role="region"
      aria-label={`Run of ${r.workflowName}`}
      style={{ width: "100%", maxWidth: 620, gap: 16 }}
    >
      <View>
        <T bold>{runText[r.status]}</T>
        <T size={13} muted>
          {[`To ${r.targetName || "a chat"}`, by && `by ${by}`, when(r.createdAt)].filter(Boolean).join(", ")}
        </T>
      </View>
      <ErrorText text={r.status === RunStatus.FAILED ? r.error : ""} />
      {r.source !== "" && !waits && <QuoteBox name={r.targetName} body={r.source} color={t.ink} />}
      {r.steps.length > 0 && (
        <Card padded>
          {r.steps.map((s, i) => (
            <View key={i} style={{ flexDirection: "row", gap: 12 }}>
              <Mark status={s.status} />
              <View style={{ flex: 1, minWidth: 0 }}>
                <T size={14} weight="medium">
                  {s.title}
                </T>
                {s.detail !== "" && (
                  <T size={13} muted lines={6}>
                    {s.detail}
                  </T>
                )}
              </View>
            </View>
          ))}
        </Card>
      )}
      {waits ? (
        <Card>
          <Approval
            networks={networks}
            waits={{
              run: r,
              name: r.workflowName,
              to: r.targetName,
              network: r.network,
              team: r.target.case === "teamId",
            }}
          />
        </Card>
      ) : (
        r.body !== "" && (
          <Card padded>
            <T size={13} muted>
              The message
            </T>
            <T>{r.body}</T>
          </Card>
        )
      )}
    </View>
  );
}

function Mark(props: { status: StepStatus }) {
  const t = useTheme();
  const done = props.status === StepStatus.DONE;
  const failed = props.status === StepStatus.FAILED;
  const waits = props.status === StepStatus.WAITING;
  const Icon = done ? Check : waits ? Clock : failed ? Close : Stop;
  return (
    <View
      style={{
        width: 22,
        height: 22,
        borderRadius: 11,
        alignItems: "center",
        justifyContent: "center",
        borderWidth: waits ? 1.5 : 0,
        borderColor: t.ink,
        backgroundColor: done ? t.ink : waits ? t.surface : t.tile,
      }}
    >
      <Icon size={14} color={done ? t.onInk : failed ? t.danger : t.ink} />
    </View>
  );
}
