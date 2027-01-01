import { create } from "@bufbuild/protobuf";
import {
  AssistantLevel,
  type AssistantSettings,
  AssistantSettingsSchema,
  type Chat,
  type ChatOptions,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";

/** What the assistant does by itself when a message arrives. */
export const levels = [
  { label: "Do nothing", value: AssistantLevel.OFF },
  { label: "Write a draft", value: AssistantLevel.ASK },
  { label: "Send a reply", value: AssistantLevel.ALONE },
];

/** The same for all the chats, where OFF stops the assistant and its buttons too. */
export const everywhere = levels.map((l) =>
  l.value === AssistantLevel.OFF ? { ...l, value: AssistantLevel.UNSPECIFIED } : l,
);

/** DRAFT is from an older version of the app, and does nothing by itself. */
export const shownLevel = (level: AssistantLevel) =>
  level === AssistantLevel.DRAFT ? AssistantLevel.OFF : level;

/** What makes DRAFT different from "Do nothing". */
export const readsNote = (level?: AssistantLevel) =>
  level === AssistantLevel.DRAFT ? "It still reads for your questions" : undefined;

/** The messages that the assistant sends in a day before it asks. */
export const dailyLimit = (a: AssistantSettings) => a.maxMessagesADay || 20;

export function levelEverywhere(s: Settings): AssistantLevel {
  const level = s.assistant?.level ?? AssistantLevel.UNSPECIFIED;
  return level === AssistantLevel.DRAFT ? AssistantLevel.UNSPECIFIED : level;
}

export const isStopped = (s: Settings) => s.assistant?.level === AssistantLevel.OFF;

/** The level that applies in a chat on one network. A chat wins over a network. */
export function levelIn(s: Settings, network: string, chat?: ChatOptions): AssistantLevel {
  if (isStopped(s)) return AssistantLevel.OFF;
  return chat?.assistant || s.networkRules[network]?.assistant || s.assistant?.level || AssistantLevel.OFF;
}

/** True when the assistant knows the chat without a press on one of its buttons. */
export const readsByItself = (s: Settings, network: string, chat?: ChatOptions) =>
  levelIn(s, network, chat) !== AssistantLevel.OFF;

/** True when the assistant uses the chat to answer a question. */
export const usesChat = (s: Settings, c: Chat) =>
  (!c.flags?.hidden || s.assistantReadsHidden) && c.networks.some((n) => readsByItself(s, n, c.options));

/** Writes a draft for each new message, or nothing. */
export const withDrafts = (on: boolean) => withLevel(on ? AssistantLevel.ASK : AssistantLevel.UNSPECIFIED);

/** Changes the level for all the chats. */
export const withLevel = (level: AssistantLevel) => (s: Settings) => withAssistant(s, { level });

export const withAssistant = (s: Settings, change: Partial<AssistantSettings>) => ({
  assistant: { ...(s.assistant ?? create(AssistantSettingsSchema)), ...change } as AssistantSettings,
});
