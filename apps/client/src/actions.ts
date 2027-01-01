import { useEffect, useRef } from "react";
import { KeySet, type Network } from "./gen/tutti/v1/tutti_pb";

/**
 * An action is something that the user can do from the keyboard and from
 * the command palette. Each screen gives the actions that work at this moment.
 */
export type Action = {
  id: string;
  /** The argument is the message that a draft answers, or the number of a filter. */
  run: (what?: string) => void;
  /** Works only when one part of the screen has it, because the user must see what it does. */
  alone?: boolean;
  /** True while it wins over a different command with the same keys. */
  first?: () => boolean;
};

/** The name and the default keys of an action. */
export type ActionInfo = {
  id: string;
  label: string;
  keys: string;
  /** More default keys, where a browser, the system, or the keyboard can keep the first ones away. */
  also?: string;
  group: Group;
  /** The page of the shortcuts shows it only with all the commands. */
  rare?: boolean;
  network?: string;
};

export type Group =
  "Move around" | "Chats" | "Write and send" | "Assistant" | "Everywhere on this computer" | "Networks";

type Line = [id: string, label: string, keys: string, also?: string];

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);

const main: Partial<Record<Group, Line[]>> = {
  "Move around": [
    ["palette", "Command palette", "mod+k"],
    ["threads", "Threads", "mod+shift+t", "alt+d"],
    ["activity", "Activity", "mod+shift+a"],
    ["space", "Change space", "mod+shift+s"],
    ["fold", "Fold the chat list", "mod+\\", "alt+b"],
    ["next-chat", "Next chat", "j"],
    ["previous-chat", "Previous chat", "k"],
    ["next-unread", "Next unread", "alt+arrowdown"],
    ["filter", "Go to filter 1 to 9", "mod+1-9"],
    ["search-chat", "Search in this chat", "mod+f"],
    ["person", "Person page", "mod+i"],
  ],
  Chats: [
    ["archive", "Archive", "e"],
    ["pin", "Pin", "p"],
    ["merge", "Merge with another chat", "mod+m", "alt+shift+m"],
    ["remind", "Remind me", "h"],
    ["unlock", "Show or lock hidden chats", "mod+shift+h"],
  ],
  "Write and send": [
    ["send", "Send", "enter"],
    ["send-later", "Send later", "mod+shift+enter"],
    ["next-target", "Next network", "alt+n"],
    ["attach", "Attach a file", "mod+u"],
    ["forward", "Forward", "mod+shift+f"],
    // Only a Mac has a key for Control and a key for Command.
    isMac ? ["emoji", "Emoji", "ctrl+mod+space", "alt+shift+e"] : ["emoji", "Emoji", "alt+shift+e"],
    ["react", "React", "e"],
  ],
  Assistant: [
    ["draft", "Draft a reply", "mod+j"],
    ["redraft", "Another draft", "mod+shift+j"],
    ["approve", "Approve and send", "mod+enter"],
    ["stop-assistant", "Stop the assistant", "mod+."],
  ],
  "Everywhere on this computer": [
    ["open-tutti", "Open Tutti", "alt+space"],
    ["quick-message", "Quick message", "alt+shift+space"],
  ],
};

const rare: Partial<Record<Group, Line[]>> = {
  "Move around": [
    ["search", "Find a chat or a message", "/"],
    ["search-all", "Search messages and files", "alt+shift+f"],
    ["clear-filters", "Show all messages", "alt+0"],
    ["chats", "Show the chats", "alt+g"],
    ["starred", "Starred messages", "alt+shift+s"],
    ["calls", "Calls", "alt+shift+c"],
    ["workflows", "Workflows", "alt+w"],
    ["settings", "Settings", "mod+,"],
    ["lock-app", "Lock Tutti now", "alt+shift+k"],
  ],
  Chats: [
    ["call", "Call", "mod+shift+c"],
    ["more", "Chat options", "alt+o"],
    ["mute", "Mute or unmute the chat", "alt+s"],
    ["hide", "Hide or show the chat", "alt+h"],
    ["timers", "Messages that delete themselves", "alt+shift+t"],
    ["new-chat", "New chat", "alt+j"],
    ["new-contact", "New contact", "alt+shift+n"],
    ["new-team", "New team", "alt+t"],
  ],
  "Write and send": [
    ["write", "Write a message", "alt+m"],
    ["gif", "Send a GIF", "alt+v"],
    ["poll", "Send a poll", "alt+shift+p"],
    ["event", "Send an event", "alt+shift+d"],
    ["location", "Send a location", "alt+shift+g"],
  ],
  Assistant: [
    ["assistant", "Assistant", "alt+x"],
    ["analyze", "Analyze with AI", "alt+y"],
  ],
};

/** The keys that are not the ones of Tutti. A command that a set does not name keeps its keys of Tutti. */
const keySets: Partial<Record<KeySet, Record<string, string>>> = {
  [KeySet.SLACK]: {
    threads: "mod+shift+t",
    activity: "mod+shift+m",
    space: "",
    fold: "mod+shift+d",
    starred: "mod+shift+s",
    react: "r",
    forward: "f",
    remind: "m",
  },
  [KeySet.GMAIL]: {
    mute: "m",
    remind: "b",
    write: "r",
    react: "alt+shift+r",
    forward: "f",
    "new-chat": "c",
  },
};

/** The actions of this device, in the order of the settings screen. */
export function actionList(
  networks: Pick<Network, "id" | "label">[],
  options: { keySet?: KeySet; enterIsSend?: boolean; wide?: boolean; computer?: boolean } = {},
): ActionInfo[] {
  const { keySet = KeySet.UNSPECIFIED, enterIsSend = true, wide, computer } = options;
  const keysIn = (id: string, keys: string) =>
    keySet === KeySet.NONE ? "" : (keySets[keySet]?.[id] ?? keys);
  const lines = (from: typeof main, isRare?: boolean) =>
    Object.entries(from).flatMap(([group, list]) =>
      list.map(([id, label, keys, also]) => ({
        id,
        label,
        keys: id === "send" ? (enterIsSend ? "enter" : "mod+enter") : keysIn(id, keys),
        also: keysIn(id, keys) === keys ? also : undefined,
        group: group as Group,
        rare: isRare,
      })),
    );
  const ofNetworks = (id: string, verb: string, keys: string) =>
    networks.map((n, i) => ({
      id: `${id}:${n.id}`,
      label: `${verb} ${n.label}`,
      keys: i < 9 ? keysIn(`${id}:${n.id}`, `${keys}+${i + 1}`) : "",
      group: "Networks" as const,
      rare: true,
      network: n.id,
    }));
  return [
    ...lines(main),
    ...lines(rare, true),
    ...ofNetworks("send", "Send with", "alt"),
    ...ofNetworks("show", "Show only", "alt+shift"),
  ].filter((a) => (wide || a.id !== "fold") && (computer || !isGlobal(a)));
}

/** True for a command that works while a different app is in front. */
export const isGlobal = (a: ActionInfo) => a.group === "Everywhere on this computer";

export function keysOf(action: ActionInfo, changed: Record<string, string>): string {
  return changed[action.id] ?? action.keys;
}

/** The keys that the user selected. */
const chosenKeysOf = (action: ActionInfo, changed: Record<string, string>) => changed[action.id] ?? "";

/** The keys that also start the command, until the user selects different ones. */
export const moreKeysOf = (action: ActionInfo, changed: Record<string, string>) =>
  (changed[action.id] === undefined && action.also) || "";

/** The keys of the message field. They do nothing outside it, so another command can have them too. */
export const isFieldKey = (id: string, keys: string) => id === "send" && /^(mod\+)?enter$/.test(keys);

const digits = "1-9";
/** The text that a command keeps for the pressed keys. A command with a number takes each digit. */
export const keptKeys = (id: string, keys: string) =>
  id === "filter" ? keys.replace(/[1-9]$/, digits) : keys;
/** True when the pressed keys start the command. "mod+3" also starts the one with "mod+1-9". */
const starts = (keys: string, pressed: string) =>
  keys === pressed || (keys.endsWith(digits) && keys === pressed.replace(/[1-9]$/, digits));

/** The next command with the same keys. Only the first one of the two tells it. */
export function sharesKeys(a: ActionInfo, all: ActionInfo[], changed: Record<string, string>) {
  const keys = keysOf(a, changed);
  if (!keys || isFieldKey(a.id, keys)) return undefined;
  return all.slice(all.indexOf(a) + 1).find((b) => {
    const other = keysOf(b, changed);
    return !isFieldKey(b.id, other) && (starts(keys, other) || starts(other, keys));
  });
}

// The screens on top of each other. The newest one wins.
const screens = new Set<{ current: Action[] }>();

/** Gives the actions of a screen while the screen is open. */
export function useActions(actions: Action[]) {
  const ref = useRef(actions);
  ref.current = actions;
  useEffect(() => {
    screens.add(ref);
    return () => void screens.delete(ref);
  }, []);
}

export function findAction(id: string): Action | undefined {
  const found = [...screens]
    .reverse()
    .flatMap((s) => s.current)
    .filter((a) => a.id === id);
  return found[0]?.alone && found.length > 1 ? undefined : found[0];
}

/** Runs an action of a screen that is not open yet. */
export function runSoon(id: string, other = id, messageId?: string) {
  let tries = 0;
  const look = () => {
    const action = findAction(id) ?? (tries > 40 ? findAction(other) : undefined);
    if (action) action.run(messageId);
    else if (tries++ <= 40) setTimeout(look, 50);
  };
  setTimeout(look, 50);
}

// The letters on the keys. On a Mac, Alt changes the typed character, and the
// position of a key alone is wrong on a keyboard such as AZERTY.
let layout: ReadonlyMap<string, string> | undefined;
type Keyboard = { getLayoutMap?: () => Promise<ReadonlyMap<string, string>> };
if (typeof navigator !== "undefined") {
  const { keyboard } = navigator as Navigator & { keyboard?: Keyboard };
  void keyboard?.getLayoutMap?.().then(
    (m) => {
      layout = m;
    },
    () => undefined, // The position of the key is good enough.
  );
}

export type Key = {
  key: string;
  code: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
};

/** Writes the pressed keys as text, for example "mod+shift+k". */
export function keysOfEvent(e: Key): string {
  if (e.key === "Dead" && !e.altKey) return "";
  if (["Alt", "Control", "Meta", "Shift"].includes(e.key)) return "";
  let key = e.key.toLowerCase();
  let named = key.length > 1;
  // With Alt, a Mac writes a different space.
  if (e.code === "Space") {
    key = "space";
    named = true;
  }
  if (e.code.startsWith("Digit") && (e.altKey || e.ctrlKey || e.metaKey)) {
    key = e.code.slice(5);
    named = true;
  } else if (e.altKey && /^(Key|Semicolon|Comma|Period|Slash|Quote|Bracket)/.test(e.code)) {
    key = layout?.get(e.code)?.toLowerCase() ?? e.code.replace("Key", "").toLowerCase();
  }
  // Shift is a part of a character such as "?", so only a letter shows it.
  const shift = e.shiftKey && (named || /^\p{L}$/u.test(key));
  const mod = e.metaKey && e.ctrlKey ? "ctrl+mod" : e.metaKey || e.ctrlKey ? "mod" : "";
  return [mod, e.altKey ? "alt" : "", shift ? "shift" : "", key].filter(Boolean).join("+");
}

const symbols: Record<string, string> = {
  ctrl: "⌃",
  mod: isMac ? "⌘" : "Ctrl",
  alt: isMac ? "⌥" : "Alt",
  shift: isMac ? "⇧" : "Shift",
  arrowup: "↑",
  arrowdown: "↓",
  arrowleft: "←",
  arrowright: "→",
  enter: "↵",
  escape: "esc",
  space: "Space",
};

/** True for a sign that each device has, and that the fonts of the texts do not have or draw smaller. */
export const isSign = (label: string) => /^[⌃⌘⌥⇧↵]$/.test(label);

/** The labels of the keys, for the screen. */
export function keyLabels(keys: string): string[] {
  return keys ? keys.split("+").map((k) => symbols[k] ?? k.toUpperCase()) : [];
}

/** True when the keys write a character and not the plain letter of the key. */
const writesText = (e: Key, keys: string) =>
  e.key === "Dead" || (e.key.length === 1 && e.key !== " " && e.key.toLowerCase() !== keys.split("+").at(-1));

let paused = false;

/** Stops the shortcuts while the user selects new keys. */
export function pauseShortcuts(on: boolean) {
  paused = on;
}

/** Runs the action of the pressed keys. */
export function useShortcuts(list: ActionInfo[], changed: Record<string, string>) {
  const ref = useRef({ list, changed });
  ref.current = { list, changed };
  useEffect(() => {
    if (typeof document === "undefined") return;
    const onKey = (e: KeyboardEvent) => {
      if (paused || e.defaultPrevented || e.isComposing) return;
      if (document.querySelector('[role="dialog"], [role="menu"]')) return;
      const keys = keysOfEvent(e);
      const typing = (e.target as HTMLElement | null)?.matches?.("input, textarea");
      // Without Ctrl, Command, or Alt, the key is a part of the text.
      if (!keys || (typing && !/^(ctrl|mod|alt)\+/.test(keys))) return;
      // On a Mac, Alt and a key write a character such as "@" or an accent.
      if (typing && isMac && keys.startsWith("alt+") && writesText(e, keys)) return;
      // In a text, these keys send the text and nothing else.
      if (typing && keys === "mod+enter") return;
      const { list, changed } = ref.current;
      const startedBy = (ownKeys: typeof keysOf) =>
        list.flatMap((a) => {
          const own = ownKeys(a, changed);
          const action = !isFieldKey(a.id, own) && starts(own, keys) ? findAction(a.id) : undefined;
          return action ? [{ action, what: own === keys ? undefined : keys.slice(-1) }] : [];
        });
      // Two commands can have the same keys. The choice of the user wins, then the keys that the page shows.
      const found = [chosenKeysOf, keysOf, moreKeysOf].map(startedBy).find((list) => list.length > 0);
      const best = found?.find((x) => x.action.first?.()) ?? found?.[0];
      if (!best) return;
      e.preventDefault();
      best.action.run(best.what);
    };
    // Listen first, because a text field stops the event.
    document.addEventListener("keydown", onKey, true);
    return () => document.removeEventListener("keydown", onKey, true);
  }, []);
}
