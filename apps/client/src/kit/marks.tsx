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
      }}
    >
      <T size={11} bold color={props.next ? t.onSignal : t.ink} style={{ lineHeight: 17 * t.scale }}>
        {props.value}
      </T>
    </View>
  );
}

/** The number of new messages. */
export function Badge(props: { value: number }) {
  const t = useTheme();
  if (props.value === 0) return null;
  return (
    <View
      style={{
        minWidth: 20,
        height: 20,
        paddingHorizontal: 6,
        borderRadius: 10,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: t.ink,
      }}
    >
      <T size={12 / t.scale} bold color={t.onInk} style={{ lineHeight: 20 }}>
        {props.value > 99 ? "99+" : props.value}
      </T>
    </View>
  );
}
