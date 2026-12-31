import type { ReactNode } from "react";
import { View } from "react-native";
import { StepKind } from "./gen/tutti/v1/tutti_pb";
import { Calendar, Clock, Close, Down, Fork, Globe, type Icon, Pencil, Redo, Search, Up } from "./icons";
import { Field, IconButton, Segments, T } from "./kit";
import type { Step } from "./steps";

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
    icon: Search,
    group: "AI",
    label: "What to find",
    example: "The date and the address",
  },
  {
    kind: StepKind.MESSAGE,
    add: "Write a message",
    about: "A message before the last one",
    icon: Pencil,
    group: "AI",
    label: "What to write",
    example: "Ask them for a date",
  },
  {
    kind: StepKind.CONDITION,
    add: "If, else",
    about: "If something is true do this, else do that",
    icon: Fork,
    group: "Logic",
    label: "Question",
    example: "Is there a date?",
  },
  {
    kind: StepKind.REPEAT,
    add: "Repeat",
    about: "Do steps again, with a limit",
    icon: Redo,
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
];

export const kindOf = (kind: StepKind) => kinds.find((k) => k.kind === kind);
export const kindsOf = (group: string) => kinds.filter((k) => k.group === group);

/** A number of hours in its largest unit. */
export function span(hours: number): string {
  const [n, unit] = hours >= 24 && hours % 24 === 0 ? [hours / 24, "day"] : [hours, "hour"];
  return `${n} ${unit}${n === 1 ? "" : "s"}`;
}

/** What a step does, in a few words. */
export function titleOf(s: Step): string {
  if (s.kind === StepKind.WAIT) return `Wait for their answer, ${span(Number(s.wait))}`;
  if (s.kind === StepKind.CALENDAR) return "Look at the calendar";
  if (s.kind === StepKind.REPEAT) return s.text ? `Repeat until: ${s.text}` : "Repeat";
  return s.text || (kindOf(s.kind)?.add ?? "");
}

export function Labeled(props: { title: string; children: ReactNode }) {
  return (
    <View style={{ gap: 6, alignItems: "flex-start" }}>
      <T size={14} weight="medium">
        {props.title}
      </T>
      {props.children}
    </View>
  );
}

const hints: Partial<Record<StepKind, string>> = {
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

/** The options of one step. */
export function StepForm(props: {
  step: Step;
  up: boolean;
  down: boolean;
  onChange: (s: Partial<Step>) => void;
  onMove: (by: number) => void;
  onRemove: () => void;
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
      {k?.label && (
        <Field
          autoFocus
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
    </>
  );
}
