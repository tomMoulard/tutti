import { create } from "@bufbuild/protobuf";
import { createContext, useContext } from "react";
import { api } from "./api";
import {
  type Chat,
  ChatAction,
  type ChatFlags,
  Density,
  MessageAction,
  type Settings,
  SettingsSchema,
} from "./gen/tutti/v1/tutti_pb";

export const PrefsContext = createContext<Settings>(create(SettingsSchema));

/** The options of the user, with the default of each gesture. */
export function usePrefs() {
  const s = useContext(PrefsContext);
  return {
    compact: s.density === Density.COMPACT,
    hidePreviews: s.hidePreviews,
    enterIsSend: s.enterIsSend,
    composerSwipe: s.composerSwipe,
    shortcuts: s.shortcuts,
    swipeRight: s.chatSwipeRight || ChatAction.PIN,
    swipeLeft: s.chatSwipeLeft || ChatAction.ARCHIVE,
    messageSwipe: s.messageSwipe || MessageAction.QUOTE,
    doubleTap: s.messageDoubleTap || MessageAction.COPY,
  };
}

type Flag = "pinned" | "archived" | "hidden";

/** Turns one flag of a chat on or off. */
export function toggleFlag(chat: Chat, flag: Flag) {
  const { pinned = false, archived = false, hidden = false } = (chat.flags ?? {}) as Partial<ChatFlags>;
  const flags = { pinned, archived, hidden };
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
