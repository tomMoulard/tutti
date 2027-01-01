import { type ReactNode, useState } from "react";
import { type PressableProps, View, type ViewStyle } from "react-native";
import { Check } from "../icons";
import { usePrefs } from "../prefs";
import { contrastOf, corners, mix, sizes, type Theme, useTheme } from "../theme";
import { CheckBox, Input } from "./fields";
import type { useAnchor } from "./menus";
import { Touch } from "./press";
import { T } from "./text";

/** The colors of a text that left, that arrived, or that did not leave. */
const bubbles = (t: Theme) => ({
  mine: { color: t.onMine, back: t.mine, edge: "transparent" },
  theirs: { color: t.onTheirs, back: t.theirs, edge: "transparent" },
  /** It is on its way, or it waits for an answer of the user. */
  waits: { color: t.ink, back: t.surface, edge: t.strong },
  /** Only one person of the chat gets it. */
  private: { color: t.ink, back: t.surface, edge: t.ink },
  /** It leaves at its time. */
  later: { color: t.ink, back: t.surface, edge: t.strong },
  failed: { color: t.ink, back: t.surface, edge: t.danger },
  deleted: { color: t.muted, back: t.picture ? t.surface : "transparent", edge: t.line },
  /** Its author deleted it, and Tutti keeps a copy. */
  kept: { color: t.ink, back: t.surface, edge: t.strong },
});
export type BubbleKind = keyof ReturnType<typeof bubbles>;

/** The color of the text in a bubble, and the one behind it. */
export const useBubbleColors = (kind: BubbleKind) => bubbles(useTheme())[kind];

/** The shape of a bubble of a chat. */
export function useBubble(kind: BubbleKind): ViewStyle {
  const t = useTheme();
  const { compact } = usePrefs();
  const { back, edge } = bubbles(t)[kind];
  return {
    paddingHorizontal: 14,
    paddingVertical: compact ? 5 : 10,
    borderRadius: t.radius,
    borderWidth: 1.5,
    borderStyle: ["later", "private", "kept"].includes(kind) ? "dashed" : "solid",
    borderColor: edge,
    backgroundColor: back,
  };
}

/** A text in the shape of a message. */
export function BubbleText(props: {
  kind: BubbleKind;
  /** The most lines that it shows. */
  lines?: number;
  /** The user can select a part of the text. */
  selectable?: boolean;
  /** Without the space for a border, where no text changes its kind. */
  flat?: boolean;
  children: string;
}) {
  const { color } = bubbles(useTheme())[props.kind];
  return (
    <View style={[useBubble(props.kind), props.flat && { borderWidth: 0 }]}>
      <T
        exact
        color={color}
        lines={props.lines}
        style={{ userSelect: props.selectable ? "text" : undefined }}
      >
        {props.children}
      </T>
    </View>
  );
}

/** A text that the user changes in its bubble. The bubble grows with it. */
export function BubbleField(props: {
  label: string;
  value: string;
  onChangeText: (text: string) => void;
  autoFocus?: boolean;
  /** Ends the change. */
  onEscape?: () => void;
}) {
  const { onEscape, ...field } = props;
  const t = useTheme();
  const [focus, setFocus] = useState(false);
  const bubble = useBubble("waits");
  return (
    <View
      style={{
        ...bubble,
        maxWidth: "100%",
        ...(focus && { borderColor: t.ink, boxShadow: `inset 0 0 0 0.5px ${t.ink}` }),
      }}
    >
      {/* The same text gives the field its size, also in a browser without "field-sizing". */}
      <View aria-hidden style={{ minWidth: 80, opacity: 0 }}>
        <T>{`${props.value}\u200B`}</T>
      </View>
      <Input
        {...field}
        multiline
        onKeyPress={(e) => e.nativeEvent.key === "Escape" && onEscape?.()}
        onFocus={() => setFocus(true)}
        onBlur={() => setFocus(false)}
        style={{
          position: "absolute",
          inset: 0,
          width: "100%",
          height: "100%",
          paddingHorizontal: bubble.paddingHorizontal,
          paddingVertical: bubble.paddingVertical,
          lineHeight: sizes.text.normal * t.scale * 1.45,
        }}
      />
    </View>
  );
}

/** Something to press on the small line below a message. */
export function LineLink(props: {
  label: string;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  /** Without a line below it, for a word that stands alone. */
  plain?: boolean;
  /** As quiet as the text around it. */
  muted?: boolean;
  /** In a line with the height of a button. */
  large?: boolean;
  bold?: boolean;
  onPress: () => void;
}) {
  return (
    <Touch
      role="button"
      aria-label={props.hint}
      onPress={props.onPress}
      // The finger gets a large target, and the line keeps its height.
      style={() => ({
        height: sizes.touch,
        marginVertical: -13,
        paddingHorizontal: props.large ? 6 : props.plain ? 0 : 4,
        justifyContent: "center",
      })}
    >
      <T
        size={props.large ? sizes.text.second : sizes.text.small}
        weight={props.muted ? "regular" : props.bold ? "semibold" : "medium"}
        muted={props.muted}
        style={{ textDecorationLine: props.plain ? "none" : "underline" }}
      >
        {props.label}
      </T>
    </Touch>
  );
}

/** The bubble of a message in a chat. The user can act on it with a tap or a long press. */
export function MessageBox(
  props: Pick<PressableProps, "onPress" | "onLongPress" | "delayLongPress"> & {
    kind: BubbleKind;
    /** "bare" is only the text, and "frame" is around a content with its own surface. */
    look?: "bare" | "frame";
    children: ReactNode;
  },
) {
  const { kind, look, ...rest } = props;
  const bubble = useBubble(kind);
  const shape = {
    bare: { ...bubble, paddingHorizontal: 3, paddingVertical: 0, backgroundColor: "transparent" },
    frame: { borderRadius: bubble.borderRadius },
    bubble,
  }[look ?? "bubble"];
  // The keyboard has the buttons of the message.
  return <Touch tabIndex={-1} {...rest} style={() => ({ ...shape, cursor: "auto" })} />;
}

/** A message during a selection. Its own buttons do not work then. */
export function SelectableRow(props: {
  label: string;
  on: boolean;
  /** Has more space above it, as the first message of a sender. */
  first: boolean;
  onPress: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const { on } = props;
  return (
    <Touch
      role="checkbox"
      aria-label={props.label}
      aria-checked={on}
      onPress={props.onPress}
      style={({ hovered }) => ({
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        padding: 8,
        marginTop: props.first ? 6 : 2,
        borderRadius: Math.max(t.radius - 2, 0),
        backgroundColor: on ? t.soft : hovered ? mix(t.surface, t.soft, 0.5) : "transparent",
      })}
    >
      <CheckBox on={on} />
      <View style={{ flex: 1, minWidth: 0, pointerEvents: "none" }}>{props.children}</View>
    </Touch>
  );
}

/** The buttons that show above a message while the pointer is on it. */
export function Toolbar(props: {
  label: string;
  right?: boolean;
  /** Stays while one of its buttons has a menu on the screen. */
  stays?: boolean;
  children: ReactNode;
}) {
  const t = useTheme();
  return (
    <View
      role="toolbar"
      aria-label={props.label}
      {...(props.stays && { dataSet: { stays: "" } })}
      style={{
        position: "absolute",
        top: -44,
        [props.right ? "right" : "left"]: 0,
        flexDirection: "row",
        padding: 2,
        borderRadius: corners.bar,
        borderWidth: 1,
        borderColor: t.edge,
        backgroundColor: t.surface,
        boxShadow: `0 6px 18px ${t.shadow}`,
      }}
    >
      {props.children}
    </View>
  );
}

/** Puts an icon beside a bubble, and a line below it, as in a chat. */
export function Beside(props: {
  icon: ReactNode;
  right?: boolean;
  below?: string;
  /** A check mark after the line below: the text arrived. */
  done?: boolean;
  children: ReactNode;
}) {
  const t = useTheme();
  const { lineWidth } = usePrefs();
  const { right } = props;
  return (
    <View
      style={{
        alignSelf: right ? "flex-end" : "flex-start",
        // The icon is a part of the width.
        maxWidth: `min(${lineWidth}px, 94%)` as ViewStyle["maxWidth"],
        flexDirection: right ? "row-reverse" : "row",
        gap: 8,
      }}
    >
      <View style={{ paddingTop: 12 }}>{props.icon}</View>
      <View
        style={{
          flexShrink: 1,
          minWidth: 0,
          gap: 5,
          alignItems: right ? "flex-end" : "flex-start",
        }}
      >
        {props.children}
        {props.below ? (
          <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 4 }}>
            <T size={13} muted>
              {props.below}
            </T>
            {props.done && <Check size={14} color={t.muted} />}
          </View>
        ) : null}
      </View>
    </View>
  );
}

/** The text that a message answers. `on` is the color behind it. onPress opens the thread of the two. */
export function QuoteBox(props: {
  /** Empty for a message without an author to show. */
  name: string;
  body: string;
  color?: string;
  on?: string;
  /** The name and the text are in one line. */
  short?: boolean;
  onPress?: () => void;
}) {
  const t = useTheme();
  // The empty line below the subject of an email takes the place of its text.
  const body = props.body.replace(/\n\s*\n/g, "\n") || "File";
  const words = props.name ? `${props.name}: ${body}` : body;
  const { color = t.ink, on = t.surface } = props;
  const softer = mix(on, color, 0.8);
  // The colors of the user can be near each other, and then the text keeps its own one.
  const text = contrastOf(softer, on) >= 4.5 ? softer : color;
  return (
    <Touch
      role={props.onPress && "button"}
      aria-label={props.onPress && `Open the thread of ${words}`}
      tabIndex={props.onPress ? undefined : -1}
      disabled={!props.onPress}
      onPress={props.onPress}
      style={() => ({ borderLeftWidth: 3, borderColor: t.strong, paddingLeft: 10, marginBottom: 6 })}
    >
      {!props.short && props.name !== "" && (
        <T size={14} color={text} lines={1}>
          {props.name}
        </T>
      )}
      <T size={14} color={text} lines={2}>
        {props.short ? words : body}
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

/** The line above the first new message. It also tells the day when this message starts one. */
export function NewLine(props: {
  count: number;
  day?: string;
  /** The options of the line open beside its text. */
  menu: Pick<ReturnType<typeof useAnchor>, "ref" | "open">;
}) {
  const t = useTheme();
  const { compact } = usePrefs();
  const line = <View style={{ flex: 1, height: 1.5, backgroundColor: t.ink }} />;
  return (
    <View
      role="separator"
      aria-label="New messages start here"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        paddingTop: compact ? 8 : 14,
      }}
    >
      {line}
      {props.day && (
        <>
          <T size={13} muted>
            {props.day}
          </T>
          {line}
        </>
      )}
      <View ref={props.menu.ref}>
        <LineLink
          plain
          bold
          label={props.day ? "New" : `${props.count} new`}
          hint="Options of this line"
          onPress={props.menu.open}
        />
      </View>
    </View>
  );
}
