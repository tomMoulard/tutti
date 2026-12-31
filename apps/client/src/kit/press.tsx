import { type ComponentRef, createContext, type ReactNode, type Ref, useContext } from "react";
import { Pressable, type PressableProps, type View, type ViewStyle } from "react-native";
import { corners, type Theme, useTheme } from "../theme";

/** React Native for the web adds `hovered`. The phone apps do not have it. */
export type Press = { pressed: boolean; hovered?: boolean };

/** The gallery shows a part in one state. Everywhere else, the pointer and the keyboard give it. */
export const ShownState = createContext<"hover" | "pressed" | "focus" | undefined>(undefined);

type TouchProps = Omit<PressableProps, "style"> & {
  ref?: Ref<ComponentRef<typeof View>>;
  style: (now: Press) => ViewStyle;
};

/** The base of each part of the kit that reacts to a press. */
export function Touch({ style, ...rest }: TouchProps) {
  const t = useTheme();
  const shown = useContext(ShownState);
  return (
    <Pressable
      {...rest}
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
  plain: { rest: "transparent", over: t.soft, down: t.pressed, on: t.soft },
  /** In a list on the color of the panel. */
  list: { rest: "transparent", over: t.hover, down: t.pressed, on: t.selected },
  /** With a border. */
  card: { rest: t.surface, over: t.soft, down: t.pressed, on: t.soft },
});

/** The colors, the borders, and the corners come from `kind` and `corner`. */
type Layout = Omit<ViewStyle, "backgroundColor" | "borderColor" | "borderWidth" | "borderRadius">;

/** A place with its own content that the user presses, for example a row or a card. */
export function Tap({
  label,
  kind = "plain",
  corner,
  selected,
  style,
  ...rest
}: Omit<PressableProps, "style" | "aria-label"> & {
  /** Read by a screen reader. */
  label: string;
  kind?: keyof ReturnType<typeof looks>;
  /** "frame" is the inner side of a card with a border. */
  corner?: keyof typeof corners | "frame";
  selected?: boolean;
  style?: Layout;
  children: ReactNode;
}) {
  const t = useTheme();
  const look = looks(t)[kind];
  return (
    <Touch
      role="button"
      aria-label={label}
      aria-pressed={selected}
      {...rest}
      style={({ pressed, hovered }) => ({
        ...style,
        borderRadius: corner === "frame" ? Math.max(t.radius - 1, 0) : corner && corners[corner],
        borderWidth: kind === "card" ? 1 : 0,
        borderColor: t.edge,
        backgroundColor: pressed ? look.down : selected ? look.on : hovered ? look.over : look.rest,
      })}
    />
  );
}
