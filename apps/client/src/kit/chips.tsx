import { type ReactNode, useContext } from "react";
import { ScrollView, useWindowDimensions, View, type ViewStyle } from "react-native";
import { Close, type Icon } from "../icons";
import { corners, sizes, spaces, useTheme } from "../theme";
import { Below } from "./below";
import { Net } from "./networks";
import { Touch } from "./press";
import { T } from "./text";

/** One choice of a small set, for example a topic. */
export function Chip(props: {
  label: string;
  hint?: string;
  /** Without this, the chip does something, and is not a choice. */
  selected?: boolean;
  /** Shows a complete sentence. */
  long?: boolean;
  onPress: () => void;
  network?: string;
  icon?: Icon;
  /** Has the shape of a button, for a short word such as a day. "wide" is for a longer one, such as a filter. */
  block?: boolean | "wide";
}) {
  const t = useTheme();
  const { block } = props;
  const Mark = props.icon;
  return (
    <Touch
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        minHeight: sizes.touch,
        maxWidth: props.long ? undefined : 260,
        flexShrink: props.long ? 0 : undefined,
        flexDirection: "row",
        alignItems: "center",
        justifyContent: "center",
        minWidth: sizes.touch,
        gap: 7,
        paddingHorizontal: block === "wide" ? 13 : block ? 8 : 14,
        borderRadius: block ? corners.control : sizes.touch / 2,
        borderWidth: 1,
        borderColor: props.selected ? t.ink : block ? t.soft : t.edge,
        backgroundColor: props.selected
          ? t.ink
          : pressed
            ? t.pressed
            : hovered
              ? block
                ? t.selected
                : t.soft
              : block
                ? t.soft
                : t.surface,
      })}
    >
      {props.network !== undefined && <Net network={props.network} size={20} />}
      {Mark && <Mark size={16} color={props.selected ? t.onInk : t.ink} />}
      <T
        size={14}
        weight="medium"
        color={props.selected ? t.onInk : t.ink}
        lines={1}
        style={{ flexShrink: 1 }}
      >
        {props.label}
      </T>
    </Touch>
  );
}

/** One word of a list that the user makes. A press removes it, unless it must stay. */
export function ListChip(props: { label: string; onRemove?: () => void }) {
  const t = useTheme();
  const look: ViewStyle = {
    minHeight: sizes.touch,
    maxWidth: "100%",
    flexDirection: "row",
    alignItems: "center",
    gap: spaces.gap,
    paddingLeft: 14,
    paddingRight: props.onRemove ? 10 : 14,
    borderRadius: corners.control,
    borderWidth: 1,
    borderColor: t.edge,
  };
  const text = (
    <T size={sizes.text.second} weight="medium" lines={1} style={{ flexShrink: 1 }}>
      {props.label}
    </T>
  );
  if (!props.onRemove) return <View style={look}>{text}</View>;
  return (
    <Touch
      role="button"
      aria-label={`Remove ${props.label}`}
      onPress={props.onRemove}
      style={({ pressed, hovered }) => ({
        ...look,
        backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.surface,
      })}
    >
      {text}
      <Close size={16} color={t.ink} />
    </Touch>
  );
}

/**
 * Chips in one row. On a phone the row moves to the side, up to the edges of
 * the place around it, and `side` is the space there.
 */
export function ChipRow(props: {
  side: number;
  gap?: number;
  /** One row on a large screen too, for a place that must keep its height. */
  one?: boolean;
  children: ReactNode;
}) {
  const phone = useWindowDimensions().width < 600;
  if (!phone && !props.one)
    return (
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: props.gap ?? 8 }}>{props.children}</View>
    );
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      keyboardShouldPersistTaps="handled"
      style={{ marginHorizontal: -props.side }}
      contentContainerStyle={{ gap: props.gap ?? 8, paddingHorizontal: props.side }}
    >
      {props.children}
    </ScrollView>
  );
}

/** One list of a page with many lists. The open one has a line below it. */
export function LineTab(props: {
  label: string;
  icon?: Icon;
  /** Has less space at its sides, for a phone. */
  tight?: boolean;
  selected: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { icon: Mark, selected } = props;
  const color = selected ? t.ink : t.muted;
  return (
    <Touch
      role="button"
      aria-label={props.label}
      aria-pressed={selected}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        minHeight: 46,
        flexDirection: "row",
        alignItems: "center",
        gap: 6,
        paddingHorizontal: props.tight ? 9 : 12,
        borderBottomWidth: 2,
        borderColor: selected ? t.ink : "transparent",
        backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
      })}
    >
      {Mark && <Mark size={18} color={color} />}
      <T size={14} weight={selected ? "semibold" : "medium"} color={color}>
        {props.label}
      </T>
    </Touch>
  );
}

const equalParts = {
  display: "grid",
  gridAutoFlow: "column",
  gridAutoColumns: "1fr",
  flexGrow: 1,
  maxWidth: "100%",
} as unknown as ViewStyle;

/** Two to five choices of equal importance. One is active, or with `values` some of them. */
export function Segments<V>(props: {
  /**
   * The hint is for a screen reader, when the label is a sign. A network shows only its icon.
   * In a control with `fill`, a choice with a larger share is wider. Without it, a sign can have a width.
   */
  options: { label: string; hint?: string; value: V; network?: string; share?: number; width?: number }[];
  value?: V;
  /** The active choices, when more than one can be active. */
  values?: V[];
  onChange: (v: V) => void;
  /** The choice shows a different form, and is not a value. */
  tabs?: boolean;
  /**
   * The space on each side of a text. No text is cut then: the choices that do
   * not fit go to a second row.
   */
  side?: number;
  /**
   * Higher parts, for the main choice of a sheet or of a page. "button" is as high as a
   * button with its frame, and its active choice has the color of the page. "row" has the
   * same height in a row of options.
   */
  high?: boolean | "button" | "row";
  /** A line around each active choice, where more than one can be active. */
  edged?: boolean;
  disabled?: boolean;
  /** Uses the complete width. The parts are equal, but never smaller than their text. */
  fill?: boolean;
}) {
  const t = useTheme();
  // On a phone, the parts are equal. The control stays beside its title when it is small enough.
  // Below the title, it takes the width of the row.
  const below = useContext(Below);
  // A large text needs the space at its sides.
  const side = props.side ?? (below ? (t.scale > 1.2 ? 3 : 8) : props.fill ? 8 : 12);
  const thumb = props.high === "button" ? t.surface : t.thumb;
  const height = !props.high ? 38 : props.high === true ? sizes.touch : 40;
  return (
    <View
      role={props.tabs ? "tablist" : undefined}
      style={[
        { flexDirection: "row", backgroundColor: t.soft, borderRadius: 13, padding: 3, gap: 2 },
        below && equalParts,
        props.side !== undefined && { flexWrap: "wrap" },
      ]}
    >
      {props.options.map((o) => {
        const on = props.values ? props.values.includes(o.value) : o.value === props.value;
        return (
          <Touch
            key={o.label}
            role={props.tabs ? "tab" : "button"}
            aria-label={o.hint ?? o.label}
            {...(props.tabs ? { "aria-selected": on } : { "aria-pressed": on })}
            disabled={props.disabled}
            onPress={() => props.onChange(o.value)}
            style={({ pressed, hovered }) => ({
              opacity: props.disabled ? 0.5 : 1,
              flexGrow: o.share ?? 1,
              flexShrink: 1,
              flexBasis: props.fill ? 0 : "auto",
              minHeight: height,
              minWidth: props.fill ? "auto" : (o.width ?? (below ? 34 : 0)),
              paddingHorizontal: o.width && !props.fill ? 0 : side,
              borderRadius: corners.inner,
              alignItems: "center",
              justifyContent: "center",
              ...(props.edged && { borderWidth: 1, borderColor: on ? t.edge : "transparent" }),
              backgroundColor: on ? thumb : pressed || hovered ? t.pressed : "transparent",
            })}
          >
            {o.network !== undefined ? (
              <Net network={o.network} next={on} />
            ) : (
              <T size={14} weight="medium" lines={1}>
                {o.label}
              </T>
            )}
          </Touch>
        );
      })}
    </View>
  );
}
