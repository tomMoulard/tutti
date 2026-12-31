import type { ReactNode } from "react";
import { Text, type TextStyle, View } from "react-native";
import { fontStyle, type Weight } from "../fonts";
import { ErrorMark } from "../icons";
import { sizes, useTheme } from "../theme";

export function T(props: {
  children: ReactNode;
  size?: number;
  weight?: Weight;
  /** A code, a command, or a file. */
  code?: boolean;
  bold?: boolean;
  muted?: boolean;
  danger?: boolean;
  color?: string;
  lines?: number;
  heading?: boolean;
  /** Makes the text a link. */
  onPress?: () => void;
  style?: TextStyle;
}) {
  const t = useTheme();
  const size = (props.size ?? sizes.text.normal) * t.scale;
  const color = props.color ?? (props.danger ? t.danger : props.muted ? t.muted : t.ink);
  return (
    <Text
      role={props.heading ? "heading" : props.onPress ? "link" : undefined}
      onPress={props.onPress}
      numberOfLines={props.lines}
      style={[
        {
          color,
          fontSize: size,
          lineHeight: Math.round(size * (size > 18 ? 1.25 : 1.45)),
          letterSpacing: size > 18 ? size * -0.02 : 0,
          ...fontStyle(
            props.code ? t.codeFont : t.font,
            props.weight ?? (props.bold ? "semibold" : "regular"),
          ),
        },
        props.onPress && { color: t.ink, textDecorationLine: "underline" },
        props.style,
      ]}
    >
      {props.children}
    </Text>
  );
}

/** Starts a text with a capital letter, and ends it with a period. */
export const fullSentence = (text: string) =>
  text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? "" : ".");

export function ErrorText(props: {
  text?: string;
  /** For a page with one form: an icon, a larger text, and a complete sentence. */
  marked?: boolean;
}) {
  const t = useTheme();
  if (props.text && props.marked)
    return (
      <View role="alert" style={{ flexDirection: "row", gap: 8 }}>
        {/* The icon stays beside the first line of a long error. */}
        <View style={{ height: Math.round(14 * t.scale * 1.45), justifyContent: "center" }}>
          <ErrorMark size={18} color={t.danger} />
        </View>
        <T danger size={sizes.text.second} style={{ flex: 1 }}>
          {fullSentence(props.text)}
        </T>
      </View>
    );
  return props.text ? (
    <View role="alert">
      <T danger size={sizes.text.small}>
        {props.text}
      </T>
    </View>
  ) : null;
}
