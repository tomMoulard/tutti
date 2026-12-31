import { useEffect, useSyncExternalStore } from "react";
import { View } from "react-native";
import { useAction } from "./api";
import { ActionBar, Notice } from "./kit";
import { usePrefs } from "./prefs";
import { corners, useTheme } from "./theme";

/** What the user did last, and the way back when there is one. `label` is for a screen reader. */
type Undo = {
  text: string;
  label?: string;
  run?: () => Promise<unknown>;
  /** Also when the gestures offer no way back. */
  always?: boolean;
};

let last: Undo | undefined;
const listeners = new Set<() => void>();

/** Shows a bar with the way back. A new one takes the place of the old one. */
export function offerUndo(undo: Undo | undefined) {
  last = undo;
  for (const l of listeners) l();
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

/** The bar at the bottom of the list. */
export function UndoBar(props: { error?: string }) {
  const t = useTheme();
  const undo = useUndo();
  const { gestureUndo } = usePrefs();
  const { run, error } = useAction();
  const back = undo?.run;
  useEffect(() => {
    if (!undo) return;
    const seconds = undo.always && gestureUndo === 0 ? 5 : gestureUndo;
    const timer = setTimeout(() => offerUndo(undefined), seconds * 1000);
    return () => clearTimeout(timer);
  }, [undo, gestureUndo]);
  const problem = props.error || error;
  if (!undo && !problem) return null;
  return (
    <View
      style={{
        position: "absolute",
        left: 12,
        bottom: 76,
        maxWidth: 336,
        borderRadius: undo ? corners.bar : t.radius,
        boxShadow: `0 8px 24px ${t.shadow}`,
      }}
    >
      {undo ? (
        <ActionBar
          text={undo.text}
          action={back && "Undo"}
          hint={undo.label}
          onPress={() => {
            offerUndo(undefined);
            if (back) void run(back);
          }}
        />
      ) : (
        <Notice state="danger" title={problem} />
      )}
    </View>
  );
}
