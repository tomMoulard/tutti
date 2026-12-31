import { Children, isValidElement, type ReactNode } from "react";
import { View, type ViewStyle } from "react-native";
import { sizes, spaces, useTheme } from "../theme";
import { T } from "./text";

/** A title, a line of help, and one card. */
export function Section(props: { title?: string; note?: string; children: ReactNode }) {
  return (
    <View style={{ gap: 10 }}>
      {(props.title || props.note) && (
        <View style={{ gap: 2 }}>
          {props.title && (
            <T bold heading>
              {props.title}
            </T>
          )}
          {props.note && (
            <T size={sizes.text.second} muted>
              {props.note}
            </T>
          )}
        </View>
      )}
      {props.children}
    </View>
  );
}

/** A surface with a line between its children. */
export function Card(props: { children: ReactNode; padded?: boolean; style?: ViewStyle }) {
  const t = useTheme();
  const box: ViewStyle = {
    backgroundColor: t.surface,
    borderRadius: t.radius,
    borderWidth: 1,
    borderColor: t.line,
    overflow: "hidden",
  };
  if (props.padded)
    return <View style={[box, { padding: spaces.side, gap: 14 }, props.style]}>{props.children}</View>;
  return (
    <View style={[box, props.style]}>
      {Children.toArray(props.children).map((child, i) => (
        <View
          key={isValidElement(child) ? child.key : i}
          style={{ borderTopWidth: i > 0 ? 1 : 0, borderColor: t.line }}
        >
          {child}
        </View>
      ))}
    </View>
  );
}
