import {
  type ComponentProps,
  type ComponentRef,
  createElement,
  type ReactNode,
  type Ref,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { Platform, TextInput, type TextInputProps, type TextStyle, View } from "react-native";
import { fontStyle, type Weight } from "../fonts";
import { Check, type Icon } from "../icons";
import { corners, sizes, useTheme } from "../theme";
import { ShownState, Touch } from "./press";
import { ErrorText, T } from "./text";

/** Moves the cursor to a field. */
export type InputRef = ComponentRef<typeof TextInput>;

/** A field without a border, for a place that has its own one. */
export function Input(
  props: Omit<TextInputProps, "aria-label"> & { label: string; weight?: Weight; ref?: Ref<InputRef> },
) {
  const t = useTheme();
  const { label, weight, style, ...rest } = props;
  return (
    <TextInput
      aria-label={label}
      placeholderTextColor={t.hint}
      style={[{ color: t.ink, fontSize: sizes.text.normal * t.scale, ...fontStyle(t.font, weight) }, style]}
      {...rest}
    />
  );
}

export function Field(
  props: ComponentProps<typeof Input> & {
    hideLabel?: boolean;
    icon?: Icon;
    /** A search above a list or a grid, which is less strong than what it searches. */
    pale?: boolean;
    right?: ReactNode;
    /** As high as the button beside it. */
    low?: boolean;
    /** The main field of a page. It always has the focus, so it does not show it. */
    large?: boolean;
    /** What is wrong with the text. */
    error?: string;
    /** More about it, below the field. */
    note?: string;
    /** The user can make it higher, with the handle in its corner. */
    resizes?: boolean;
  },
) {
  const t = useTheme();
  const [active, setActive] = useState(false);
  const focus = useContext(ShownState) === "focus" || active;
  const { hideLabel, style, icon: Mark, pale, right, low, large, error, note, resizes, ...rest } = props;
  const ring = focus && !large;
  const disabled = props.editable === false;
  return (
    <View style={{ gap: 6, flexGrow: 1, flexShrink: 1, minWidth: 130 }}>
      {!hideLabel && (
        <T size={sizes.text.second} weight="medium">
          {props.label}
        </T>
      )}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: right && !large ? 8 : 10,
          minHeight: large ? 48 : low ? sizes.touch : 46,
          paddingLeft: resizes ? 0 : 14,
          paddingRight: resizes ? 0 : right ? (large ? 3 : 8) : 14,
          borderRadius: large ? corners.bar : corners.control,
          borderWidth: 1,
          borderColor: error ? t.danger : ring ? t.ink : pale ? t.line : t.edge,
          boxShadow: ring ? `0 0 0 1px ${error ? t.danger : t.ink}` : undefined,
          backgroundColor: disabled ? t.disabled : resizes ? t.area : t.surface,
        }}
      >
        {Mark && <Mark size={large ? 20 : 18} color={pale ? t.muted : t.ink} />}
        <Input
          onFocus={() => setActive(true)}
          onBlur={() => setActive(false)}
          {...{ "aria-invalid": Boolean(error) }}
          style={[
            {
              flex: 1,
              minWidth: 0,
              color: disabled ? t.onDisabled : t.ink,
              paddingVertical: low ? 10 : 11,
              paddingLeft: Mark ? 2 : 0,
            },
            large && { fontSize: 16 * t.scale, paddingHorizontal: 2 },
            resizes && ({ resize: "vertical", paddingHorizontal: 14 } as TextStyle),
            // A long placeholder ends with "...", not in the middle of a letter.
            { textOverflow: "ellipsis" } as TextStyle,
            style,
          ]}
          {...rest}
        />
        {right}
      </View>
      {note && (
        <T size={sizes.text.second} muted>
          {note}
        </T>
      )}
      <ErrorText text={error} />
    </View>
  );
}

/** A line with a point that the user moves. Each move changes the value immediately. */
export function Range(props: {
  label: string;
  /** Read by a screen reader in place of the number. */
  text: string;
  value: number;
  from: number;
  to: number;
  step?: number;
  width: number | "100%";
  onChange: (value: number) => void;
}) {
  const { from, to, value, onChange } = props;
  if (Platform.OS !== "web") return null;
  return createElement("input", {
    type: "range",
    "aria-label": props.label,
    "aria-valuetext": props.text,
    min: from,
    max: to,
    step: props.step ?? 1,
    value,
    onChange: (e: { target: { value: string } }) => onChange(Number(e.target.value)),
    style: { width: props.width, "--part": `${((value - from) / (to - from || 1)) * 100}%` },
  });
}

/** A date, a time, or both, in the time zone of the device. The browser shows its own calendar and clock. */
export function MomentField(props: {
  label: string;
  /** The parts that it asks for. Without this, it is both. */
  only?: "date" | "time";
  /** As "2027-01-31T09:30", or one part of it. Empty until all of it is complete. */
  value: string;
  onChange: (value: string) => void;
}) {
  const t = useTheme();
  return (
    <View
      style={{
        gap: 6,
        flexGrow: 1,
        flexShrink: 1,
        // A date and a time stand beside each other, and are equally wide.
        flexBasis: props.only ? 0 : "auto",
        minWidth: 0,
      }}
    >
      <T size={sizes.text.second} weight="medium">
        {props.label}
      </T>
      {Platform.OS === "web" &&
        createElement("input", {
          type: props.only ?? "datetime-local",
          "aria-label": props.label,
          value: props.value,
          onChange: (e: { target: { value: string } }) => props.onChange(e.target.value),
          style: {
            boxSizing: "border-box",
            width: "100%",
            minHeight: 46,
            padding: "0 14px",
            border: `1px solid ${t.edge}`,
            borderRadius: corners.control,
            backgroundColor: t.surface,
            color: t.ink,
            colorScheme: t.dark ? "dark" : "light",
            fontSize: sizes.text.normal * t.scale,
            ...fontStyle(t.font),
          },
        })}
    </View>
  );
}

/** A number between two limits. It tells the value after the last move. */
export function Slider(props: {
  label: string;
  value: number;
  from: number;
  to: number;
  step?: number;
  /** The smallest value that it gives, when the line starts before it. */
  least?: number;
  /** The text beside it, for example "15 px". */
  text: (value: number) => string;
  onChange: (value: number) => void;
}) {
  const { from, to, least = from, onChange } = props;
  const [moved, setMoved] = useState<number>();
  const value = moved ?? props.value;
  const last = useRef(onChange);
  last.current = onChange;
  const sent = useRef<number>(undefined);
  useEffect(() => {
    if (moved === undefined) return;
    const timer = setTimeout(() => {
      sent.current = moved;
      last.current(moved);
    }, 200);
    return () => clearTimeout(timer);
  }, [moved]);
  // The saved value arrives, and it wins from now on. A move after the save stays, and its save follows.
  useEffect(() => setMoved((m) => (m === sent.current ? undefined : m)), [props.value]);
  return (
    <View style={{ minHeight: sizes.touch, flexDirection: "row", alignItems: "center", gap: 10 }}>
      <Range
        label={props.label}
        text={props.text(value)}
        value={value}
        from={from}
        to={to}
        step={props.step}
        width={120}
        onChange={(n) => setMoved(Math.max(n, least))}
      />
      <T size={sizes.text.second} style={{ minWidth: 44, textAlign: "right" }}>
        {props.text(value)}
      </T>
    </View>
  );
}

export function Switch(props: {
  label: string;
  on: boolean;
  disabled?: boolean;
  /** In a menu, where a row is less high. */
  low?: boolean;
  onChange: (on: boolean) => void;
}) {
  const t = useTheme();
  const { on, disabled } = props;
  const height = 28;
  return (
    <Touch
      role="switch"
      aria-label={props.label}
      aria-checked={on}
      disabled={disabled}
      onPress={() => props.onChange(!on)}
      hitSlop={8}
      style={() => ({
        width: 48,
        height,
        marginHorizontal: 2,
        marginVertical: props.low ? 0 : (sizes.touch - height) / 2,
        borderRadius: 14,
        padding: 3,
        alignItems: on ? "flex-end" : "flex-start",
        backgroundColor: disabled ? t.disabledSwitch : on ? t.ink : t.off,
      })}
    >
      <View
        style={{
          width: 22,
          height: 22,
          borderRadius: 11,
          backgroundColor: on && !disabled ? t.onInk : t.surface,
        }}
      />
    </Touch>
  );
}

/** A choice inside a form, with its text beside the box. */
export function CheckLine(props: { label: string; on: boolean; onChange: (on: boolean) => void }) {
  return (
    <Touch
      role="checkbox"
      aria-label={props.label}
      aria-checked={props.on}
      onPress={() => props.onChange(!props.on)}
      style={() => ({ flexDirection: "row", alignItems: "center", gap: 10, minHeight: sizes.touch })}
    >
      <CheckBox look="form" on={props.on} />
      <T size={sizes.text.second}>{props.label}</T>
    </Touch>
  );
}

const boxes = {
  /** In a list where you can select more than one row. */
  row: { size: 24, corner: 8, line: 1.5, mark: 16 },
  /** Beside a photo in a card of the assistant. */
  card: { size: 22, corner: 7, line: 1.5, mark: 14 },
  /** A choice in a form. */
  form: { size: 20, corner: 2.5, line: 1, mark: 16 },
  /** A choice in a table, with a bold check that fills it. */
  table: { size: 20, corner: 3, line: 1.5, mark: 18 },
  /** Inside a button, for all the rows of a list. */
  all: { size: 18, corner: 2.5, line: 1, mark: 14 },
};

/** The box of something that you can select. */
export function CheckBox(props: { on: boolean; look?: keyof typeof boxes }) {
  const t = useTheme();
  const { on, look = "row" } = props;
  const { size, corner, line, mark } = boxes[look];
  return (
    <View
      style={{
        width: size,
        height: size,
        borderRadius: corner,
        borderWidth: on && look === "table" ? 0 : line,
        borderColor: on || look === "card" ? t.ink : t.strong,
        backgroundColor: on ? t.ink : look === "table" && t.dark ? t.tile : t.surface,
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      {on && <Check size={mark} color={t.onInk} strokeWidth={look === "table" ? 3.4 : undefined} />}
    </View>
  );
}
