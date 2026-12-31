import type { ReactNode } from "react";
import { View } from "react-native";
import { useTheme } from "../theme";
import { Tap } from "./press";

/** The frame of a file or of a page in a message. A press opens it. */
export function MediaCard(props: {
  label: string;
  role?: "button" | "link";
  onPress: () => void;
  /** A button beside it, for example the download. */
  right?: ReactNode;
  children: ReactNode;
}) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 300,
        maxWidth: "100%",
        flexDirection: "row",
        alignItems: "center",
        paddingRight: props.right ? 6 : 0,
        borderRadius: t.radius,
        borderWidth: 1,
        borderColor: t.line,
        backgroundColor: t.surface,
      }}
    >
      <Tap
        label={props.label}
        role={props.role ?? "button"}
        corner="frame"
        onPress={props.onPress}
        style={{ flex: 1, minWidth: 0, overflow: "hidden" }}
      >
        {props.children}
      </Tap>
      {props.right}
    </View>
  );
}
