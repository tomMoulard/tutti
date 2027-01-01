import {
  type ComponentRef,
  createContext,
  type ReactNode,
  type Ref,
  useContext,
  useImperativeHandle,
  useRef,
} from "react";
import { Pressable, type PressableProps, type View, type ViewStyle } from "react-native";
import { corners, type Theme, useTheme } from "../theme";
import { useTip } from "./tip";

/** React Native for the web adds `hovered`. The phone apps do not have it. */
export type Press = { pressed: boolean; hovered?: boolean };

/** The gallery shows a part in one state. Everywhere else, the pointer and the keyboard give it. */
export const ShownState = createContext<"hover" | "pressed" | "focus" | undefined>(undefined);

type ViewRef = ComponentRef<typeof View>;

type TouchProps = Omit<PressableProps, "style"> & {
  ref?: Ref<ViewRef>;
  /** The mouse shows it after a moment, for a button without a text. */
  tip?: string;
  style: (now: Press) => ViewStyle;
};

/** The base of each part of the kit that reacts to a press. */
export function Touch({ style, tip, ref, ...rest }: TouchProps) {
  const t = useTheme();
  const own = useRef<ViewRef>(null);
  useImperativeHandle(ref, () => own.current as ViewRef);
  useTip(own, tip);
  const shown = useContext(ShownState);
  return (
    <Pressable
      {...rest}
      ref={own}
      style={({ pressed, hovered }: Press) => ({
        ...(shown === "focus" && {
          outlineWidth: 2,
          outlineStyle: "solid",
          outlineOffset: 2,
          outlineColor: t.ink,
        }),
        ...style({ pressed: pressed || shown === "pressed", hovered: hovered || shown === "hover" }),
      })}
    />
  );
}

/** The place around a menu or a sheet. A press closes it. */
export function Backdrop(props: { dark?: boolean; onPress: () => void }) {
  const t = useTheme();
  return (
    <Pressable
      aria-hidden
      tabIndex={-1}
      onPress={props.onPress}
      style={{
        position: "absolute",
        inset: 0,
        cursor: "auto",
        backgroundColor: props.dark ? t.scrim : undefined,
      }}
    />
  );
}

const looks = (t: Theme) => ({
  /** On a page or a card. */
  plain: { rest: "transparent", over: t.soft, down: t.pressed, on: t.selected },
  /** In a card. The selected row is as gray as the one below the mouse. */
  row: { rest: "transparent", over: t.soft, down: t.pressed, on: t.soft },
  /** In a list on the color of the panel. */
  list: { rest: "transparent", over: t.hover, down: t.pressed, on: t.selected },
  /** A gray box, for example a large button with an icon above its name. */
  tile: { rest: t.soft, over: t.soft, down: t.softPressed, on: t.tile },
  /** With a border. The border is dark while it is selected. */
  card: { rest: t.surface, over: t.soft, down: t.pressed, on: t.surface },
  /** In a gray box, as a part of a segmented control. */
  segment: { rest: "transparent", over: t.pressed, down: t.pressed, on: t.thumb },
  /** Its content has its own surface, so the content itself reacts. */
  bare: { rest: "transparent", over: "transparent", down: "transparent", on: "transparent" },
});

/** The colors, the borders, and the corners come from `kind` and `corner`. */
type Layout = Omit<ViewStyle, "backgroundColor" | "borderColor" | "borderWidth" | "borderRadius">;

/** "dashed" waits for something, "faint" is one of many cards near each other, and "thin" has one line at all times. */
type Edge = "dashed" | "faint" | "thin";

/** The border of a card. It becomes thicker while the card is selected, and the text does not move. */
function borderOf(t: Theme, on: boolean, edge?: Edge, style?: Layout): ViewStyle {
  if (edge === "thin") return { borderWidth: 1.5, borderColor: on ? t.ink : t.edge };
  const dashed = edge === "dashed";
  const padding = Number(style?.paddingHorizontal ?? style?.padding ?? 0);
  return {
    borderWidth: 1,
    borderStyle: dashed ? "dashed" : "solid",
    borderColor: on ? t.ink : edge === "faint" ? t.line : t.edge,
    ...(on && !dashed && { boxShadow: `inset 0 0 0 1px ${t.ink}` }),
    // A shadow has no dashes, so a dashed border takes the space of the padding.
    ...(on && dashed && { borderWidth: 2, paddingHorizontal: Math.max(padding - 1, 0) }),
  };
}

/** How a screen reader learns that a part of a list is selected. */
const marks = { option: "aria-selected", radio: "aria-checked" };

/**
 * A place with its own content that the user presses, for example a row or a card.
 * The page or the thing that is open now has `aria-current`, and looks as selected.
 */
export function Tap({
  label,
  kind = "plain",
  corner,
  edge,
  selected,
  opened,
  style,
  ...rest
}: Omit<PressableProps, "style" | "aria-label"> & {
  ref?: Ref<ComponentRef<typeof View>>;
  /** Read by a screen reader. */
  label: string;
  /** The mouse shows it after a moment. */
  tip?: string;
  kind?: keyof ReturnType<typeof looks>;
  /** "card" is the corner of a card, and "frame" is its inner side. */
  corner?: keyof typeof corners | "card" | "frame";
  /** For a card. */
  edge?: Edge;
  selected?: boolean;
  /** What it opened is on the screen, so it looks as if the pointer is still on it. */
  opened?: boolean;
  "aria-current"?: "page" | "true";
  style?: Layout;
  children: ReactNode;
}) {
  const t = useTheme();
  const look = looks(t)[kind];
  const on = selected || Boolean(rest["aria-current"]);
  return (
    <Touch
      role="button"
      aria-label={label}
      {...{ [marks[rest.role as keyof typeof marks] ?? "aria-pressed"]: selected }}
      {...rest}
      style={({ pressed, hovered }) => ({
        ...style,
        borderRadius: corner && { ...corners, card: t.radius, frame: Math.max(t.radius - 1, 0) }[corner],
        ...(kind === "card" && borderOf(t, on, edge, style)),
        opacity: rest.disabled ? 0.5 : kind === "bare" && (pressed || hovered) ? 0.8 : 1,
        backgroundColor: pressed ? look.down : on ? look.on : hovered || opened ? look.over : look.rest,
      })}
    />
  );
}
