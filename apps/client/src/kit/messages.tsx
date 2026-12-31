import type { ReactNode } from "react";
import { View, type ViewStyle } from "react-native";
import { usePrefs } from "../prefs";
import { contrastOf, mix, sizes, type Theme, useTheme } from "../theme";
import { Touch } from "./press";
import { T } from "./text";

/** The colors of a text that left, that arrived, or that did not leave. */
const bubbles = (t: Theme) => ({
  mine: { color: t.onMine, back: t.mine, edge: "transparent" },
  theirs: { color: t.onTheirs, back: t.theirs, edge: "transparent" },
  /** It is on its way, or it waits for an answer of the user. */
  waits: { color: t.ink, back: t.surface, edge: t.strong },
  /** It leaves at its time. */
  later: { color: t.ink, back: t.surface, edge: t.strong },
  failed: { color: t.ink, back: t.surface, edge: t.danger },
  deleted: { color: t.muted, back: t.surface, edge: t.line },
});
type BubbleKind = keyof ReturnType<typeof bubbles>;

/** The shape of a bubble of a chat, for a text that is not a message of a chat. */
export function useBubble(kind: BubbleKind): ViewStyle {
  const t = useTheme();
  const { compact } = usePrefs();
  const { back, edge } = bubbles(t)[kind];
  return {
    paddingHorizontal: 14,
    paddingVertical: compact ? 5 : 10,
    borderRadius: t.radius,
    borderWidth: 1.5,
    borderStyle: kind === "later" ? "dashed" : "solid",
    borderColor: edge,
    backgroundColor: back,
  };
}

/** A text in the shape of a message. */
export function BubbleText(props: { kind: BubbleKind; children: string }) {
  const { color } = bubbles(useTheme())[props.kind];
  return (
    <View style={useBubble(props.kind)}>
      <T color={color}>{props.children}</T>
    </View>
  );
}

/** Something to press on the small line below a message. */
export function LineLink(props: { label: string; onPress: () => void }) {
  return (
    <Touch
      role="button"
      onPress={props.onPress}
      // The finger gets a large target, and the line keeps its height.
      style={() => ({ height: sizes.touch, marginVertical: -13, justifyContent: "center" })}
    >
      <T size={13} weight="medium" style={{ textDecorationLine: "underline" }}>
        {props.label}
      </T>
    </Touch>
  );
}

/** Puts an icon beside a bubble, and a line below it, as in a chat. */
export function Beside(props: { icon: ReactNode; right?: boolean; below?: string; children: ReactNode }) {
  const { lineWidth } = usePrefs();
  const { right } = props;
  return (
    <View
      style={{
        alignSelf: right ? "flex-end" : "flex-start",
        maxWidth: "94%",
        flexDirection: right ? "row-reverse" : "row",
        gap: 8,
      }}
    >
      <View style={{ paddingTop: 12 }}>{props.icon}</View>
      <View
        style={{
          flexShrink: 1,
          minWidth: 0,
          maxWidth: lineWidth,
          gap: 5,
          alignItems: right ? "flex-end" : "flex-start",
        }}
      >
        {props.children}
        {props.below ? (
          <T size={13} muted style={{ paddingHorizontal: 4 }}>
            {props.below}
          </T>
        ) : null}
      </View>
    </View>
  );
}

/** The text that a message answers. `on` is the color behind it. onPress opens the thread of the two. */
export function QuoteBox(props: {
  name: string;
  body: string;
  color?: string;
  on?: string;
  onPress?: () => void;
}) {
  const t = useTheme();
  const { color = t.ink, on = t.surface } = props;
  const softer = mix(on, color, 0.8);
  // The colors of the user can be near each other, and then the text keeps its own one.
  const text = contrastOf(softer, on) >= 4.5 ? softer : color;
  return (
    <Touch
      role={props.onPress && "button"}
      aria-label={props.onPress && `Open the thread of ${props.name}: ${props.body || "File"}`}
      tabIndex={props.onPress ? undefined : -1}
      disabled={!props.onPress}
      onPress={props.onPress}
      style={() => ({ borderLeftWidth: 3, borderColor: t.strong, paddingLeft: 10, marginBottom: 6 })}
    >
      <T size={14} color={text} lines={1}>
        {props.name}
      </T>
      <T size={14} color={text} lines={2}>
        {props.body || "File"}
      </T>
    </Touch>
  );
}

/** A line with a day. The space below it comes from the message, or from `below`. */
export function Separator(props: { text: string; below?: number }) {
  const t = useTheme();
  const { compact } = usePrefs();
  const line = <View style={{ flex: 1, height: 1, backgroundColor: t.line }} />;
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 14,
        paddingTop: compact ? 8 : 14,
        paddingBottom: props.below,
      }}
    >
      {line}
      <T size={13} muted>
        {props.text}
      </T>
      {line}
    </View>
  );
}
