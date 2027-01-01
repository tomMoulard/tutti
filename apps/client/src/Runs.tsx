import { useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { Approval } from "./Approval";
import { api, useAction, useLive } from "./api";
import { FileLine } from "./files";
import {
  ChangeKind,
  type Network,
  RunStatus,
  type RunStep,
  StepStatus,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Clock, Close, type Icon, Redo, Stop } from "./icons";
import {
  Beside,
  BubbleText,
  Button,
  Card,
  ErrorText,
  Header,
  IconButton,
  Net,
  Row,
  Section,
  T,
  Tap,
} from "./kit";
import { placeName } from "./targets";
import { sizes, useTheme } from "./theme";
import { when, whenShort, withYourClock } from "./time";
import { useWholeWindow } from "./whole";

const runText: Record<number, string> = {
  [RunStatus.WAITING]: "Waits for you",
  [RunStatus.SENT]: "Sent",
  [RunStatus.DISMISSED]: "You did not send it",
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
  if (!ended || r.sent === 0)
    return r.call && r.status === RunStatus.DISMISSED ? "You did not call" : (runText[r.status] ?? "");
  const by = networks.find((n) => n.id === r.network)?.label;
  const sent = `sent ${r.sent} ${by ? `by ${by}` : "to the team"}`;
  return r.status === RunStatus.DISMISSED ? `You refused the last message, ${sent}` : `Done, ${sent}`;
}

/** The state in a list, with its reason: "Failed. No signal. Tried 3 times", or "You stopped it". */
export function shortLine(r: WorkflowRun, networks: Network[]): string {
  if (r.status === RunStatus.STOPPED && r.error) return r.error;
  const line = runLine(r, networks);
  return r.status === RunStatus.FAILED && r.error ? `${line}. ${r.error}` : line;
}

/** A run that still has steps to do. */
const canStop = (r: WorkflowRun) =>
  [RunStatus.RUNNING, RunStatus.PAUSED, RunStatus.WAITING].includes(r.status);

/** The runs, the newest one first. */
function RunList(props: {
  runs: WorkflowRun[];
  now?: WorkflowRun;
  networks: Network[];
  onSelect: (id: string) => void;
}) {
  const { scale } = useTheme();
  // The two lines stand near each other.
  const near = (size: number) => ({ lineHeight: size * scale * 1.25 });
  return (
    <View role="list" aria-label="Runs" style={{ gap: 2 }}>
      {props.runs.map((r) => (
        <View key={r.id} role="listitem">
          <Tap
            kind="list"
            corner="bar"
            label={`${r.workflowName}, ${runLine(r, props.networks)}`}
            aria-current={props.now?.id === r.id ? "true" : undefined}
            onPress={() => props.onSelect(r.id)}
            style={{
              minHeight: sizes.row,
              flexDirection: "row",
              alignItems: "center",
              gap: 12,
              paddingHorizontal: 12,
              paddingVertical: 8,
            }}
          >
            <View style={{ flex: 1, minWidth: 0 }}>
              <T weight="medium" lines={1} style={near(sizes.text.normal)}>
                {r.workflowName}
              </T>
              <T
                size={sizes.text.second}
                muted={r.status !== RunStatus.FAILED}
                danger={r.status === RunStatus.FAILED}
                lines={1}
                style={near(sizes.text.second)}
              >
                {shortLine(r, props.networks)}
              </T>
            </View>
            <T size={13} muted>
              {whenShort(r.createdAt)}
            </T>
          </Tap>
        </View>
      ))}
    </View>
  );
}

/** Each run of each workflow, with its steps. On a small screen it is the newest run, with the other ones below it. */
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
  useWholeWindow();
  // A new run does not take the place of the one that the user reads.
  if (width > 0 && !wide && !selected && runs[0]) setSelected(runs[0].id);
  const now = runs.find((r) => r.id === selected) ?? runs[0];
  const list = <RunList runs={runs} now={now} networks={props.networks} onSelect={setSelected} />;
  // Without the list beside it, the top of the page tells which run this is.
  const alone = !wide && now;
  const stopAll = { label: "Stop all workflows", act: () => api.stopWorkflows({}) };
  const stop: { label: string; act: () => Promise<unknown> } | undefined = !alone
    ? stopAll
    : canStop(now)
      ? { label: "Stop this run", act: () => api.stopRun({ runId: now.id }) }
      : undefined;
  return (
    <View style={{ flex: 1 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      <Header
        title={alone ? now.workflowName : "Run log"}
        subtitle={
          alone
            ? runLine(now, props.networks)
            : phone
              ? "Every step, and every message"
              : "Every step, and every message a workflow wrote"
        }
        onBack={props.onBack}
      >
        {stop &&
          (phone ? (
            <IconButton label={stop.label} icon={Stop} disabled={busy} onPress={() => void run(stop.act)} />
          ) : (
            <Button
              space="roomy"
              kind="light"
              icon={Stop}
              label={stop.label}
              disabled={busy}
              onPress={() => void run(stop.act)}
            />
          ))}
      </Header>
      <ErrorText text={error || stopError} />
      <View style={{ flex: 1, flexDirection: "row" }}>
        {wide && (
          <ScrollView
            style={{
              flexGrow: 0,
              // Between a phone and a large screen, the run needs the space more than the list.
              width: width >= 1000 ? 380 : 280,
              borderRightWidth: 1,
              borderColor: t.line,
              backgroundColor: t.panel,
            }}
            contentContainerStyle={{ paddingHorizontal: 10, paddingVertical: 14 }}
          >
            {list}
          </ScrollView>
        )}
        {data && !now && (
          <T muted style={{ padding: phone ? 16 : 28 }}>
            No workflow ran until now.
          </T>
        )}
        {now && (
          <ScrollView
            key={now.id}
            style={{ flex: 1 }}
            contentContainerStyle={{ padding: phone ? 16 : 28, alignItems: "center", gap: 28 }}
          >
            <Run run={now} networks={props.networks} titled={Boolean(alone)} />
            {alone && (
              <View style={{ width: "100%", maxWidth: 620, gap: 14 }}>
                {runs.length > 1 && <Section title="All runs">{list}</Section>}
                <Row>
                  <Button
                    space="roomy"
                    kind="light"
                    icon={Stop}
                    label={stopAll.label}
                    disabled={busy}
                    onPress={() => void run(stopAll.act)}
                  />
                </Row>
              </View>
            )}
          </ScrollView>
        )}
      </View>
    </View>
  );
}

/** titled: the header has the state of the run, and the button that stops it. */
function Run(props: { run: WorkflowRun; networks: Network[]; titled: boolean }) {
  const phone = useWindowDimensions().width < 600;
  const { run: r, networks } = props;
  const waits = r.status === RunStatus.WAITING;
  // "Do not send" stops a run that waits for you.
  const stops = !props.titled && !waits && canStop(r);
  const { run, error, busy } = useAction();
  const by = networks.find((n) => n.id === r.network)?.label;
  const stepTells = r.steps.some((s) => s.detail === r.error);
  return (
    <View
      role="region"
      aria-label={`Run of ${r.workflowName}`}
      style={{ width: "100%", maxWidth: 620, gap: phone ? 14 : 20 }}
    >
      <RunSource run={r} />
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
      <RunSteps run={r} />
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
        (r.body !== "" || r.file) && (
          <Card padded>
            <T size={13} muted>
              {r.call ? "The call" : "The message"}
            </T>
            {r.file && <FileLine file={r.file} />}
            {r.body !== "" && <T>{r.body}</T>}
          </Card>
        )
      )}
      {(r.canRetry || stops) && (
        <Row>
          {r.canRetry && (
            <Button
              space="roomy"
              icon={Redo}
              label="Try again"
              disabled={busy}
              onPress={() => void run(() => api.retryRun({ runId: r.id }))}
            />
          )}
          {stops && (
            <Button
              space="roomy"
              icon={Stop}
              label="Stop this run"
              disabled={busy}
              onPress={() => void run(() => api.stopRun({ runId: r.id }))}
            />
          )}
        </Row>
      )}
      <ErrorText text={error} />
    </View>
  );
}

/** The message that started a run, with the address that it came from. */
export function RunSource({ run: r }: { run: WorkflowRun }) {
  if (!r.source) return null;
  const from = placeName(r.sourceFrom) || r.targetName || "a chat";
  return (
    <Beside
      icon={<Net network={r.network} />}
      below={[`From ${from}`, when(r.sourceAt)].filter(Boolean).join(", ")}
    >
      <BubbleText kind="theirs">{r.source}</BubbleText>
    </Beside>
  );
}

/** The time when a step started to wait, or the address where the message goes. */
function stepDetail(r: WorkflowRun, s: RunStep): string {
  if (s.detail) return s.hasTimes ? withYourClock(s.detail) : s.detail;
  if (s.status === StepStatus.WAITING) return s.since ? `Since ${when(s.since)}` : "";
  const to = placeName(r.to);
  return s.status === StepStatus.NOT_STARTED && to ? `Goes to ${to}` : "";
}

export function RunSteps({ run: r }: { run: WorkflowRun }) {
  if (r.steps.length === 0) return null;
  return (
    <Card padded style={{ paddingVertical: 18, gap: 16 }}>
      {r.steps.map((s, i) => {
        const detail = stepDetail(r, s);
        return (
          <View key={i} style={{ flexDirection: "row", gap: 12 }}>
            <Mark status={s.status} />
            <View style={{ flex: 1, minWidth: 0, paddingTop: 1 }}>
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
  );
}

const marks: Partial<Record<StepStatus, Icon>> = {
  [StepStatus.DONE]: Check,
  [StepStatus.WAITING]: Clock,
  [StepStatus.FAILED]: Close,
  [StepStatus.STOPPED]: Stop,
};

function Mark(props: { status: StepStatus }) {
  const t = useTheme();
  const done = props.status === StepStatus.DONE;
  const failed = props.status === StepStatus.FAILED;
  const waits = props.status === StepStatus.WAITING;
  const Sign = marks[props.status];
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
        backgroundColor: done ? t.ink : failed ? t.danger : waits ? t.surface : t.tile,
      }}
    >
      {Sign && <Sign size={14} color={done ? t.onInk : failed ? t.onDanger : t.ink} />}
    </View>
  );
}
