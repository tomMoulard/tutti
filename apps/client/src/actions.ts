import { useEffect, useRef } from "react";
import type { Network } from "./gen/tutti/v1/tutti_pb";

/**
 * An action is something that the user can do from the keyboard and from
 * quick access. Each screen gives the actions that work at this moment.
 */
export type Action = {
  id: string;
  /** The draft can answer one message, and its ID is then the argument. */
  run: (messageId?: string) => void;
};

/** The name and the default keys of an action. */
export type ActionInfo = { id: string; label: string; keys: string; network?: string };

/** All the actions, in the order of the settings screen. */
export function actionList(networks: Network[]): ActionInfo[] {
  return [
    { id: "palette", label: "Quick access", keys: "mod+k" },
    { id: "search", label: "Find a chat or a message", keys: "/" },
    { id: "search-all", label: "Search messages and files", keys: "alt+shift+f" },
    { id: "next-chat", label: "Next chat", keys: "alt+arrowdown" },
    { id: "previous-chat", label: "Previous chat", keys: "alt+arrowup" },
    { id: "write", label: "Write a message", keys: "alt+m" },
    { id: "next-target", label: "Send with the next network", keys: "alt+n" },
    { id: "attach", label: "Attach a file", keys: "alt+f" },
    { id: "location", label: "Send a location", keys: "alt+shift+g" },
    { id: "draft", label: "Draft a reply", keys: "alt+r" },
    { id: "send-later", label: "Send later", keys: "alt+l" },
    { id: "call", label: "Call", keys: "alt+c" },
    { id: "more", label: "Chat options", keys: "alt+o" },
    { id: "person", label: "Person and topics, or members", keys: "alt+i" },
    { id: "merge", label: "Merge with another chat", keys: "alt+shift+m" },
    { id: "timers", label: "Messages that delete themselves", keys: "alt+shift+t" },
    { id: "analyze", label: "Analyze with AI", keys: "alt+y" },
    { id: "workflows", label: "Workflows", keys: "alt+w" },
    { id: "clear-filters", label: "Show all messages", keys: "alt+0" },
    { id: "pin", label: "Pin or unpin the chat", keys: "alt+p" },
    { id: "mute", label: "Mute or unmute the chat", keys: "alt+s" },
    { id: "archive", label: "Archive or unarchive the chat", keys: "alt+e" },
    { id: "hide", label: "Hide or show the chat", keys: "alt+h" },
    { id: "space", label: "Change space", keys: "mod+shift+s" },
    { id: "chats", label: "Show the chats", keys: "alt+g" },
    { id: "activity", label: "Activity", keys: "alt+a" },
    { id: "starred", label: "Starred messages", keys: "alt+shift+s" },
    { id: "calls", label: "Calls", keys: "alt+shift+c" },
    { id: "threads", label: "Threads", keys: "alt+d" },
    { id: "assistant", label: "Assistant", keys: "alt+x" },
    { id: "fold", label: "Fold or open the chat list", keys: "alt+b" },
    { id: "new-chat", label: "New chat", keys: "alt+j" },
    { id: "new-contact", label: "New contact", keys: "alt+shift+n" },
    { id: "new-team", label: "New team", keys: "alt+t" },
    { id: "settings", label: "Settings", keys: "mod+," },
    { id: "unlock", label: "Show the hidden chats", keys: "alt+u" },
    { id: "lock", label: "Lock the hidden chats", keys: "alt+shift+l" },
    { id: "lock-app", label: "Lock Tutti now", keys: "alt+shift+k" },
    ...networks.map((n, i) => ({
      id: `send:${n.id}`,
      label: `Send with ${n.label}`,
      keys: `alt+${i + 1}`,
      network: n.id,
    })),
    ...networks.map((n, i) => ({
      id: `show:${n.id}`,
      label: `Show only ${n.label}`,
      keys: `alt+shift+${i + 1}`,
      network: n.id,
    })),
  ];
}

export function keysOf(action: ActionInfo, changed: Record<string, string>): string {
  return changed[action.id] ?? action.keys;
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
  return [...screens]
    .reverse()
    .flatMap((s) => s.current)
    .find((a) => a.id === id);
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
  if (e.code.startsWith("Digit") && (e.altKey || e.ctrlKey || e.metaKey)) {
    key = e.code.slice(5);
    named = true;
  } else if (e.altKey && /^(Key|Semicolon|Comma|Period|Slash|Quote|Bracket)/.test(e.code)) {
    key = layout?.get(e.code)?.toLowerCase() ?? e.code.replace("Key", "").toLowerCase();
  }
  if (key === " ") key = "space";
  // Shift is a part of a character such as "?", so only a letter shows it.
  const shift = e.shiftKey && (named || /^\p{L}$/u.test(key));
  return [e.metaKey || e.ctrlKey ? "mod" : "", e.altKey ? "alt" : "", shift ? "shift" : "", key]
    .filter(Boolean)
    .join("+");
}

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);
const symbols: Record<string, string> = {
  mod: isMac ? "⌘" : "Ctrl",
  alt: isMac ? "⌥" : "Alt",
  shift: isMac ? "⇧" : "Shift",
  arrowup: "↑",
  arrowdown: "↓",
  arrowleft: "←",
  arrowright: "→",
  enter: "↵",
  escape: "Esc",
  space: "Space",
};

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
      if (!keys || (typing && !/^(mod|alt)\+/.test(keys))) return;
      // On a Mac, Alt and a key write a character such as "@" or an accent.
      if (typing && isMac && keys.startsWith("alt+") && writesText(e, keys)) return;
      const info = ref.current.list.find((a) => keysOf(a, ref.current.changed) === keys);
      const action = info && findAction(info.id);
      if (!action) return;
      e.preventDefault();
      action.run();
    };
    // Listen first, because a text field stops the event.
    document.addEventListener("keydown", onKey, true);
    return () => document.removeEventListener("keydown", onKey, true);
  }, []);
}
