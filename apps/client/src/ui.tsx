import { Children, type ComponentRef, type ReactNode, type Ref, useState } from "react";
import {
  Modal,
  Pressable,
  ScrollView,
  Text,
  TextInput,
  type TextInputProps,
  type TextStyle,
  useWindowDimensions,
  View,
  type ViewStyle,
} from "react-native";
import Svg, { Circle } from "react-native-svg";
import * as I from "./icons";
import { fonts, networkColor, networkFill, useTheme } from "./theme";

/** React Native for the web adds `hovered`. The phone apps do not have it. */
type Press = { pressed: boolean; hovered?: boolean };

export function T(props: {
  children: ReactNode;
  size?: number;
  weight?: keyof typeof fonts;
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
        {
          color,
          fontSize: size,
          lineHeight: Math.round(size * (size > 18 ? 1.25 : 1.42)),
          letterSpacing: size > 18 ? -0.3 : 0,
          fontFamily: fonts[props.weight ?? (props.bold ? "semibold" : "regular")],
        },
        props.style,
      ]}
    >
      {props.children}
    </Text>
  );
}

const glyphs: Record<string, I.LucideIcon> = {
  whatsapp: I.Bubble,
  sms: I.Text,
  telegram: I.Plane,
  email: I.Mail,
  slack: I.Hash,
  teams: I.Work,
};

/** The small symbol of a network. A relay team has the group symbol. */
export function Glyph(props: { network: string; size?: number; color?: string }) {
  const t = useTheme();
  const Icon = glyphs[props.network] ?? I.Group;
  return (
    <Icon size={props.size ?? 14} strokeWidth={2.25} color={props.color ?? networkColor(t, props.network)} />
  );
}

/** A ring with one arc for each network. */
export function Ring(props: { networks: string[]; size: number; stroke: number }) {
  const t = useTheme();
  const { networks, size, stroke } = props;
  const r = (size - stroke) / 2;
  const around = 2 * Math.PI * r;
  const arc = around / Math.max(networks.length, 1);
  const gap = networks.length > 1 ? Math.min(stroke * 1.1, size * 0.06) : 0;
  return (
    <Svg width={size} height={size} style={{ transform: [{ rotate: "-90deg" }] }}>
      {(networks.length > 0 ? networks : [""]).map((n, i) => (
        <Circle
          key={n}
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke={n ? networkColor(t, n) : t.line}
          strokeWidth={stroke}
          strokeDasharray={[arc - gap, around - arc + gap]}
          strokeDashoffset={-(arc * i + gap / 2)}
        />
      ))}
    </Svg>
  );
}

function initials(name: string): string {
  const words = name.split(/\s+/).filter((w) => /^[\p{L}\p{N}]/u.test(w));
  const first = [...(words[0] ?? "?")][0] ?? "?";
  const last = words.length > 1 ? ([...(words.at(-1) ?? "")][0] ?? "") : "";
  return (first + last).toUpperCase();
}

/** The person is the main object. The ring shows where you can reach them. */
export function Avatar(props: { name: string; networks: string[]; size?: number; group?: boolean }) {
  const t = useTheme();
  const size = props.size ?? 46;
  const stroke = size >= 40 ? 2.5 : 2;
  const inner = size - stroke * 4;
  return (
    <View aria-hidden style={{ width: size, height: size, alignItems: "center", justifyContent: "center" }}>
      <View style={{ position: "absolute", top: 0, left: 0 }}>
        <Ring networks={props.networks} size={size} stroke={stroke} />
      </View>
      <View
        style={{
          width: inner,
          height: inner,
          borderRadius: inner / 2,
          backgroundColor: t.raised,
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        {props.group ? (
          <I.Group size={inner * 0.48} color={t.ink} strokeWidth={2} />
        ) : (
          <T size={(inner * 0.36) / t.scale} bold>
            {initials(props.name)}
          </T>
        )}
      </View>
    </View>
  );
}

/** The mark of Tutti: all the networks in one ring. */
export function Mark(props: { size: number }) {
  const t = useTheme();
  return <Ring networks={Object.keys(t.networks)} size={props.size} stroke={props.size * 0.2} />;
}

export function Button(props: {
  label: string;
  onPress: () => void;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  /** "light" is for a button on a colored background. */
  kind?: "solid" | "soft" | "quiet" | "light";
  icon?: I.LucideIcon;
  danger?: boolean;
  disabled?: boolean;
  small?: boolean;
}) {
  const t = useTheme();
  const kind = props.kind ?? "soft";
  const ink = props.danger ? t.danger : t.ink;
  const color = kind === "solid" ? t.onInk : kind === "light" ? "#15181D" : ink;
  const back = { solid: t.ink, soft: t.raised, quiet: "transparent", light: "#FFFFFF" }[kind];
  const Icon = props.icon;
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.label}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: props.small ? 32 : 40,
        flexDirection: "row",
        gap: 7,
        alignItems: "center",
        justifyContent: "center",
        paddingHorizontal: props.small ? 12 : 16,
        borderRadius: 20,
        backgroundColor: kind === "quiet" && hovered ? t.hover : back,
        opacity: props.disabled ? 0.4 : pressed ? 0.7 : hovered && kind !== "quiet" ? 0.86 : 1,
      })}
    >
      {Icon && <Icon size={16} color={color} strokeWidth={2.25} />}
      <T size={props.small ? 13 : 14} weight="semibold" color={color} lines={1}>
        {props.label}
      </T>
    </Pressable>
  );
}

export function IconButton(props: {
  label: string;
  icon: I.LucideIcon;
  onPress: () => void;
  disabled?: boolean;
  size?: number;
  /** A background. The icon is then white. */
  fill?: string;
  active?: boolean;
}) {
  const t = useTheme();
  const size = props.size ?? 40;
  const Icon = props.icon;
  return (
    <Pressable
      role="button"
      aria-label={props.label}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        width: size,
        height: size,
        borderRadius: size / 2,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.fill ?? (hovered || props.active ? t.raised : "transparent"),
        opacity: props.disabled ? 0.35 : pressed ? 0.7 : 1,
      })}
    >
      <Icon size={Math.round(size * 0.5)} color={props.fill ? "#FFFFFF" : t.ink} strokeWidth={2} />
    </Pressable>
  );
}

/** One choice of a small set, for example a network or a topic. */
export function Chip(props: {
  label: string;
  hint?: string;
  selected: boolean;
  onPress: () => void;
  /** Undefined when the choice is not a place. */
  network?: string;
  icon?: I.LucideIcon;
}) {
  const t = useTheme();
  const place = props.network !== undefined;
  const fill = place ? networkFill(t, props.network ?? "") : t.ink;
  const color = props.selected ? (place ? "#FFFFFF" : t.onInk) : t.ink;
  const Icon = props.icon;
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: 32,
        maxWidth: 260,
        flexDirection: "row",
        alignItems: "center",
        gap: 6,
        paddingHorizontal: 12,
        borderRadius: 16,
        backgroundColor: props.selected ? fill : t.raised,
        opacity: pressed ? 0.7 : hovered ? 0.86 : 1,
      })}
    >
      {place && <Glyph network={props.network ?? ""} color={props.selected ? color : undefined} />}
      {Icon && <Icon size={14} color={props.selected ? color : t.muted} strokeWidth={2.25} />}
      <T size={13} weight={props.selected ? "semibold" : "medium"} color={color} lines={1}>
        {props.label}
      </T>
    </Pressable>
  );
}

/** Two to five choices of equal importance. Exactly one is active. */
export function Segments<V>(props: {
  options: { label: string; value: V }[];
  value: V;
  onChange: (v: V) => void;
  /** Uses more lines when the options do not fit on one. */
  wrap?: boolean;
}) {
  const t = useTheme();
  return (
    <View
      style={{
        flexDirection: "row",
        flexWrap: props.wrap ? "wrap" : "nowrap",
        backgroundColor: t.raised,
        borderRadius: 12,
        padding: 3,
        gap: 2,
      }}
    >
      {props.options.map((o) => {
        const on = o.value === props.value;
        return (
          <Pressable
            key={o.label}
            role="button"
            aria-label={o.label}
            aria-pressed={on}
            onPress={() => props.onChange(o.value)}
            style={({ pressed }) => ({
              flexGrow: 1,
              flexShrink: props.wrap ? 0 : 1,
              flexBasis: props.wrap ? "auto" : 0,
              minWidth: 0,
              minHeight: 34,
              paddingHorizontal: props.wrap ? 12 : 2,
              borderRadius: 9,
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: on ? (t.dark ? "#454A54" : t.surface) : "transparent",
              opacity: pressed ? 0.7 : 1,
            })}
          >
            <T size={13} weight={on ? "semibold" : "medium"} color={on ? t.ink : t.muted} lines={1}>
              {o.label}
            </T>
          </Pressable>
        );
      })}
    </View>
  );
}

export function Field(
  props: TextInputProps & {
    label: string;
    hideLabel?: boolean;
    icon?: I.LucideIcon;
    ref?: Ref<ComponentRef<typeof TextInput>>;
  },
) {
  const t = useTheme();
  const [focus, setFocus] = useState(false);
  const { label, hideLabel, style, icon: Icon, ...rest } = props;
  return (
    <View style={{ gap: 6, flexGrow: 1, flexShrink: 1, minWidth: 130 }}>
      {!hideLabel && (
        <T size={13} weight="medium" muted>
          {label}
        </T>
      )}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 8,
          paddingHorizontal: 12,
          borderRadius: 12,
          borderWidth: 1.5,
          borderColor: focus ? t.ink : "transparent",
          backgroundColor: t.raised,
        }}
      >
        {Icon && <Icon size={16} color={t.muted} strokeWidth={2.25} />}
        <TextInput
          aria-label={label}
          placeholderTextColor={t.muted}
          onFocus={() => setFocus(true)}
          onBlur={() => setFocus(false)}
          style={[
            {
              flex: 1,
              minWidth: 0,
              color: t.ink,
              paddingVertical: 9,
              fontSize: 15 * t.scale,
              fontFamily: fonts.regular,
            },
            style,
          ]}
          {...rest}
        />
      </View>
    </View>
  );
}

export function Row(props: { children: ReactNode; gap?: number; wrap?: boolean; end?: boolean }) {
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        justifyContent: props.end ? "flex-end" : "flex-start",
        gap: props.gap ?? 8,
        flexWrap: props.wrap === false ? "nowrap" : "wrap",
      }}
    >
      {props.children}
    </View>
  );
}

/** A titled group. The explanation is below the group, as in phone settings. */
export function Section(props: { title?: string; note?: string; children: ReactNode }) {
  return (
    <View style={{ gap: 8 }}>
      {props.title && (
        <View style={{ paddingHorizontal: 4 }}>
          <T bold size={14} heading>
            {props.title}
          </T>
        </View>
      )}
      {props.children}
      {props.note && (
        <View style={{ paddingHorizontal: 4 }}>
          <T size={13} muted>
            {props.note}
          </T>
        </View>
      )}
    </View>
  );
}

/** A surface with a line between its children. */
export function Card(props: { children: ReactNode; padded?: boolean; style?: ViewStyle }) {
  const t = useTheme();
  if (props.padded) {
    return (
      <View style={[{ backgroundColor: t.surface, borderRadius: 16, padding: 14, gap: 12 }, props.style]}>
        {props.children}
      </View>
    );
  }
  return (
    <View style={[{ backgroundColor: t.surface, borderRadius: 16, overflow: "hidden" }, props.style]}>
      {Children.toArray(props.children).map((child, i) => (
        <View key={i} style={{ borderTopWidth: i > 0 ? 1 : 0, borderColor: t.line }}>
          {child}
        </View>
      ))}
    </View>
  );
}

export function ListRow(props: {
  title: string;
  subtitle?: string;
  hint?: string;
  left?: ReactNode;
  icon?: I.LucideIcon;
  right?: ReactNode;
  selected?: boolean;
  onPress?: () => void;
}) {
  const t = useTheme();
  const Icon = props.icon;
  const content = (
    <>
      {props.left}
      {Icon && <Icon size={19} color={t.ink} strokeWidth={2} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium" lines={1}>
          {props.title}
        </T>
        {props.subtitle && (
          <T size={13} muted lines={2}>
            {props.subtitle}
          </T>
        )}
      </View>
      {props.right}
    </>
  );
  const style: ViewStyle = {
    minHeight: 50,
    flexDirection: "row",
    alignItems: "center",
    gap: 12,
    paddingHorizontal: 14,
    paddingVertical: 8,
  };
  if (!props.onPress) return <View style={style}>{content}</View>;
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.title}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        ...style,
        backgroundColor: hovered ? t.hover : "transparent",
        opacity: pressed ? 0.7 : 1,
      })}
    >
      {content}
    </Pressable>
  );
}

export function SwitchRow(props: {
  title: string;
  subtitle?: string;
  on: boolean;
  onChange: (on: boolean) => void;
}) {
  const t = useTheme();
  return (
    <Pressable
      role="switch"
      aria-label={props.title}
      aria-checked={props.on}
      onPress={() => props.onChange(!props.on)}
    >
      <ListRow
        title={props.title}
        subtitle={props.subtitle}
        right={
          <View
            style={{
              width: 44,
              height: 26,
              borderRadius: 13,
              padding: 3,
              alignItems: props.on ? "flex-end" : "flex-start",
              backgroundColor: props.on ? t.ink : t.raised,
            }}
          >
            <View
              style={{
                width: 20,
                height: 20,
                borderRadius: 10,
                backgroundColor: props.on ? t.onInk : t.muted,
              }}
            />
          </View>
        }
      />
    </Pressable>
  );
}

export function ErrorText(props: { text?: string }) {
  return props.text ? (
    <View role="alert">
      <T danger size={14} weight="medium">
        {props.text}
      </T>
    </View>
  ) : null;
}

/** A dialog on a large screen, and a sheet from the bottom on a phone. */
export function Sheet(props: { title: string; onClose: () => void; children: ReactNode }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  return (
    <Modal transparent animationType={phone ? "slide" : "fade"} onRequestClose={props.onClose}>
      <View
        style={{
          flex: 1,
          alignItems: "center",
          justifyContent: phone ? "flex-end" : "center",
          padding: phone ? 0 : 24,
        }}
      >
        <Pressable
          aria-hidden
          tabIndex={-1}
          onPress={props.onClose}
          style={{ position: "absolute", top: 0, right: 0, bottom: 0, left: 0, backgroundColor: t.scrim }}
        />
        <View
          role="dialog"
          aria-label={props.title}
          style={{
            backgroundColor: t.canvas,
            borderTopLeftRadius: 24,
            borderTopRightRadius: 24,
            borderBottomLeftRadius: phone ? 0 : 24,
            borderBottomRightRadius: phone ? 0 : 24,
            width: "100%",
            maxWidth: 480,
            maxHeight: "90%",
            boxShadow: "0 24px 64px #00000040",
          }}
        >
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              justifyContent: "space-between",
              paddingLeft: 20,
              paddingRight: 12,
              paddingTop: 14,
              paddingBottom: 6,
            }}
          >
            <T weight="bold" size={20} heading lines={1}>
              {props.title}
            </T>
            <IconButton label="Close" icon={I.Close} onPress={props.onClose} />
          </View>
          <ScrollView contentContainerStyle={{ padding: 16, paddingTop: 10, paddingBottom: 24, gap: 24 }}>
            {props.children}
          </ScrollView>
        </View>
      </View>
    </Modal>
  );
}
