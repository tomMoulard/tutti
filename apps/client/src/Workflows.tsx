import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type Network,
  RunStatus,
  type Workflow,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import { useTheme } from "./theme";
import { clock, minutesOfDay, when } from "./time";
import { Button, Card, Chip, ErrorText, Field, Row, Section, Segments, Sheet, T } from "./ui";

type Target = { case: "personId"; value: string } | { case: "teamId"; value: string };
type Form = {
  id: string;
  name: string;
  network: string;
  instructions: string;
  min: string;
  max: string;
  from: string;
  to: string;
  auto: boolean;
};

const hour = 3600_000;

function empty(networks: Network[]): Form {
  return {
    id: "",
    name: "",
    network: networks[0]?.id ?? "",
    instructions: "",
    min: "6",
    max: "8",
    from: "08:00",
    to: "20:00",
    auto: false,
  };
}

function toForm(w: Workflow): Form {
  return {
    id: w.id,
    name: w.name,
    network: w.network,
    instructions: w.instructions,
    min: String(w.minInterval ? durationMs(w.minInterval) / hour : 6),
    max: String(w.maxInterval ? durationMs(w.maxInterval) / hour : 8),
    from: clock(w.windowStartMinute),
    to: clock(w.windowEndMinute),
    auto: w.autoSend,
  };
}

export function WorkflowSheet(props: { target: Target; networks: Network[]; onClose: () => void }) {
  const [form, setForm] = useState<Form>();
  const { data, error } = useLive("workflows", [ChangeKind.WORKFLOW], () => api.listWorkflows({}));
  const mine = data?.workflows.filter((w) => w.target.value === props.target.value) ?? [];
  return (
    <Sheet title="Workflows" onClose={props.onClose}>
      <T size={14} muted>
        A workflow asks your LLM to write a message in this chat at random times. The LLM reads the last 200
        messages of the same network only.
      </T>
      {!form && mine.map((w) => <WorkflowCard key={w.id} workflow={w} onEdit={() => setForm(toForm(w))} />)}
      {form ? (
        <WorkflowForm {...props} form={form} setForm={setForm} />
      ) : (
        <Button icon={Plus} label="New workflow" onPress={() => setForm(empty(props.networks))} />
      )}
      <ErrorText text={error} />
    </Sheet>
  );
}

const runText: Record<number, string> = {
  [RunStatus.WAITING]: "Waits for you",
  [RunStatus.SENT]: "Sent",
  [RunStatus.DISMISSED]: "Dismissed",
  [RunStatus.SKIPPED]: "Nothing to say",
  [RunStatus.FAILED]: "Failed",
};

function WorkflowCard(props: { workflow: Workflow; onEdit: () => void }) {
  const t = useTheme();
  const { workflow: w } = props;
  const { run, error, busy } = useAction();
  return (
    <View
      role="region"
      aria-label={w.name}
      style={{ backgroundColor: t.surface, borderRadius: 16, padding: 14, gap: 10 }}
    >
      <T bold>{w.name}</T>
      <T size={13} muted>
        {w.enabled ? `Next run: ${when(w.nextRunAt)}` : "Off"} ·{" "}
        {w.autoSend ? "sends alone" : "asks you first"}
      </T>
      <Row>
        <Button
          small
          label={w.enabled ? "Turn off" : "Turn on"}
          onPress={() => void run(() => api.saveWorkflow({ workflow: { ...w, enabled: !w.enabled } }))}
        />
        <Button small label="Edit" onPress={props.onEdit} />
        <Button
          small
          label={busy ? "Please wait" : "Run now"}
          disabled={busy}
          onPress={() => void run(() => api.runWorkflow({ workflowId: w.id }))}
        />
        <Button
          small
          label="Delete"
          kind="quiet"
          danger
          onPress={() => void run(() => api.deleteWorkflow({ workflowId: w.id }))}
        />
      </Row>
      {w.recentRuns.map((r) => (
        <Run key={r.id} run={r} />
      ))}
      <ErrorText text={error} />
    </View>
  );
}

function Run(props: { run: WorkflowRun }) {
  const { run: r } = props;
  const [body, setBody] = useState(r.body);
  const { run, error, busy } = useAction();
  return (
    <View style={{ gap: 6 }}>
      <T size={13} muted>
        {when(r.createdAt)} · {runText[r.status]}
        {r.error ? `: ${r.error}` : ""}
      </T>
      {r.status === RunStatus.WAITING ? (
        <>
          <Field label="Proposed message" hideLabel multiline value={body} onChangeText={setBody} />
          <Row>
            <Button
              small
              kind="solid"
              label="Approve and send"
              disabled={busy || !body.trim()}
              onPress={() => void run(() => api.approveRun({ runId: r.id, body }))}
            />
            <Button
              small
              label="Dismiss"
              disabled={busy}
              onPress={() => void run(() => api.dismissRun({ runId: r.id }))}
            />
          </Row>
        </>
      ) : (
        r.body !== "" && <T size={14}>{r.body}</T>
      )}
      <ErrorText text={error} />
    </View>
  );
}

function WorkflowForm(props: {
  target: Target;
  networks: Network[];
  form: Form;
  setForm: (f?: Form) => void;
}) {
  const { form, setForm } = props;
  const { run, error, busy } = useAction();
  const set = (change: Partial<Form>) => setForm({ ...form, ...change });
  const from = minutesOfDay(form.from);
  const to = minutesOfDay(form.to);
  const min = Number(form.min);
  const max = Number(form.max);
  const valid =
    form.name.trim() &&
    form.instructions.trim() &&
    min > 0 &&
    max >= min &&
    from !== undefined &&
    to !== undefined;
  const save = () =>
    void run(() =>
      api.saveWorkflow({
        workflow: {
          id: form.id,
          name: form.name,
          target: props.target,
          network: form.network,
          instructions: form.instructions,
          minInterval: durationFromMs(min * hour),
          maxInterval: durationFromMs(max * hour),
          windowStartMinute: from,
          windowEndMinute: to,
          timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
          autoSend: form.auto,
          enabled: true,
        },
      }),
    ).then((ok) => ok && setForm(undefined));
  return (
    <Section title={form.id ? "Edit workflow" : "New workflow"}>
      <Card padded>
        <Field label="Name" value={form.name} onChangeText={(name) => set({ name })} />
        {props.networks.length > 0 && (
          <Row>
            {props.networks.map((n) => (
              <Chip
                key={n.id}
                label={n.label}
                hint={`Write by ${n.label}`}
                network={n.id}
                selected={form.network === n.id}
                onPress={() => set({ network: n.id })}
              />
            ))}
          </Row>
        )}
        <Field
          label="Instructions for the LLM"
          multiline
          value={form.instructions}
          onChangeText={(instructions) => set({ instructions })}
          style={{ minHeight: 80 }}
        />
        <Row>
          <Field label="Shortest time (hours)" value={form.min} onChangeText={(v) => set({ min: v })} />
          <Field label="Longest time (hours)" value={form.max} onChangeText={(v) => set({ max: v })} />
        </Row>
        <Row>
          <Field label="Not before" value={form.from} onChangeText={(v) => set({ from: v })} />
          <Field label="Not after" value={form.to} onChangeText={(v) => set({ to: v })} />
        </Row>
        <Segments
          value={form.auto}
          onChange={(auto) => set({ auto })}
          options={[
            { label: "Ask me first", value: false },
            { label: "Send alone", value: true },
          ]}
        />
        {form.auto && (
          <T size={14}>The LLM writes in your name, and you do not see the message before it leaves.</T>
        )}
        <Row>
          <Button kind="solid" label="Save workflow" disabled={!valid || busy} onPress={save} />
          <Button kind="quiet" label="Cancel" onPress={() => setForm(undefined)} />
        </Row>
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}
