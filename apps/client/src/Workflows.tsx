import { useState } from "react";
import { Pressable, useWindowDimensions, View } from "react-native";
import { Approval, useWorkflows, waitingRuns } from "./Approval";
import { named } from "./Assistant";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type Chat,
  type Network,
  RunStatus,
  TriggerKind,
  type Workflow,
} from "./gen/tutti/v1/tutti_pb";
import { Clock, Plus } from "./icons";
import { chatKey } from "./prefs";
import { RunsPage, runText } from "./Runs";
import { useTheme } from "./theme";
import { when } from "./time";
import { Button, Card, Column, ErrorText, Header, IconButton, Page, Row, Section, Switch, T } from "./ui";
import { type Form, newForm, summary, toForm, WorkflowEditor } from "./WorkflowEditor";

/** All the workflows, or only the workflows of one chat. */
export function WorkflowsPage(props: {
  only?: string;
  large?: boolean;
  onBack?: () => void;
  /** Opens this workflow first. */
  edit?: string;
}) {
  const phone = useWindowDimensions().width < 600;
  const { data, error } = useWorkflows();
  const { data: list } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) =>
    hub.listChats({}),
  );
  const { data: known } = useLive("networks", [ChangeKind.ACCOUNT], (hub) => hub.listNetworks({}));
  const [form, setForm] = useState<Form>();
  const [edit, setEdit] = useState(props.edit);
  const first = edit && data?.workflows.find((w) => w.id === edit);
  if (first) {
    setForm(toForm(first));
    setEdit(undefined);
  }
  const [log, setLog] = useState(false);
  const chats = list?.chats ?? [];
  const networks = known?.networks ?? [];
  const mine = (data?.workflows ?? []).filter(
    (w) => !props.only || `${w.target.case}/${w.target.value}` === props.only,
  );
  const chatOf = (w: Workflow) => chats.find((c) => chatKey(c) === `${w.target.case}/${w.target.value}`);
  const waiting = waitingRuns(data)
    .filter((w) => !props.only || mine.some((x) => x.id === w.run.workflowId))
    .map((w) => named(w, data?.workflows, chats));
  const on = mine.filter((w) => w.enabled).length;
  const only = chats.find((c) => chatKey(c) === props.only);
  const count = `${on} on, ${mine.length - on} off`;
  const loading = Boolean(props.only) && !only; // The chat list still loads.
  const create = () => setForm(newForm(only));
  if (log) return <RunsPage networks={networks} onBack={() => setLog(false)} />;
  if (form) {
    return (
      <WorkflowEditor
        key={form.id}
        start={form}
        chats={chats}
        networks={networks}
        fixed={Boolean(props.only)}
        onClose={() => setForm(undefined)}
      />
    );
  }
  return (
    <View style={{ flex: 1 }}>
      <Header
        large={props.large}
        title="Workflows"
        subtitle={only ? `${only.title}, ${count}` : count}
        onBack={props.onBack}
      >
        {!props.only &&
          (phone ? (
            <IconButton label="Run log" icon={Clock} onPress={() => setLog(true)} />
          ) : (
            <Button label="Run log" onPress={() => setLog(true)} />
          ))}
        {phone ? (
          <IconButton label="New workflow" icon={Plus} disabled={loading} onPress={create} />
        ) : (
          <Button kind="solid" icon={Plus} label="New workflow" disabled={loading} onPress={create} />
        )}
      </Header>
      <Page max={820}>
        <Column gap={phone ? 18 : 24}>
          <ErrorText text={error} />
          {waiting.length > 0 && (
            <Section title="Waiting for you">
              <Card>
                {waiting.map((w) => (
                  <Approval key={w.run.id} waits={w} networks={networks} />
                ))}
              </Card>
            </Section>
          )}
          <Section title="Your workflows">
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
    </View>
  );
}

type Shown = { workflow: Workflow; chat?: Chat; networks: Network[] };

const by = (p: Shown) => p.networks.find((n) => n.id === p.workflow.network)?.label ?? p.workflow.network;

function Item(props: Shown & { onEdit: () => void }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { workflow: w } = props;
  const [open, setOpen] = useState(false);
  const { run, error, busy } = useAction();
  const last = w.recentRuns[0];
  const runs = w.recentRuns.filter((r) => r.status !== RunStatus.WAITING);
  const place = w.target.case === "personId" ? ` by ${by(props)}` : "";
  const name = props.chat?.title ?? "the chat";
  const start = summary(w, name, props.networks)[0]?.text ?? "";
  // The times of a workflow do not have the name of the chat.
  const does =
    (w.plan?.trigger ?? TriggerKind.UNSPECIFIED) === TriggerKind.UNSPECIFIED
      ? `${start}, write to ${name}${place}`
      : `When ${start}, ${w.plan?.trigger === TriggerKind.MESSAGE ? "answer" : "write"}${place}`;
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
            paddingVertical: 8,
          }}
        >
          <T weight="medium">{w.name}</T>
          <T size={14} muted>
            {does}. {w.autoSend ? "Sends on its own." : "Asks you first."}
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
            {!w.enabled ? "Off" : w.nextRunAt ? `Next run: ${when(w.nextRunAt)}` : `It starts when: ${start}`}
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
