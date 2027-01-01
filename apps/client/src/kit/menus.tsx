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
 * that has the button, the menu does not cover the box.
 */
export function useAnchor(around?: Box) {
  const ref = useRef<ComponentRef<typeof View>>(null);
  const [anchor, setAnchor] = useState<Anchor>();
  return {
    ref,
    anchor,
    open: () =>
      placeOf(ref, (button) =>
        around ? placeOf(around, ({ y, height }) => setAnchor({ ...button, y, height })) : setAnchor(button),
      ),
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
  /** It ends where the button ends, and does not start with it. */
  end?: boolean;
  /** Its rows are less high, for a menu with many short commands. */
  low?: boolean;
  onClose: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const screen = useWindowDimensions();
  const { anchor: a } = props;
  const width = Math.min(props.width, screen.width - 16);
  const start = props.end ? a.x + a.width - width : a.x;
  const left = Math.max(8, Math.min(start, screen.width - width - 8));
  const above = a.y > screen.height - a.y - a.height;
  const place = above ? { bottom: screen.height - a.y + 6 } : { top: a.y + a.height + 6 };
  return (
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <Backdrop onPress={props.onClose} />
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
  left?: ReactNode;
  right?: ReactNode;
  selected?: boolean;
  /** On a page. A selected row looks like the open chat of the list. */
  onPage?: boolean;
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
      kind={onPage ? "list" : "plain"}
      corner="control"
      selected={props.selected}
      aria-pressed={props.selected ?? props.checked}
      onPress={props.onPress}
      style={{
        minHeight: low ? 40 : props.detail || onPage ? (phone ? 60 : 56) : 48,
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
          size={props.labelStyle ? 19 : low ? sizes.text.second : sizes.text.normal}
          weight={low ? "regular" : "medium"}
          danger={props.danger}
          lines={1}
          // A name in Arabic starts on the side of the others.
          style={{ textAlign: "left", ...props.labelStyle }}
        >
          {props.label}
        </T>
        {props.detail && (
          <T size={sizes.text.second} muted>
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
export function MenuLine() {
  const t = useTheme();
  return <View style={{ height: 1, marginVertical: 6, marginHorizontal: 12, backgroundColor: t.line }} />;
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
      <Switch label={props.label} on={props.on} onChange={props.onChange} />
    </View>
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
  /** As large as the button beside it. */
  roomy?: boolean;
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
  if (props.look === "add" || props.roomy) return [16, 16];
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
  const quiet = look === "quiet";
  const size = cell ? cellSize(props.shown ?? props.text) : add || roomy ? 15 : 14;
  const wide = props.wide || cell;
  const long = cell || tight;
  const soft = add || (cell && !look);
  const [left, right] = sidesOf(props);
  const color = look === "same" ? t.muted : t.ink;
  return (
    <Touch
      ref={props.ref}
      role="button"
      aria-label={props.label}
      aria-haspopup={props.opens}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        minHeight: cell ? 40 : sizes.touch,
        flexDirection: "row",
        alignItems: "center",
        justifyContent: cell || next ? "center" : "flex-start",
        gap: quiet || add || roomy ? 8 : next ? 4 : 6,
        paddingLeft: left,
        paddingRight: right,
        width: wide ? "100%" : next ? 60 : "auto",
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
          weight={cell && look === "same" ? "regular" : "medium"}
          color={color}
          lines={long ? 2 : 1}
          texts={wide || long ? undefined : props.texts}
          style={{
            ...(wide ? { flex: 1 } : { flexShrink: 1 }),
            ...(long && { lineHeight: Math.round(size * 1.25 * t.scale) }),
            ...(cell && { textAlign: "center" }),
          }}
        >
          {props.shown ?? props.text}
        </T>
      )}
      {!cell && !add && <Down size={quiet ? 14 : 16} color={color} />}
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
  const { look, cell, tight, roomy, shown, hideIcon } = props;
  const options = props.options.filter((o) => !o.old || o.value === props.value);
  const now = options.find((o) => o.value === props.value);
  return (
    <>
      <Picker
        {...{ look, cell, tight, roomy, shown, hideIcon }}
        ref={ref}
        opens="menu"
        label={props.text ? props.label : `${props.label}: ${now?.label ?? ""}`}
        text={props.text ?? now?.label ?? ""}
        texts={props.text || shown ? undefined : options.map((o) => o.label)}
        icon={now?.icon}
        wide={props.wide}
        next={props.place ? now?.network : undefined}
        onPress={open}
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
