import { useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";
import { Approval } from "./Approval";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Network, RunStatus, StepStatus, type WorkflowRun } from "./gen/tutti/v1/tutti_pb";
import { Check, Clock, Close, Stop } from "./icons";
import { Beside, useBubble } from "./kit";
import { useTheme } from "./theme";
import { when, whenShort } from "./time";
import { Button, Card, ErrorText, Header, IconButton, Net, type Press, T } from "./ui";

const runText: Record<number, string> = {
  [RunStatus.WAITING]: "Waits for you",
  [RunStatus.SENT]: "Sent",
  [RunStatus.DISMISSED]: "Not sent, because you refused it",
  [RunStatus.SKIPPED]: "Nothing to say",
  [RunStatus.FAILED]: "Failed",
  [RunStatus.TOLD]: "Done, wrote to you",
  [RunStatus.DRAFTED]: "Done, wrote 1 draft",
  [RunStatus.PAUSED]: "Waits for an answer",
  [RunStatus.RUNNING]: "Runs now",
  [RunStatus.STOPPED]: "Stopped",
};

/** For example "Done, sent 1 by SMS". A run can end without a last message after it sent others. */
export function runLine(r: WorkflowRun, networks: Network[]): string {
  // A run of an older version did not count its messages.
  const ended = [RunStatus.SENT, RunStatus.SKIPPED, RunStatus.DISMISSED].includes(r.status);
  if (!ended || r.sent === 0) return runText[r.status] ?? "";
  const by = networks.find((n) => n.id === r.network)?.label;
  const sent = `sent ${r.sent} ${by ? `by ${by}` : "to the team"}`;
  return r.status === RunStatus.DISMISSED ? `You refused the last message, ${sent}` : `Done, ${sent}`;
}

/** The status in the list, with its reason. */
function shortLine(r: WorkflowRun, networks: Network[]): string {
  const why = r.status === RunStatus.FAILED || r.status === RunStatus.STOPPED;
  return why && r.error ? `${runText[r.status]}: ${r.error}` : runLine(r, networks);
}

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
  const phone = useWindowDimensions().width < 600;
  const runs = data?.runs ?? [];
  const now = runs.find((r) => r.id === selected) ?? (wide ? runs[0] : undefined);
  const list = (
    <ScrollView
      style={
        wide
          ? {
              flexGrow: 0,
              // Between a phone and a large screen, the run needs the space more than the list.
              width: width >= 1000 ? 380 : 280,
              borderRightWidth: 1,
              borderColor: t.line,
              backgroundColor: t.panel,
            }
          : { flex: 1 }
      }
      contentContainerStyle={{ paddingHorizontal: 10, paddingVertical: 14 }}
    >
      <View role="list" aria-label="Runs" style={{ gap: 2 }}>
        {runs.map((r) => (
          <View key={r.id} role="listitem">
            <Pressable
              role="button"
              aria-label={`${r.workflowName}, ${runLine(r, props.networks)}`}
              aria-current={now?.id === r.id ? "true" : undefined}
              onPress={() => setSelected(r.id)}
              style={({ pressed, hovered }: Press) => ({
                minHeight: 60,
                flexDirection: "row",
                alignItems: "center",
                gap: 12,
                paddingHorizontal: 12,
                paddingVertical: 8,
                borderRadius: 14,
                backgroundColor: pressed
                  ? t.pressed
                  : now?.id === r.id
                    ? t.selected
                    : hovered
                      ? t.hover
                      : "transparent",
              })}
            >
              <View style={{ flex: 1, minWidth: 0 }}>
                <T weight="medium" lines={1}>
                  {r.workflowName}
                </T>
                <T
                  size={14}
                  muted={r.status !== RunStatus.FAILED}
                  danger={r.status === RunStatus.FAILED}
                  lines={1}
                >
                  {shortLine(r, props.networks)}
                </T>
              </View>
              <T size={13} muted>
                {whenShort(r.createdAt)}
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
  const stop = () => void run(() => api.stopWorkflows({}));
  // Without the list beside it, the top of the page tells which run this is.
  const alone = !wide && now;
  const back = !wide && now ? () => setSelected(undefined) : props.onBack;
  return (
    <View style={{ flex: 1 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      <Header
        title={alone ? now.workflowName : "Run log"}
        subtitle={
          alone
            ? runLine(now, props.networks)
            : phone
              ? "Each step, and each message"
              : "Each step, and each message that the LLM wrote"
        }
        onBack={back}
      >
        {phone ? (
          <IconButton label="Stop all workflows" icon={Stop} disabled={busy} onPress={stop} />
        ) : (
          <Button kind="light" icon={Stop} label="Stop all workflows" disabled={busy} onPress={stop} />
        )}
      </Header>
      <ErrorText text={error || stopError} />
      <View style={{ flex: 1, flexDirection: "row" }}>
        {(wide || !now) && list}
        {now && (
          <ScrollView
            style={{ flex: 1 }}
            contentContainerStyle={{ padding: phone ? 16 : 28, alignItems: "center" }}
          >
            <Run key={now.id} run={now} networks={props.networks} titled={Boolean(alone)} />
          </ScrollView>
        )}
      </View>
    </View>
  );
}

/** titled: the state of the run is in the header. */
function Run(props: { run: WorkflowRun; networks: Network[]; titled: boolean }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const bubble = useBubble("theirs");
  const { run: r, networks } = props;
  const waits = r.status === RunStatus.WAITING;
  const by = networks.find((n) => n.id === r.network)?.label;
  const stepTells = r.steps.some((s) => s.detail === r.error);
  return (
    <View
      role="region"
      aria-label={`Run of ${r.workflowName}`}
      style={{ width: "100%", maxWidth: 620, gap: phone ? 14 : 20 }}
    >
      {r.source !== "" && (
        <Beside icon={<Net network={r.network} />} below={`From ${r.targetName || "a chat"}`}>
          <View style={{ ...bubble, maxWidth: "100%" }}>
            <T color={t.onTheirs}>{r.source}</T>
          </View>
        </Beside>
      )}
      {/* The card of a run that waits has the same facts. */}
      {!waits && (
        <View>
          {!props.titled && <T bold>{runLine(r, networks)}</T>}
          <T size={13} muted>
            {[
              r.status === RunStatus.TOLD ? "" : `To ${r.targetName || "a chat"}`,
              by && `by ${by}`,
              when(r.createdAt),
            ]
              .filter(Boolean)
              .join(", ")}
          </T>
        </View>
      )}
      <ErrorText text={r.status === RunStatus.FAILED && !stepTells ? r.error : ""} />
      {r.status === RunStatus.STOPPED && r.error !== "" && !stepTells && <T>{r.error}</T>}
      {r.steps.length > 0 && (
        <Card padded style={{ paddingVertical: 18, gap: 16 }}>
          {r.steps.map((s, i) => {
            const detail = s.detail || (s.status === StepStatus.WAITING ? `Since ${when(r.createdAt)}` : "");
            return (
              <View key={i} style={{ flexDirection: "row", gap: 12 }}>
                <Mark status={s.status} />
                <View style={{ flex: 1, minWidth: 0 }}>
                  <T weight="medium">{s.title}</T>
                  {detail !== "" && (
                    <T size={14} muted lines={6}>
                      {detail}
                    </T>
                  )}
                </View>
              </View>
            );
          })}
        </Card>
      )}
      {waits ? (
        <Card>
          <Approval
            noSource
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
        width: 24,
        height: 24,
        borderRadius: 12,
        alignItems: "center",
        justifyContent: "center",
        borderWidth: waits ? 2 : 0,
        borderColor: t.ink,
        backgroundColor: done ? t.ink : failed ? t.dangerFill : waits ? t.surface : t.tile,
      }}
    >
      <Icon size={14} color={done ? t.onInk : failed ? "#FFFFFF" : t.ink} />
    </View>
  );
}
