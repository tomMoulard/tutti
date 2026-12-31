import { Children, isValidElement, type ReactNode } from "react";
import { View, type ViewStyle } from "react-native";
import { Info } from "../icons";
import { sizes, spaces, useTheme } from "../theme";
import { Net } from "./networks";
import { T } from "./text";

/** A title, a line of help, and one card. */
export function Section(props: {
  title?: string;
  /** Shows the icon of a network beside the title. */
  network?: string;
  note?: string;
  children: ReactNode;
}) {
  return (
    <View style={{ gap: 10 }}>
      {(props.title || props.note) && (
        <View style={{ gap: 2 }}>
          {props.title && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: spaces.gap }}>
              {props.network && <Net network={props.network} />}
              <T bold heading style={{ flexShrink: 1 }}>
                {props.title}
              </T>
            </View>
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

/** Something to know before a choice. */
export function InfoBox(props: { text: string }) {
  const t = useTheme();
  return (
    <View
      style={{
        flexDirection: "row",
        gap: 10,
        paddingVertical: 12,
        paddingHorizontal: 14,
        borderRadius: t.radius,
        backgroundColor: t.panel,
      }}
    >
      <Info color={t.ink} />
      <T size={sizes.text.second} style={{ flex: 1 }}>
        {props.text}
      </T>
    </View>
  );
}
