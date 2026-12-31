import { type ReactNode, useState } from "react";
import { useWindowDimensions, View, type ViewStyle } from "react-native";
import { fontStyle } from "../fonts";
import { spaces, useTheme } from "../theme";
import { Input } from "./fields";
import { T } from "./text";

/** A field for the text of a file, with its name and its buttons above it. */
export function CodeField(props: {
  label: string;
  /** The name of the file. */
  title: string;
  value: string;
  onChangeText: (text: string) => void;
  buttons?: ReactNode;
  /** The line below the text. */
  foot?: ReactNode;
  /** The height of the text. Without it, the field takes the free space. */
  lines?: number;
}) {
  const t = useTheme();
  const [focus, setFocus] = useState(false);
  const { lines } = props;
  const look = useCodeLook();
  const part: ViewStyle = {
    flexDirection: "row",
    alignItems: "center",
    gap: spaces.gap,
    paddingHorizontal: 16,
    borderColor: t.line,
  };
  return (
    <View
      style={{
        flexGrow: lines ? 0 : 1,
        borderRadius: t.radius,
        borderWidth: 1,
        borderColor: focus ? t.ink : t.edge,
        boxShadow: focus ? `0 0 0 1px ${t.ink}` : undefined,
        backgroundColor: t.surface,
        overflow: "hidden",
      }}
    >
      <View
        style={{
          ...part,
          minHeight: 56,
          paddingVertical: 6,
          paddingRight: 8,
          borderBottomWidth: 1,
          backgroundColor: t.panel,
        }}
      >
        <T size={14} weight="medium" lines={1} style={{ flex: 1 }}>
          {props.title}
        </T>
        {props.buttons}
      </View>
      <Input
        label={props.label}
        multiline
        spellCheck={false}
        autoCapitalize="none"
        value={props.value}
        onChangeText={props.onChangeText}
        onFocus={() => setFocus(true)}
        onBlur={() => setFocus(false)}
        style={{
          ...look,
          ...(lines ? { height: look.lineHeight * lines + 32 } : { flex: 1, minHeight: 0 }),
          padding: 16,
          color: t.ink,
        }}
      />
      {props.foot && <View style={{ ...part, paddingVertical: 12, borderTopWidth: 1 }}>{props.foot}</View>}
    </View>
  );
}

/** A part of a file, only to read. */
export function CodeText(props: { label: string; text: string }) {
  const t = useTheme();
  return (
    <View
      role="group"
      aria-label={props.label}
      style={{
        paddingHorizontal: 16,
        paddingVertical: 14,
        borderRadius: t.radius,
        borderWidth: 1,
        borderColor: t.line,
        backgroundColor: t.surface,
      }}
    >
      <T style={{ ...useCodeLook(), userSelect: "text" }}>{props.text}</T>
    </View>
  );
}

function useCodeLook() {
  const { scale, codeFont } = useTheme();
  const phone = useWindowDimensions().width < 600;
  const fontSize = (phone ? 13 : 14) * scale;
  return { ...fontStyle(codeFont), fontSize, lineHeight: Math.round(fontSize * 1.55) };
}
