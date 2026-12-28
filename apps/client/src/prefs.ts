import { create } from "@bufbuild/protobuf";
import { createContext, useContext, useState } from "react";
import { api } from "./api";
import {
  AssistantLevel,
  type Chat,
  ChatAction,
  type ChatFlags,
  Density,
  MessageAction,
  type Settings,
  SettingsSchema,
} from "./gen/tutti/v1/tutti_pb";

export const PrefsContext = createContext<Settings>(create(SettingsSchema));

/** The languages that the user reads. The first one is the most important. */
export function readLanguages(s: Settings): string[] {
  return s.languages.length > 0 ? s.languages : [s.language || "English"];
}

/** The options of the user, with the default of each gesture. */
export function usePrefs() {
  const s = useContext(PrefsContext);
  return {
    compact: s.density === Density.COMPACT,
    roomy: s.density === Density.ROOMY,
    hidePreviews: s.hidePreviews,
    enterIsSend: s.enterIsSend,
    composerSwipe: s.composerSwipe,
    repliesInChat: s.repliesInChat,
    linkPreviews: !s.hideLinkPreviews,
    longPreviews: s.longPreviews,
    textEmoji: s.textEmoji,
    lines: s.messageLines,
    lineWidth: s.lineWidth || 560,
    networkOnChange: s.networkOnChange,
    networkNames: s.networkNames,
    groupMinutes: s.groupMinutes ?? 5,
    chatOrder: s.chatOrder,
    showDrafts: !s.hideDrafts,
    archiveAfterDays: s.archiveAfterDays,
    askFirst: s.askFirst,
    spelling: !s.noSpelling,
    plainText: s.plainText,
    forwardSilent: s.forwardSilent,
    autoplay: s.autoplay,
    views: s.views,
    languages: readLanguages(s),
    autoTranslate: s.autoTranslate,
    assistantOn: (s.assistant?.level ?? 0) > AssistantLevel.OFF,
    shortcuts: s.shortcuts,
    swipeRight: s.chatSwipeRight || ChatAction.PIN,
    swipeLeft: s.chatSwipeLeft || ChatAction.ARCHIVE,
    messageSwipe: s.messageSwipe || MessageAction.QUOTE,
    doubleTap: s.messageDoubleTap || MessageAction.COPY,
  };
}

export const chatKey = (c: Chat) => `${c.target.case}/${c.target.value}`;

let owner = "";
/**
 * Separates the choices of the users of one device. The first user keeps the
 * names from before the accounts.
 */
export const keepFor = (user: { id: string; admin: boolean }) => {
  owner = user.admin ? "" : `${user.id}-`;
};

/** A choice that belongs to this device, such as a folded list. */
export function useKept<V>(name: string, start: V): [V, (v: V) => void] {
  const [value, setValue] = useState<V>(() => {
    try {
      return JSON.parse(localStorage.getItem(`tutti-${owner}${name}`) ?? "") as V;
    } catch {
      return start; // Nothing is there, or the device has no such storage.
    }
  });
  return [
    value,
    (v) => {
      setValue(v);
      if (typeof localStorage !== "undefined")
        localStorage.setItem(`tutti-${owner}${name}`, JSON.stringify(v));
    },
  ];
}

export type Flag = "pinned" | "archived" | "hidden" | "muted";

/** Turns one flag of a chat on or off. */
export function toggleFlag(chat: Chat, flag: Flag) {
  const {
    pinned = false,
    archived = false,
    hidden = false,
    muted = false,
  } = (chat.flags ?? {}) as Partial<ChatFlags>;
  const flags = { pinned, archived, hidden, muted };
  return api.setChatFlags({
    target: chat.target as { case: "personId"; value: string },
    flags: { ...flags, [flag]: !flags[flag] },
  });
}

export const flagOf: Partial<Record<ChatAction, Flag>> = {
  [ChatAction.PIN]: "pinned",
  [ChatAction.ARCHIVE]: "archived",
  [ChatAction.HIDE]: "hidden",
};
