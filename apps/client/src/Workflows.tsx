import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
import { Pressable, useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type Chat,
  type Network,
  RunStatus,
  type Workflow,
  type WorkflowRun,
} from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import { chatKey } from "./prefs";
import { useTheme } from "./theme";
import { clock, minutesOfDay, when } from "./time";
import {
  Button,
  Card,
  Chip,
  Column,
  ErrorText,
  Field,
  Header,
  Page,
  Row,
  Section,
  Segments,
  Select,
  Sheet,
  Switch,
  T,
} from "./ui";

type Form = {
  id: string;
  name: string;
  /** The key of the chat, such as "personId/123". */
  chat: string;
  network: string;
  instructions: string;
  min: string;
  max: string;
  from: string;
  to: string;
  auto: boolean;
  enabled: boolean;
};

const hour = 3600_000;
const hours = (d: Workflow["minInterval"], other: number) => (d ? durationMs(d) / hour : other);

function toForm(w: Workflow): Form {
  return {
    id: w.id,
    name: w.name,
    chat: `${w.target.case}/${w.target.value}`,
    network: w.network,
    instructions: w.instructions,
    min: String(hours(w.minInterval, 6)),
    max: String(hours(w.maxInterval, 8)),
    from: clock(w.windowStartMinute),
    to: clock(w.windowEndMinute),
    auto: w.autoSend,
    enabled: w.enabled,
  };
}

/** All the workflows, or only the workflows of one chat. */
export function WorkflowsPage(props: { only?: string; large?: boolean; onBack?: () => void }) {
  const [form, setForm] = useState<Form>();
  const { data, error } = useLive("workflows", [ChangeKind.WORKFLOW, ChangeKind.DIRECTORY], () =>
    api.listWorkflows({}),
  );
  const { data: list } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () => api.listChats({}));
  const { data: known } = useLive("networks", [ChangeKind.ACCOUNT], () => api.listNetworks({}));
  const chats = list?.chats ?? [];
  const networks = known?.networks ?? [];
  const mine = (data?.workflows ?? []).filter(
    (w) => !props.only || `${w.target.case}/${w.target.value}` === props.only,
  );
  const chatOf = (w: Workflow) => chats.find((c) => chatKey(c) === `${w.target.case}/${w.target.value}`);
  const waiting = mine.flatMap((w) =>
    w.recentRuns.filter((r) => r.status === RunStatus.WAITING).map((run) => ({ w, run })),
  );
  const on = mine.filter((w) => w.enabled).length;
  const only = chats.find((c) => chatKey(c) === props.only);
  const add = () =>
    setForm({
      id: "",
      name: "",
      chat: props.only ?? "",
      network: only?.target.case === "personId" ? (only.networks[0] ?? "") : "",
      instructions: "",
      min: "6",
      max: "8",
      from: "08:00",
      to: "20:00",
      auto: false,
      enabled: true,
    });
  const count = `${on} on, ${mine.length - on} off`;
  return (
    <View style={{ flex: 1 }}>
      <Header
        large={props.large}
        title="Workflows"
        subtitle={only ? `${only.title}, ${count}` : count}
        onBack={props.onBack}
      >
        <Button kind="solid" icon={Plus} label="New workflow" onPress={add} />
      </Header>
      <Page max={820}>
        <Column>
          <ErrorText text={error} />
          {waiting.length > 0 && (
            <Section title="Waiting for you">
              <Card>
                {waiting.map(({ w, run }) => (
                  <Waiting key={run.id} workflow={w} run={run} chat={chatOf(w)} networks={networks} />
                ))}
              </Card>
            </Section>
          )}
          <Section
            title="Your workflows"
            note="A workflow asks your LLM to write a message at random times. The LLM reads the last 200 messages of the same network only."
          >
            {mine.length > 0 && (
              <Card>
                {mine.map((w) => (
                  <Item
                    key={w.id}
                    workflow={w}
                    chat={chatOf(w)}
                    networks={networks}
                    onEdit={() => setForm(toForm(w))}
                  />
                ))}
              </Card>
            )}
          </Section>
        </Column>
      </Page>
      {form && (
        <Sheet title={form.id ? "Edit workflow" : "New workflow"} onClose={() => setForm(undefined)}>
          <WorkflowForm
            form={form}
            setForm={setForm}
            chats={props.only || form.id ? undefined : chats}
            networks={networks.filter((n) =>
              chats
                .find((c) => chatKey(c) === form.chat && c.target.case === "personId")
                ?.networks.includes(n.id),
            )}
          />
        </Sheet>
      )}
    </View>
  );
}

const runText: Record<number, string> = {
  [RunStatus.WAITING]: "Waits for you",
  [RunStatus.SENT]: "Sent",
  [RunStatus.DISMISSED]: "Not sent, because you refused it",
  [RunStatus.SKIPPED]: "Nothing to say",
  [RunStatus.FAILED]: "Failed",
};

type Shown = { workflow: Workflow; chat?: Chat; networks: Network[] };

const by = (p: Shown) => p.networks.find((n) => n.id === p.workflow.network)?.label ?? p.workflow.network;

/** A message that leaves only after your answer. */
function Waiting(props: Shown & { run: WorkflowRun }) {
  const { workflow: w, run: r } = props;
  const [body, setBody] = useState(r.body);
  const { run, error, busy } = useAction();
  const person = w.target.case === "personId";
  return (
    <View role="region" aria-label={`${w.name} waits`} style={{ padding: 16, gap: 12 }}>
      <View>
        <T bold>
          {w.name} wants to write to {props.chat?.title ?? "a chat"}
        </T>
        <T size={13} muted>
          {when(r.createdAt)}
        </T>
      </View>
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
          network={w.network}
          next
          label={person ? `Send by ${by(props)}` : "Send to the team"}
          disabled={busy || !body.trim()}
          onPress={() => void run(() => api.approveRun({ runId: r.id, body }))}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}

function Item(props: Shown & { onEdit: () => void }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { workflow: w } = props;
  const [open, setOpen] = useState(false);
  const { run, error, busy } = useAction();
  const last = w.recentRuns[0];
  const runs = w.recentRuns.filter((r) => r.status !== RunStatus.WAITING);
  const place = w.target.case === "personId" ? ` by ${by(props)}` : "";
  const min = hours(w.minInterval, 6);
  const max = hours(w.maxInterval, 8);
  const every = min === max ? `${min}` : `${min} to ${max}`;
  return (
    <View role="region" aria-label={w.name}>
      <View style={{ flexDirection: "row", alignItems: "center", paddingRight: 16, gap: 12 }}>
        <Pressable
          role="button"
          aria-label={`Details of ${w.name}`}
          aria-expanded={open}
          onPress={() => setOpen(!open)}
          style={{
            flex: 1,
            minWidth: 0,
            minHeight: 60,
            justifyContent: "center",
            paddingLeft: 16,
            paddingVertical: 10,
          }}
        >
          <T weight="medium">{w.name}</T>
          <T size={14} muted>
            {props.chat?.title ?? "A chat"}
            {place}, every {every} hours from {clock(w.windowStartMinute)} to {clock(w.windowEndMinute)}.{" "}
            {w.autoSend ? "Sends on its own." : "Asks you first."}
          </T>
        </Pressable>
        {!phone && (
          <T size={13} muted>
            {last ? `Ran ${when(last.createdAt)}` : "Never ran"}
          </T>
        )}
        <Switch
          label={`${w.name} is on`}
          on={w.enabled}
          onChange={(enabled) => void run(() => api.saveWorkflow({ workflow: { ...w, enabled } }))}
        />
      </View>
      {open && (
        <View style={{ padding: 16, paddingTop: 6, gap: 14 }}>
          <T>{w.instructions}</T>
          <Row>
            <Button
              kind="solid"
              label={busy ? "Please wait" : "Run now"}
              disabled={busy}
              onPress={() => void run(() => api.runWorkflow({ workflowId: w.id }))}
            />
            <Button label="Edit" onPress={props.onEdit} />
            <Button
              label="Delete"
              kind="quiet"
              danger
              onPress={() => void run(() => api.deleteWorkflow({ workflowId: w.id }))}
            />
          </Row>
          <T size={13} muted>
            {w.enabled ? `Next run: ${when(w.nextRunAt)}` : "Off"}
          </T>
          {runs.map((r) => (
            <View key={r.id} style={{ gap: 2, borderTopWidth: 1, borderColor: t.line, paddingTop: 10 }}>
              <T size={13} muted>
                {when(r.createdAt)}, {runText[r.status]}
                {r.error ? `: ${r.error}` : ""}
              </T>
              {r.body !== "" && <T size={14}>{r.body}</T>}
            </View>
          ))}
        </View>
      )}
      {error !== "" && (
        <View style={{ paddingHorizontal: 16, paddingBottom: 12 }}>
          <ErrorText text={error} />
        </View>
      )}
    </View>
  );
}

function WorkflowForm(props: {
  form: Form;
  setForm: (f?: Form) => void;
  /** Set when the user can select the chat. */
  chats?: Chat[];
  /** The networks of the person. Empty for a team. */
  networks: Network[];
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
    form.chat &&
    form.instructions.trim() &&
    min > 0 &&
    max >= min &&
    from !== undefined &&
    to !== undefined;
  const [kind, id] = form.chat.split("/");
  const save = () =>
    void run(() =>
      api.saveWorkflow({
        workflow: {
          id: form.id,
          name: form.name,
          target: { case: kind as "personId", value: id ?? "" },
          network: form.network,
          instructions: form.instructions,
          minInterval: durationFromMs(min * hour),
          maxInterval: durationFromMs(max * hour),
          windowStartMinute: from,
          windowEndMinute: to,
          timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
          autoSend: form.auto,
          enabled: form.enabled,
        },
      }),
    ).then((ok) => ok && setForm(undefined));
  return (
    <>
      <Field label="Name" value={form.name} onChangeText={(name) => set({ name })} />
      {props.chats && (
        <View style={{ gap: 6 }}>
          <T size={14} weight="medium">
            Chat
          </T>
          <Row>
            <Select
              label="Chat"
              value={form.chat}
              onChange={(chat) => {
                const c = props.chats?.find((x) => chatKey(x) === chat);
                set({ chat, network: c?.target.case === "personId" ? (c.networks[0] ?? "") : "" });
              }}
              options={[
                ...(form.chat ? [] : [{ label: "Select a chat", value: "" }]),
                ...props.chats.map((c) => ({ label: c.title, value: chatKey(c) })),
              ]}
            />
          </Row>
        </View>
      )}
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
      <Row wrap={false}>
        <Field label="Shortest time (hours)" value={form.min} onChangeText={(v) => set({ min: v })} />
        <Field label="Longest time (hours)" value={form.max} onChangeText={(v) => set({ max: v })} />
      </Row>
      <Row wrap={false}>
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
      <Button wide kind="solid" label="Save workflow" disabled={!valid || busy} onPress={save} />
      <ErrorText text={error} />
    </>
  );
}
