import type { ViewStyle } from "react-native";
import { Emoji, type Icon, Next } from "../icons";
import { corners, sizes, spaces, type Theme, useTheme } from "../theme";
import { Net } from "./networks";
import { Tap, Touch } from "./press";
import { T } from "./text";

export function Button(props: {
  label: string;
  onPress: () => void;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  /** "inside" is on the gray of a message, on the line of its text. "raised" is white on a gray bar. */
  kind?: "solid" | "soft" | "quiet" | "light" | "danger" | "inside" | "raised";
  icon?: Icon;
  /** Shows the icon of a network. */
  network?: string;
  /** True when the button sends to this network. */
  next?: boolean;
  /** Red text, and a red border for the kind "light". The kind "danger" has a red background. */
  danger?: boolean;
  /** Shows an arrow after the label, because the button opens something. */
  opens?: boolean;
  /** True while the thing that the button opens is on the screen. */
  open?: boolean;
  /** The same, but only a screen reader tells it, because the thing is large and near. */
  expanded?: boolean;
  disabled?: boolean;
  /** Uses the complete width. */
  wide?: boolean;
  /** Smaller letters (14), for a button on the line of a text. */
  small?: boolean;
  iconSize?: number;
  /** Its icon stands nearer to its edge and to its text, for a button that starts where the text above it starts. */
  flush?: boolean;
  /** Always easy to see, also while it is disabled. */
  strong?: boolean;
  /** Less or more space at its sides than the usual one. "link" is for a button that continues a text. */
  space?: "link" | "tight" | "near" | "narrow" | "snug" | "roomy" | "wide";
  /** Without the line around it, which takes one pixel at each side. */
  flat?: boolean;
  /** A solid button that is gray until it can start, with the color of its text. */
  waits?: boolean;
  height?: number;
}) {
  const t = useTheme();
  const { kind = "soft", disabled } = props;
  const red = kind === "danger";
  const gray = disabled && props.waits;
  const pale = disabled && !props.strong && !gray && !red;
  const look = {
    solid: { rest: t.main, over: t.mainHover, down: t.mainPressed, edge: t.main, color: t.onMain },
    soft: { rest: t.soft, over: t.soft, down: t.pressed, edge: "transparent", color: t.ink },
    quiet: { rest: "transparent", over: t.soft, down: t.pressed, edge: "transparent", color: t.ink },
    light: {
      rest: t.surface,
      over: t.soft,
      down: t.pressed,
      edge: props.danger ? t.danger : t.edge,
      color: t.ink,
    },
    raised: { rest: t.surface, over: t.soft, down: t.pressed, edge: t.soft, color: t.ink },
    inside: { rest: "transparent", over: t.tile, down: t.softPressed, edge: "transparent", color: t.ink },
    danger: {
      rest: t.danger,
      over: t.dangerHover,
      down: t.dangerHover,
      edge: "transparent",
      color: t.onDanger,
    },
  }[kind];
  const color = pale ? t.onDisabled : props.danger ? t.danger : look.color;
  const Mark = props.icon;
  const height = props.height ?? sizes.touch;
  const side = {
    link: 8,
    tight: 9,
    near: 10,
    narrow: 12,
    snug: 14,
    usual: props.small && props.wide ? 8 : kind === "light" || red ? 16 : 14,
    roomy: 16,
    wide: 17,
  }[props.space ?? "usual"];
  return (
    <Touch
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.open}
      aria-expanded={props.expanded}
      disabled={disabled}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        minHeight: height,
        width: props.wide ? "100%" : "auto",
        flexDirection: "row",
        gap: props.flush ? 6 : spaces.gap,
        alignItems: "center",
        justifyContent: "center",
        paddingLeft: props.flush ? 7 : side,
        paddingRight: props.flush ? 11 : side,
        // A deletion stays red until it can start.
        opacity: disabled && red ? 0.4 : 1,
        borderRadius: height >= 48 ? corners.bar : corners.control,
        borderWidth: kind === "inside" || props.flat ? 0 : 1,
        borderColor: props.open
          ? t.ink
          : gray
            ? t.strong
            : !pale
              ? look.edge
              : kind === "light"
                ? t.line
                : "transparent",
        backgroundColor: pale
          ? kind === "quiet"
            ? "transparent"
            : t.disabled
          : gray
            ? t.strong
            : pressed
              ? look.down
              : hovered
                ? look.over
                : look.rest,
      })}
    >
      {Mark && <Mark size={props.iconSize} color={color} />}
      {props.network !== undefined && <Net network={props.network} next={props.next && !disabled} />}
      <T
        size={props.small ? sizes.text.second : sizes.text.normal}
        weight="medium"
        color={color}
        lines={1}
        style={{ flexShrink: 1 }}
      >
        {props.label}
      </T>
      {props.opens && <Next size={16} color={color} />}
    </Touch>
  );
}

const emojiLooks = (t: Theme) => ({
  /** One of many, in a list with columns. */
  grid: { height: sizes.touch, corner: corners.inner, size: 24, rest: "transparent", over: t.soft },
  /** In the toolbar of a message. */
  bar: { height: 38, corner: corners.inner, size: 18, rest: "transparent", over: t.soft },
  /** In the row of reactions at a message. */
  strip: { height: sizes.touch, corner: corners.control, size: 22, rest: "transparent", over: t.soft },
  /** In the sheet of a message. */
  large: { height: 48, corner: corners.bar, size: 24, rest: t.soft, over: t.tile },
});

/** One emoji to send, or to react with. Without an emoji, it opens the list of all of them. */
export function EmojiButton(props: {
  emoji?: string;
  label: string;
  look: keyof ReturnType<typeof emojiLooks>;
  /** The width. Without it, the button fills its place. */
  width?: ViewStyle["width"];
  onPress: () => void;
}) {
  const t = useTheme();
  const look = emojiLooks(t)[props.look];
  return (
    <Touch
      role="button"
      aria-label={props.label}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        width: props.width ?? "100%",
        height: look.height,
        borderRadius: look.corner,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: pressed ? t.softPressed : hovered ? look.over : look.rest,
      })}
    >
      {props.emoji ? <T size={look.size / t.scale}>{props.emoji}</T> : <Emoji color={t.ink} />}
    </Touch>
  );
}

/** A large button with an icon above its name. A row of them shares its width. */
export function TileButton(props: { label: string; icon: Icon; high?: boolean; onPress: () => void }) {
  const t = useTheme();
  return (
    <Tap
      label={props.label}
      kind="tile"
      corner="bar"
      onPress={props.onPress}
      style={{
        flex: 1,
        minWidth: 0,
        minHeight: props.high ? 76 : 68,
        alignItems: "center",
        justifyContent: "center",
        gap: props.high ? 6 : 4,
      }}
    >
      <props.icon size={props.high ? 22 : undefined} color={t.ink} />
      <T size={13} weight="medium" lines={1}>
        {props.label}
      </T>
    </Tap>
  );
}

export function IconButton(props: {
  label: string;
  icon: Icon;
  onPress: () => void;
  disabled?: boolean;
  size?: number;
  /** Without it, the corner of a usual button. */
  corner?: keyof typeof corners;
  /** The size of the icon. */
  mark?: number;
  /** Less than its height, where many buttons share a row. */
  width?: number;
  solid?: boolean;
  /** A solid button that is always easy to see, also while it is disabled. */
  strong?: boolean;
  /** For a button beside the main one, or one of a pair. While it is disabled, its icon is as clear as before. */
  second?: boolean;
  /** A solid button that is gray until it can start, with the color of its icon. */
  waits?: boolean;
  /** Stays visible on a surface with the color of a solid button. */
  raised?: boolean;
  round?: boolean;
  active?: boolean;
  /** A small button beside a title. Its icon is as strong as the title. */
  quiet?: boolean;
  /** Its icon is gray, because few people need it. */
  muted?: boolean;
  /** For a button that opens something below it. */
  expanded?: boolean;
  /** Runs after a long press. */
  onHold?: () => void;
  /** Shown below the pointer of a mouse in place of the label. */
  tip?: string;
}) {
  const t = useTheme();
  const size = props.size ?? sizes.touch;
  const Mark = props.icon;
  const { raised, disabled, strong } = props;
  const solid = props.solid || raised;
  const rest = solid ? t.onMain : props.quiet || props.muted ? t.muted : t.ink;
  const pale = props.second ? t.ink : solid ? t.onMain : t.strong;
  const iconColor = disabled && !strong ? pale : rest;
  return (
    <Touch
      role="button"
      aria-label={props.label}
      tip={props.tip ?? props.label}
      aria-expanded={props.expanded}
      disabled={disabled}
      onPress={props.onPress}
      onLongPress={props.onHold}
      style={({ pressed, hovered }) => ({
        width: props.width ?? size,
        height: size,
        borderRadius: props.round ? size / 2 : corners[props.corner ?? (props.quiet ? "inner" : "control")],
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: solid
          ? disabled && !strong
            ? props.waits
              ? t.strong
              : props.second
                ? t.soft
                : t.edge
            : strong && pressed
              ? t.mainPressed
              : ((hovered || pressed) && !disabled) !== Boolean(raised)
                ? t.mainHover
                : t.main
          : pressed
            ? t.pressed
            : (hovered && !disabled) || props.active
              ? t.soft
              : "transparent",
      })}
    >
      <Mark size={props.mark ?? (props.quiet ? 18 : undefined)} color={iconColor} />
    </Touch>
  );
}
