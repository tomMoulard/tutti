import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { Approval, useWorkflows, waitingRuns } from "./Approval";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Chat, type Network, RunStatus, type Workflow } from "./gen/tutti/v1/tutti_pb";
import { Clock, Plus } from "./icons";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Header,
  IconButton,
  Page,
  Row,
  Section,
  Switch,
  T,
  Tap,
  useLineHeight,
} from "./kit";
import { NewWorkflow } from "./NewWorkflow";
import { chatKey } from "./prefs";
import { RunsPage, shortLine } from "./Runs";
import { sizes, useTheme } from "./theme";
import { when } from "./time";
import { WorkflowEditor } from "./WorkflowEditor";
import {
  chatName,
  type Form,
  type Line,
  newForm,
  resultText,
  sentence,
  startsByAnyone,
  toForm,
  whenLine,
} from "./workflow";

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
  const [starts, setStarts] = useState(false);
  const chats = list?.chats ?? [];
  const networks = known?.networks ?? [];
  const mine = (data?.workflows ?? []).filter(
    (w) => !props.only || `${w.target.case}/${w.target.value}` === props.only,
  );
  const waiting = waitingRuns(data).filter((w) => !props.only || mine.some((x) => x.id === w.run.workflowId));
  const on = mine.filter((w) => w.enabled).length;
  const only = chats.find((c) => chatKey(c) === props.only);
  const count = `${on} on, ${mine.length - on} off`;
  const loading = Boolean(props.only) && !only; // The chat list still loads.
  // A large screen has the space for the editor, which also opens the assistant.
  const create = () => (phone ? setStarts(true) : setForm(newForm(only)));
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
  if (starts) {
    return (
      <NewWorkflow
        chat={only}
        chats={chats}
        networks={networks}
        onEdit={(f = newForm(only)) => {
          setStarts(false);
          setForm(f);
        }}
        onSaved={() => setStarts(false)}
        onBack={() => setStarts(false)}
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
            <Button space="roomy" label="Run log" onPress={() => setLog(true)} />
          ))}
        {phone ? (
          <IconButton label="New workflow" icon={Plus} disabled={loading} onPress={create} />
        ) : (
          <Button
            space="roomy"
            kind="solid"
            icon={Plus}
            label="New workflow"
            disabled={loading}
            onPress={create}
          />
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
                    chats={chats}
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

/** For example "It starts when Bob writes, by SMS". */
const startsText = ({ title, text }: Line) =>
  `It starts ${[title, text]
    .filter(Boolean)
    .map((x) => x.charAt(0).toLowerCase() + x.slice(1))
    .join(", ")}`;

function Item(props: { workflow: Workflow; chats: Chat[]; networks: Network[]; onEdit: () => void }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { workflow: w } = props;
  const line = useLineHeight();
  const [open, setOpen] = useState(false);
  const { run, error, busy } = useAction();
  const last = w.recentRuns[0];
  const runs = w.recentRuns.filter((r) => r.status !== RunStatus.WAITING);
  const form = toForm(w);
  const chat = chatName(form, props.chats);
  return (
    <View role="region" aria-label={w.name}>
      <View
        style={{ flexDirection: "row", alignItems: "center", paddingTop: line, paddingRight: 16, gap: 12 }}
      >
        <Tap
          kind="bare"
          label={`Details of ${w.name}`}
          aria-expanded={open}
          onPress={() => setOpen(!open)}
          style={{
            flex: 1,
            minWidth: 0,
            minHeight: sizes.row,
            justifyContent: "center",
            paddingLeft: 16,
            paddingVertical: 8,
          }}
        >
          <T weight="medium">{w.name}</T>
          <T size={14} muted>
            {sentence(form, chat, props.networks)}. {resultText(form, props.networks)}
          </T>
        </Tap>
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
            {!startsByAnyone(w) && (
              <Button
                space="roomy"
                kind="solid"
                label={busy ? "Please wait" : "Run now"}
                disabled={busy}
                onPress={() => void run(() => api.runWorkflow({ workflowId: w.id }))}
              />
            )}
            <Button space="roomy" label="Edit" onPress={props.onEdit} />
            <Button
              space="roomy"
              label="Delete"
              kind="quiet"
              danger
              onPress={() => void run(() => api.deleteWorkflow({ workflowId: w.id }))}
            />
          </Row>
          <T size={13} muted>
            {!w.enabled
              ? "Off"
              : w.nextRunAt
                ? `Next run: ${when(w.nextRunAt)}`
                : startsText(whenLine(form, chat, props.networks))}
          </T>
          {runs.map((r) => (
            <View key={r.id} style={{ gap: 2, borderTopWidth: 1, borderColor: t.line, paddingTop: 10 }}>
              <T size={13} muted>
                {when(r.createdAt)}, {shortLine(r, props.networks)}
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
