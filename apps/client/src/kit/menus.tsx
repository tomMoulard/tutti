import {
  type ComponentRef,
  type ReactNode,
  type Ref,
  type RefObject,
  useContext,
  useRef,
  useState,
} from "react";
import { Modal, ScrollView, type TextStyle, useWindowDimensions, View } from "react-native";
import type { Weight } from "../fonts";
import { Check, Down, type Icon, Plus } from "../icons";
import { corners, sizes, spaces, useTheme } from "../theme";
import { Switch } from "./fields";
import { Low } from "./low";
import { Net } from "./networks";
import { Backdrop, Tap, Touch } from "./press";
import { T } from "./text";

export type Anchor = { x: number; y: number; width: number; height: number };

type Box = RefObject<ComponentRef<typeof View> | null>;

const placeOf = (box: Box, found: (place: Anchor) => void) =>
  box.current?.measureInWindow((x, y, width, height) => found({ x, y, width, height }));

/**
 * Finds the place of a button, so that a menu can open beside it. With `around`, a box
 * that has the button, the menu opens beside the box.
 */
export function useAnchor(around?: Box) {
  const ref = useRef<ComponentRef<typeof View>>(null);
  const [anchor, setAnchor] = useState<Anchor>();
  return {
    ref,
    anchor,
    open: () => placeOf(around ?? ref, setAnchor),
    close: () => setAnchor(undefined),
  };
}

/** The space between a small window and the edge of the screen. */
const margin = 8;

/** A small window beside a button: below it, or above it when it does not fit there. */
export function Popover(props: {
  anchor: Anchor;
  label: string;
  width?: number;
  /** In place of a fixed width, when its content gives it. */
  minWidth?: number;
  /** It holds a form, and not a list of choices. */
  dialog?: boolean;
  /** The largest height. The rest comes with a scroll. */
  height?: number;
  radius?: number;
  /** It ends where the button ends, and does not start with it. */
  end?: boolean;
  /** It covers the top of the anchor, and is not beside it. */
  over?: boolean;
  /** The space between the edge of the anchor and the window. */
  gap?: number;
  padding?: number;
  /** Its rows are less high, for a menu with many short commands. */
  low?: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const screen = useWindowDimensions();
  const { anchor: a, gap = 6, padding = 6 } = props;
  // Its place depends on its height. It stays there when its content changes.
  const [height, setHeight] = useState<number>();
  const width = Math.min(props.width ?? props.minWidth ?? 0, screen.width - 2 * margin);
  const start = props.end ? a.x + a.width - width : a.x;
  const left = Math.max(margin, Math.min(start, screen.width - width - margin));
  // With a width from its content, it grows away from the edge that it has with the anchor.
  const side = props.width
    ? { left, width }
    : props.end
      ? { right: screen.width - left - width, minWidth: width, maxWidth: left + width - margin }
      : { left, minWidth: width, maxWidth: screen.width - left - margin };
  const spaceAbove = a.y - gap - margin;
  const spaceBelow = screen.height - a.y - a.height - gap - margin;
  const needed = height ?? 0;
  const above = !props.over && needed > spaceBelow && spaceAbove > spaceBelow;
  const overTop = Math.max(margin, Math.min(a.y + gap, screen.height - needed - margin));
  const space = props.over ? screen.height - overTop - margin : above ? spaceAbove : spaceBelow;
  return (
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <Backdrop onPress={props.onClose} />
      <View
        role={props.dialog ? "dialog" : "menu"}
        aria-label={props.label}
        onLayout={(e) => setHeight((known) => known ?? e.nativeEvent.layout.height)}
        style={{
          position: "absolute",
          ...side,
          ...(above
            ? { bottom: screen.height - a.y + gap }
            : { top: props.over ? overTop : a.y + a.height + gap }),
          maxHeight: height === undefined ? props.height : Math.min(space, props.height ?? space),
          opacity: height === undefined ? 0 : 1,
          padding,
          borderRadius: props.radius ?? corners.menu,
          borderWidth: 1,
          borderColor: t.edge,
          backgroundColor: t.surface,
          boxShadow: `0 12px 32px ${t.shadow}`,
        }}
      >
        <ScrollView keyboardShouldPersistTaps="handled">
          <Low value={Boolean(props.low)}>{props.children}</Low>
        </ScrollView>
      </View>
    </Modal>
  );
}

export function MenuRow(props: {
  label: string;
  hint?: string;
  /** It is never cut, because it can have an address. */
  detail?: string;
  /** For a label that shows its own font. It is larger. */
  labelStyle?: TextStyle;
  /** In place of the usual ones of the menu. */
  height?: number;
  size?: number;
  detailSize?: number;
  weight?: Weight;
  left?: ReactNode;
  right?: ReactNode;
  selected?: boolean;
  /** On a page. A selected row looks like the open chat of the list. */
  onPage?: boolean;
  /** A selected row is as gray as the one below the mouse. */
  pale?: boolean;
  /** As selected, but the row shows it with what is at its left. */
  checked?: boolean;
  /** Red, for an end or a deletion. */
  danger?: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { onPage } = props;
  const low = useContext(Low);
  const phone = useWindowDimensions().width < 600;
  return (
    <Tap
      label={props.hint ?? props.label}
      kind={onPage ? "list" : props.pale ? "row" : "plain"}
      corner="control"
      // In a menu, the check alone shows the choice.
      selected={(onPage || props.pale) && props.selected}
      aria-pressed={props.selected ?? props.checked}
      onPress={props.onPress}
      style={{
        minHeight: props.height ?? (low ? 40 : props.detail || onPage ? (phone ? 60 : 56) : 48),
        flexDirection: "row",
        alignItems: "center",
        gap: onPage ? spaces.near : 10,
        paddingHorizontal: 12,
        paddingVertical: 4,
      }}
    >
      {props.left}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T
          size={props.size ?? (props.labelStyle ? 19 : low ? sizes.text.second : sizes.text.normal)}
          weight={props.weight ?? (low ? "regular" : "medium")}
          danger={props.danger}
          lines={1}
          // A name in Arabic starts on the side of the others.
          style={{ textAlign: "left", ...props.labelStyle }}
        >
          {props.label}
        </T>
        {props.detail && (
          <T size={props.detailSize ?? (props.size ? sizes.text.small : sizes.text.second)} muted>
            {props.detail}
          </T>
        )}
      </View>
      {props.right}
      {props.selected && <Check color={t.ink} />}
    </Tap>
  );
}

/** The name of a group of rows. */
export function MenuTitle(props: { text: string }) {
  return (
    <T size={sizes.text.small} muted style={{ paddingVertical: 4, paddingHorizontal: 12 }}>
      {props.text}
    </T>
  );
}

/** Separates the groups of a menu. */
export function MenuLine(props: { space?: number }) {
  const t = useTheme();
  const { space = 6 } = props;
  return <View style={{ height: 1, marginVertical: space, marginHorizontal: 12, backgroundColor: t.line }} />;
}

/** An option in the menu of the thing that it changes. */
export function MenuSwitch(props: {
  label: string;
  detail?: string;
  on: boolean;
  onChange: (on: boolean) => void;
}) {
  const low = useContext(Low);
  return (
    <View
      style={{
        minHeight: low ? 40 : 48,
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        paddingHorizontal: 12,
        paddingVertical: low ? 4 : 6,
      }}
    >
      <View style={{ flex: 1, minWidth: 0 }}>
        <T size={low ? sizes.text.second : sizes.text.normal} weight={low ? "regular" : "medium"}>
          {props.label}
        </T>
        {props.detail && (
          <T size={sizes.text.second} muted>
            {props.detail}
          </T>
        )}
      </View>
      <Switch low label={props.label} on={props.on} onChange={props.onChange} />
    </View>
  );
}

/** How the button of a menu looks. Without this, it is a box with the usual border. */
export type PickerLook = {
  /**
   * "same" is a value that follows a different one, "changed" is a value of the user, "add" is a
   * soft button with a plus, "quiet" has no border, for the header of a screen, and "plain" is only
   * the gray text of a value.
   */
  look?: "same" | "changed" | "add" | "quiet" | "plain";
  /** Each press takes the next choice, without a menu. */
  steps?: boolean;
  /** Fills the cell of a table, without an arrow. */
  cell?: boolean;
  /** Has less space at its sides, for a small place. */
  tight?: boolean;
  /** As large as the button beside it, or as the row around it. */
  roomy?: boolean;
  /** As wide as its present value. Without this, it is as wide as its longest one. */
  snug?: boolean;
  width?: number;
  /** Shown in place of the value. The name for a screen reader stays. */
  shown?: string;
  /** The icon of the value is only in the menu. */
  hideIcon?: boolean;
};

/** A long value of a cell is smaller, so that it stays in its cell. */
const cellSize = (text: string) => (text.length > 15 || text.split(" ").some((w) => w.length > 9) ? 10 : 14);

/** The space before and after the content of a picker. */
function sidesOf(props: PickerLook & { next?: string }) {
  if (props.next) return props.roomy ? [10, 10] : [0, 0];
  if (props.cell) return [1, 1];
  if (props.look === "quiet") return [8, 8];
  if (props.snug) return [12, 12];
  if (props.look === "plain") return [0, 0];
  if (props.look === "add" || props.roomy) return [16, 16];
  return props.tight ? [12, 8] : [14, 10];
}

/** The button that opens a menu or a sheet, and shows the present value. */
export function Picker(
  props: PickerLook & {
    ref?: Ref<ComponentRef<typeof View>>;
    label: string;
    text: string;
    /** Without this, it opens a page. */
    opens?: "menu" | "dialog";
    onPress: () => void;
    wide?: boolean;
    icon?: Icon;
    /** The other texts that it can show. The button is as wide as the longest one. */
    texts?: string[];
    /** Shows only this network, because the next message goes there. */
    next?: string;
  },
) {
  const t = useTheme();
  const { cell, look, next, tight, roomy } = props;
  const add = look === "add";
  const plain = look === "plain";
  const quiet = look === "quiet" || plain;
  const size = cell ? cellSize(props.shown ?? props.text) : add || roomy ? 15 : 14;
  const wide = props.wide || cell;
  const long = cell || tight;
  const soft = add || (cell && !look);
  const [left, right] = sidesOf(props);
  const color = look === "same" || plain ? t.muted : t.ink;
  return (
    <Touch
      ref={props.ref}
      role="button"
      aria-label={props.label}
      aria-haspopup={props.opens}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        // The one that opens a page is as high as the parts of a choice beside it.
        minHeight: cell ? 40 : props.opens ? sizes.touch : 46,
        flexDirection: "row",
        alignItems: "center",
        justifyContent: cell || next ? "center" : "flex-start",
        gap: next && !roomy ? 4 : cell || tight ? 6 : 8,
        paddingLeft: left,
        paddingRight: right,
        width: wide ? "100%" : next && !roomy ? 60 : (props.width ?? "auto"),
        maxWidth: "100%",
        borderRadius: cell ? corners.inner : corners.control,
        borderWidth: 1,
        borderColor: look === "changed" ? t.ink : soft || cell || quiet ? "transparent" : t.edge,
        backgroundColor: soft
          ? pressed
            ? t.softPressed
            : hovered
              ? t.tile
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
      {add && <Plus size={20} color={t.ink} />}
      {props.icon && !props.hideIcon && <props.icon size={17} color={t.ink} />}
      {next ? (
        <Net network={next} next />
      ) : (
        <T
          size={size}
          weight={plain || (cell && look === "same") ? "regular" : "medium"}
          color={color}
          lines={long ? 2 : 1}
          texts={wide || long ? undefined : props.texts}
          style={{
            ...(wide || props.width ? { flex: 1 } : { flexShrink: 1 }),
            ...(long && { lineHeight: Math.round(size * 1.25 * t.scale) }),
            ...(cell && { textAlign: "center" }),
          }}
        >
          {props.shown ?? props.text}
        </T>
      )}
      {!cell && !add && !plain && <Down size={quiet || (next && !roomy) ? 14 : 16} color={color} />}
    </Touch>
  );
}

export type Choice<V> = {
  label: string;
  hint?: string;
  value: V;
  network?: string;
  icon?: Icon;
  /** A choice from before. The menu has it only for a user who already has this value. */
  old?: boolean;
};

/** One choice of a longer list. The button shows the present choice. */
export function Select<V>(
  props: PickerLook & {
    label: string;
    options: Choice<V>[];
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
  const { look, cell, tight, roomy, snug, width, shown, hideIcon, steps } = props;
  const options = props.options.filter((o) => !o.old || o.value === props.value);
  const now = options.find((o) => o.value === props.value);
  const takeNext = () => {
    const next = options[now ? (options.indexOf(now) + 1) % options.length : 0];
    if (next) props.onChange(next.value);
  };
  return (
    <>
      <Picker
        {...{ look, cell, tight, roomy, snug, width, shown, hideIcon }}
        ref={ref}
        opens={steps ? undefined : "menu"}
        label={props.text ? props.label : `${props.label}: ${now?.label ?? ""}`}
        text={props.text ?? now?.label ?? ""}
        texts={
          props.text || shown || snug || steps || look === "plain" ? undefined : options.map((o) => o.label)
        }
        icon={now?.icon}
        wide={props.wide}
        next={props.place ? now?.network : undefined}
        onPress={steps ? takeNext : open}
      />
      {anchor && (
        <Popover anchor={anchor} label={props.label} width={Math.max(anchor.width, 220)} onClose={close}>
          {options.map((o) => (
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
