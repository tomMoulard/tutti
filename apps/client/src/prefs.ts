import { create } from "@bufbuild/protobuf";
import { type Timestamp, timestampFromMs, timestampMs } from "@bufbuild/protobuf/wkt";
import { createContext, useContext, useState } from "react";
import { api, inOrder } from "./api";
import { onlyTouch, onWifi } from "./device";
import {
  type Chat,
  ChatAction,
  type ChatFlags,
  type ChatOptions,
  ChatOptionsSchema,
  Density,
  MessageAction,
  type Network,
  ReplyBy,
  type Settings,
  SettingsSchema,
  TapSpeed,
  ViewerAction,
} from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { readLanguages, translateInto } from "./languages";
import { canAskPlace } from "./shell";

export const PrefsContext = createContext<Settings>(create(SettingsSchema));

/** The emoji of most of the reactions of the user. */
export const TopEmojiContext = createContext("👍");

/** The chats of the list. */
export const ChatsContext = createContext<Chat[]>([]);
/** The chat, or the chat of the thread, that shows a message. */
export const PlaceContext = createContext<Chat["target"] | undefined>(undefined);

/** The chat of a message. A message of a team also shows in the chats of its people. */
export function useChatOf(teamId = ""): Chat | undefined {
  const chats = useContext(ChatsContext);
  const place = useContext(PlaceContext);
  return (
    chats.find((c) => teamId && c.target.value === teamId) ??
    chats.find((c) => c.target.case === place?.case && c.target.value === place?.value)
  );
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
    left: s.messageSwipeLeft || MessageAction.REMIND,
    longLeft: s.messageLongLeft || MessageAction.COPY,
    double: s.messageDoubleTap || MessageAction.LIKE,
    hold: s.messageHold || MessageAction.MENU,
    twoFingers: s.messageTwoFingers || MessageAction.SELECT,
  };
  const viewer = {
    tap: s.viewerTap || ViewerAction.BUTTONS,
    doublePhoto: s.viewerDoubleTap || ViewerAction.ZOOM,
    doubleVideo: s.viewerDoubleTapVideo || ViewerAction.SKIP,
    side: !s.noViewerSwipe,
    down: s.viewerSwipeDown || ViewerAction.CLOSE,
    zoom: !s.noViewerZoom,
    hold: s.viewerHold || ViewerAction.MENU,
  };
  return { chat, message, viewer };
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

/** The option for the Enter key of this device. The Return key of a phone has its own one. */
export const sendKey = () => (onlyTouch() ? "phoneEnterSends" : "enterIsSend");

/** The options of the user, with the default of each gesture. */
export function usePrefs() {
  const s = useContext(PrefsContext);
  const { chat, message, viewer } = gesturesOf(s);
  silent = s.noVibration;
  return {
    topEmoji: useContext(TopEmojiContext),
    compact: s.density === Density.COMPACT,
    roomy: s.density === Density.ROOMY,
    hidePreviews: s.hidePreviews,
    enterIsSend: s[sendKey()],
    composerSwipe: s.composerSwipe,
    repliesInChat: s.repliesInChat,
    quotesInChat: s.quotesInChat,
    newLineStays: s.newLineStays,
    pauseImport: s.pauseImport,
    threadsFull: s.threadsFull,
    /** A reply there goes in a thread: the one of the network, or the one that Tutti builds from quotes. */
    threadsOn: (n?: Network) => Boolean(n?.hasThreads) || !s.quotesInChat,
    linkPreviews: !s.hideLinkPreviews,
    longPreviews: s.longPreviews,
    textEmoji: s.textEmoji,
    lines: s.messageLines || s.compactMessages,
    oneLine: s.compactMessages,
    photosInChats: s.photosInChats,
    fullSenderNames: s.fullSenderNames,
    shortMentions: s.shortMentions,
    lineWidth: s.lineWidth || 560,
    networkOnChange: s.networkOnChange && !s.networkIcons,
    networkIcons: s.networkIcons,
    networkNames: s.networkNames,
    initialsOnly: s.initialsOnly,
    groupMinutes: s.groupMinutes ?? 5,
    showDrafts: !s.hideDrafts,
    askFirst: s.askFirst,
    mailReply: s.mailReply,
    warnPeople: s.warnPeople,
    // Undefined leaves the decision to the device.
    spelling: s.noSpelling ? false : s.alwaysSpelling || undefined,
    newEmail: s.newEmail,
    asksNetwork: s.replyBy === ReplyBy.ASK,
    plainText: s.plainText,
    forwardSilent: s.forwardSilent,
    askForward: s.askForward,
    autoplay: s.autoplay && (!s.autoplayOnWifi || onWifi()),
    askPlace: s.askSavePlace && canAskPlace(),
    quickReactions: reactionsOf(s),
    views: s.views,
    languages: readLanguages(s),
    translateInto: translateInto(s),
    autoTranslate: s.autoTranslate,
    translateOnDevice: s.translateOnDevice,
    assistantReadsHidden: s.assistantReadsHidden,
    voiceText: !s.noVoiceText,
    voiceOnDevice: s.voiceTextOnDevice,
    shortcuts: s.shortcuts,
    onChat: s.swapSides ? swapped(chat) : chat,
    onMessage: s.swapSides ? swapped(message) : message,
    onViewer: viewer,
    swipeDistance: (s.swipeDistance || 30) / 100,
    longSwipe: (s.longSwipe || 60) / 100,
    times: tapTimes[s.tapSpeed] ?? tapTimes[TapSpeed.UNSPECIFIED],
    gestureUndo: s.gestureUndoSeconds ?? 5,
    trackpad: !s.noTrackpadSwipe,
    /** What two persons become that the mouse puts together. */
    onDragChat: !s.noDragMerge && (s.dragMakesTeam ? ("team" as const) : ("merge" as const)),
    dropFiles: !s.noDropFiles,
    askOnDrop: s.askOnDrop,
    hoverActions: !s.noHoverActions,
    holdSend: !s.noHoldSend,
    pageSwipe: !s.noPageSwipe,
    swapSides: s.swapSides,
    pullDown: s.pullDown,
    findHidden: !s.hiddenNotInSearch,
  };
}

export const chatKey = (c: Chat) => `${c.target.case}/${c.target.value}`;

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

export type Change<M> = Partial<Omit<M, "$typeName" | "$unknown">>;

/** Changes some options of the user. The ones on the screen can be older than the last save. */
export const changeSettings = (change: (now: Settings) => Change<Settings>) =>
  replaceSettings((now) => ({ ...now, ...change(now) }));

/** Puts new options in the place of all the old ones. */
export const replaceSettings = (next: (now: Settings) => Settings) =>
  inOrder(async () => {
    const now = (await api.getSettings({})).settings ?? create(SettingsSchema);
    await api.updateSettings({ settings: next(now) });
  });

/** Changes some options of one chat, which the open space shows unless `allSpaces` is on. */
export const changeChat = (chat: Chat, change: Change<ChatOptions>, allSpaces = false) =>
  replaceChatOptions(chat, { ...(chat.options ?? create(ChatOptionsSchema)), ...change }, allSpaces);

/** Puts new options in the place of all the old ones of a chat. */
export const replaceChatOptions = (chat: Chat, options: ChatOptions, allSpaces = false) =>
  inOrder(() =>
    api.setChatOptions({
      target: chat.target as { case: "personId"; value: string },
      options,
      allSpaces,
    }),
  );

/** True when the chat is muted now, for ever or for a time. */
export const isMuted = (c?: Chat) => c?.flags?.muted || isLater(c?.options?.mutedUntil);
export const isLater = (at?: Timestamp) => at !== undefined && timestampMs(at) > Date.now();
export const inOneHour = (from = Date.now()) => timestampFromMs(from + 3600_000);

export type Flag = "pinned" | "archived" | "hidden" | "muted";

/** Turns one flag of a chat on or off. */
export function toggleFlag(chat: Chat, flag: Flag) {
  const flags = flagsOf(chat);
  return setFlags(chat, { ...flags, [flag]: !flags[flag] });
}
/** Gives a chat the flags of this copy again. */
export const restoreFlags = (chat: Chat) => setFlags(chat, flagsOf(chat));

const setFlags = (chat: Chat, flags: Record<Flag, boolean>) =>
  api.setChatFlags({ target: chat.target as { case: "personId"; value: string }, flags });

function flagsOf(chat: Chat): Record<Flag, boolean> {
  const {
    pinned = false,
    archived = false,
    hidden = false,
    muted = false,
  } = (chat.flags ?? {}) as Partial<ChatFlags>;
  return { pinned, archived, hidden, muted };
}

export const flagOf: Partial<Record<ChatAction, Flag>> = {
  [ChatAction.PIN]: "pinned",
  [ChatAction.ARCHIVE]: "archived",
  [ChatAction.HIDE]: "hidden",
  [ChatAction.MUTE]: "muted",
};
