import type { Icon } from "../icons";
import { corners, sizes, spaces, useTheme } from "../theme";
import { Net } from "./networks";
import { Touch } from "./press";
import { T } from "./text";

export function Button(props: {
  label: string;
  onPress: () => void;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  kind?: "solid" | "soft" | "quiet" | "light" | "danger";
  icon?: Icon;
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
  const Mark = props.icon;
  return (
    <Touch
      role="button"
      aria-label={props.hint ?? props.label}
      aria-pressed={props.open}
      disabled={disabled}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        minHeight: props.height ?? sizes.touch,
        width: props.wide ? "100%" : "auto",
        flexDirection: "row",
        gap: spaces.gap,
        alignItems: "center",
        justifyContent: "center",
        paddingHorizontal: props.small ? 14 : spaces.side,
        borderRadius: corners.control,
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
      {Mark && <Mark color={color} />}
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
    </Touch>
  );
}

export function IconButton(props: {
  label: string;
  icon: Icon;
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
  /** For a button that opens something below it. */
  expanded?: boolean;
  /** Runs after a long press. */
  onHold?: () => void;
}) {
  const t = useTheme();
  const size = props.size ?? sizes.touch;
  const Mark = props.icon;
  const { raised, disabled, strong } = props;
  const solid = props.solid || raised;
  return (
    <Touch
      role="button"
      aria-label={props.label}
      aria-expanded={props.expanded}
      disabled={disabled}
      onPress={props.onPress}
      onLongPress={props.onHold}
      style={({ pressed, hovered }) => ({
        width: props.width ?? size,
        height: size,
        borderRadius: props.round ? size / 2 : props.quiet ? corners.inner : corners.control,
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
      <Mark
        size={props.quiet ? 18 : undefined}
        color={disabled && !strong ? t.strong : solid ? t.onInk : props.quiet ? t.muted : t.ink}
      />
    </Touch>
  );
}
