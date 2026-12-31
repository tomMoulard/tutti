import { type ComponentRef, useContext, useEffect, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { Approval, useWorkflows, waitingRuns } from "./Approval";
import { api, useAction, useLive } from "./api";
import { pickFiles, uploadedId, useUploads } from "./files";
import { ChangeKind, type Chat, type Network, type Workflow } from "./gen/tutti/v1/tutti_pb";
import { Settings as SettingsIcon, Trash } from "./icons";
import { Button, Card, ErrorText, Header, IconButton, ListRow, Row, Separator, T } from "./kit";
import { readsByItself } from "./levels";
import { useModels } from "./Models";
import { PrefsContext } from "./prefs";
import { AssistantBar, Lines, Said } from "./talk";
import { day, time } from "./time";
import { chatName, summary, toForm } from "./workflow";

const examples = [
  "Who waits for an answer from me?",
  "What did people ask me this week?",
  "When someone asks for a meeting, propose two times.",
];

/** The conversation with the assistant. Nobody else sees it. */
export function AssistantPage(props: {
  chats: Chat[];
  networks: Network[];
  onBack?: () => void;
  onSettings: () => void;
  /** The first text of the field. The user sends it. */
  start?: string;
  /** Opens the editor of a workflow. */
  onEdit: (workflowId: string) => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const settings = useContext(PrefsContext);
  const reads = props.chats.some((c) => c.networks.some((n) => readsByItself(settings, n, c.options)));
  const { data, error } = useLive("assistant", [ChangeKind.ASSISTANT], (hub) =>
    hub.listAssistantMessages({}),
  );
  const { inUse: ready } = useModels();
  const { data: workflows } = useWorkflows();
  const [text, setText] = useState(props.start ?? "");
  const { run, error: askError, busy } = useAction();
  const { run: clear } = useAction();
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const messages = data?.messages ?? [];
  const waiting = waitingRuns(workflows);
  useEffect(() => {
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [messages.length, waiting.length, busy]);
  const pictures = useUploads([], undefined, false);
  const picture = pictures.list.at(-1);
  const ask = (body: string) => {
    if (busy) return;
    setText("");
    void run(async () => {
      const fileId = picture && (await uploadedId(picture));
      await api.askAssistant({ body: body.trim(), fileId });
      pictures.clear();
    }).then((ok) => {
      if (!ok) setText((now) => now || body); // The user does not write it again.
    });
  };
  return (
    <View style={{ flex: 1 }}>
      <Header title="Assistant" subtitle="Reads your chats. Asks before it sends." onBack={props.onBack}>
        {messages.length > 0 && (
          <IconButton
            label="Clear the conversation"
            icon={Trash}
            onPress={() => void clear(() => api.clearAssistantMessages({}))}
          />
        )}
        <IconButton label="Options of the assistant" icon={SettingsIcon} onPress={props.onSettings} />
      </Header>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        contentContainerStyle={{ padding: phone ? 16 : 28, gap: 14, flexGrow: 1 }}
      >
        <ErrorText text={error} />
        {data && messages.length === 0 && (
          <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 14 }}>
            <T bold size={20}>
              Ask about your messages
            </T>
            {!ready || !reads ? (
              <>
                <T muted style={{ textAlign: "center", maxWidth: 420 }}>
                  {ready
                    ? "The assistant answers from the chats where it writes a draft or sends a reply. Select them in the settings."
                    : "The assistant needs a model. Add one in the settings."}
                </T>
                <Button kind="solid" label="Open the settings" onPress={props.onSettings} />
              </>
            ) : (
              <Card style={{ width: "100%", maxWidth: 480 }}>
                {examples.map((e) => (
                  <ListRow key={e} title={e} opens onPress={() => ask(e)} />
                ))}
              </Card>
            )}
          </View>
        )}
        <View role="log" aria-label="Conversation with the assistant" style={{ gap: 14 }}>
          {messages.map((m, i) => (
            <View key={m.id} style={{ gap: 14 }}>
              {day(messages[i - 1]?.at) !== day(m.at) && <Separator text={day(m.at)} />}
              <Said body={m.body} fromMe={m.fromMe} at={time(m.at)} by={m.workflowName} picture={m.file} />
              {m.workflowId !== "" && (
                <Proposal
                  workflow={workflows?.workflows.find((w) => w.id === m.workflowId)}
                  known={Boolean(workflows)}
                  chats={props.chats}
                  networks={props.networks}
                  onEdit={() => props.onEdit(m.workflowId)}
                />
              )}
            </View>
          ))}
          {busy && <Said body="I read your messages." fromMe={false} at="" />}
        </View>
        {waiting.map((w) => (
          <Card key={w.run.id} style={{ width: "100%", maxWidth: 520 }}>
            <Approval waits={w} networks={props.networks} />
          </Card>
        ))}
      </ScrollView>
      <AssistantBar
        text={text}
        onText={setText}
        placeholder="Ask, or describe a workflow"
        busy={busy}
        error={askError}
        picture={{
          file: picture,
          onSelect: () =>
            pickFiles(
              (files) => {
                pictures.clear();
                pictures.addFiles(files);
              },
              { only: "image/png,image/jpeg" },
            ),
          onRemove: pictures.clear,
          onRetry: () => picture && pictures.retry(picture),
        }}
        onAsk={ask}
      />
    </View>
  );
}

/** A workflow that the assistant made. */
function Proposal(props: {
  workflow?: Workflow;
  known: boolean;
  chats: Chat[];
  networks: Network[];
  onEdit: () => void;
}) {
  const { workflow: w } = props;
  const { run, error, busy } = useAction();
  if (!w) {
    return props.known ? (
      <T size={13} muted>
        This workflow does not exist now.
      </T>
    ) : null;
  }
  const turn = (enabled: boolean) => void run(() => api.saveWorkflow({ workflow: { ...w, enabled } }));
  const form = toForm(w);
  return (
    <View role="region" aria-label={`Workflow ${w.name}`} style={{ width: "100%", maxWidth: 480 }}>
      <Card padded>
        <View>
          <T bold>New workflow: {w.name}</T>
          <T size={14} muted>
            {w.enabled ? "It is on" : "Off until you turn it on"}
          </T>
        </View>
        <Lines of={summary(form, chatName(form, props.chats), props.networks)} />
        <Row>
          {w.enabled ? (
            <Button label="Turn it off" disabled={busy} onPress={() => turn(false)} />
          ) : (
            <Button kind="solid" label="Turn it on" disabled={busy} onPress={() => turn(true)} />
          )}
          <Button label="Change the steps" onPress={props.onEdit} />
        </Row>
        <ErrorText text={error} />
      </Card>
    </View>
  );
}
