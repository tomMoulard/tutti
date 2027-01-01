import type { ReactNode } from "react";
import { type GestureResponderEvent, Text, type TextStyle, View } from "react-native";
import { fontStyle, type Weight } from "../fonts";
import { ErrorMark } from "../icons";
import { spaced } from "../phone";
import { sizes, useTheme } from "../theme";

export function T(props: {
  children: ReactNode;
  size?: number;
  weight?: Weight;
  /** A code, a command, or a file. */
  code?: boolean;
  /** A message, which stays as its author wrote it. */
  exact?: boolean;
  bold?: boolean;
  muted?: boolean;
  danger?: boolean;
  color?: string;
  lines?: number;
  /** Its lines are near each other, in a card with a choice. */
  tight?: boolean;
  /** Its lines are a little near each other, in a bar. */
  near?: boolean;
  /** The text is as wide as the longest of these. */
  texts?: string[];
  heading?: boolean;
  /** Makes the text a link. */
  onPress?: (e: GestureResponderEvent) => void;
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
      {...(props.texts && { dataSet: { texts: props.texts.join("\n") } })}
      style={[
        {
          color,
          fontSize: size,
          lineHeight: Math.round(size * (size > 18 ? 1.25 : props.tight ? 1.29 : props.near ? 1.35 : 1.45)),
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
      {/* A person without a name has the number in its place, on each screen. */}
      {typeof props.children === "string" && !props.code && !props.exact
        ? spaced(props.children)
        : props.children}
    </Text>
  );
}

/** Starts a text with a capital letter, and ends it with a period. */
export const fullSentence = (text: string) =>
  text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? "" : ".");

const sentences = (text: string) =>
  fullSentence(text)
    .replace(/([.!?]) /g, "$1\n")
    .split("\n");

export function ErrorText(props: {
  text?: string;
  /** For a page with one form: an icon, a larger text, and complete sentences beside each other. */
  marked?: boolean;
}) {
  const t = useTheme();
  if (props.text && props.marked)
    return (
      <View role="alert" style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
        <ErrorMark size={18} color={t.danger} />
        {sentences(props.text).map((sentence) => (
          <T key={sentence} danger size={sizes.text.second} style={{ flexShrink: 1 }}>
            {sentence}
          </T>
        ))}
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
