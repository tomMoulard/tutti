import { useEffect, useSyncExternalStore } from "react";
import { Pressable, View } from "react-native";
import { useAction } from "./api";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";
import { ErrorText, T } from "./ui";

/** What the user did last, and the way back. `label` is for a screen reader. */
type Undo = {
  text: string;
  label: string;
  run: () => Promise<unknown>;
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

/** The bar at the bottom of the list, for the gestures, the merges, and the splits. */
export function UndoBar(props: { error?: string }) {
  const t = useTheme();
  const undo = useUndo();
  const { gestureUndo } = usePrefs();
  const { run, error } = useAction();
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
          <T size={14} color={t.onInk} style={{ flexShrink: 1 }}>
            {undo.text}
          </T>
          <Pressable
            role="button"
            aria-label={undo.label}
            onPress={() => {
              offerUndo(undefined);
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
        <ErrorText text={problem} />
      )}
    </View>
  );
}
