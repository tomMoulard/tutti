import type { MessageInitShape } from "@bufbuild/protobuf";
import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import {
  type Chat,
  type Network,
  OnFailure,
  StepKind,
  TriggerKind,
  type Workflow,
  WorkflowResult,
  type WorkflowSchema,
} from "./gen/tutti/v1/tutti_pb";
import { chatKey } from "./prefs";
import { kindOf, span, timesText, titleOf } from "./StepForm";
import * as tree from "./steps";
import { inWords } from "./targets";
import { clock, minutesOfDay, shownZone } from "./time";
import { type At, atText, validDay } from "./WhenForm";

/** In place of the key of a chat: each person can start the workflow, or it reads many chats. */
export const anyone = "anyone";

/** A workflow in the editor. The numbers are texts, because the user types them. */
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
  /** What the LLM can read. */
  newMessage: boolean;
  earlier: boolean;
  calendar: boolean;
  otherChats: boolean;
  onFailure: OnFailure;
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
  newMessage: true,
  earlier: true,
  calendar: false,
  otherChats: false,
  onFailure: OnFailure.UNSPECIFIED,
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
    newMessage: !w.plan?.hideNewMessage,
    earlier: !w.plan?.onlyNewMessage,
    calendar: w.plan?.readCalendar ?? false,
    otherChats: w.plan?.readOtherChats ?? false,
    onFailure: w.plan?.onFailure ?? OnFailure.UNSPECIFIED,
  };
}

export const startsByMessage = (f: Form) =>
  f.trigger === TriggerKind.MESSAGE || f.trigger === TriggerKind.NO_ANSWER;

/** Without a message, it has no person to write to. */
export const startsByAnyone = (w: Workflow) => !w.target.case && startsByMessage(toForm(w));

/** A workflow that reads many chats has no chat to write to. */
export const writesOnlyToMe = (f: Form) => f.chat === anyone && !startsByMessage(f);

export const resultOf = (f: Form) => (writesOnlyToMe(f) ? WorkflowResult.ME : f.result);

/** The answer goes where the person wrote. */
export const answersThere = (f: Form) => startsByMessage(f) && f.networks.length > 0;

/** The workflow for the hub. */
export function toWorkflow(f: Form): MessageInitShape<typeof WorkflowSchema> {
  const [kind, id = ""] = f.chat.split("/");
  const open = f.chat === anyone;
  const onMessage = startsByMessage(f);
  const atATime = f.trigger === TriggerKind.SET_TIME;
  return {
    id: f.id,
    name: f.name,
    target: open || !f.chat ? { case: undefined } : { case: kind as "personId", value: id },
    network: f.network,
    instructions: f.instructions,
    minInterval: durationFromMs((Number(f.min) || 6) * hour),
    maxInterval: durationFromMs((Number(f.max) || 8) * hour),
    // The set time is the only limit of a workflow at a set time.
    windowStartMinute: atATime ? 0 : (minutesOfDay(f.from) ?? 0),
    windowEndMinute: atATime ? 1440 : (minutesOfDay(f.to) ?? 1440),
    timeZone: shownZone(),
    autoSend: f.auto,
    enabled: f.enabled,
    plan: {
      trigger: f.trigger,
      about: onMessage ? f.about.trim() : "",
      sender: open && onMessage ? f.sender.trim() : "",
      networks: open || onMessage ? f.networks : [],
      result: resultOf(f),
      at: atATime
        ? {
            minute: minutesOfDay(f.at.time) ?? 0,
            weekdays: f.at.yearly ? [] : f.at.days,
            month: f.at.yearly ? f.at.month : 0,
            day: f.at.yearly ? Number(f.at.day) : 0,
          }
        : undefined,
      noAnswerAfter: durationFromMs((Number(f.silence) || 3) * hour),
      steps: f.steps.map(tree.fromStep),
      modelId: f.model,
      hideNewMessage: onMessage && !f.newMessage,
      onlyNewMessage: onMessage && !f.earlier,
      readCalendar: f.calendar,
      readOtherChats: kind === "personId" || (open && onMessage) ? f.otherChats : false,
      onFailure: f.onFailure,
    },
  };
}

/** A fixed part of the workflow, a step such as "step:2/no/0", or a place for a new step such as "add:2/no". */
export type Selected = string;

function missingTime(f: Form): string | undefined {
  const [from, to] = [minutesOfDay(f.from), minutesOfDay(f.to)];
  const [min, max] = [Number(f.min), Number(f.max)];
  switch (f.trigger) {
    case TriggerKind.UNSPECIFIED:
      return min > 0 && max >= min && from !== undefined && to !== undefined ? undefined : "Enter the times.";
    case TriggerKind.NO_ANSWER:
      return Number(f.silence) > 0 ? undefined : "Enter the time without an answer.";
    case TriggerKind.SET_TIME:
      return (minutesOfDay(f.at.time) ?? 1440) < 1440 && validDay(f.at)
        ? undefined
        : "Enter the time and the day.";
  }
}

/** The first thing that is missing, and the step that has it. */
export function missingIn(f: Form): [Selected, string] | undefined {
  if (!f.name.trim()) return ["when", "Give the workflow a name."];
  if (!f.chat) return ["when", "Select a chat."];
  const time = missingTime(f);
  if (time) return ["when", time];
  if (f.chat === anyone && startsByMessage(f)) {
    if (f.networks.length === 0) return ["when", "Select a network."];
    if (!f.sender.trim() && !f.about.trim())
      return ["when", "Tell who writes, or what the message is about."];
  }
  if (startsByMessage(f) && f.about.trim() && !f.newMessage)
    return ["write", 'Turn on "This message". The model reads it to know what it is about.'];
  const wrong = tree.problem(f.steps);
  if (wrong) return [`step:${wrong[0]}`, wrong[1]];
  if (!f.instructions.trim()) return ["write", "Tell the LLM what to write."];
}

export const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** For example "SMS, WhatsApp or email". */
function labels(ids: string[], networks: Network[]): string {
  const names = ids.map((id) => inWords(networks.find((n) => n.id === id)?.label ?? id));
  const last = names.pop() ?? "";
  return names.length > 0 ? `${names.join(", ")} or ${last}` : last;
}

/** The networks where a message starts it, or the one that it writes on. */
function byText(f: Form, networks: Network[]): string {
  const ids = f.networks.length > 0 ? f.networks : [f.network].filter(Boolean);
  return ids.length > 0 ? `By ${labels(ids, networks)}` : "";
}

/** When it starts. It can be after the word "when", if a message starts it. */
export function whenText(f: Form, chat: string): string {
  // Who writes: the chat, or the kind of person.
  const who = f.chat === anyone ? f.sender.trim() || "anybody" : chat;
  const about = f.about ? ` about ${f.about}` : "";
  switch (f.trigger) {
    case TriggerKind.SET_TIME:
      return atText(f.at);
    case TriggerKind.MESSAGE:
      return `${who} writes${about}`;
    case TriggerKind.NO_ANSWER:
      return `I do not answer ${who}${about} in ${f.silence} ${f.silence === "1" ? "hour" : "hours"}`;
  }
  const every = f.min === f.max ? f.min : `${f.min} to ${f.max}`;
  return `Every ${every} hours, from ${f.from} to ${f.to}`;
}

const startText = (f: Form, chat: string) =>
  startsByMessage(f) ? `When ${whenText(f, chat)}` : whenText(f, chat);

/** What happens to the text, for the list of the workflows. */
export function resultText(f: Form, networks: Network[]): string {
  const result = resultOf(f);
  if (result === WorkflowResult.ME) return "Writes only to you.";
  if (result === WorkflowResult.DRAFT) return "Drafts only.";
  if (!f.auto) return "Asks you first.";
  const by = byText(f, networks);
  return by ? `On its own, ${by.replace("By", "by")}.` : "On its own.";
}

/** The first sentence of the instructions, as the end of a longer sentence. */
function inSentence(instructions: string): string {
  const [first = ""] = instructions.trim().split(/[.!?](?:\s|$)|\n/);
  return /^\p{Lu}\p{Ll}/u.test(first) ? first.charAt(0).toLowerCase() + first.slice(1) : first;
}

/** A message comes "in" these networks, and "by" the other ones. */
const workplaces = ["slack", "teams", "zulip", "irc", "googlechat", "discord"];

/** The one network where the message arrives, when the end of the line does not name it. */
function arrivesText(f: Form, networks: Network[]): string {
  const [id, ...others] = f.networks.length > 0 ? f.networks : [f.network];
  const named = f.auto && resultOf(f) === WorkflowResult.UNSPECIFIED;
  if (f.trigger !== TriggerKind.MESSAGE || !id || others.length > 0 || named) return "";
  return ` ${workplaces.includes(id) ? "in" : "by"} ${labels([id], networks)}`;
}

/** What a step of the model does, or what it sends. The list of the workflows has no other step. */
function stepAct(s: tree.Step): string {
  switch (s.kind) {
    case StepKind.FIND: {
      const what = inSentence(s.text);
      return /^(find|read|look)\b/.test(what) ? what : `find ${what}`;
    }
    case StepKind.MESSAGE:
    case StepKind.AGENT:
      return inSentence(s.text);
    case StepKind.PICTURE:
      return "send a picture";
    case StepKind.VIDEO:
      return "send a video";
    case StepKind.VOICE:
      return "send a voice message";
    case StepKind.CALL:
      return "start a call";
  }
  return "";
}

/** Its steps and the answer, such as "find the date and answer". Without these steps, what it writes. */
function actText(f: Form): string {
  const acts = f.steps.map(stepAct).filter(Boolean).join(", ");
  if (!acts) return inSentence(f.instructions);
  const end =
    resultOf(f) === WorkflowResult.ME ? "write to me" : startsByMessage(f) ? "answer" : "write a message";
  return `${acts}${/, | and /.test(acts) ? "," : ""} and ${end}`;
}

/** What a workflow does, for the list: "When Bob writes by SMS, say that I am free". */
export const sentence = (f: Form, chat: string, networks: Network[]) =>
  `${startText(f, chat)}${arrivesText(f, networks)}, ${actText(f)}`;

/** One line of a workflow: what it does, and how. */
export type Line = { title: string; text: string };

export const whenLine = (f: Form, chat: string, networks: Network[]): Line => ({
  title: startText(f, chat),
  text: startsByMessage(f)
    ? byText(f, networks)
    : f.chat === anyone
      ? "It reads the chats that the assistant can read"
      : `For ${chat}`,
});

export const writeTitle = (f: Form) => (startsByMessage(f) ? "Write an answer" : "Write a message");

/** What happens after the last text. The editor speaks as the user, and the assistant speaks to the user. */
export function endLines(
  f: Form,
  chat: string,
  networks: Network[],
  me: "me" | "you",
): { ask?: Line; send: Line } {
  switch (resultOf(f)) {
    case WorkflowResult.ME:
      return { send: { title: `Write only to ${me}`, text: "Nobody else sees it" } };
    case WorkflowResult.DRAFT:
      return { send: { title: `Save a draft for ${chat}`, text: "You send it" } };
  }
  return {
    ask: f.auto
      ? { title: `It does not ask ${me}`, text: "The message leaves on its own" }
      : { title: `Ask ${me} before it goes`, text: "You approve each message" },
    send: sendLine(f, chat, networks),
  };
}

function sendLine(f: Form, chat: string, networks: Network[]): Line {
  if (answersThere(f)) return { title: "Send on the network they used", text: "Never on another one" };
  const by = networks.find((n) => n.id === f.network)?.label;
  if (by) return { title: `Send by ${inWords(by)}`, text: `To ${chat}` };
  return { title: `Send to ${chat}`, text: "Each person gets it on their own network" };
}

/** What a step does, and with what. `ai` tells who does the steps of a model. */
export function stepLine(s: tree.Step, ai: string): Line {
  if (s.kind === StepKind.WAIT) return { title: "Wait for their answer", text: span(Number(s.wait)) };
  return { title: titleOf(s), text: stepText(s, ai) };
}

function stepText(s: tree.Step, ai: string): string {
  switch (s.kind) {
    case StepKind.FIND:
    case StepKind.MESSAGE:
    case StepKind.AGENT:
      return ai;
    case StepKind.CALENDAR:
      return "Free and busy times only";
    case StepKind.CALL:
      return s.text || "It asks you first";
    case StepKind.CONDITION:
      return ifNo(s);
  }
  if (s.fileName) return s.text ? `${s.fileName}, with the text: ${s.text}` : s.fileName;
  return kindOf(s.kind)?.about ?? "";
}

/** What happens after "no". The steps of Else have their own lines. */
function ifNo(s: tree.Step): string {
  if (s.no.length > 0) return "";
  if (s.goOn) return "If no: go on";
  return `If no: ${s.otherwise || "stop"}`;
}

/** The steps of a workflow as short lines, for the cards of the assistant. */
export function summary(f: Form, chat: string, networks: Network[]): Line[] {
  const lines = (steps: tree.Step[], start: string): Line[] =>
    steps.flatMap((s) => {
      const reads = s.kind === StepKind.FIND && startsByMessage(f);
      const { title, text } = stepLine(s, reads ? "The model reads the message" : "The model does it");
      return [
        { title: start + title, text },
        ...lines(s.yes, "Then: "),
        ...lines(s.no, "Else: "),
        ...lines(s.again, `At most ${timesText(s.times)}: `),
      ];
    });
  const { ask, send } = endLines(f, chat, networks, "you");
  return [
    whenLine(f, chat, networks),
    ...lines(f.steps, ""),
    { title: startsByMessage(f) ? "Write the answer" : writeTitle(f), text: f.instructions },
    ...(ask ? [ask] : []),
    send,
  ];
}

/** A test needs one message, and a workflow that reads many chats has none. */
export const canTest = (f: Form) => !writesOnlyToMe(f);

/** The name of the chat in a sentence. */
export function chatName(f: Form, chats: Chat[]): string {
  if (f.chat === anyone) return "the person who writes";
  return chats.find((c) => chatKey(c) === f.chat)?.title ?? "the chat";
}
