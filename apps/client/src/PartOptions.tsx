import type { ReactNode } from "react";
import { type Chat, type Network, OnFailure, TriggerKind, WorkflowResult } from "./gen/tutti/v1/tutti_pb";
import { Bot, Pencil, Send } from "./icons";
import { Button, Card, Chip, Field, Row, Segments, Select, SwitchRow, T } from "./kit";
import { useModels } from "./Models";
import { chatKey } from "./prefs";
import { Labeled, StepForm, WaitButton } from "./StepForm";
import * as tree from "./steps";
import { useTheme } from "./theme";
import { NetworkChips, SetTimeForm } from "./WhenForm";
import {
  answersThere,
  anyone,
  type Form,
  resultOf,
  type Selected,
  startsByMessage,
  writesOnlyToMe,
  writeTitle,
} from "./workflow";

export const triggers = [
  { label: "Message arrives", value: TriggerKind.MESSAGE },
  { label: "No answer after…", value: TriggerKind.NO_ANSWER },
  { label: "At a set time", value: TriggerKind.SET_TIME },
  { label: "At random times", value: TriggerKind.UNSPECIFIED },
];

export const results = [
  { label: "Send a message", value: WorkflowResult.UNSPECIFIED, about: "To the chat", icon: Send },
  { label: "Save a draft", value: WorkflowResult.DRAFT, about: "You send it", icon: Pencil },
  { label: "Write only to me", value: WorkflowResult.ME, about: "Nobody else sees it", icon: Bot },
];

type Shared = {
  form: Form;
  set: (change: Partial<Form>) => void;
  chats: Chat[];
  networks: Network[];
};

/** The networks of the person that the workflow is for. A team has none, because each member has its own. */
function networksOf({ form, chats, networks }: Shared): Network[] {
  const chat = chats.find((c) => chatKey(c) === form.chat);
  if (chat?.target.case !== "personId") return [];
  return networks.filter((n) => chat.networks.includes(n.id));
}

/** The name of a part of the workflow. A step has its name in its own form. */
export function titleOfPart(selected: Selected, form: Form): string | undefined {
  if (selected.startsWith("add:")) return "Add a step";
  return { when: "When", write: writeTitle(form), ask: "Ask me", send: "Send" }[selected];
}

/** The options of the selected part of a workflow. */
export function PartOptions(
  props: Shared & {
    selected: Selected;
    onSelect: (to: Selected) => void;
    /** The selected step does not exist now. */
    onRemoved: () => void;
    /** The page belongs to one chat. */
    fixed?: boolean;
    /** The list of a phone has no place to add a step to a repeat. */
    addsInside?: boolean;
    /** Adds the step that waits for an answer at the selected place. */
    onWait?: () => void;
    onTalk?: () => void;
  },
): ReactNode {
  const { selected, onSelect, onRemoved, fixed, addsInside, onWait, onTalk, ...shared } = props;
  switch (selected) {
    case "when":
      return (
        <>
          <WhenOptions {...shared} fixed={fixed} />
          {onWait && <WaitButton onPress={onWait} />}
          {onTalk && (
            <Row>
              <Button space="roomy" label="Tell the assistant" onPress={onTalk} />
            </Row>
          )}
        </>
      );
    case "write":
      return (
        <>
          <WriteOptions {...shared} />
          {onWait && <WaitButton onPress={onWait} />}
        </>
      );
    case "ask":
      return <AskOptions {...shared} />;
    case "send":
      return <SendOptions {...shared} />;
  }
  if (selected.startsWith("add:"))
    return (
      <>
        <T muted>Select a step in the list of steps. It goes here.</T>
        {onWait && <WaitButton onPress={onWait} />}
      </>
    );
  return (
    <StepOptions
      {...shared}
      at={selected.slice(5)}
      addsInside={addsInside}
      onSelect={onSelect}
      onRemoved={onRemoved}
      onWait={onWait}
    />
  );
}

function StepOptions(
  props: Shared & {
    at: tree.Place;
    addsInside?: boolean;
    onSelect: (to: Selected) => void;
    onRemoved: () => void;
    onWait?: () => void;
  },
) {
  const { form, set, at, onSelect } = props;
  const step = tree.stepAt(form.steps, at);
  if (!step) return null;
  return (
    <StepForm
      key={at}
      step={step}
      {...tree.canMove(form.steps, at)}
      onChange={(what) => set({ steps: tree.change(form.steps, at, what) })}
      onMove={(by) => {
        const [steps, to] = tree.move(form.steps, at, by);
        set({ steps });
        onSelect(`step:${to}`);
      }}
      onRemove={() => {
        set({ steps: tree.remove(form.steps, at) });
        props.onRemoved();
      }}
      onAddInside={props.addsInside ? () => onSelect(`add:${tree.place(at, "again")}`) : undefined}
      onWait={props.onWait}
    />
  );
}

function WhenOptions(props: Shared & { fixed?: boolean }) {
  const { form, set } = props;
  const open = form.chat === anyone;
  const onMessage = startsByMessage(form);
  const networks = networksOf(props);
  return (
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
            ids.length > 1 ? set({ networks: ids }) : set({ networks: [], network: ids[0] ?? form.network })
          }
        />
      )}
      {open && (
        <T size={13} muted>
          It reads only the chats that the assistant can read, and never a hidden chat.
        </T>
      )}
      {form.trigger === TriggerKind.SET_TIME && <SetTimeForm at={form.at} onChange={(at) => set({ at })} />}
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
  );
}

function WriteOptions(props: Shared) {
  const { form, set } = props;
  const { models, inUse } = useModels();
  const { scale } = useTheme();
  const known = !form.model || models.some((m) => m.id === form.model);
  // The choices show the models by name when they have space for each one.
  const few = known && models.length > 1 && models.length < 4;
  return (
    <>
      <Field
        label="What it should do"
        multiline
        resizes
        value={form.instructions}
        onChangeText={(instructions) => set({ instructions })}
        style={{ minHeight: 133, lineHeight: 21.75 * scale }}
      />
      <Labeled wide={few} title="Model">
        {few ? (
          <Segments
            fill
            high="button"
            value={form.model || inUse?.id}
            onChange={(id) => set({ model: id === inUse?.id ? "" : id })}
            options={models.map((m) => ({ label: m.name, value: m.id }))}
          />
        ) : (
          <Select
            label="Model"
            value={form.model}
            onChange={(model) => set({ model })}
            options={[
              { label: inUse ? `In use: ${inUse.name}` : "The model in use", value: "" },
              ...models.map((m) => ({ label: m.name, value: m.id })),
              ...(known ? [] : [{ label: "A deleted model", value: form.model }]),
            ]}
          />
        )}
      </Labeled>
      <Reads {...props} />
      <Labeled wide title="If it fails">
        <Segments
          fill
          high="button"
          value={form.onFailure}
          onChange={(onFailure) => set({ onFailure })}
          options={[
            { label: "Ask me", value: OnFailure.UNSPECIFIED },
            { label: "Try again", value: OnFailure.TRY_AGAIN },
            { label: "Stop", value: OnFailure.STOP },
          ]}
        />
      </Labeled>
      {form.onFailure !== OnFailure.UNSPECIFIED && (
        <T size={13} muted>
          {onFailureText[form.onFailure]}
        </T>
      )}
    </>
  );
}

const onFailureText = {
  [OnFailure.TRY_AGAIN]: "After a failure, it tries 3 times before it tells you.",
  [OnFailure.STOP]: "After a failure, the run ends.",
};

/** What the LLM can read for this workflow. */
function Reads({ form, set }: Shared) {
  const onMessage = startsByMessage(form);
  const isTeam = form.chat.startsWith("teamId");
  const note = writesOnlyToMe(form)
    ? "The LLM reads the messages since the last run, of one day at least and seven days at most."
    : form.otherChats && "With the other chats, it always asks you before a message leaves.";
  return (
    <>
      <Labeled wide title="It can use">
        <Card>
          {onMessage && (
            <SwitchRow
              title="This message"
              on={form.newMessage}
              onChange={(newMessage) => set({ newMessage })}
            />
          )}
          {onMessage && (
            <SwitchRow
              title="Earlier messages"
              subtitle={isTeam ? "In this team" : "With this person"}
              on={form.earlier}
              onChange={(earlier) => set({ earlier })}
            />
          )}
          <SwitchRow
            title="Free and busy times"
            on={form.calendar}
            onChange={(calendar) => set({ calendar })}
          />
          {!isTeam && !writesOnlyToMe(form) && (
            <SwitchRow
              title="Other chats"
              on={form.otherChats}
              onChange={(otherChats) => set({ otherChats })}
            />
          )}
        </Card>
      </Labeled>
      {note && (
        <T size={13} muted>
          {note}
        </T>
      )}
    </>
  );
}

function AskOptions({ form, set }: Shared) {
  const open = form.chat === anyone;
  return (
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
  );
}

function SendOptions(props: Shared) {
  const { form, set } = props;
  const result = resultOf(form);
  return (
    <>
      <Labeled title="Where the text goes">
        <Select
          label="Result"
          value={result}
          onChange={(to) => set({ result: to })}
          options={writesOnlyToMe(form) ? results.filter((x) => x.value === WorkflowResult.ME) : results}
        />
      </Labeled>
      {result === WorkflowResult.ME && (
        <T muted>The text comes in the chat of the assistant, with a notification. Nobody else sees it.</T>
      )}
      {result === WorkflowResult.DRAFT && (
        <T muted>The text goes in the message field of the chat. It leaves only when you send it.</T>
      )}
      {result !== WorkflowResult.ME && <Way {...props} />}
    </>
  );
}

/** The network of the message. */
function Way(props: Shared) {
  const { form, set } = props;
  const networks = networksOf(props);
  if (answersThere(form)) {
    return <T muted>The answer goes on the network they used, and never on another one.</T>;
  }
  if (networks.length === 0) {
    return (
      <T muted>
        {form.chat ? "Each person of the team gets it on their own network." : "Select a chat first."}
      </T>
    );
  }
  return (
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
  );
}
