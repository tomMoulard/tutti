import type { ReactNode } from "react";
import { View } from "react-native";
import { StepKind } from "./gen/tutti/v1/tutti_pb";
import {
  Agent,
  Calendar,
  Clock,
  Close,
  Code,
  Down,
  Find,
  Globe,
  type Icon,
  IfElse,
  Mic,
  Phone,
  Picture,
  Plus,
  Repeat,
  Up,
  Video,
  Write,
} from "./icons";
import { Button, CodeField, Field, IconButton, Row, Segments, T } from "./kit";
import { factOf, stillNo } from "./question";
import { StepFile } from "./StepFile";
import { type Step, sendsFile, writesToChat } from "./steps";

const kinds: {
  kind: StepKind;
  add: string;
  /** What it is for, in the sheet of the steps. */
  about: string;
  icon: Icon;
  group: string;
  label: string;
  example: string;
}[] = [
  {
    kind: StepKind.FIND,
    add: "Read and find",
    about: "A date, an address, a price",
    icon: Find,
    group: "AI",
    label: "What to find",
    example: "The date and the address",
  },
  {
    kind: StepKind.MESSAGE,
    add: "Write a message",
    about: "A draft for you, or to send",
    icon: Write,
    group: "AI",
    label: "What to write",
    example: "Ask them for a date",
  },
  {
    kind: StepKind.AGENT,
    add: "Run an agent",
    about: "It works on a task by itself",
    icon: Agent,
    group: "AI",
    label: "The task",
    example: "Read https://example.com/prices and find the lowest price",
  },
  {
    kind: StepKind.CONDITION,
    add: "If, else",
    about: "If something is true do this, else do that",
    icon: IfElse,
    group: "Logic",
    label: "Question",
    example: "Is there a date?",
  },
  {
    kind: StepKind.REPEAT,
    add: "Repeat",
    about: "Do steps again, with a limit",
    icon: Repeat,
    group: "Logic",
    label: "Repeat until",
    example: "Is there a date?",
  },
  {
    kind: StepKind.WAIT,
    add: "Wait for an answer",
    about: "Go on when they write",
    icon: Clock,
    group: "Logic",
    label: "",
    example: "",
  },
  {
    kind: StepKind.CALENDAR,
    add: "Calendar",
    about: "Free and busy times",
    icon: Calendar,
    group: "Tool",
    label: "",
    example: "",
  },
  {
    kind: StepKind.WEB,
    add: "Web request",
    about: "Read a page of the web",
    icon: Globe,
    group: "Tool",
    label: "Web address",
    example: "https://example.com/weather",
  },
  {
    kind: StepKind.CODE,
    add: "Run code",
    about: "JavaScript, alone in a sandbox",
    icon: Code,
    group: "Tool",
    label: "",
    example: "",
  },
  {
    kind: StepKind.PICTURE,
    add: "Send a picture",
    about: "The same one each time",
    icon: Picture,
    group: "Send",
    label: "Text with the picture",
    example: "Empty: only the picture",
  },
  {
    kind: StepKind.VIDEO,
    add: "Send a video",
    about: "The same one each time",
    icon: Video,
    group: "Send",
    label: "Text with the video",
    example: "Empty: only the video",
  },
  {
    kind: StepKind.VOICE,
    add: "Voice message",
    about: "You record it one time",
    icon: Mic,
    group: "Send",
    label: "",
    example: "",
  },
  {
    kind: StepKind.CALL,
    add: "Start a call",
    about: "It always asks you first",
    icon: Phone,
    group: "Call",
    label: "What the call is about",
    example: "The keys of the flat",
  },
];

export const kindOf = (kind: StepKind) => kinds.find((k) => k.kind === kind);
export const kindsOf = (group: string) => kinds.filter((k) => k.group === group);

/** A number of hours in its largest unit. */
export function span(hours: number): string {
  const [n, unit] = hours >= 24 && hours % 24 === 0 ? [hours / 24, "day"] : [hours, "hour"];
  return `${n} ${unit}${n === 1 ? "" : "s"}`;
}

export const timesText = (n: number) => (n === 1 ? "1 time" : `${n} times`);

/** What the workflow does when a repeat ends without a "yes". */
export const afterLast = (s: Step) => `${stillNo(s.text)}: ${s.goOn ? "go on" : "stop and tell me"}`;

/** What a step does, in a few words. */
export function titleOf(s: Step): string {
  if (s.kind === StepKind.WAIT) return `Wait for their answer, ${span(Number(s.wait))}`;
  if (s.kind === StepKind.CALENDAR) return "Look at the calendar";
  if (s.kind === StepKind.REPEAT) return s.text ? repeatTitle(s.text) : "Repeat";
  if (s.kind === StepKind.CODE || s.kind === StepKind.CALL || sendsFile(s.kind)) return nameOf(s.kind);
  return s.text || nameOf(s.kind);
}

const nameOf = (kind: StepKind) => kindOf(kind)?.add ?? "";

function repeatTitle(question: string): string {
  const fact = factOf(question);
  return fact ? `Repeat until ${fact}` : `Repeat until: ${question}`;
}

/** wide: its content uses the complete width. */
export function Labeled(props: { title: string; wide?: boolean; children: ReactNode }) {
  return (
    <View style={{ gap: 10, alignItems: props.wide ? "stretch" : "flex-start" }}>
      <T bold>{props.title}</T>
      {props.children}
    </View>
  );
}

const fileHint =
  "The same file leaves each time. It asks you first when the workflow asks you first. The LLM does not see it.";

const hints: Partial<Record<StepKind, string>> = {
  [StepKind.PICTURE]: fileHint,
  [StepKind.VIDEO]: fileHint,
  [StepKind.VOICE]: fileHint,
  [StepKind.CALL]:
    "Nobody hears a call that you did not start. The workflow waits until you call, or until you say no.",
  [StepKind.AGENT]:
    "The LLM works in many steps. It can run code, and read the web addresses that you write in the task. It sends nothing.",
  [StepKind.CODE]:
    'The code has the texts "message" and "facts", which is what the steps before it found. The LLM can use its last value. It has no web and no files, and it stops after 2 seconds.',
  [StepKind.CALENDAR]:
    "The LLM gets your free and busy times of the next 14 days, and never the name of an event. If Tutti cannot read your calendar, the workflow stops.",
  [StepKind.WEB]:
    "Tutti loads this address, and the LLM can use its text. The address does not get your messages.",
  [StepKind.MESSAGE]:
    "This message goes to the chat before the last one. It asks you first when the workflow asks you first.",
  [StepKind.WAIT]:
    "The workflow continues when they write, or at the end of this time. It does not start a second time in this chat while it waits.",
  [StepKind.REPEAT]:
    "The LLM answers the question before each time. After yes, the workflow does the steps below the repeat.",
};

/** The steps that offer the wait for an answer on a large screen, which does not have it in its list of steps. */
const canWaitAfter = (kind: StepKind) =>
  writesToChat(kind) || kind === StepKind.CONDITION || kind === StepKind.REPEAT;

export const WaitButton = (props: { onPress: () => void }) => (
  <Row>
    <Button space="roomy" icon={Plus} label={nameOf(StepKind.WAIT)} onPress={props.onPress} />
  </Row>
);

/** The options of one step. */
export function StepForm(props: {
  step: Step;
  up: boolean;
  down: boolean;
  onChange: (s: Partial<Step>) => void;
  onMove: (by: number) => void;
  onRemove: () => void;
  /** Adds a step at the end of a repeat. */
  onAddInside?: () => void;
  /** Adds the step that waits for an answer after this one. */
  onWait?: () => void;
}) {
  const { step: s, onChange } = props;
  const k = kindOf(s.kind);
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
        {button("Move the step up", Up, () => props.onMove(-1), !props.up)}
        {button("Move the step down", Down, () => props.onMove(1), !props.down)}
        {button("Remove the step", Close, props.onRemove)}
      </View>
      {sendsFile(s.kind) && <StepFile step={s} onChange={onChange} />}
      {s.kind === StepKind.CODE && (
        <CodeField
          label="Code"
          title="JavaScript"
          lines={10}
          value={s.text}
          onChangeText={(text) => onChange({ text })}
        />
      )}
      {k?.label && (
        <Field
          autoFocus={!sendsFile(s.kind)}
          multiline={s.kind === StepKind.AGENT}
          label={k.label}
          placeholder={k.example}
          autoCapitalize={s.kind === StepKind.WEB ? "none" : "sentences"}
          value={s.text}
          onChangeText={(text) => onChange({ text })}
        />
      )}
      {s.kind === StepKind.WAIT && (
        <Field label="Hours to wait" value={s.wait} onChangeText={(wait) => onChange({ wait })} />
      )}
      {s.kind === StepKind.REPEAT && (
        <Labeled title="Still no after the last time">
          <Segments
            value={s.goOn}
            onChange={(goOn) => onChange({ goOn })}
            options={[
              { label: "Stop and tell me", value: false },
              { label: "Go on", value: true },
            ]}
          />
        </Labeled>
      )}
      {s.kind === StepKind.CONDITION &&
        (s.no.length > 0 ? (
          <T size={13} muted>
            After the steps of Then or Else, the workflow does the next steps.
          </T>
        ) : (
          <>
            <Labeled title="If no">
              <Segments
                value={s.goOn}
                onChange={(goOn) => onChange({ goOn })}
                options={[
                  { label: "Stop or write this", value: false },
                  { label: "Go on", value: true },
                ]}
              />
            </Labeled>
            {!s.goOn && (
              <>
                <Field
                  label="If no, what to write"
                  placeholder="Empty: stop here"
                  value={s.otherwise}
                  onChangeText={(otherwise) => onChange({ otherwise })}
                />
                <T size={13} muted>
                  After "no", the workflow does not do the next steps. To do other steps, add them to Else.
                </T>
              </>
            )}
          </>
        ))}
      {hints[s.kind] && (
        <T size={13} muted>
          {hints[s.kind]}
        </T>
      )}
      {s.kind === StepKind.REPEAT && props.onAddInside && (
        <Row>
          <Button space="roomy" icon={Plus} label="Add a step to Repeat" onPress={props.onAddInside} />
        </Row>
      )}
      {props.onWait && canWaitAfter(s.kind) && <WaitButton onPress={props.onWait} />}
    </>
  );
}
