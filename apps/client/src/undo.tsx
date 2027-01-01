import { create } from "@bufbuild/protobuf";
import { useEffect, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { useWindowDimensions, View } from "react-native";
import { useAction } from "./api";
import { type Chat, type ChatOptions, ChatOptionsSchema, type Settings } from "./gen/tutti/v1/tutti_pb";
import { ActionBar, Notice } from "./kit";
import { type Change, changeChat, changeSettings, replaceChatOptions, usePrefs } from "./prefs";
import { corners, useTheme } from "./theme";

/** What the user did last, and the way back when there is one. `label` is for a screen reader. */
export type Undo = {
  text: string;
  label?: string;
  run?: () => Promise<unknown>;
  /** Also when the gestures offer no way back. */
  always?: boolean;
  /** How long the way back exists. Without it, the option of the gestures tells. */
  seconds?: number;
};

let last: Undo | undefined;
const listeners = new Set<() => void>();

/** Shows a bar with the way back. A new one takes the place of the old one. */
export function offerUndo(undo: Undo | undefined) {
  last = undo;
  for (const l of listeners) l();
}

/** Changes some options in the menu of the thing that they change, and offers the way back. */
export async function changeHere(text: string, change: (now: Settings) => Change<Settings>) {
  let before: Change<Settings> = {};
  await changeSettings((now) => {
    const next = change(now);
    before = Object.fromEntries(Object.keys(next).map((name) => [name, now[name as keyof Settings]]));
    return next;
  });
  offerUndo({ text, always: true, run: () => changeSettings(() => before) });
}

/** The same for the options of one chat. */
export const changeChatHere = async (text: string, chat: Chat, change: Change<ChatOptions>) =>
  offerUndo({ ...(await changedChat(text, chat, change)), always: true });

/** Changes some options of one chat, and returns the way back. */
export async function changedChat(text: string, chat: Chat, change: Change<ChatOptions>): Promise<Undo> {
  await changeChat(chat, change);
  const before = chat.options ?? create(ChatOptionsSchema);
  return { text, run: () => replaceChatOptions(chat, before) };
}

/** The bar on the screen now. */
export const useUndo = () =>
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => last,
  );

/** The top of the message field on a phone. It grows with its text. */
const topOfField = () => document.querySelector("[data-composer]")?.getBoundingClientRect().top;

/** The bar at the bottom of the list, or above the message field on a phone. No sheet covers it. */
export function UndoBar(props: { error?: string }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const undo = useUndo();
  const { gestureUndo } = usePrefs();
  const { run, error } = useAction();
  const back = undo?.run;
  useEffect(() => {
    if (!undo) return;
    const seconds = undo.seconds ?? (undo.always && gestureUndo === 0 ? 5 : gestureUndo);
    const timer = setTimeout(() => offerUndo(undefined), seconds * 1000);
    return () => clearTimeout(timer);
  }, [undo, gestureUndo]);
  const problem = props.error || error;
  if ((!undo && !problem) || typeof document === "undefined") return null;
  const top = phone ? topOfField() : undefined;
  const aboveField = top !== undefined;
  return createPortal(
    <View
      style={{
        position: "absolute",
        zIndex: 10_000,
        ...(aboveField
          ? { left: 16, right: 16, bottom: window.innerHeight - top + 24 }
          : {
              left: 12,
              bottom: 76,
              maxWidth: 336,
              borderRadius: undo ? corners.bar : t.radius,
              boxShadow: `0 8px 24px ${t.shadow}`,
            }),
      }}
    >
      {undo ? (
        <ActionBar
          large={aboveField}
          text={undo.text}
          action={back && "Undo"}
          hint={undo.label}
          quiet={undo.always}
          onPress={() => {
            offerUndo(undefined);
            if (back) void run(back);
          }}
        />
      ) : (
        <Notice state="danger" title={problem} />
      )}
    </View>,
    document.body,
  );
}
