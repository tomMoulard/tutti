import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import { type ReactNode, useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { api, useAction } from "./api";
import { Arrow, Flow, large, Node, type Size, small, spread } from "./Flow";
import {
  type Chat,
  type Network,
  StepKind,
  TriggerKind,
  type Workflow,
  WorkflowResult,
} from "./gen/tutti/v1/tutti_pb";
import { Play } from "./icons";
import { useModels } from "./Models";
import { chatKey } from "./prefs";
import { kindOf, kindsOf, Labeled, StepForm, titleOf } from "./StepForm";
import * as tree from "./steps";
import { mix, useTheme } from "./theme";
import { clock, minutesOfDay } from "./time";
import { Button, Chip, ErrorText, Field, Header, Net, type Press, Row, Segments, Select, T } from "./ui";
import { type At, atText, NetworkChips, SetTimeForm, validDay } from "./WhenForm";

/** In place of the key of a chat: each person can start the workflow, or it reads many chats. */
const anyone = "anyone";

export type Form = {
  id: string;
  name: string;
  /** The key of the chat, such as "personId/123", or "anyone". */
  chat: string;
  network: string;
  /** The networks where a message starts it. Empty means the one above. */
  networks: string[];
  /** The kind of person, for "anyone". */
  sender: string;
  result: WorkflowResult;
  at: At;
  instructions: string;
  min: string;
  max: string;
  from: string;
  to: string;
  auto: boolean;
  enabled: boolean;
  trigger: TriggerKind;
  about: string;
  /** Hours without an answer. */
  silence: string;
  steps: tree.Step[];
  /** Empty means the model in use. */
  model: string;
  onlyNew: boolean;
};

const hour = 3600_000;
const hours = (d: Workflow["minInterval"], other: number) => (d ? durationMs(d) / hour : other);

export const newForm = (chat?: Chat): Form => ({
  id: "",
  name: "",
  chat: chat ? chatKey(chat) : "",
  network: chat?.target.case === "personId" ? (chat.networks[0] ?? "") : "",
  networks: [],
  sender: "",
  result: WorkflowResult.UNSPECIFIED,
  at: { time: "08:00", days: [1, 2, 3, 4, 5], yearly: false, day: "1", month: 1 },
  instructions: "",
  min: "6",
  max: "8",
  from: "08:00",
  to: "20:00",
  auto: false,
  enabled: true,
  trigger: TriggerKind.UNSPECIFIED,
  about: "",
  silence: "3",
  steps: [],
  model: "",
  onlyNew: false,
});

export function toForm(w: Workflow): Form {
  const at = w.plan?.at;
  return {
    id: w.id,
    name: w.name,
    chat: w.target.case ? `${w.target.case}/${w.target.value}` : anyone,
    network: w.network,
    networks: w.plan?.networks ?? [],
    sender: w.plan?.sender ?? "",
    result: w.plan?.result ?? WorkflowResult.UNSPECIFIED,
    at: at
      ? {
          time: clock(at.minute),
          days: at.weekdays,
          yearly: at.month > 0,
          day: String(at.day || 1),
          month: at.month || 1,
        }
      : newForm().at,
    instructions: w.instructions,
    min: String(hours(w.minInterval, 6)),
    max: String(hours(w.maxInterval, 8)),
    from: clock(w.windowStartMinute),
    to: clock(w.windowEndMinute),
    auto: w.autoSend,
    enabled: w.enabled,
    trigger: w.plan?.trigger ?? TriggerKind.UNSPECIFIED,
    about: w.plan?.about ?? "",
    silence: String(hours(w.plan?.noAnswerAfter, 3)),
    steps: (w.plan?.steps ?? []).map(tree.toStep),
    model: w.plan?.modelId ?? "",
    onlyNew: w.plan?.onlyNewMessage ?? false,
  };
}

const triggers = [
  { label: "Message arrives", value: TriggerKind.MESSAGE },
  { label: "No answer", value: TriggerKind.NO_ANSWER },
  { label: "At a set time", value: TriggerKind.SET_TIME },
  { label: "At random times", value: TriggerKind.UNSPECIFIED },
];

const results = [
  { label: "Send a message", value: WorkflowResult.UNSPECIFIED },
  { label: "Save a draft", value: WorkflowResult.DRAFT },
  { label: "Write only to me", value: WorkflowResult.ME },
];

export const startsByMessage = (f: Form) =>
  f.trigger === TriggerKind.MESSAGE || f.trigger === TriggerKind.NO_ANSWER;

/** Who writes: the chat, or the kind of person. */
function writer(f: Form, chat: string): string {
  if (f.chat !== anyone) return chat;
  return f.sender.trim() || "anybody";
}

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** For example "SMS, WhatsApp". */
const labels = (ids: string[], networks: Network[]) =>
  ids.map((id) => networks.find((n) => n.id === id)?.label ?? id).join(", ");

/** When it starts. It can be after the word "when". */
export function whenText(f: Form, chat: string, networks: Network[]): string {
  const who = writer(f, chat);
  const place = startsByMessage(f) && f.networks.length > 0 ? `, by ${labels(f.networks, networks)}` : "";
  if (f.trigger === TriggerKind.SET_TIME) return atText(f.at);
  if (f.trigger === TriggerKind.MESSAGE) return `${who} writes${f.about ? ` about ${f.about}` : ""}${place}`;
  if (f.trigger === TriggerKind.NO_ANSWER) {
    return `I do not answer ${who} for ${f.silence} h${f.about ? ` about ${f.about}` : ""}${place}`;
  }
  const every = f.min === f.max ? f.min : `${f.min} to ${f.max}`;
  return `Every ${every} hours, from ${f.from} to ${f.to}`;
}

/** What happens to the text, for the list of the workflows. */
export function resultText(f: Form): string {
  if (f.result === WorkflowResult.ME) return "Writes only to you.";
  if (f.result === WorkflowResult.DRAFT) return "Drafts only.";
  return f.auto ? "Sends on its own." : "Asks you first.";
}

/** What a workflow does, for the list: "When Bob writes, answer by SMS". */
export function sentence(f: Form, chat: string, networks: Network[]): string {
  const start = whenText(f, chat, networks);
  if (f.result === WorkflowResult.ME) return capital(start);
  const place = f.network && f.networks.length === 0 ? ` by ${labels([f.network], networks)}` : "";
  if (!startsByMessage(f)) return `${start}, write to ${chat}${place}`;
  return `When ${start}, ${f.trigger === TriggerKind.MESSAGE ? "answer" : "write"}${place}`;
}

/** The steps of a workflow as short lines. */
export function summary(w: Workflow, chat: string, networks: Network[]): { title: string; text: string }[] {
  const f = toForm(w);
  const by = f.networks.length > 0 ? "" : networks.find((n) => n.id === w.network)?.label;
  const used =
    f.networks.length > 0 && startsByMessage(f) ? "On the network they used, never on another one" : "";
  const lines = (steps: tree.Step[], start: string): { title: string; text: string }[] =>
    steps.flatMap((s) => [
      {
        title: start + (kindOf(s.kind)?.add ?? "Step"),
        text:
          (s.kind === StepKind.CALENDAR ? "Free and busy times" : titleOf(s)) +
          (s.otherwise ? ` If no: ${s.otherwise}` : ""),
      },
      ...lines(s.yes, "Then: "),
      ...lines(s.no, "Else: "),
      ...lines(s.again, `At most ${s.times} times: `),
    ]);
  const end = {
    [WorkflowResult.ME]: { title: "Write to you", text: "Nobody else sees it" },
    [WorkflowResult.DRAFT]: { title: "Save a draft", text: "You send it" },
    [WorkflowResult.UNSPECIFIED]: f.auto
      ? {
          title: "Send it",
          text: used || (by ? `By ${by}, without a question to you` : "Without a question to you"),
        }
      : { title: "Ask you, then send it", text: used || (by ? `By ${by}` : "") },
  };
  return [
    { title: "When", text: capital(whenText(f, chat, networks)) },
    ...lines(f.steps, ""),
    { title: "Write a message", text: w.instructions },
    end[f.result],
  ];
}

/** A fixed part of the workflow, a step such as "step:2/no/0", or a place for a new step such as "add:2/no". */
type Selected = string;

const titles: Record<Selected, string> = {
  when: "When",
  write: "Write a message",
  ask: "You",
  send: "Send",
};

/** Draws the steps of a workflow. A click on a step opens its options. */
export function WorkflowEditor(props: {
  start: Form;
  chats: Chat[];
  networks: Network[];
  /** True when the page belongs to one chat. */
  fixed?: boolean;
  onClose: () => void;
}) {
  const t = useTheme();
  const [form, setForm] = useState(props.start);
  const [saved, setSaved] = useState(props.start);
  const [selected, setSelected] = useState<Selected>("when");
  const [width, setWidth] = useState(0);
  // The hint shows only after a click on "Save".
  const [tried, setTried] = useState(false);
  const { run, error, busy } = useAction();
  const { models, inUse } = useModels();
  const wide = width >= 860;
  const roomy = width >= 1000;
  const [aside, options] = roomy ? [200, 360] : [160, 310];
  // Two quick changes must not lose one of them.
  const set = (change: Partial<Form>) => setForm((old) => ({ ...old, ...change }));
  const chat = props.chats.find((c) => chatKey(c) === form.chat);
  const open = form.chat === anyone;
  const who = open ? "the person who writes" : (chat?.title ?? "the person");
  const networks = props.networks.filter(
    (n) => chat?.target.case === "personId" && chat.networks.includes(n.id),
  );
  const by = networks.find((n) => n.id === form.network)?.label;
  const from = minutesOfDay(form.from);
  const to = minutesOfDay(form.to);
  const min = Number(form.min);
  const max = Number(form.max);
  const silence = Number(form.silence);
  const onMessage = startsByMessage(form);
  // A workflow that reads many chats has no chat to write to.
  const onlyMe = open && !onMessage;
  const result = onlyMe ? WorkflowResult.ME : form.result;
  const sends = result === WorkflowResult.UNSPECIFIED;
  // An answer goes where the person wrote.
  const used = onMessage && form.networks.length > 0;
  const wrong = tree.problem(form.steps);
  // The first thing that is missing, and the step that has it.
  const missing: [Selected, string] | undefined = !form.name.trim()
    ? ["when", "Give the workflow a name."]
    : !form.chat
      ? ["when", "Select a chat."]
      : form.trigger === TriggerKind.UNSPECIFIED &&
          !(min > 0 && max >= min && from !== undefined && to !== undefined)
        ? ["when", "Enter the times."]
        : form.trigger === TriggerKind.NO_ANSWER && !(silence > 0)
          ? ["when", "Enter the time without an answer."]
          : form.trigger === TriggerKind.SET_TIME &&
              ((minutesOfDay(form.at.time) ?? 1440) >= 1440 || !validDay(form.at))
            ? ["when", "Enter the time and the day."]
            : open && onMessage && form.networks.length === 0
              ? ["when", "Select a network."]
              : open && onMessage && !form.sender.trim() && !form.about.trim()
                ? ["when", "Tell who writes, or what the message is about."]
                : wrong
                  ? [`step:${wrong[0]}`, wrong[1]]
                  : !form.instructions.trim()
                    ? ["write", "Tell the LLM what to write."]
                    : undefined;
  const changed = JSON.stringify(form) !== JSON.stringify(saved);
  const [kind, id] = form.chat.split("/");
  const save = () => {
    setTried(true);
    if (missing) return setSelected(missing[0]);
    void run(async () => {
      const { workflow } = await api.saveWorkflow({
        workflow: {
          id: form.id,
          name: form.name,
          target: open ? { case: undefined } : { case: kind as "personId", value: id ?? "" },
          network: form.network,
          instructions: form.instructions,
          minInterval: durationFromMs((min || 6) * hour),
          maxInterval: durationFromMs((max || 8) * hour),
          // The set time is the only limit of a workflow at a set time.
          windowStartMinute: form.trigger === TriggerKind.SET_TIME ? 0 : (from ?? 0),
          windowEndMinute: form.trigger === TriggerKind.SET_TIME ? 1440 : (to ?? 1440),
          timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
          autoSend: form.auto,
          enabled: form.enabled,
          plan: {
            trigger: form.trigger,
            about: onMessage ? form.about.trim() : "",
            sender: open && onMessage ? form.sender.trim() : "",
            networks: open || onMessage ? form.networks : [],
            result,
            at:
              form.trigger === TriggerKind.SET_TIME
                ? {
                    minute: minutesOfDay(form.at.time) ?? 0,
                    weekdays: form.at.yearly ? [] : form.at.days,
                    month: form.at.yearly ? form.at.month : 0,
                    day: form.at.yearly ? Number(form.at.day) : 0,
                  }
                : undefined,
            noAnswerAfter: durationFromMs((silence || 3) * hour),
            steps: form.steps.map(tree.fromStep),
            modelId: form.model,
            onlyNewMessage: onMessage && form.onlyNew,
          },
        },
      });
      if (workflow && !props.start.id) return props.onClose();
      setSaved(form);
    });
  };
  // A new step goes after the selected one, and always before the last message.
  const [list, at]: [tree.Place, number] = selected.startsWith("add:")
    ? [selected.slice(4), tree.listAt(form.steps, selected.slice(4)).length]
    : selected.startsWith("step:")
      ? tree.after(selected.slice(5))
      : ["", selected === "when" ? 0 : form.steps.length];
  const add = (k: StepKind) => {
    set({ steps: tree.withList(form.steps, list, (old) => old.toSpliced(at, 0, tree.newStep(k))) });
    setSelected(`step:${tree.place(list, at)}`);
  };
  const full = tree.count(form.steps) >= 20;
  const off = (k: StepKind) =>
    full ||
    (k === StepKind.MESSAGE && !sends) ||
    (k === StepKind.WAIT && onlyMe) ||
    ((k === StepKind.CONDITION || k === StepKind.REPEAT) && tree.depth(list) >= 2);
  const space = wide ? width - aside - options - 2 : width;
  const branches = form.steps.some((s) => s.kind === StepKind.CONDITION);
  const size: Size = spread(large, branches) <= space - 12 ? large : small;
  const node = (
    key: Selected,
    group: string,
    title: string,
    extra?: { left?: ReactNode; empty?: boolean },
  ) => (
    <Node
      key={key}
      size={size}
      group={group}
      title={title}
      left={extra?.left}
      empty={extra?.empty}
      selected={selected === key}
      onPress={() => setSelected(key)}
    />
  );
  const end = (what: Partial<Form>, to: Selected) => {
    set(what);
    setSelected(to);
  };
  const palette = (
    <Palette
      wide={wide}
      roomy={roomy}
      groups={[
        {
          title: "When",
          items: triggers.map((x) => ({
            label: x.label,
            on: form.trigger === x.value,
            run: () => end({ trigger: x.value }, "when"),
          })),
        },
        ...["AI", "Logic", "Tool"].map((title) => ({
          title,
          items: kindsOf(title).map((k) => ({ label: k.add, off: off(k.kind), run: () => add(k.kind) })),
        })),
        {
          title: "You",
          items: [
            { label: "Ask me", off: !sends, on: sends && !form.auto, run: () => end({ auto: false }, "ask") },
          ],
        },
        {
          title: "Send",
          items: results.map((x) => ({
            label: x.label,
            on: result === x.value,
            off: onlyMe && x.value !== WorkflowResult.ME,
            run: () => end({ result: x.value }, "send"),
          })),
        },
      ]}
    />
  );
  const sendTitle =
    result === WorkflowResult.ME
      ? "Write only to me"
      : result === WorkflowResult.DRAFT
        ? `Save a draft for ${who}`
        : used
          ? "On the network they used"
          : by
            ? `By ${by} to ${who}`
            : `To ${who}`;
  const graph = (
    <View style={{ paddingTop: 24, paddingBottom: 40, paddingHorizontal: 6, alignItems: "flex-start" }}>
      {node("when", "When", capital(whenText(form, who, props.networks)))}
      <Flow
        size={size}
        steps={form.steps}
        selected={selected}
        onSelect={setSelected}
        onChange={(where, what) => set({ steps: tree.change(form.steps, where, what) })}
      />
      <Arrow size={size} />
      {node("write", "AI", form.instructions || "Write a message", { empty: !form.instructions })}
      <Arrow size={size} />
      {sends && (
        <>
          {node("ask", "You", form.auto ? "It does not ask me" : "Ask me before it goes")}
          <Arrow size={size} />
        </>
      )}
      {node("send", "Send", sendTitle, {
        left: sends && !used && form.network ? <Net network={form.network} next /> : undefined,
      })}
    </View>
  );
  const where = selected.startsWith("step:") ? selected.slice(5) : "";
  const step = where ? tree.stepAt(form.steps, where) : undefined;
  const moves = tree.canMove(form.steps, where);
  const panel = (
    <View
      role="region"
      aria-label="Step"
      style={roomy ? { paddingVertical: 22, paddingHorizontal: 20, gap: 18 } : { padding: 20, gap: 16 }}
    >
      {titles[selected] && (
        <T bold size={17} heading>
          {titles[selected]}
        </T>
      )}
      {selected === "when" && (
        <>
          <Field label="Name" value={form.name} onChangeText={(name) => set({ name })} />
          {!props.fixed && (
            <Labeled title="Chat">
              <Select
                label="Chat"
                value={form.chat}
                onChange={(value) => {
                  const c = props.chats.find((x) => chatKey(x) === value);
                  set({
                    chat: value,
                    network: c?.target.case === "personId" ? (c.networks[0] ?? "") : "",
                    networks: [],
                  });
                }}
                options={[
                  ...(form.chat ? [] : [{ label: "Select a chat", value: "" }]),
                  { label: onMessage ? "Anyone" : "Many chats", value: anyone },
                  ...props.chats.map((c) => ({ label: c.title, value: chatKey(c) })),
                ]}
              />
            </Labeled>
          )}
          <Labeled title="Start">
            <Select
              label="Start"
              value={form.trigger}
              onChange={(trigger) => set({ trigger })}
              options={triggers}
            />
          </Labeled>
          {open && onMessage && (
            <Field
              label="What kind of person"
              placeholder="An estate agent"
              value={form.sender}
              onChangeText={(sender) => set({ sender })}
            />
          )}
          {open && (
            <NetworkChips
              title={onMessage ? "They write by" : "Only these networks"}
              networks={props.networks}
              selected={form.networks}
              onChange={(networks) => set({ networks })}
            />
          )}
          {!open && onMessage && networks.length > 1 && (
            <NetworkChips
              title="They write by"
              networks={networks}
              selected={form.networks.length > 0 ? form.networks : [form.network]}
              onChange={(ids) =>
                ids.length > 1
                  ? set({ networks: ids })
                  : set({ networks: [], network: ids[0] ?? form.network })
              }
            />
          )}
          {open && (
            <T size={13} muted>
              It reads only the chats that the assistant can read, and never a hidden chat.
            </T>
          )}
          {form.trigger === TriggerKind.SET_TIME && (
            <SetTimeForm at={form.at} onChange={(at) => set({ at })} />
          )}
          {form.trigger === TriggerKind.NO_ANSWER && (
            <Field
              label="Hours without an answer from you"
              value={form.silence}
              onChangeText={(v) => set({ silence: v })}
            />
          )}
          {onMessage && (
            <Field
              label="Only when the message is about"
              placeholder="Empty: each message"
              value={form.about}
              onChangeText={(about) => set({ about })}
            />
          )}
          {form.trigger === TriggerKind.UNSPECIFIED && (
            <>
              <Row wrap={false}>
                <Field label="Shortest time (hours)" value={form.min} onChangeText={(v) => set({ min: v })} />
                <Field label="Longest time (hours)" value={form.max} onChangeText={(v) => set({ max: v })} />
              </Row>
              <Row wrap={false}>
                <Field label="Not before" value={form.from} onChangeText={(v) => set({ from: v })} />
                <Field label="Not after" value={form.to} onChangeText={(v) => set({ to: v })} />
              </Row>
            </>
          )}
        </>
      )}
      {step && (
        <StepForm
          key={where}
          step={step}
          up={moves.up}
          down={moves.down}
          onChange={(what) => set({ steps: tree.change(form.steps, where, what) })}
          onMove={(by) => {
            const [steps, to] = tree.move(form.steps, where, by);
            set({ steps });
            setSelected(`step:${to}`);
          }}
          onRemove={() => {
            set({ steps: tree.remove(form.steps, where) });
            setSelected("write");
          }}
        />
      )}
      {selected.startsWith("add:") && <T muted>Select a step in the list of steps. It goes here.</T>}
      {selected === "write" && (
        <>
          <Field
            label="Instructions for the LLM"
            multiline
            value={form.instructions}
            onChangeText={(instructions) => set({ instructions })}
            style={{ minHeight: 110 }}
          />
          <Labeled title="Model">
            <Select
              label="Model"
              value={form.model}
              onChange={(model) => set({ model })}
              options={[
                { label: inUse ? `In use: ${inUse.name}` : "The model in use", value: "" },
                ...models.map((m) => ({ label: m.name, value: m.id })),
                ...(form.model && !models.some((m) => m.id === form.model)
                  ? [{ label: "A deleted model", value: form.model }]
                  : []),
              ]}
            />
          </Labeled>
          {onMessage && (
            <Labeled title="It reads">
              <Segments
                value={form.onlyNew}
                onChange={(onlyNew) => set({ onlyNew })}
                options={[
                  { label: "The chat", value: false },
                  { label: "The new message", value: true },
                ]}
              />
            </Labeled>
          )}
          <T size={13} muted>
            {onlyMe
              ? "The LLM reads the messages since the last run, of one day at least and seven days at most."
              : form.onlyNew && onMessage
                ? "The LLM reads only the message that starts the workflow, and the answers to it."
                : `The LLM reads the last 200 messages of this chat${used ? ", and only those of the network they used" : by ? `, and only those of ${by}` : ""}.`}{" "}
            It can also decide that there is nothing to say.
          </T>
        </>
      )}
      {selected === "ask" && (
        <>
          <Segments
            value={form.auto}
            onChange={(auto) => set({ auto })}
            options={[
              { label: "Ask me first", value: false },
              { label: "Send alone", value: true },
            ]}
          />
          <T size={14} muted={!form.auto}>
            {form.auto
              ? open
                ? "The LLM writes in your name, and you do not see the message before it leaves. It still asks you about a code, a password, or money, and before the first message to a new person."
                : "The LLM writes in your name, and you do not see the message before it leaves."
              : "The message waits for you in Workflows and in the chat of the assistant."}
          </T>
        </>
      )}
      {selected === "send" && (
        <Labeled title="Where the text goes">
          <Select
            label="Result"
            value={result}
            onChange={(to) => set({ result: to })}
            options={onlyMe ? results.filter((x) => x.value === WorkflowResult.ME) : results}
          />
        </Labeled>
      )}
      {selected === "send" && result === WorkflowResult.ME && (
        <T muted>The text comes in the chat of the assistant, with a notification. Nobody else sees it.</T>
      )}
      {selected === "send" && result === WorkflowResult.DRAFT && (
        <T muted>The text goes in the message field of the chat. It leaves only when you send it.</T>
      )}
      {selected === "send" && used && result !== WorkflowResult.ME && (
        <T muted>The answer goes on the network they used, and never on another one.</T>
      )}
      {selected === "send" &&
        !used &&
        result !== WorkflowResult.ME &&
        (networks.length > 0 ? (
          <Labeled title="Network">
            <Row>
              {networks.map((n) => (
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
          </Labeled>
        ) : (
          <T muted>
            {chat ? "Each person of the team gets it on their own network." : "Select a chat first."}
          </T>
        ))}
    </View>
  );
  const state = `${form.enabled ? "On" : "Off"}. ${resultText({ ...form, result })}`;
  // Two branches can need more space than the screen has.
  const sheet = (
    <ScrollView horizontal contentContainerStyle={{ flexGrow: 1, justifyContent: "center" }}>
      {graph}
    </ScrollView>
  );
  const behind = mix(t.surface, t.panel, 0.5);
  return (
    <View style={{ flex: 1 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      <Header title={form.name || "New workflow"} subtitle={state} onBack={props.onClose}>
        {form.id !== "" && !changed && !(open && onMessage) && (
          <Button
            icon={Play}
            label="Run now"
            disabled={busy}
            onPress={() =>
              void run(() => api.runWorkflow({ workflowId: form.id })).then((ok) => ok && props.onClose())
            }
          />
        )}
        <Button
          kind="solid"
          label="Save workflow"
          disabled={busy || (!changed && form.id !== "")}
          onPress={save}
        />
      </Header>
      {(error !== "" || (tried && missing)) && (
        <View style={{ paddingHorizontal: 20, paddingVertical: 8 }}>
          <ErrorText text={error || missing?.[1]} />
        </View>
      )}
      {/* A page for the wrong width would lose a field that the user fills in now. */}
      {width > 0 &&
        (wide ? (
          <View style={{ flex: 1, flexDirection: "row" }}>
            <ScrollView
              style={{
                flexGrow: 0,
                width: aside,
                borderRightWidth: 1,
                borderColor: t.line,
                backgroundColor: t.panel,
              }}
            >
              {palette}
            </ScrollView>
            <ScrollView style={{ flex: 1, backgroundColor: behind }}>{sheet}</ScrollView>
            <ScrollView style={{ flexGrow: 0, width: options, borderLeftWidth: 1, borderColor: t.line }}>
              {panel}
            </ScrollView>
          </View>
        ) : (
          <ScrollView style={{ flex: 1 }}>
            {palette}
            <View style={{ borderBottomWidth: 1, borderColor: t.line, backgroundColor: behind }}>
              {sheet}
            </View>
            {panel}
          </ScrollView>
        ))}
    </View>
  );
}

type Item = { label: string; on?: boolean; off?: boolean; run: () => void };

function Palette(props: {
  wide: boolean;
  /** The column is wide enough for each text on one line. */
  roomy: boolean;
  groups: { title: string; items: Item[] }[];
}) {
  return (
    <View
      role="group"
      aria-label="Steps"
      style={{
        paddingHorizontal: props.roomy ? 16 : 12,
        paddingVertical: props.roomy ? 18 : 12,
        gap: 14,
        flexDirection: props.wide ? "column" : "row",
        flexWrap: "wrap",
      }}
    >
      {props.groups.map((g) => (
        <View key={g.title} style={{ gap: 6 }}>
          <T size={13} muted>
            {g.title}
          </T>
          {g.items.map((i) => (
            <PaletteItem key={i.label} {...i} high={props.roomy} />
          ))}
        </View>
      ))}
    </View>
  );
}

function PaletteItem(props: Item & { high: boolean }) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={props.label}
      aria-pressed={props.on}
      disabled={props.off}
      onPress={props.run}
      style={({ pressed, hovered }: Press) => ({
        minHeight: props.high ? 44 : 40,
        justifyContent: "center",
        paddingHorizontal: 12,
        borderRadius: 12,
        borderWidth: 1,
        borderColor: props.on ? t.ink : t.line,
        opacity: props.off ? 0.5 : 1,
        backgroundColor: pressed ? t.pressed : hovered ? t.hover : t.surface,
      })}
    >
      <T size={14} weight="medium">
        {props.label}
      </T>
    </Pressable>
  );
}
