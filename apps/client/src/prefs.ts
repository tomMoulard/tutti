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
  TapSpeed,
} from "./gen/tutti/v1/tutti_pb";

export const PrefsContext = createContext<Settings>(create(SettingsSchema));

/** The languages that the user reads. The first one is the most important. */
export function readLanguages(s: Settings): string[] {
  return s.languages.length > 0 ? s.languages : [s.language || "English"];
}

const firstReactions = ["👌", "❤️", "👀", "😂", "👍"];
/** The emoji that a message offers first. The toolbar of a mouse shows three. */
export const reactionsOf = (s: Settings) => (s.quickReactions.length > 0 ? s.quickReactions : firstReactions);

/** The time between two taps, and the time of a hold. */
const tapTimes = {
  [TapSpeed.UNSPECIFIED]: { tap: 300, hold: 500 },
  [TapSpeed.FAST]: { tap: 200, hold: 300 },
  [TapSpeed.SLOW]: { tap: 500, hold: 800 },
};

/** The gestures, with the default of each one. */
export function gesturesOf(s: Settings) {
  const chat = {
    right: s.chatSwipeRight || ChatAction.DRAFT,
    longRight: s.chatLongRight || ChatAction.PIN,
    left: s.chatSwipeLeft || ChatAction.ARCHIVE,
    longLeft: s.chatLongLeft || ChatAction.HIDE,
    double: s.chatDoubleTap || ChatAction.CALL,
    hold: s.chatHold || ChatAction.PREVIEW,
    twoFingers: s.twoFingersUp || ChatAction.NEXT_UNREAD,
    middle: s.middleClick || ChatAction.NEW_WINDOW,
  };
  const message = {
    right: s.messageSwipe || MessageAction.QUOTE,
    longRight: s.messageLongRight || MessageAction.FORWARD,
    left: s.messageSwipeLeft || MessageAction.BACK,
    longLeft: s.messageLongLeft || MessageAction.REMIND,
    double: s.messageDoubleTap || MessageAction.LIKE,
    hold: s.messageHold || MessageAction.MENU,
  };
  return { chat, message };
}

/** The same gestures for the left hand. */
const swapped = <V extends { right: unknown; longRight: unknown; left: unknown; longLeft: unknown }>(
  g: V,
): V => ({
  ...g,
  right: g.left,
  longRight: g.longLeft,
  left: g.right,
  longLeft: g.longRight,
});

let silent = false;
/** Tells the finger that a gesture is far enough. Some devices cannot do it. */
export const vibrate = () => {
  if (!silent && typeof navigator !== "undefined") navigator.vibrate?.(10);
};

/** The options of the user, with the default of each gesture. */
export function usePrefs() {
  const s = useContext(PrefsContext);
  const { chat, message } = gesturesOf(s);
  silent = s.noVibration;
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
    quickReactions: reactionsOf(s),
    views: s.views,
    languages: readLanguages(s),
    autoTranslate: s.autoTranslate,
    voiceText: !s.noVoiceText,
    assistantOn: (s.assistant?.level ?? 0) > AssistantLevel.OFF,
    shortcuts: s.shortcuts,
    onChat: s.swapSides ? swapped(chat) : chat,
    onMessage: s.swapSides ? swapped(message) : message,
    swipeDistance: (s.swipeDistance || 30) / 100,
    longSwipe: (s.longSwipe || 60) / 100,
    times: tapTimes[s.tapSpeed] ?? tapTimes[TapSpeed.UNSPECIFIED],
    gestureUndo: s.gestureUndoSeconds ?? 5,
    trackpad: !s.noTrackpadSwipe,
    dragMerges: !s.noDragMerge,
    dropFiles: !s.noDropFiles,
    hoverActions: !s.noHoverActions,
    holdSend: !s.noHoldSend,
    pageSwipe: !s.noPageSwipe,
    swapSides: s.swapSides,
    pullDown: s.pullDown,
    hiddenApart: s.hiddenApart,
    findHidden: !s.hiddenNotInSearch,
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

/** The name of a value that this device keeps for the user. */
export const keptName = (name: string) => `tutti-${owner}${name}`;

/** Removes all that this device keeps for the user, and nothing of the others. */
export function forgetKept() {
  if (typeof localStorage === "undefined") return;
  for (const name of Object.keys(localStorage)) {
    // The ID of a different user is a UUID after the first word.
    const mine = owner ? name.startsWith(`tutti-${owner}`) : /^tutti-(?![0-9a-f]{8}-[0-9a-f]{4}-)/.test(name);
    if (mine) localStorage.removeItem(name);
  }
}

/** A choice that belongs to this device, such as a folded list. */
export function useKept<V>(name: string, start: V): [V, (v: V) => void] {
  const [value, setValue] = useState<V>(() => {
    try {
      return JSON.parse(localStorage.getItem(keptName(name)) ?? "") as V;
    } catch {
      return start; // Nothing is there, or the device has no such storage.
    }
  });
  return [
    value,
    (v) => {
      setValue(v);
      if (typeof localStorage !== "undefined") localStorage.setItem(keptName(name), JSON.stringify(v));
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
  [ChatAction.MUTE]: "muted",
};
