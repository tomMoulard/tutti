import { View } from "react-native";
import { useTheme } from "../theme";
import { T } from "./text";

/** A small number. On `signal`, it is the number of people who get a message. */
export function Count(props: { value: number; next?: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        minWidth: 25,
        paddingHorizontal: 5,
        borderRadius: 4,
        alignItems: "center",
        backgroundColor: props.next ? t.signal : t.tile,
        boxShadow: props.next ? `0 0 0 1px ${t.signalEdge}` : undefined,
      }}
    >
      <T size={11} bold color={props.next ? t.onSignal : t.ink} style={{ lineHeight: 17 * t.scale }}>
        {props.value}
      </T>
    </View>
  );
}

/** The number of new messages. */
export function Badge(props: {
  value: number;
  /** On the corner of an avatar. */
  small?: boolean;
  /** At the end of a line, as high as its letters. */
  low?: boolean;
}) {
  const t = useTheme();
  if (props.value === 0) return null;
  const size = props.low ? 16 : props.small ? 18 : 20;
  return (
    <View
      style={{
        minWidth: size,
        height: size,
        paddingHorizontal: props.small ? 5 : 6,
        borderRadius: size / 2,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: t.ink,
      }}
    >
      <T size={(props.small ? 11 : 12) / t.scale} bold color={t.onInk} style={{ lineHeight: size }}>
        {props.value > 99 ? "99+" : props.value}
      </T>
    </View>
  );
}

/** A message was not sent. */
export function FailedMark() {
  const t = useTheme();
  return (
    <View
      style={{
        width: 18,
        height: 18,
        borderRadius: 9,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: t.danger,
      }}
    >
      <T size={12 / t.scale} bold color={t.onDanger} style={{ lineHeight: 18 }}>
        !
      </T>
    </View>
  );
}
