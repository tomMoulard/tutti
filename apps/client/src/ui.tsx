import {
  Children,
  type ComponentRef,
  createContext,
  createElement,
  isValidElement,
  type ReactNode,
  type Ref,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import {
  Image,
  Modal,
  Platform,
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
import { useBack } from "./back";
import { fontStyle, type Weight } from "./fonts";
import * as I from "./icons";
import { type Face, useFace, usePhoto } from "./photos";
import { useTheme } from "./theme";

/** React Native for the web adds `hovered`. The phone apps do not have it. */
export type Press = { pressed: boolean; hovered?: boolean };

export function T(props: {
  children: ReactNode;
  size?: number;
  weight?: Weight;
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
  const size = (props.size ?? 15) * t.scale;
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
          ...fontStyle(t.font, props.weight ?? (props.bold ? "semibold" : "regular")),
        },
        props.onPress && { color: t.ink, textDecorationLine: "underline" },
        props.style,
      ]}
    >
      {props.children}
    </Text>
  );
}

const marks: Record<string, I.Icon> = {
  whatsapp: I.WhatsApp,
  signal: I.Signal,
  sms: I.Sms,
  telegram: I.Telegram,
  email: I.Email,
  slack: I.Slack,
  teams: I.Teams,
  imessage: I.IMessage,
  linkedin: I.LinkedIn,
  instagram: I.Instagram,
  messenger: I.Messenger,
  zulip: I.Zulip,
  irc: I.Irc,
  phone: I.Phone,
};

/**
 * The icon of a network, in the color of its network. "next" means that the
 * next message goes there: the tile then has the highlight color, and the icon
 * has the color of the text on it, so the color of a network never says it.
 */
export function Net(props: { network: string; next?: boolean; on?: boolean; size?: number }) {
  const t = useTheme();
  const size = props.size ?? 21;
  const Mark = marks[props.network] ?? I.Group;
  return (
    <View
      {...{ dataSet: { network: props.network } }}
      style={{
        width: size,
        height: size,
        borderRadius: size * 0.29,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.next ? t.signal : props.on ? t.ink : t.tile,
      }}
    >
      <Mark
        size={size * 0.76}
        strokeWidth={1.7}
        color={props.next ? t.onSignal : props.on ? t.onInk : (t.networks[props.network] ?? t.ink)}
      />
    </View>
  );
}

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

function initials(name: string): string {
  if (/^\+?[\d\s().-]+$/.test(name)) return "?";
  const words = name.split(/\s+/).filter((w) => /^[\p{L}\p{N}]/u.test(w));
  const first = [...(words[0] ?? "?")][0] ?? "?";
  const last = words.length > 1 ? ([...(words.at(-1) ?? "")][0] ?? "") : "";
  return (first + last).toUpperCase();
}

/**
 * A circle for a person, and a rounded square for a team. It has the initials
 * when there is no photo, or until the photo loads.
 */
export function Avatar(props: {
  name: string;
  /** Who has the photo. */
  of?: Face;
  /** The photo of a contact that has no chat. */
  photo?: string;
  /** In place of the first letters. */
  short?: string;
  size?: number;
  /** The size of the letters in pixels, where the circle is too small for its usual ones. */
  letters?: number;
  group?: boolean;
  /** On a selected row, the usual background is not visible. */
  selected?: boolean;
}) {
  const t = useTheme();
  const size = props.size ?? 46;
  const face = useFace(props.of);
  const url = usePhoto(props.photo) ?? face;
  return (
    <View
      aria-hidden
      style={{
        width: size,
        height: size,
        borderRadius: props.group ? size * 0.26 : size / 2,
        backgroundColor: props.selected ? t.surface : t.tile,
        alignItems: "center",
        justifyContent: "center",
        overflow: "hidden",
      }}
    >
      {url && !props.short ? (
        <Image source={{ uri: url }} resizeMode="cover" style={{ width: size, height: size }} />
      ) : (
        <T size={(props.letters ?? size * 0.3) / t.scale} bold>
          {props.short ?? initials(props.name)}
        </T>
      )}
    </View>
  );
}

export function Button(props: {
  label: string;
  onPress: () => void;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  kind?: "solid" | "soft" | "quiet" | "light" | "danger";
  icon?: I.Icon;
  /** Shows the icon of a network. */
  network?: string;
  /** True when the button sends to this network. */
  next?: boolean;
  /** Red text. The kind "danger" has a red background. */
  danger?: boolean;
  /** True while the thing that the button opens is on the screen. */
  open?: boolean;
  disabled?: boolean;
  /** Uses the complete width. */
  wide?: boolean;
  /** Smaller letters (14), for a button on the line of a text. */
  small?: boolean;
  height?: number;
}) {
  const t = useTheme();
  const { kind = "soft", disabled } = props;
  const look = {
    solid: { rest: t.ink, over: t.inkHover, down: t.inkPressed, edge: t.ink, color: t.onInk },
    soft: { rest: t.soft, over: t.selected, down: t.softPressed, edge: "transparent", color: t.ink },
    quiet: { rest: "transparent", over: t.soft, down: t.pressed, edge: "transparent", color: t.ink },
    light: { rest: t.surface, over: t.soft, down: t.pressed, edge: t.edge, color: t.ink },
    danger: {
      rest: t.dangerFill,
      over: t.dangerFill,
      down: t.dangerFill,
      edge: "transparent",
      color: "#FFFFFF",
    },
  }[kind];
  const color = disabled ? t.muted : props.danger ? t.danger : look.color;
  const Icon = props.icon;
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.open}
      disabled={disabled}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: props.height ?? 44,
        width: props.wide ? "100%" : "auto",
        flexDirection: "row",
        gap: 8,
        alignItems: "center",
        justifyContent: "center",
        paddingHorizontal: props.small ? 14 : 16,
        borderRadius: 12,
        borderWidth: 1,
        borderColor: props.open ? t.ink : !disabled ? look.edge : kind === "light" ? t.line : "transparent",
        backgroundColor: disabled
          ? kind === "quiet"
            ? "transparent"
            : t.soft
          : pressed
            ? look.down
            : hovered
              ? look.over
              : look.rest,
      })}
    >
      {Icon && <Icon color={color} />}
      {props.network !== undefined && <Net network={props.network} next={props.next && !disabled} />}
      <T size={props.small ? 14 : 15} weight="medium" color={color} lines={1} style={{ flexShrink: 1 }}>
        {props.label}
      </T>
    </Pressable>
  );
}

export function IconButton(props: {
  label: string;
  icon: I.Icon;
  onPress: () => void;
  disabled?: boolean;
  size?: number;
  /** Less than its height, where many buttons share a row. */
  width?: number;
  solid?: boolean;
  /** A solid button that is always easy to see, also while it is disabled. */
  strong?: boolean;
  /** Stays visible on a surface with the color of a solid button. */
  raised?: boolean;
  round?: boolean;
  active?: boolean;
  /** A small button beside a title. Its icon is as strong as the title. */
  quiet?: boolean;
  /** Runs after a long press. */
  onHold?: () => void;
}) {
  const t = useTheme();
  const size = props.size ?? 44;
  const Icon = props.icon;
  const { raised, disabled, strong } = props;
  const solid = props.solid || raised;
  return (
    <Pressable
      role="button"
      aria-label={props.label}
      disabled={disabled}
      onPress={props.onPress}
      onLongPress={props.onHold}
      style={({ pressed, hovered }: Press) => ({
        width: props.width ?? size,
        height: size,
        borderRadius: props.round ? size / 2 : props.quiet ? 10 : 12,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: solid
          ? disabled
            ? strong
              ? t.strong
              : t.soft
            : strong && pressed
              ? t.inkPressed
              : (hovered || pressed) !== Boolean(raised)
                ? t.inkHover
                : t.ink
          : pressed
            ? t.pressed
            : (hovered && !disabled) || props.active
              ? t.soft
              : "transparent",
      })}
    >
      <Icon
        size={props.quiet ? 18 : undefined}
        color={disabled && !strong ? t.strong : solid ? t.onInk : props.quiet ? t.muted : t.ink}
      />
    </Pressable>
  );
}

/** One choice of a small set, for example a topic. */
export function Chip(props: {
  label: string;
  hint?: string;
  selected: boolean;
  onPress: () => void;
  network?: string;
  icon?: I.Icon;
}) {
  const t = useTheme();
  const height = 44;
  const Icon = props.icon;
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: height,
        maxWidth: 260,
        flexDirection: "row",
        alignItems: "center",
        gap: 7,
        paddingHorizontal: 14,
        borderRadius: height / 2,
        borderWidth: 1,
        borderColor: props.selected ? t.ink : t.edge,
        backgroundColor: props.selected ? t.ink : pressed ? t.pressed : hovered ? t.soft : t.surface,
      })}
    >
      {props.network !== undefined && <Net network={props.network} size={20} />}
      {Icon && <Icon size={16} color={props.selected ? t.onInk : t.ink} />}
      <T
        size={14}
        weight="medium"
        color={props.selected ? t.onInk : t.ink}
        lines={1}
        style={{ flexShrink: 1 }}
      >
        {props.label}
      </T>
    </Pressable>
  );
}

/** True in an option row of a phone, where a wide control goes below its title. */
const Below = createContext(false);
const equalParts = {
  display: "grid",
  gridAutoFlow: "column",
  gridAutoColumns: "1fr",
  flexGrow: 1,
  maxWidth: "100%",
} as unknown as ViewStyle;

/** Two to five choices of equal importance. Exactly one is active. */
export function Segments<V>(props: {
  /**
   * The hint is for a screen reader, when the label is a sign. A network shows only its icon.
   * In a control with `fill`, a choice with a larger share is wider.
   */
  options: { label: string; hint?: string; value: V; network?: string; share?: number }[];
  value: V;
  onChange: (v: V) => void;
  /** The choice shows a different form, and is not a value. */
  tabs?: boolean;
  /**
   * The space on each side of a text. No text is cut then: the choices that do
   * not fit go to a second row.
   */
  side?: number;
  /** For a row of a list that has two lines of text. */
  low?: boolean;
  /** Uses the complete width. The parts are equal, but never smaller than their text. */
  fill?: boolean;
}) {
  const t = useTheme();
  // On a phone, the parts are equal. The control stays beside its title when it is small enough.
  // Below the title, it takes the width of the row.
  const below = useContext(Below);
  // A large text needs the space at its sides.
  const side = props.side ?? (below ? (t.scale > 1.2 ? 3 : 8) : props.fill ? 8 : props.low ? 10 : 13);
  return (
    <View
      role={props.tabs ? "tablist" : undefined}
      style={[
        { flexDirection: "row", backgroundColor: t.soft, borderRadius: 13, padding: 3, gap: 2 },
        below && equalParts,
        props.side !== undefined && { flexWrap: "wrap" },
      ]}
    >
      {props.options.map((o) => {
        const on = o.value === props.value;
        return (
          <Pressable
            key={o.label}
            role={props.tabs ? "tab" : "button"}
            aria-label={o.hint ?? o.label}
            {...(props.tabs ? { "aria-selected": on } : { "aria-pressed": on })}
            onPress={() => props.onChange(o.value)}
            style={({ pressed, hovered }: Press) => ({
              flexGrow: o.share ?? 1,
              flexShrink: 1,
              flexBasis: props.fill ? 0 : "auto",
              minHeight: props.fill ? 44 : props.low ? 38 : 40,
              minWidth: props.fill ? "auto" : below ? 34 : 0,
              paddingHorizontal: side,
              borderRadius: 10,
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: on ? t.thumb : pressed || hovered ? t.pressed : "transparent",
            })}
          >
            {o.network !== undefined ? (
              <Net network={o.network} next={on} />
            ) : (
              <T size={14} weight="medium" lines={1}>
                {o.label}
              </T>
            )}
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
    icon?: I.Icon;
    /** The field adds something, so its icon is as strong as its text. */
    adds?: boolean;
    right?: ReactNode;
    /** As high as the button beside it. */
    low?: boolean;
    /** The main field of a page. */
    large?: boolean;
    ref?: Ref<ComponentRef<typeof TextInput>>;
  },
) {
  const t = useTheme();
  const [focus, setFocus] = useState(false);
  const { label, hideLabel, style, icon: Icon, adds, right, low, large, ...rest } = props;
  return (
    <View style={{ gap: 6, flexGrow: 1, flexShrink: 1, minWidth: 130 }}>
      {!hideLabel && (
        <T size={14} weight="medium">
          {label}
        </T>
      )}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: right ? 8 : 10,
          // A search field is lower than a field with a label.
          minHeight: large ? 48 : Icon || low ? 44 : 46,
          paddingLeft: 14,
          paddingRight: right ? (large ? 3 : 8) : 14,
          borderRadius: large ? 14 : 12,
          borderWidth: 1,
          borderColor: focus ? t.ink : Icon && !adds && !large ? t.line : t.edge,
          boxShadow: focus ? `0 0 0 1px ${t.ink}` : undefined,
          backgroundColor: t.surface,
        }}
      >
        {Icon && <Icon color={adds || large ? t.ink : t.muted} />}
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
              paddingVertical: Icon || low ? 10 : 11,
              fontSize: (large ? 16 : 15) * t.scale,
              ...fontStyle(t.font),
            },
            // A long placeholder ends with "...", not in the middle of a letter.
            { textOverflow: "ellipsis" } as TextStyle,
            style,
          ]}
          {...rest}
        />
        {right}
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
            <T size={14} muted>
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
  if (props.padded) return <View style={[box, { padding: 16, gap: 14 }, props.style]}>{props.children}</View>;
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

export function ListRow(props: {
  title: string;
  subtitle?: string;
  hint?: string;
  left?: ReactNode;
  icon?: I.Icon;
  right?: ReactNode;
  selected?: boolean;
  /** The subtitle tells a problem. */
  danger?: boolean;
  /** Shows an arrow, because the row opens something. */
  opens?: boolean;
  /** Shows the complete subtitle. The controls on the right go below it when they leave no space for a word. */
  whole?: boolean;
  height?: number;
  onPress?: () => void;
}) {
  const t = useTheme();
  const Icon = props.icon;
  const { whole } = props;
  const name = (
    <>
      {props.left}
      {Icon && <Icon color={t.ink} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium" lines={1}>
          {props.title}
        </T>
        {props.subtitle && (
          <T size={14} muted danger={props.danger} lines={whole ? undefined : 2}>
            {props.subtitle}
          </T>
        )}
      </View>
    </>
  );
  const content = (
    <>
      {whole ? (
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 12,
            flexGrow: 1,
            flexShrink: 1,
            flexBasis: 140 * t.scale,
            // Never smaller than its longest word, such as a phone number.
            minWidth: "auto",
          }}
        >
          {name}
        </View>
      ) : (
        name
      )}
      {whole ? <View style={{ marginLeft: "auto" }}>{props.right}</View> : props.right}
      {props.opens && <I.Next color={t.ink} />}
    </>
  );
  const style: ViewStyle = {
    minHeight: props.height ?? 60,
    flexDirection: "row",
    flexWrap: whole ? "wrap" : "nowrap",
    alignItems: "center",
    columnGap: 12,
    rowGap: 8,
    paddingHorizontal: 16,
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
        backgroundColor: pressed ? t.pressed : hovered || props.selected ? t.soft : "transparent",
      })}
    >
      {content}
    </Pressable>
  );
}

/** One option: its name on the left, and its control on the right. */
export function OptionRow(props: {
  title: string;
  subtitle?: string;
  /** Read by a screen reader when the title alone is not clear. */
  name?: string;
  children: ReactNode;
}) {
  const phone = useWindowDimensions().width < 600;
  return (
    <View
      role="group"
      aria-label={props.name ?? props.title}
      style={{
        minHeight: 60,
        flexDirection: "row",
        flexWrap: "wrap",
        alignContent: "center",
        alignItems: "center",
        columnGap: 12,
        rowGap: 8,
        paddingHorizontal: 16,
        paddingVertical: 8,
      }}
    >
      {/* The title takes the free space. A control takes it only on its own line. */}
      <View style={{ flexGrow: phone ? 1000 : 1, flexShrink: 1, flexBasis: 130 }}>
        <T weight="medium">{props.title}</T>
        {props.subtitle && (
          <T size={14} muted>
            {props.subtitle}
          </T>
        )}
      </View>
      <Below value={phone}>{props.children}</Below>
    </View>
  );
}

/** A number between two limits. It tells the value after the last move. */
export function Slider(props: {
  label: string;
  value: number;
  from: number;
  to: number;
  step?: number;
  /** The text beside it, for example "15 px". */
  text: (value: number) => string;
  onChange: (value: number) => void;
}) {
  const { from, to, onChange } = props;
  const [moved, setMoved] = useState<number>();
  const value = moved ?? props.value;
  const last = useRef(onChange);
  last.current = onChange;
  const sent = useRef<number>(undefined);
  useEffect(() => {
    if (moved === undefined) return;
    const timer = setTimeout(() => {
      sent.current = moved;
      last.current(moved);
    }, 200);
    return () => clearTimeout(timer);
  }, [moved]);
  // The saved value arrives, and it wins from now on. A move after the save stays, and its save follows.
  useEffect(() => setMoved((m) => (m === sent.current ? undefined : m)), [props.value]);
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
      {Platform.OS === "web" &&
        createElement("input", {
          type: "range",
          "aria-label": props.label,
          "aria-valuetext": props.text(value),
          min: from,
          max: to,
          step: props.step ?? 1,
          value,
          onChange: (e: { target: { value: string } }) => setMoved(Number(e.target.value)),
          style: { width: 128, "--part": `${((value - from) / (to - from)) * 100}%` },
        })}
      <T size={14} style={{ minWidth: 46, textAlign: "right" }}>
        {props.text(value)}
      </T>
    </View>
  );
}

export function Switch(props: { label: string; on: boolean; onChange: (on: boolean) => void }) {
  const t = useTheme();
  return (
    <Pressable
      role="switch"
      aria-label={props.label}
      aria-checked={props.on}
      onPress={() => props.onChange(!props.on)}
      hitSlop={8}
      style={{
        width: 48,
        height: 28,
        borderRadius: 14,
        padding: 3,
        alignItems: props.on ? "flex-end" : "flex-start",
        backgroundColor: props.on ? t.ink : t.strong,
      }}
    >
      <View
        style={{ width: 22, height: 22, borderRadius: 11, backgroundColor: props.on ? t.onInk : "#FFFFFF" }}
      />
    </Pressable>
  );
}

export function SwitchRow(props: {
  title: string;
  subtitle?: string;
  on: boolean;
  onChange: (on: boolean) => void;
}) {
  return (
    <OptionRow title={props.title} subtitle={props.subtitle}>
      <Switch label={props.title} on={props.on} onChange={props.onChange} />
    </OptionRow>
  );
}

/** The box of a list where you can select more than one row. */
export function CheckBox(props: { on: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 24,
        height: 24,
        borderRadius: 8,
        borderWidth: 1.5,
        borderColor: props.on ? t.ink : t.strong,
        backgroundColor: props.on ? t.ink : t.surface,
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      {props.on && <I.Check size={15} color={t.onInk} strokeWidth={2} />}
    </View>
  );
}

export type Anchor = { x: number; y: number; width: number; height: number };

/** Finds the place of a button, so that a menu can open beside it. */
export function useAnchor() {
  const ref = useRef<ComponentRef<typeof View>>(null);
  const [anchor, setAnchor] = useState<Anchor>();
  return {
    ref,
    anchor,
    open: () => ref.current?.measureInWindow((x, y, width, height) => setAnchor({ x, y, width, height })),
    close: () => setAnchor(undefined),
  };
}

/** A small window beside a button. It opens on the side that has more space. */
export function Popover(props: {
  anchor: Anchor;
  label: string;
  width: number;
  /** It holds a form, and not a list of choices. */
  dialog?: boolean;
  /** The largest height. The rest comes with a scroll. */
  height?: number;
  radius?: number;
  onClose: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const screen = useWindowDimensions();
  const { anchor: a } = props;
  const width = Math.min(props.width, screen.width - 16);
  const left = Math.max(8, Math.min(a.x, screen.width - width - 8));
  const above = a.y > screen.height - a.y - a.height;
  const place = above ? { bottom: screen.height - a.y + 6 } : { top: a.y + a.height + 6 };
  return (
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <Pressable aria-hidden tabIndex={-1} onPress={props.onClose} style={{ flex: 1, cursor: "auto" }} />
      <View
        role={props.dialog ? "dialog" : "menu"}
        aria-label={props.label}
        style={{
          position: "absolute",
          left,
          width,
          ...place,
          maxHeight: Math.min(
            (above ? a.y : screen.height - a.y - a.height) - 16,
            props.height ?? screen.height,
          ),
          padding: 6,
          borderRadius: props.radius ?? 18,
          borderWidth: 1,
          borderColor: t.edge,
          backgroundColor: t.surface,
          boxShadow: `0 12px 32px ${t.shadow}`,
        }}
      >
        <ScrollView keyboardShouldPersistTaps="handled">{props.children}</ScrollView>
      </View>
    </Modal>
  );
}

export function MenuRow(props: {
  label: string;
  hint?: string;
  detail?: string;
  left?: ReactNode;
  selected?: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: 48,
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        paddingHorizontal: 10,
        paddingVertical: 4,
        borderRadius: 12,
        backgroundColor: pressed ? t.pressed : hovered || props.selected ? t.soft : "transparent",
      })}
    >
      {props.left}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T size={14} weight="medium" lines={1}>
          {props.label}
        </T>
        {props.detail && (
          <T size={13} muted lines={1}>
            {props.detail}
          </T>
        )}
      </View>
      {props.selected && <I.Check color={t.ink} />}
    </Pressable>
  );
}

/** How the button of a menu looks. Without this, it is a box with the usual border. */
export type PickerLook = {
  /**
   * "same" is a value that follows a different one, "changed" is a value of the user, "add" is a
   * soft button with a plus, and "quiet" has no border, for the header of a screen.
   */
  look?: "same" | "changed" | "add" | "quiet";
  /** Fills the cell of a table, without an arrow. */
  cell?: boolean;
  /** Has less space at its sides, for a small place. */
  tight?: boolean;
  /** Shown in place of the value. The name for a screen reader stays. */
  shown?: string;
  /** The icon of the value is only in the menu. */
  hideIcon?: boolean;
};

/** A long value of a cell is smaller, so that it stays in its cell. */
const cellSize = (text: string) => (text.length > 15 || text.split(" ").some((w) => w.length > 9) ? 10 : 14);

/** The space before and after the content of a picker. */
function sidesOf(props: PickerLook & { next?: string }) {
  if (props.next) return [0, 0];
  if (props.cell) return [1, 1];
  if (props.look === "quiet") return [8, 8];
  if (props.look === "add") return [16, 16];
  return props.tight ? [12, 8] : [14, 10];
}

/** The button that opens a menu or a sheet, and shows the present value. */
export function Picker(
  props: PickerLook & {
    ref?: Ref<ComponentRef<typeof View>>;
    label: string;
    text: string;
    opens: "menu" | "dialog";
    onPress: () => void;
    wide?: boolean;
    icon?: I.Icon;
    /** Shows only this network, because the next message goes there. */
    next?: string;
  },
) {
  const t = useTheme();
  const { cell, look, next, tight } = props;
  const add = look === "add";
  const quiet = look === "quiet";
  const size = cell ? cellSize(props.shown ?? props.text) : add ? 15 : 14;
  const wide = props.wide || cell;
  const long = cell || tight;
  const soft = add || (cell && !look);
  const [left, right] = sidesOf(props);
  const color = look === "same" ? t.muted : t.ink;
  return (
    <Pressable
      ref={props.ref}
      role="button"
      aria-label={props.label}
      aria-haspopup={props.opens}
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({
        minHeight: cell ? 40 : 44,
        flexDirection: "row",
        alignItems: "center",
        justifyContent: cell || next ? "center" : "flex-start",
        gap: quiet || add ? 8 : next ? 4 : 6,
        paddingLeft: left,
        paddingRight: right,
        width: wide ? "100%" : next ? 60 : "auto",
        maxWidth: "100%",
        borderRadius: cell ? 10 : 12,
        borderWidth: 1,
        borderColor: look === "changed" ? t.ink : soft || cell || quiet ? "transparent" : t.edge,
        backgroundColor: soft
          ? pressed
            ? t.softPressed
            : hovered
              ? t.selected
              : t.soft
          : pressed
            ? t.pressed
            : hovered
              ? t.soft
              : quiet || (cell && look === "same")
                ? "transparent"
                : t.surface,
      })}
    >
      {add && <I.Plus size={20} color={t.ink} />}
      {props.icon && !props.hideIcon && <props.icon size={17} color={t.ink} />}
      {next ? (
        <Net network={next} next />
      ) : (
        <T
          size={size}
          weight={cell && look === "same" ? "regular" : "medium"}
          color={color}
          lines={long ? 2 : 1}
          style={{
            ...(wide ? { flex: 1 } : { flexShrink: 1 }),
            ...(long && { lineHeight: Math.round(size * 1.25 * t.scale) }),
            ...(cell && { textAlign: "center" }),
          }}
        >
          {props.shown ?? props.text}
        </T>
      )}
      {!cell && !add && <I.Down size={quiet ? 14 : 16} color={color} />}
    </Pressable>
  );
}

/** One choice of a longer list. The button shows the present choice. */
export function Select<V>(
  props: PickerLook & {
    label: string;
    options: { label: string; hint?: string; value: V; network?: string; icon?: I.Icon }[];
    value: V;
    onChange: (v: V) => void;
    /** Uses the complete width of its place. */
    wide?: boolean;
    /** Shown in place of the present value. */
    text?: string;
    /** Shows only the network, because the next message goes there. */
    place?: boolean;
  },
) {
  const t = useTheme();
  const { ref, anchor, open, close } = useAnchor();
  const { look, cell, tight, shown, hideIcon } = props;
  const now = props.options.find((o) => o.value === props.value);
  return (
    <>
      <Picker
        {...{ look, cell, tight, shown, hideIcon }}
        ref={ref}
        opens="menu"
        label={props.text ? props.label : `${props.label}: ${now?.label ?? ""}`}
        text={props.text ?? now?.label ?? ""}
        icon={now?.icon}
        wide={props.wide}
        next={props.place ? now?.network : undefined}
        onPress={open}
      />
      {anchor && (
        <Popover anchor={anchor} label={props.label} width={Math.max(anchor.width, 220)} onClose={close}>
          {props.options.map((o) => (
            <MenuRow
              key={o.label}
              label={o.label}
              hint={o.hint}
              left={
                o.icon ? (
                  <o.icon size={18} color={t.ink} />
                ) : (
                  o.network && <Net network={o.network} next={props.place && o.value === props.value} />
                )
              }
              selected={o.value === props.value}
              onPress={() => {
                close();
                props.onChange(o.value);
              }}
            />
          ))}
        </Popover>
      )}
    </>
  );
}

/** Starts a text with a capital letter, and ends it with a period. */
const sentence = (text: string) =>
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
          <I.ErrorMark size={18} color={t.danger} />
        </View>
        <T danger size={14} style={{ flex: 1 }}>
          {sentence(props.text)}
        </T>
      </View>
    );
  return props.text ? (
    <View role="alert">
      <T danger size={13}>
        {props.text}
      </T>
    </View>
  ) : null;
}

/** The top of each screen: the title, one line below it, and the buttons. */
export function Header(props: {
  title: string;
  subtitle?: string;
  /** Replaces the subtitle. */
  below?: ReactNode;
  left?: ReactNode;
  /** A line below all of it. */
  foot?: string;
  /** A quiet button beside the title. On a phone it goes below a title that needs the space. */
  reset?: ReactNode;
  onBack?: () => void;
  /** Shows a cross in place of the arrow, because the way back saves nothing. */
  closes?: boolean;
  /** Makes the title a link. */
  onTitle?: () => void;
  /** The first screen of a tab on a phone has a large title. */
  large?: boolean;
  /** The top of a narrow panel, where the title starts nearer to the side. */
  narrow?: boolean;
  /** Where the title starts, to stand above a content with its own space at the side. */
  start?: number;
  children?: ReactNode;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  useBack(props.onBack);
  const title = (
    <>
      <T
        bold
        size={props.large ? 26 : 17}
        lines={1}
        heading
        style={props.large ? undefined : { letterSpacing: 17 * t.scale * -0.01 }}
      >
        {props.title}
      </T>
      {props.below ??
        (props.subtitle ? (
          <T size={13} muted lines={1}>
            {props.subtitle}
          </T>
        ) : null)}
    </>
  );
  // On a phone, the arrow and the buttons are near the edges.
  const tight = phone && props.onBack !== undefined;
  const start = props.start ?? (tight ? 4 : props.onBack ? 8 : props.large || props.narrow ? 20 : 28);
  return (
    <View
      style={{
        borderBottomWidth: props.large ? 0 : 1,
        borderColor: t.line,
        backgroundColor: t.surface,
      }}
    >
      <View
        style={{
          minHeight: 68,
          flexDirection: "row",
          alignItems: "center",
          gap: tight ? 4 : 10,
          paddingLeft: start,
          paddingRight: tight ? 8 : props.large || props.narrow ? 12 : 20,
          paddingVertical: 10,
        }}
      >
        {props.onBack && (
          <IconButton
            label={props.closes ? "Close without saving" : "Back"}
            icon={props.closes ? I.Close : I.Back}
            onPress={props.onBack}
          />
        )}
        {tight && props.left ? <View style={{ marginHorizontal: 3 }}>{props.left}</View> : props.left}
        {phone && props.reset ? (
          <View
            style={{
              flex: 1,
              minWidth: 0,
              flexDirection: "row",
              flexWrap: "wrap",
              alignItems: "center",
              columnGap: 20,
            }}
          >
            <View style={{ flexGrow: 1, minWidth: 0, maxWidth: "100%", gap: 2 }}>{title}</View>
            {/* On the line below, the text of the button starts where the title starts. */}
            <View style={{ marginLeft: -17 }}>{props.reset}</View>
          </View>
        ) : props.onTitle ? (
          <Pressable
            role="link"
            aria-label={props.title}
            onPress={props.onTitle}
            style={({ hovered }: Press) => ({
              flex: 1,
              minWidth: 0,
              gap: 2,
              borderRadius: 10,
              backgroundColor: hovered ? t.soft : "transparent",
            })}
          >
            {title}
          </Pressable>
        ) : (
          <View style={{ flex: 1, minWidth: 0, gap: 2 }}>{title}</View>
        )}
        {props.children}
        {!phone && props.reset}
      </View>
      {props.foot ? (
        <T
          size={13}
          muted
          lines={1}
          style={{ paddingLeft: Math.max(start, 16), paddingRight: 20, paddingBottom: 10 }}
        >
          {props.foot}
        </T>
      ) : null}
    </View>
  );
}

/** The body of a screen. The columns go below each other on a phone. */
export function Page(props: {
  children: ReactNode;
  max?: number;
  /** The space between two columns. */
  gap?: number;
}) {
  const phone = useWindowDimensions().width < 600;
  return (
    <ScrollView style={{ flex: 1 }} contentContainerStyle={{ padding: phone ? 16 : 28, paddingBottom: 48 }}>
      <View
        style={{
          width: "100%",
          maxWidth: props.max ?? 1120,
          alignSelf: "center",
          flexDirection: "row",
          flexWrap: "wrap",
          alignItems: "flex-start",
          gap: props.gap ?? 26,
        }}
      >
        {props.children}
      </View>
    </ScrollView>
  );
}

export function Column(props: {
  children: ReactNode;
  width?: number;
  /** The part of the free space that it takes. */
  grow?: number;
  /** The space between two sections. */
  gap?: number;
  /** Stays below the header while the other column scrolls. */
  stays?: boolean;
}) {
  return (
    <View
      style={{
        ...(props.stays && ({ position: "sticky", top: 28 } as unknown as ViewStyle)),
        flexGrow: props.grow ?? 1,
        flexShrink: 1,
        flexBasis: props.width ?? 320,
        minWidth: 0,
        maxWidth: "100%",
        gap: props.gap ?? 26,
      }}
    >
      {props.children}
    </View>
  );
}

/** A dialog on a large screen, and a sheet from the bottom on a phone. */
export function Sheet(props: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  /** Stays below the part that scrolls. */
  footer?: ReactNode;
  /** Without a line above the footer. */
  openFooter?: boolean;
  /** The largest width on a large screen. */
  width?: number;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  return (
    // The animation of Modal ends late, and the dialog then takes the Escape
    // key from a menu that opened above it. So the styles of theme.ts move it.
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <View
        {...{ dataSet: { sheet: phone ? "slide" : "fade" } }}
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
            backgroundColor: t.surface,
            borderTopLeftRadius: phone ? 22 : 20,
            borderTopRightRadius: phone ? 22 : 20,
            borderBottomLeftRadius: phone ? 0 : 20,
            borderBottomRightRadius: phone ? 0 : 20,
            width: "100%",
            maxWidth: props.width ?? 480,
            maxHeight: "92%",
          }}
        >
          {phone && (
            <View
              style={{
                alignSelf: "center",
                width: 36,
                height: 4,
                marginTop: 8,
                borderRadius: 2,
                backgroundColor: t.edge,
              }}
            />
          )}
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              justifyContent: "space-between",
              paddingLeft: 20,
              paddingRight: phone ? 8 : 12,
              paddingTop: phone ? 4 : 12,
              paddingBottom: phone ? 2 : 8,
            }}
          >
            <T bold size={17} heading lines={1}>
              {props.title}
            </T>
            <IconButton label="Close" icon={I.Close} onPress={props.onClose} />
          </View>
          <ScrollView
            contentContainerStyle={{
              // The line around the first part needs these 4.
              paddingTop: 4,
              paddingHorizontal: phone ? 16 : 20,
              // Without a footer, the sheet of a phone ends above the bar of the system.
              paddingBottom: !phone ? 20 : props.footer ? 12 : 34,
              gap: phone ? 16 : 18,
            }}
          >
            {props.children}
          </ScrollView>
          {props.footer && (
            <View
              style={{
                paddingTop: props.openFooter ? 4 : 16,
                paddingHorizontal: phone ? 16 : 20,
                paddingBottom: phone ? 34 : 16,
                borderTopWidth: props.openFooter ? 0 : 1,
                borderColor: t.line,
              }}
            >
              {props.footer}
            </View>
          )}
        </View>
      </View>
    </Modal>
  );
}
