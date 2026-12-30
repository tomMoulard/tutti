import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import { type ReactNode, useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { api, useAction } from "./api";
import {
  type Chat,
  type Network,
  StepKind,
  TriggerKind,
  type Workflow,
  type WorkflowStep,
} from "./gen/tutti/v1/tutti_pb";
import { Close, Down, type Icon, Play, Up } from "./icons";
import { useModels } from "./Models";
import { chatKey } from "./prefs";
import { mix, useTheme } from "./theme";
import { clock, minutesOfDay } from "./time";
import {
  Button,
  Chip,
  ErrorText,
  Field,
  Header,
  IconButton,
  Net,
  type Press,
  Row,
  Segments,
  Select,
  T,
} from "./ui";

type Step = Pick<WorkflowStep, "kind" | "text" | "otherwise">;

export type Form = {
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
  trigger: TriggerKind;
  about: string;
  /** Hours without an answer. */
  silence: string;
  steps: Step[];
  /** Empty means the model in use. */
  model: string;
  onlyNew: boolean;
};

const hour = 3600_000;
export const hours = (d: Workflow["minInterval"], other: number) => (d ? durationMs(d) / hour : other);

export const newForm = (chat?: Chat): Form => ({
  id: "",
  name: "",
  chat: chat ? chatKey(chat) : "",
  network: chat?.target.case === "personId" ? (chat.networks[0] ?? "") : "",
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
    trigger: w.plan?.trigger ?? TriggerKind.UNSPECIFIED,
    about: w.plan?.about ?? "",
    silence: String(hours(w.plan?.noAnswerAfter, 3)),
    steps: (w.plan?.steps ?? []).map(({ kind, text, otherwise }) => ({ kind, text, otherwise })),
    model: w.plan?.modelId ?? "",
    onlyNew: w.plan?.onlyNewMessage ?? false,
  };
}

const kinds: { kind: StepKind; add: string; group: string; label: string; example: string }[] = [
  {
    kind: StepKind.FIND,
    add: "Read and find",
    group: "AI",
    label: "What to find",
    example: "The date and the address",
  },
  {
    kind: StepKind.CONDITION,
    add: "Yes or no",
    group: "AI",
    label: "Question",
    example: "Is there a date?",
  },
  {
    kind: StepKind.WEB,
    add: "Web request",
    group: "Tool",
    label: "Web address",
    example: "https://example.com/weather",
  },
  {
    kind: StepKind.CALENDAR,
    add: "Look at the calendar",
    group: "Tool",
    label: "",
    example: "",
  },
];

const triggers = [
  { label: "Message arrives", value: TriggerKind.MESSAGE },
  { label: "No answer", value: TriggerKind.NO_ANSWER },
  { label: "At random times", value: TriggerKind.UNSPECIFIED },
];

function whenText(f: Form, who: string): string {
  if (f.trigger === TriggerKind.MESSAGE) return `${who} writes${f.about ? ` about ${f.about}` : ""}`;
  if (f.trigger === TriggerKind.NO_ANSWER) {
    return `I do not answer ${who} for ${f.silence} h${f.about ? ` about ${f.about}` : ""}`;
  }
  const every = f.min === f.max ? f.min : `${f.min} to ${f.max}`;
  return `Every ${every} hours, from ${f.from} to ${f.to}`;
}

/** The steps of a workflow as short lines. */
export function summary(w: Workflow, chat: string, networks: Network[]): { title: string; text: string }[] {
  const f = toForm(w);
  const by = networks.find((n) => n.id === w.network)?.label;
  return [
    { title: "When", text: whenText(f, chat) },
    ...f.steps.map((s) => ({
      title: kinds.find((k) => k.kind === s.kind)?.add ?? "Step",
      text: (s.text || "Free and busy times") + (s.otherwise ? ` If no: ${s.otherwise}` : ""),
    })),
    { title: "Write a message", text: w.instructions },
    f.auto
      ? { title: "Send it", text: by ? `By ${by}, without a question to you` : "Without a question to you" }
      : { title: "Ask you, then send it", text: by ? `By ${by}` : "" },
  ];
}

/** The calendar step needs no text. */
const isEmpty = (s: Step) => s.kind !== StepKind.CALENDAR && !s.text.trim();

type Selected = "when" | "write" | "ask" | "send" | number;

const titles = { when: "When", write: "Write a message", ask: "You", send: "Send" };

/** The boxes of the plan: their size, and the space to the box of a "no". */
type Size = { width: number; height: number; gap: number; side: number };
const large: Size = { width: 260, height: 66, gap: 20, side: 240 };
const small: Size = { width: 230, height: 56, gap: 24, side: 126 };
// With a "no" at its side, on a phone.
const narrow: Size = { width: 190, height: 56, gap: 24, side: 128 };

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
  const who = chat?.title ?? "the person";
  const networks = props.networks.filter(
    (n) => chat?.target.case === "personId" && chat.networks.includes(n.id),
  );
  const by = networks.find((n) => n.id === form.network)?.label;
  const from = minutesOfDay(form.from);
  const to = minutesOfDay(form.to);
  const min = Number(form.min);
  const max = Number(form.max);
  const silence = Number(form.silence);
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
          : form.steps.some(isEmpty)
            ? [form.steps.findIndex(isEmpty), "Complete this step."]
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
          target: { case: kind as "personId", value: id ?? "" },
          network: form.network,
          instructions: form.instructions,
          minInterval: durationFromMs((min || 6) * hour),
          maxInterval: durationFromMs((max || 8) * hour),
          windowStartMinute: from ?? 0,
          windowEndMinute: to ?? 1440,
          timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
          autoSend: form.auto,
          enabled: form.enabled,
          plan: {
            trigger: form.trigger,
            about: form.trigger === TriggerKind.UNSPECIFIED ? "" : form.about.trim(),
            noAnswerAfter: durationFromMs((silence || 3) * hour),
            steps: form.steps,
            modelId: form.model,
            onlyNewMessage: form.trigger !== TriggerKind.UNSPECIFIED && form.onlyNew,
          },
        },
      });
      if (workflow && !props.start.id) return props.onClose();
      setSaved(form);
    });
  };
  const add = (k: StepKind) => {
    // A new step goes after the selected one, and always before the message.
    const at = typeof selected === "number" ? selected + 1 : selected === "when" ? 0 : form.steps.length;
    set({ steps: form.steps.toSpliced(at, 0, { kind: k, text: "", otherwise: "" }) });
    setSelected(at);
  };
  const branches = form.steps.some((s) => s.kind === StepKind.CONDITION);
  const space = wide ? width - aside - options - 2 : width;
  const spread = (x: Size) => x.width + (branches ? x.gap + x.side : 0);
  const size = [large, small].find((x) => spread(x) <= space - 12) ?? narrow;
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
  const palette = (
    <Palette
      form={form}
      full={form.steps.length >= 10}
      onTrigger={(trigger) => {
        set({ trigger });
        setSelected("when");
      }}
      onAdd={add}
      wide={wide}
      roomy={roomy}
    />
  );
  const arrowAfter = (step: number) => (
    <Arrow label={form.steps[step]?.kind === StepKind.CONDITION ? "yes" : undefined} />
  );
  const graph = (
    // The boxes and the boxes of "no" at their side are in the middle together.
    <View style={{ width: spread(size), alignSelf: "center", paddingTop: 24, paddingBottom: 40 }}>
      <View style={{ width: size.width, alignItems: "center" }}>
        {node("when", "When", whenText(form, who))}
        {form.steps.map((s, i) => {
          const k = kinds.find((x) => x.kind === s.kind);
          const title = s.text || (k?.add ?? "");
          return (
            // The place is the only name of a step.
            <View key={i} style={{ alignItems: "center" }}>
              {arrowAfter(i - 1)}
              {s.kind === StepKind.CONDITION ? (
                <Condition
                  size={size}
                  title={title}
                  empty={isEmpty(s)}
                  otherwise={s.otherwise}
                  selected={selected === i}
                  onPress={() => setSelected(i)}
                />
              ) : (
                node(i, k?.group ?? "", title, { empty: isEmpty(s) })
              )}
            </View>
          );
        })}
        {arrowAfter(form.steps.length - 1)}
        {node("write", "AI", form.instructions || "Write a message", { empty: !form.instructions })}
        <Arrow />
        {node("ask", "You", form.auto ? "It does not ask me" : "Ask me before it goes")}
        <Arrow />
        {node("send", "Send", by ? `By ${by} to ${who}` : `To ${who}`, {
          left: form.network ? <Net network={form.network} next /> : undefined,
        })}
      </View>
    </View>
  );
  const step = typeof selected === "number" ? form.steps[selected] : undefined;
  const panel = (
    <View
      role="region"
      aria-label="Step"
      style={roomy ? { paddingVertical: 22, paddingHorizontal: 20, gap: 18 } : { padding: 20, gap: 16 }}
    >
      {typeof selected !== "number" && (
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
                  set({ chat: value, network: c?.target.case === "personId" ? (c.networks[0] ?? "") : "" });
                }}
                options={[
                  ...(form.chat ? [] : [{ label: "Select a chat", value: "" }]),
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
          {form.trigger === TriggerKind.NO_ANSWER && (
            <Field
              label="Hours without an answer from you"
              value={form.silence}
              onChangeText={(v) => set({ silence: v })}
            />
          )}
          {form.trigger !== TriggerKind.UNSPECIFIED && (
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
      {step && typeof selected === "number" && (
        <StepForm
          key={selected}
          step={step}
          at={selected}
          count={form.steps.length}
          onChange={(change) => set({ steps: form.steps.with(selected, { ...step, ...change }) })}
          onMove={(by) => {
            set({ steps: form.steps.toSpliced(selected, 1).toSpliced(selected + by, 0, step) });
            setSelected(selected + by);
          }}
          onRemove={() => {
            set({ steps: form.steps.toSpliced(selected, 1) });
            setSelected("write");
          }}
        />
      )}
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
          {form.trigger !== TriggerKind.UNSPECIFIED && (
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
            {form.onlyNew && form.trigger !== TriggerKind.UNSPECIFIED
              ? "The LLM reads only the message that starts the workflow."
              : `The LLM reads the last 200 messages of this chat${by ? `, and only those of ${by}` : ""}.`}{" "}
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
              ? "The LLM writes in your name, and you do not see the message before it leaves."
              : "The message waits for you in Workflows and in the chat of the assistant."}
          </T>
        </>
      )}
      {selected === "send" &&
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
  const state = `${form.enabled ? "On" : "Off"}. ${form.auto ? "Sends on its own." : "Asks you first."}`;
  return (
    <View style={{ flex: 1 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      <Header title={form.name || "New workflow"} subtitle={state} onBack={props.onClose}>
        {form.id !== "" && !changed && (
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
            <ScrollView style={{ flex: 1, backgroundColor: mix(t.surface, t.panel, 0.5) }}>
              {graph}
            </ScrollView>
            <ScrollView style={{ flexGrow: 0, width: options, borderLeftWidth: 1, borderColor: t.line }}>
              {panel}
            </ScrollView>
          </View>
        ) : (
          <ScrollView style={{ flex: 1 }}>
            {palette}
            <View
              style={{
                borderBottomWidth: 1,
                borderColor: t.line,
                backgroundColor: mix(t.surface, t.panel, 0.5),
              }}
            >
              {graph}
            </View>
            {panel}
          </ScrollView>
        ))}
    </View>
  );
}

function Labeled(props: { title: string; children: ReactNode }) {
  return (
    <View style={{ gap: 6, alignItems: "flex-start" }}>
      <T size={14} weight="medium">
        {props.title}
      </T>
      {props.children}
    </View>
  );
}

function StepForm(props: {
  step: Step;
  at: number;
  count: number;
  onChange: (s: Partial<Step>) => void;
  onMove: (by: number) => void;
  onRemove: () => void;
}) {
  const { step: s, at } = props;
  const k = kinds.find((x) => x.kind === s.kind);
  const button = (label: string, icon: Icon, onPress: () => void, disabled = false) => (
    <IconButton label={label} icon={icon} size={38} disabled={disabled} onPress={onPress} />
  );
  return (
    <>
      <View style={{ flexDirection: "row", alignItems: "center" }}>
        <View style={{ flex: 1 }}>
          <T bold size={17} heading>
            {k?.add}
          </T>
        </View>
        {button("Move the step up", Up, () => props.onMove(-1), at === 0)}
        {button("Move the step down", Down, () => props.onMove(1), at === props.count - 1)}
        {button("Remove the step", Close, props.onRemove)}
      </View>
      {s.kind === StepKind.CALENDAR ? (
        <T size={14} muted>
          The LLM gets your free and busy times of the next 14 days, and never the name of an event. If Tutti
          cannot read your calendar, the workflow stops.
        </T>
      ) : (
        <Field
          autoFocus
          label={k?.label ?? "Text"}
          placeholder={k?.example}
          autoCapitalize={s.kind === StepKind.WEB ? "none" : "sentences"}
          value={s.text}
          onChangeText={(text) => props.onChange({ text })}
        />
      )}
      {s.kind === StepKind.CONDITION && (
        <>
          <Field
            label="If no, what to write"
            placeholder="Empty: stop here"
            value={s.otherwise}
            onChangeText={(otherwise) => props.onChange({ otherwise })}
          />
          <T size={13} muted>
            After "no", the workflow does not do the next steps.
          </T>
        </>
      )}
      {s.kind === StepKind.WEB && (
        <T size={13} muted>
          Tutti loads this address, and the LLM can use its text. The address does not get your messages.
        </T>
      )}
    </>
  );
}

function Palette(props: {
  form: Form;
  full: boolean;
  wide: boolean;
  /** The column is wide enough for each text on one line. */
  roomy: boolean;
  onTrigger: (t: TriggerKind) => void;
  onAdd: (k: StepKind) => void;
}) {
  const group = (title: string, items: { label: string; on?: boolean; off?: boolean; run: () => void }[]) => (
    <View style={{ gap: 6 }}>
      <T size={13} muted>
        {title}
      </T>
      {items.map((i) => (
        <PaletteItem key={i.label} {...i} high={props.roomy} />
      ))}
    </View>
  );
  const add = (name: string) =>
    kinds
      .filter((k) => k.group === name)
      .map((k) => ({ label: k.add, off: props.full, run: () => props.onAdd(k.kind) }));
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
      {group(
        "When",
        triggers.map((x) => ({
          label: x.label,
          on: props.form.trigger === x.value,
          run: () => props.onTrigger(x.value),
        })),
      )}
      {group("AI", add("AI"))}
      {group("Tool", add("Tool"))}
    </View>
  );
}

function PaletteItem(props: { label: string; on?: boolean; off?: boolean; high: boolean; run: () => void }) {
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

/** The line from one box to the next one. Its head touches the box. */
function Arrow(props: { label?: string }) {
  const t = useTheme();
  return (
    <View style={{ alignItems: "center" }}>
      <View style={{ width: 2, height: 39, backgroundColor: t.muted }} />
      <Head />
      {props.label && (
        <T size={13} muted style={{ position: "absolute", left: 16, top: 12 }}>
          {props.label}
        </T>
      )}
    </View>
  );
}

function Head(props: { right?: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 0,
        height: 0,
        borderLeftWidth: 4.5,
        borderRightWidth: 4.5,
        borderTopWidth: 7,
        borderLeftColor: "transparent",
        borderRightColor: "transparent",
        borderTopColor: t.muted,
        // The turn is around the middle, so the shape moves by half of the difference.
        ...(props.right && { marginHorizontal: -1, transform: [{ rotate: "-90deg" }] }),
      }}
    />
  );
}

/** The two lines of text of a box: what kind of step it is, and what it does. */
function BoxText(props: { group: string; title: string }) {
  return (
    <View style={{ flex: 1, minWidth: 0 }}>
      <T size={13} muted lines={1}>
        {props.group}
      </T>
      <T weight="medium" lines={2}>
        {props.title}
      </T>
    </View>
  );
}

function Node(props: {
  size: Size;
  group: string;
  title: string;
  left?: ReactNode;
  empty?: boolean;
  selected: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { size } = props;
  return (
    <Pressable
      role="button"
      aria-label={`${props.group}: ${props.title}`}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ hovered }: Press) => ({
        width: size.width,
        minHeight: size.height,
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        // The text does not move when the border changes.
        paddingHorizontal: props.selected ? 13 : 14,
        paddingVertical: 8,
        borderRadius: 14,
        borderWidth: props.selected ? 2 : 1,
        borderStyle: props.empty ? "dashed" : "solid",
        borderColor: props.selected ? t.ink : t.edge,
        backgroundColor: hovered ? t.soft : t.surface,
      })}
    >
      {props.left}
      <BoxText group={props.group} title={props.title} />
    </Pressable>
  );
}

/** inset: the space to the edge of the complete shape, the same at each side. */
function Diamond(props: { width: number; height: number; color: string; inset?: number }) {
  const { width, height, color, inset = 0 } = props;
  const middleToSide = (width * height) / (2 * Math.hypot(width, height));
  // A square on its corner has this side.
  const square = height / Math.SQRT2;
  return (
    <View
      style={{
        position: "absolute",
        width: square,
        height: square,
        transform: [{ scale: 1 - inset / middleToSide }, { scaleX: width / height }, { rotate: "45deg" }],
        backgroundColor: color,
      }}
    />
  );
}

/** A question. "No" goes to the side, and "yes" goes down. */
function Condition(props: {
  size: Size;
  title: string;
  empty: boolean;
  otherwise: string;
  selected: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { size } = props;
  const height = 94;
  // The diamond is less wide than the boxes when they have enough space.
  const width = Math.min(size.width, 220);
  const beside = (size.width - width) / 2 + size.gap;
  return (
    <View style={{ width: size.width, alignItems: "center" }}>
      <Pressable
        role="button"
        aria-label={`Question: ${props.title}`}
        aria-pressed={props.selected}
        onPress={props.onPress}
        style={{ width, height, alignItems: "center", justifyContent: "center" }}
      >
        {props.selected && <Diamond width={width} height={height} color={t.ink} />}
        <Diamond width={width} height={height} color={t.tile} inset={props.selected ? 2 : 0} />
        <T weight="medium" lines={2} style={{ maxWidth: width * 0.62, textAlign: "center" }}>
          {props.title}
        </T>
      </Pressable>
      {/* The side branch does not move the center line. */}
      <View
        style={{
          position: "absolute",
          left: size.width - (size.width - width) / 2,
          top: (height - size.height) / 2,
          width: beside + size.side,
          minHeight: size.height,
          flexDirection: "row",
          alignItems: "center",
        }}
      >
        <View style={{ width: beside, flexDirection: "row", alignItems: "center" }}>
          <T
            size={13}
            muted
            style={{ position: "absolute", left: 0, right: 0, bottom: 7, textAlign: "center" }}
          >
            no
          </T>
          <View style={{ flex: 1, height: 2, backgroundColor: t.muted }} />
          <Head right />
        </View>
        <View
          style={{
            width: size.side,
            minHeight: size.height,
            justifyContent: "center",
            paddingHorizontal: 14,
            paddingVertical: 8,
            borderRadius: 14,
            borderWidth: 1,
            borderColor: t.edge,
            backgroundColor: t.surface,
          }}
        >
          <View style={{ flexDirection: "row" }}>
            <BoxText group={props.otherwise ? "AI" : "End"} title={props.otherwise || "Stop"} />
          </View>
        </View>
      </View>
    </View>
  );
}
