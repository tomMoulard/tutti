import { View } from "react-native";
import { Check } from "../icons";
import { corners, useTheme } from "../theme";
import { Touch } from "./press";
import { T } from "./text";

/** One answer of a poll: its mark, the people who picked it, and their part of all the people. */
export function VoteRow(props: {
  label: string;
  /** The names, for example "Inès, Noor". */
  who: string;
  /** From 0 to 1. */
  part: number;
  on: boolean;
  /** The user can pick more than one answer, so the mark is a box. */
  several?: boolean;
  disabled?: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { on } = props;
  return (
    <Touch
      role="checkbox"
      aria-label={[props.label, props.who].filter(Boolean).join(", ")}
      aria-checked={on}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        minHeight: 48,
        marginHorizontal: -8,
        paddingHorizontal: 8,
        borderRadius: corners.inner,
        backgroundColor: pressed ? t.pressed : hovered ? t.hover : "transparent",
      })}
    >
      <View
        style={{
          width: 22,
          height: 22,
          borderRadius: props.several ? 7 : 11,
          borderWidth: 1.5,
          borderColor: on ? t.ink : t.strong,
          backgroundColor: on ? t.ink : t.surface,
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        {on && <Check size={14} color={t.onInk} strokeWidth={2.4} />}
      </View>
      <View style={{ flex: 1, minWidth: 0, gap: 5 }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
          <T style={{ flex: 1 }}>{props.label}</T>
          <T size={13} muted lines={1} style={{ flexShrink: 1, maxWidth: "50%" }}>
            {props.who}
          </T>
        </View>
        <View style={{ height: 5, borderRadius: 3, overflow: "hidden", backgroundColor: t.soft }}>
          <View style={{ width: `${100 * props.part}%`, height: 5, backgroundColor: t.ink }} />
        </View>
      </View>
    </Touch>
  );
}
