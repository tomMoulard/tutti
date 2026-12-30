import { type ReactNode, useEffect, useRef, useState } from "react";
import { Pressable, View } from "react-native";
import { runSoon } from "./actions";
import { api, useAction, useLive } from "./api";
import type { Focus } from "./ChatScreen";
import { hasDraft } from "./drafts";
import { ChangeKind, type Chat, ChatAction, type Message } from "./gen/tutti/v1/tutti_pb";
import { Archive, Check, Draft, Hide, type Icon, Look, Mute, Next, Phone, Pin, Plus } from "./icons";
import { chatKey, flagOf, usePrefs } from "./prefs";
import { doPresses, hasPresses } from "./presses";
import { useTheme } from "./theme";
import { time } from "./time";
import { Button, ErrorText, Net, Row, Sheet, T } from "./ui";

/** The actions of a gesture on a chat. `on` is the text when the flag is set. */
export const chatActions: Partial<Record<ChatAction, { label: string; on?: string; icon: Icon }>> = {
  [ChatAction.DRAFT]: { label: "Draft a reply", icon: Draft },
  [ChatAction.PIN]: { label: "Pin", on: "Unpin", icon: Pin },
  [ChatAction.ARCHIVE]: { label: "Archive", on: "Unarchive", icon: Archive },
  [ChatAction.HIDE]: { label: "Hide", on: "Show", icon: Hide },
  [ChatAction.MUTE]: { label: "Mute", on: "Unmute", icon: Mute },
  [ChatAction.READ]: { label: "Mark as read", icon: Check },
  [ChatAction.CALL]: { label: "Call", icon: Phone },
  [ChatAction.PREVIEW]: { label: "Preview", icon: Look },
  [ChatAction.NEXT_UNREAD]: { label: "Next unread", icon: Next },
  [ChatAction.NEW_WINDOW]: { label: "Open in a new window", icon: Plus },
};

const done: Partial<Record<ChatAction, { off: string; on: string }>> = {
  [ChatAction.PIN]: { off: "Pinned", on: "Unpinned" },
  [ChatAction.ARCHIVE]: { off: "Archived", on: "Back in the list" },
  [ChatAction.HIDE]: { off: "Hidden", on: "No longer hidden" },
  [ChatAction.MUTE]: { off: "Muted", on: "No longer muted" },
};

type Target = Chat["target"];
const windowName = "chat";
/** The start of the ID of a row in the chat list. */
export const rowPrefix = "chat-row-";
/** A message gets this event when two fingers go up on it. */
export const twoFingers = "twofingers";

/**
 * The chat in the address of a new window, as text for readTarget of notify.ts.
 * The address loses it, for a reload.
 */
export function targetOfWindow(): string | undefined {
  if (typeof location === "undefined") return undefined;
  const text = new URLSearchParams(location.search).get(windowName) ?? "";
  if (!/^(activity|(personId|teamId)\/[^/]+)$/.test(text)) return undefined;
  history.replaceState(null, "", location.pathname);
  return text;
}

/** Reads the last messages of a chat. It marks nothing as read. */
async function lastMessages(target: Target, limit: number, hub = api): Promise<Message[]> {
  if (target.case === "teamId") return (await hub.getTeamChat({ teamId: target.value, limit })).messages;
  return (await hub.getPersonChat({ personId: target.value ?? "", limit })).messages;
}

/** Runs the gestures on the chats, and shows what the user can undo. */
export function useChatGestures(props: {
  /** The chats in the order of the screen. */
  chats: Chat[];
  selected?: string;
  onOpen: (target: Target, at?: Focus) => void;
}): {
  act: (action: ChatAction, chat?: Chat) => void;
  presses: () => void;
  opened: (chat: Chat) => void;
  view: ReactNode;
} {
  const t = useTheme();
  const { onChat, times, gestureUndo, assistantOn } = usePrefs();
  const { run, error } = useAction();
  const [undo, setUndo] = useState<{ text: string; run: () => Promise<unknown> }>();
  const [peek, setPeek] = useState<Chat>();
  useEffect(() => {
    if (!undo) return;
    const timer = setTimeout(() => setUndo(undefined), gestureUndo * 1000);
    return () => clearTimeout(timer);
  }, [undo, gestureUndo]);

  const act = (action: ChatAction, chat?: Chat) => {
    if (action === ChatAction.NEXT_UNREAD) {
      const at = props.chats.findIndex((c) => chatKey(c) === props.selected);
      const rest = [...props.chats.slice(at + 1), ...props.chats.slice(0, Math.max(0, at))];
      const next = rest.find((c) => c.unread > 0 && !c.flags?.muted);
      if (next) props.onOpen(next.target);
      return;
    }
    if (!chat) return;
    const flag = flagOf[action];
    if (flag) {
      const { pinned = false, archived = false, hidden = false, muted = false } = chat.flags ?? {};
      const before = { pinned, archived, hidden, muted };
      const target = chat.target as { case: "personId"; value: string };
      void run(() => api.setChatFlags({ target, flags: { ...before, [flag]: !before[flag] } })).then((ok) => {
        const text = done[action]?.[before[flag] ? "on" : "off"] ?? "";
        if (ok && gestureUndo > 0) setUndo({ text, run: () => api.setChatFlags({ target, flags: before }) });
      });
    }
    if (action === ChatAction.READ) {
      void run(async () => {
        const last = (await lastMessages(chat.target, 1)).at(-1);
        const target = chat.target as { case: "personId"; value: string };
        if (last) await api.markRead({ target, lastMessageId: last.id });
      });
    }
    if (action === ChatAction.PREVIEW) setPeek(chat);
    if (action === ChatAction.CALL) {
      props.onOpen(chat.target);
      runSoon("call");
    }
    if (action === ChatAction.DRAFT) {
      props.onOpen(chat.target);
      // The assistant never replaces a text of the user.
      const own = hasDraft(chat.target.value ?? "");
      runSoon(assistantOn && !own ? "draft" : "write", "write");
    }
    if (action === ChatAction.NEW_WINDOW) {
      const address = `${location.pathname}?${windowName}=${encodeURIComponent(chatKey(chat))}`;
      // The Android app has one window only.
      if (!window.open(address, "_blank")) props.onOpen(chat.target);
    }
  };

  /** Does the buttons of the notifications that wait, with the undo of a gesture. */
  const presses = () => {
    if (!hasPresses()) return; // An error of a gesture stays on the screen.
    void run(async () => {
      const last = await doPresses();
      if (!last || gestureUndo <= 0) return;
      const { target, before } = last;
      setUndo({
        text: done[ChatAction.ARCHIVE]?.off ?? "",
        run: () => api.setChatFlags({ target, flags: before }),
      });
    });
  };

  // The first tap opens the chat, and the second one can be on a new screen. So
  // the page looks at the place and the time, and the first tap does not wait.
  const click = useRef({ x: 0, y: 0, at: 0 });
  const first = useRef<Chat>(undefined);
  const latest = useRef({ act, onChat, times });
  latest.current = { act, onChat, times };
  useEffect(() => {
    if (typeof document === "undefined") return;
    const onClick = (e: MouseEvent) => {
      const { x, y, at } = click.current;
      // The time of the click, and not of this call: the new chat can keep the page busy.
      const now = { x: e.clientX, y: e.clientY, at: e.timeStamp };
      click.current = now;
      const chat = first.current;
      first.current = undefined;
      const { act: go, onChat: on, times: speed } = latest.current;
      if (!chat || e.detail === 0 || now.at - at > speed.tap || on.double === ChatAction.NONE) return;
      if (Math.hypot(now.x - x, now.y - y) > 24) return;
      // The rows are near each other, and the list can move between the clicks.
      const row = (e.target as Element | null)?.closest?.(`[id^="${rowPrefix}"]`);
      if (row && row.id !== `${rowPrefix}${chatKey(chat)}`) return;
      e.preventDefault();
      e.stopPropagation();
      go(on.double, chat);
    };
    // With a key between them, two clicks are not a double tap.
    const onKey = () => {
      first.current = undefined;
    };
    let from: number | undefined;
    const middle = (e: TouchEvent) =>
      [...e.touches].reduce((sum, p) => sum + p.clientY, 0) / e.touches.length;
    const onStart = (e: TouchEvent) => {
      from = e.touches.length === 2 ? middle(e) : undefined;
    };
    const onMove = (e: TouchEvent) => {
      if (from === undefined || e.touches.length !== 2 || from - middle(e) < 70) return;
      from = undefined;
      const on = (e.target as Element | null)?.closest?.('[role="log"] [role="article"], [role="checkbox"]');
      if (document.querySelector('[role="dialog"], [role="menu"]')) return;
      if (on) on.dispatchEvent(new Event(twoFingers));
      else latest.current.act(latest.current.onChat.twoFingers);
    };
    document.addEventListener("click", onClick, true);
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("touchstart", onStart, { passive: true });
    document.addEventListener("touchmove", onMove, { passive: true });
    return () => {
      document.removeEventListener("click", onClick, true);
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("touchstart", onStart);
      document.removeEventListener("touchmove", onMove);
    };
  }, []);

  const view = (
    <>
      {(undo || error) && (
        <View
          role="status"
          style={{
            position: "absolute",
            left: 12,
            bottom: 76,
            maxWidth: 336,
            minHeight: 52,
            flexDirection: "row",
            alignItems: "center",
            gap: 12,
            paddingLeft: 16,
            paddingRight: 8,
            borderRadius: 14,
            backgroundColor: undo ? t.ink : t.surface,
            boxShadow: `0 8px 24px ${t.shadow}`,
          }}
        >
          {undo ? (
            <>
              <T size={14} color={t.onInk}>
                {undo.text}
              </T>
              <Pressable
                role="button"
                aria-label="Undo the gesture"
                onPress={() => {
                  setUndo(undefined);
                  void run(undo.run);
                }}
                style={{ minHeight: 44, justifyContent: "center", paddingHorizontal: 10 }}
              >
                <T size={14} bold color={t.onInk} style={{ textDecorationLine: "underline" }}>
                  Undo
                </T>
              </Pressable>
            </>
          ) : (
            <ErrorText text={error} />
          )}
        </View>
      )}
      {peek && (
        <PeekSheet
          chat={peek}
          onClose={() => setPeek(undefined)}
          onOpen={() => {
            setPeek(undefined);
            props.onOpen(peek.target);
          }}
        />
      )}
    </>
  );
  return {
    act,
    presses,
    opened: (chat) => {
      first.current = chat;
    },
    view,
  };
}

/** The last messages of a chat. The other person does not get a receipt. */
function PeekSheet(props: { chat: Chat; onClose: () => void; onOpen: () => void }) {
  const t = useTheme();
  const { chat } = props;
  const { data, error } = useLive(`peek/${chatKey(chat)}`, [ChangeKind.CHAT], async (hub) => ({
    messages: await lastMessages(chat.target, 8, hub),
  }));
  return (
    <Sheet title={chat.title} onClose={props.onClose}>
      <ErrorText text={error} />
      <View role="log" aria-label="Last messages" style={{ gap: 12 }}>
        {data?.messages.map((m) => (
          <View key={m.id} style={{ flexDirection: "row", gap: 10 }}>
            <Net network={m.network} />
            <View style={{ flex: 1, minWidth: 0 }}>
              <T size={13} muted>
                {m.fromMe ? "You" : m.senderName}, {time(m.sentAt)}
              </T>
              <T lines={4} color={m.deleted ? t.muted : t.ink}>
                {m.deleted
                  ? "This message was deleted"
                  : m.body || m.attachments.map((a) => a.name).join(", ")}
              </T>
            </View>
          </View>
        ))}
      </View>
      <T size={13} muted>
        The messages stay unread until you open the chat.
      </T>
      <Row end>
        <Button kind="solid" label="Open the chat" onPress={props.onOpen} />
      </Row>
    </Sheet>
  );
}

/** Asks before two people become one chat. */
export function MergeSheet(props: { from: Chat; into: Chat; onClose: () => void }) {
  const { from, into } = props;
  const { run, error, busy } = useAction();
  return (
    <Sheet title="Is this the same person?" onClose={props.onClose}>
      <T>
        {from.title} and {into.title} become one chat with the name {into.title}. You can undo it on the page
        People of the settings.
      </T>
      <ErrorText text={error} />
      <Row end>
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label="Merge them"
          disabled={busy}
          onPress={() =>
            void run(() =>
              api.mergePersons({
                keepPersonId: into.target.value ?? "",
                mergePersonId: from.target.value ?? "",
              }),
            ).then((ok) => ok && props.onClose())
          }
        />
      </Row>
    </Sheet>
  );
}
