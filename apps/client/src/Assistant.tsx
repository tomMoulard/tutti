import { type ComponentRef, useEffect, useRef, useState } from "react";
import { ScrollView, TextInput, View } from "react-native";
import { Approval, useWorkflows, waitingRuns } from "./Approval";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Chat, type Network, type Workflow } from "./gen/tutti/v1/tutti_pb";
import { Bot, Send, Settings as SettingsIcon } from "./icons";
import { Separator } from "./Messages";
import { chatKey, usePrefs } from "./prefs";
import { fonts, useTheme } from "./theme";
import { day, time } from "./time";
import { Button, Card, Chip, ErrorText, Header, IconButton, Row, T } from "./ui";
import { summary } from "./WorkflowEditor";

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
  /** Opens the editor of a workflow. */
  onEdit: (workflowId: string) => void;
}) {
  const t = useTheme();
  const { enterIsSend, assistantOn } = usePrefs();
  const { data, error } = useLive("assistant", [ChangeKind.ASSISTANT], () => api.listAssistantMessages({}));
  const { data: llm } = useLive("llm", [ChangeKind.READY], () => api.getLlmSettings({}));
  const { data: workflows } = useWorkflows();
  const [text, setText] = useState("");
  const { run, error: askError, busy } = useAction();
  const { run: clear } = useAction();
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const messages = data?.messages ?? [];
  const waiting = waitingRuns(workflows);
  useEffect(() => {
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [messages.length, waiting.length, busy]);
  const ask = (body: string) => {
    if (busy || !body.trim()) return;
    setText("");
    void run(() => api.askAssistant({ body: body.trim() })).then((ok) => {
      if (!ok) setText((now) => now || body); // The user does not write it again.
    });
  };
  const ready = llm?.baseUrl && llm.model;
  return (
    <View style={{ flex: 1 }}>
      <Header title="Assistant" subtitle="Reads the chats that you permit" onBack={props.onBack}>
        {messages.length > 0 && (
          <Button
            kind="quiet"
            label="Clear"
            hint="Clear the conversation"
            onPress={() => void clear(() => api.clearAssistantMessages({}))}
          />
        )}
        <IconButton label="Options of the assistant" icon={SettingsIcon} onPress={props.onSettings} />
      </Header>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        contentContainerStyle={{ padding: 20, gap: 10, flexGrow: 1 }}
      >
        <ErrorText text={error} />
        {data && messages.length === 0 && (
          <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 14, padding: 20 }}>
            <T bold size={20}>
              Ask about your messages
            </T>
            {!ready || !assistantOn ? (
              <>
                <T muted style={{ textAlign: "center", maxWidth: 420 }}>
                  {ready
                    ? "Select what the assistant can read. It is off until you permit it."
                    : "The assistant needs an LLM. Enter its address and its key in the settings."}
                </T>
                <Button kind="solid" label="Open the settings" onPress={props.onSettings} />
              </>
            ) : (
              <Row>
                {examples.map((e) => (
                  <Chip key={e} label={e} selected={false} onPress={() => ask(e)} />
                ))}
              </Row>
            )}
          </View>
        )}
        <View role="log" aria-label="Conversation with the assistant" style={{ gap: 10 }}>
          {messages.map((m, i) => (
            <View key={m.id} style={{ gap: 10 }}>
              {day(messages[i - 1]?.at) !== day(m.at) && <Separator text={day(m.at)} />}
              <Said body={m.body} fromMe={m.fromMe} at={time(m.at)} />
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
          <Card key={w.run.id} style={{ maxWidth: 560 }}>
            <Approval waits={named(w, workflows?.workflows, props.chats)} networks={props.networks} />
          </Card>
        ))}
      </ScrollView>
      <View style={{ padding: 16, paddingTop: 8, gap: 8 }}>
        <ErrorText text={askError} />
        <View
          style={{ borderRadius: 18, borderWidth: 1.5, borderColor: t.strong, backgroundColor: t.surface }}
        >
          <TextInput
            aria-label="Ask the assistant"
            multiline
            value={text}
            onChangeText={setText}
            placeholder="Ask, or describe a workflow"
            placeholderTextColor={t.muted}
            onKeyPress={(e) => {
              const k = e.nativeEvent as unknown as KeyboardEvent;
              if (k.key !== "Enter" || k.isComposing) return;
              if (enterIsSend ? !k.shiftKey : k.metaKey || k.ctrlKey) {
                e.preventDefault();
                ask(text);
              }
            }}
            style={{
              minHeight: 48,
              maxHeight: 160,
              padding: 14,
              fontFamily: fonts.regular,
              fontSize: 15 * t.scale,
              color: t.ink,
            }}
          />
          <View style={{ flexDirection: "row", alignItems: "center", gap: 10, padding: 6, paddingLeft: 12 }}>
            <View
              style={{
                width: 26,
                height: 26,
                borderRadius: 8,
                alignItems: "center",
                justifyContent: "center",
                backgroundColor: t.signal,
              }}
            >
              <Bot size={16} color="#18191B" />
            </View>
            <View style={{ flex: 1, minWidth: 0 }}>
              <T size={14} weight="medium">
                Ask the assistant
              </T>
              <T size={13} muted lines={1}>
                Only Tutti and your LLM see it
              </T>
            </View>
            <IconButton
              solid
              round
              label="Send to the assistant"
              icon={Send}
              disabled={busy || !text.trim()}
              onPress={() => ask(text)}
            />
          </View>
        </View>
      </View>
    </View>
  );
}

/** Adds the name of the chat to a run of a workflow. */
export function named(
  w: ReturnType<typeof waitingRuns>[number],
  workflows: Workflow[] | undefined,
  chats: Chat[],
) {
  if (w.to) return w;
  const target = workflows?.find((x) => x.id === w.run.workflowId)?.target;
  return { ...w, to: chats.find((c) => chatKey(c) === `${target?.case}/${target?.value}`)?.title };
}

function Said(props: { body: string; fromMe: boolean; at: string }) {
  const t = useTheme();
  const { fromMe } = props;
  if (!props.body) return null;
  return (
    <View
      role="article"
      aria-label={`${fromMe ? "You" : "Assistant"}: ${props.body}`}
      style={{ alignItems: fromMe ? "flex-end" : "flex-start", gap: 4 }}
    >
      <View
        style={{
          maxWidth: "80%",
          paddingHorizontal: 14,
          paddingVertical: 10,
          borderRadius: 18,
          backgroundColor: fromMe ? t.ink : t.soft,
        }}
      >
        <T color={fromMe ? t.onInk : t.ink}>{props.body}</T>
      </View>
      {props.at !== "" && (
        <T size={13} muted style={{ paddingHorizontal: 8 }}>
          {props.at}
        </T>
      )}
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
  const t = useTheme();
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
  const chat = props.chats.find((c) => chatKey(c) === `${w.target.case}/${w.target.value}`);
  const lines = summary(w, chat?.title ?? "the chat", props.networks);
  return (
    <View
      role="region"
      aria-label={`Workflow ${w.name}`}
      style={{ maxWidth: 520, padding: 16, gap: 14, borderRadius: 18, borderWidth: 1, borderColor: t.line }}
    >
      <View>
        <T weight="medium">New workflow: {w.name}</T>
        <T size={13} muted>
          {w.enabled ? "It is on" : "Off until you turn it on"}
        </T>
      </View>
      {lines.map((l) => (
        <View key={l.title} style={{ flexDirection: "row", gap: 12 }}>
          <View style={{ width: 20, height: 20, borderRadius: 10, backgroundColor: t.tile }} />
          <View style={{ flex: 1, minWidth: 0 }}>
            <T size={14} weight="medium">
              {l.title}
            </T>
            {l.text !== "" && (
              <T size={13} muted>
                {l.text}
              </T>
            )}
          </View>
        </View>
      ))}
      <Row>
        {w.enabled ? (
          <Button label="Turn it off" disabled={busy} onPress={() => turn(false)} />
        ) : (
          <Button kind="solid" label="Turn it on" disabled={busy} onPress={() => turn(true)} />
        )}
        <Button label="Change the steps" onPress={props.onEdit} />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
