import type { ReactNode } from "react";
import {
  Modal,
  Pressable,
  ScrollView,
  Text,
  TextInput,
  type TextInputProps,
  type TextStyle,
  View,
} from "react-native";
import { useTheme } from "./theme";

export function T(props: {
  children: ReactNode;
  size?: number;
  bold?: boolean;
  muted?: boolean;
  danger?: boolean;
  color?: string;
  lines?: number;
  heading?: boolean;
  style?: TextStyle;
}) {
  const t = useTheme();
  const size = (props.size ?? 15) * t.scale;
  const color = props.color ?? (props.danger ? t.danger : props.muted ? t.muted : t.ink);
  return (
    <Text
      role={props.heading ? "heading" : undefined}
      numberOfLines={props.lines}
      style={[
        { color, fontSize: size, lineHeight: size * 1.4, fontWeight: props.bold ? "600" : "400" },
        props.style,
      ]}
    >
      {props.children}
    </Text>
  );
}

export function Button(props: {
  label: string;
  onPress: () => void;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  kind?: "solid" | "plain";
  color?: string;
  disabled?: boolean;
  selected?: boolean;
}) {
  const t = useTheme();
  const solid = props.kind === "solid";
  const color = props.color ?? t.ink;
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.selected}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed }) => ({
        minHeight: 36,
        justifyContent: "center",
        paddingHorizontal: 12,
        borderRadius: 8,
        borderWidth: 1,
        borderColor: solid || props.selected ? color : t.line,
        backgroundColor: solid ? color : props.selected ? `${color}22` : "transparent",
        opacity: props.disabled ? 0.45 : pressed ? 0.7 : 1,
      })}
    >
      <T size={14} bold={solid || props.selected} color={solid ? t.onInk : color}>
        {props.label}
      </T>
    </Pressable>
  );
}

export function Field(props: TextInputProps & { label: string; hideLabel?: boolean }) {
  const t = useTheme();
  const { label, hideLabel, style, ...rest } = props;
  return (
    <View style={{ gap: 4, flexShrink: 1 }}>
      {!hideLabel && (
        <T size={13} muted>
          {label}
        </T>
      )}
      <TextInput
        aria-label={label}
        placeholderTextColor={t.muted}
        style={[
          {
            color: t.ink,
            backgroundColor: t.surface,
            borderColor: t.line,
            borderWidth: 1,
            borderRadius: 8,
            paddingHorizontal: 10,
            paddingVertical: 8,
            fontSize: 15 * t.scale,
          },
          style,
        ]}
        {...rest}
      />
    </View>
  );
}

export function Row(props: { children: ReactNode; gap?: number; wrap?: boolean }) {
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: props.gap ?? 8,
        flexWrap: props.wrap === false ? "nowrap" : "wrap",
      }}
    >
      {props.children}
    </View>
  );
}

export function Section(props: { title: string; children: ReactNode }) {
  return (
    <View style={{ gap: 10 }}>
      <T bold size={16} heading>
        {props.title}
      </T>
      {props.children}
    </View>
  );
}

export function ErrorText(props: { text?: string }) {
  return props.text ? (
    <View role="alert">
      <T danger size={14}>
        {props.text}
      </T>
    </View>
  ) : null;
}

export function Sheet(props: { title: string; onClose: () => void; children: ReactNode }) {
  const t = useTheme();
  return (
    <Modal transparent animationType="fade" onRequestClose={props.onClose}>
      <View
        style={{
          flex: 1,
          backgroundColor: "#0008",
          alignItems: "center",
          justifyContent: "center",
          padding: 12,
        }}
      >
        <View
          role="dialog"
          aria-label={props.title}
          style={{
            backgroundColor: t.page,
            borderRadius: 14,
            width: "100%",
            maxWidth: 560,
            maxHeight: "92%",
          }}
        >
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              justifyContent: "space-between",
              padding: 16,
              borderBottomWidth: 1,
              borderColor: t.line,
            }}
          >
            <T bold size={18} heading>
              {props.title}
            </T>
            <Button label="Close" onPress={props.onClose} />
          </View>
          <ScrollView contentContainerStyle={{ padding: 16, gap: 22 }}>{props.children}</ScrollView>
        </View>
      </View>
    </Modal>
  );
}
