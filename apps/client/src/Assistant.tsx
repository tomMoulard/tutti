import { type ComponentRef, useContext, useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, TextInput, useWindowDimensions, View } from "react-native";
import { Approval, Beside, useBubble, useWorkflows, waitingRuns } from "./Approval";
import { api, useAction, useLive } from "./api";
import { fontStyle } from "./fonts";
import { ChangeKind, type Chat, type Network, type Workflow } from "./gen/tutti/v1/tutti_pb";
import { Bot, Next, Send, Settings as SettingsIcon } from "./icons";
import { readsByItself } from "./levels";
import { Separator } from "./Messages";
import { useModels } from "./Models";
import { chatKey, PrefsContext, usePrefs } from "./prefs";
import { useTheme } from "./theme";
import { day, time } from "./time";
import { Button, Card, ErrorText, Header, IconButton, type Press, Row, T } from "./ui";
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
  const phone = useWindowDimensions().width < 600;
  const { enterIsSend } = usePrefs();
  const settings = useContext(PrefsContext);
  const reads = props.chats.some((c) => c.networks.some((n) => readsByItself(settings, n, c.options)));
  const { data, error } = useLive("assistant", [ChangeKind.ASSISTANT], (hub) =>
    hub.listAssistantMessages({}),
  );
  const { inUse: ready } = useModels();
  const { data: workflows } = useWorkflows();
  const [text, setText] = useState("");
  const [focus, setFocus] = useState(false);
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
  const line = Math.round(15 * t.scale * 1.45);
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
                  <Example key={e} text={e} onPress={() => ask(e)} />
                ))}
              </Card>
            )}
          </View>
        )}
        <View role="log" aria-label="Conversation with the assistant" style={{ gap: 14 }}>
          {messages.map((m, i) => (
            <View key={m.id} style={{ gap: 14 }}>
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
          <Card key={w.run.id} style={{ width: "100%", maxWidth: 520 }}>
            <Approval waits={named(w, workflows?.workflows, props.chats)} networks={props.networks} />
          </Card>
        ))}
      </ScrollView>
      {/* The same place and the same outline as the bar of a chat. */}
      <View
        style={{
          paddingHorizontal: phone ? 12 : 28,
          paddingTop: 4,
          paddingBottom: phone ? 28 : 20,
          gap: 6,
        }}
      >
        <ErrorText text={askError} />
        <View
          style={{
            borderRadius: 20,
            borderWidth: 1,
            borderColor: focus ? t.ink : t.edge,
            boxShadow: focus ? `inset 0 0 0 1px ${t.ink}` : undefined,
            backgroundColor: t.surface,
          }}
        >
          <TextInput
            aria-label="Ask the assistant"
            multiline
            onFocus={() => setFocus(true)}
            onBlur={() => setFocus(false)}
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
              // Two lines, also before the first letter.
              minHeight: 2 * line + 14,
              maxHeight: 180,
              paddingHorizontal: 16,
              paddingTop: 12,
              paddingBottom: 2,
              ...fontStyle(t.font),
              fontSize: 15 * t.scale,
              lineHeight: line,
              color: t.ink,
            }}
          />
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              padding: 6,
              paddingTop: 4,
              paddingLeft: 14,
            }}
          >
            <Robot next />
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
              strong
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

/** The icon of the assistant, as large as the icon of a network. "next" means that the text goes to it. */
function Robot(props: { next?: boolean }) {
  const t = useTheme();
  return (
    <View
      aria-hidden
      style={{
        width: 21,
        height: 21,
        borderRadius: 6,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.next ? t.signal : t.tile,
      }}
    >
      <Bot size={16} strokeWidth={1.7} color={props.next ? t.onSignal : t.ink} />
    </View>
  );
}

/** A question that the user can ask with one press. */
function Example(props: { text: string; onPress: () => void }) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={props.text}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: 60,
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        paddingHorizontal: 16,
        paddingVertical: 8,
        backgroundColor: pressed ? t.pressed : hovered ? t.hover : "transparent",
      })}
    >
      <T weight="medium" style={{ flex: 1 }}>
        {props.text}
      </T>
      <Next color={t.ink} />
    </Pressable>
  );
}

function Said(props: { body: string; fromMe: boolean; at: string }) {
  const t = useTheme();
  const { fromMe } = props;
  const bubble = useBubble(fromMe ? "mine" : "theirs");
  if (!props.body) return null;
  return (
    <View role="article" aria-label={`${fromMe ? "You" : "Assistant"}: ${props.body}`}>
      <Beside right={fromMe} icon={<Robot />} below={props.at}>
        <View style={{ ...bubble, maxWidth: "100%" }}>
          <T color={fromMe ? t.onMine : t.onTheirs}>{props.body}</T>
        </View>
      </Beside>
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
      style={{
        width: "100%",
        maxWidth: 480,
        padding: 16,
        gap: 14,
        borderRadius: t.radius,
        borderWidth: 1,
        borderColor: t.line,
        backgroundColor: t.surface,
      }}
    >
      <View>
        <T bold>New workflow: {w.name}</T>
        <T size={14} muted>
          {w.enabled ? "It is on" : "Off until you turn it on"}
        </T>
      </View>
      {lines.map((l) => (
        <View key={l.title} style={{ flexDirection: "row", gap: 12 }}>
          <View style={{ width: 24, height: 24, borderRadius: 12, backgroundColor: t.tile }} />
          <View style={{ flex: 1, minWidth: 0 }}>
            <T weight="medium">{l.title}</T>
            {l.text !== "" && (
              <T size={14} muted>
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
