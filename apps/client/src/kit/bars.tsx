import type { ReactNode } from "react";
import { useWindowDimensions, View } from "react-native";
import Svg, { Circle, Path } from "react-native-svg";
import { useBack } from "../back";
import { Back, Close, Down, ErrorMark, type Icon } from "../icons";
import { spaced } from "../phone";
import { corners, mix, sizes, spaces, useTheme } from "../theme";
import { IconButton } from "./buttons";
import { Net } from "./networks";
import { Touch } from "./press";
import { T } from "./text";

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
  /** Read by a screen reader after the title, to tell what the link opens. */
  titleHint?: string;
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
      <View style={{ flexDirection: "row", alignItems: "center", gap: 5 }}>
        <T
          bold
          size={props.large ? sizes.text.title : sizes.text.header}
          lines={1}
          heading
          style={{
            flexShrink: 1,
            ...(props.large
              ? { lineHeight: Math.round(sizes.text.title * t.scale * 1.3) }
              : { letterSpacing: sizes.text.header * t.scale * -0.01 }),
          }}
        >
          {props.title}
        </T>
        {props.onTitle && <Down size={16} color={t.muted} />}
      </View>
      {props.below ??
        (props.subtitle ? (
          <T size={props.foot ? sizes.text.second : sizes.text.small} muted lines={1}>
            {props.subtitle}
          </T>
        ) : null)}
    </>
  );
  // On a phone, the arrow and the buttons are near the edges.
  const tight = phone && props.onBack !== undefined;
  // A photo there is nearer to the arrow than to the title.
  const photo = tight && Boolean(props.left);
  // Above the tabs of a page or with a line below it, a large title is less high.
  const low = props.large && (tight || Boolean(props.subtitle));
  // The line below the title needs the title nearer.
  const near = Boolean(props.foot);
  const [top, bottom] = low ? [4, 4] : near ? [10, 6] : [9, 9];
  const start = props.start ?? (tight ? 4 : props.onBack ? 16 : props.large || props.narrow ? 20 : 28);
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
          // The line below the title is a part of the height.
          minHeight: low ? 52 : props.large || near ? 68 : 67,
          flexDirection: "row",
          alignItems: "center",
          gap: low ? (tight ? 0 : 4) : photo ? 6 : tight ? 4 : near ? 12 : 10,
          paddingLeft: start,
          paddingRight: tight ? (props.closes ? 16 : 8) : low ? 8 : props.large || props.narrow ? 12 : 20,
          paddingTop: top,
          paddingBottom: bottom,
        }}
      >
        {props.onBack && (
          <IconButton
            label={props.closes ? "Close without saving" : "Back"}
            icon={props.closes ? Close : Back}
            width={photo ? 40 : undefined}
            onPress={props.onBack}
          />
        )}
        {photo ? <View style={{ marginRight: 4 }}>{props.left}</View> : props.left}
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
            <View style={{ flexGrow: 1, minWidth: 0, maxWidth: "100%" }}>{title}</View>
            {/* On the line below, the text of the button starts where the title starts. */}
            <View style={{ marginLeft: -17 }}>{props.reset}</View>
          </View>
        ) : props.onTitle ? (
          <Touch
            role="link"
            aria-label={[spaced(props.title), props.titleHint].filter(Boolean).join(". ")}
            onPress={props.onTitle}
            style={({ hovered }) => ({
              flex: 1,
              minWidth: 0,
              borderRadius: corners.inner,
              backgroundColor: hovered ? t.soft : "transparent",
            })}
          >
            {title}
          </Touch>
        ) : (
          <View style={{ flex: 1, minWidth: 0 }}>{title}</View>
        )}
        {props.children}
        {!phone && props.reset}
      </View>
      {props.foot ? (
        <T
          size={sizes.text.small}
          muted
          lines={2}
          // The line of its text is higher than its letters, so it starts one pixel higher.
          style={{ marginTop: -1, paddingLeft: Math.max(start, 16), paddingRight: 20, paddingBottom: 11 }}
        >
          {props.foot}
        </T>
      ) : null}
    </View>
  );
}

/** One place of the navigation, below the screen or in a narrow column. */
export function NavItem(props: {
  label: string;
  icon: Icon;
  /** The place that is open now. */
  on: boolean;
  /** Something new is there. The value finds the dot in a test. */
  dot?: string;
  /** Shows no text, because the column is narrow. */
  column?: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { on, column, icon: Mark } = props;
  const color = on ? t.ink : t.muted;
  return (
    <Touch
      role="button"
      aria-label={props.label}
      aria-current={on ? "page" : undefined}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        ...(column ? { width: 52, minHeight: sizes.touch } : { flex: 1, minHeight: 50 }),
        alignItems: "center",
        justifyContent: "center",
        gap: 2,
        borderRadius: column ? corners.bar : corners.inner,
        backgroundColor: pressed ? t.pressed : column && on ? t.selected : hovered ? t.hover : "transparent",
      })}
    >
      <View>
        <Mark color={column ? t.ink : color} />
        {props.dot && (
          <View
            {...{ dataSet: { dot: props.dot } }}
            style={{
              position: "absolute",
              top: -2,
              right: -5,
              width: 12,
              height: 12,
              borderRadius: 6,
              borderWidth: 2,
              borderColor: t.panel,
              backgroundColor: t.ink,
            }}
          />
        )}
      </View>
      {!column && (
        <T size={12} bold={on} color={color}>
          {props.label}
        </T>
      )}
    </Touch>
  );
}

/** How much of a task is done, from 0 to 1. */
export function Progress(props: {
  label: string;
  value: number;
  /** Stands on a gray box, so its back is darker. */
  onSoft?: boolean;
}) {
  const t = useTheme();
  const percent = Math.round(props.value * 100);
  return (
    <View
      role="progressbar"
      aria-label={props.label}
      aria-valuenow={percent}
      style={{
        height: 4,
        borderRadius: 2,
        overflow: "hidden",
        backgroundColor: props.onSoft ? t.edge : t.line,
      }}
    >
      <View style={{ width: `${percent}%`, height: "100%", backgroundColor: t.ink }} />
    </View>
  );
}

const rings = {
  /** In a card or a row. */
  card: { size: 22, track: "line", radius: 7, width: 1.8, cap: "round", part: "M10 3a7 7 0 0 1 7 7" },
  /** In a bar below the top of a page. */
  bar: { size: 20, track: "edge", radius: 9, width: 2, cap: "butt", part: "M3.64 3.64a9 9 0 0 1 12.72 0" },
} as const;

/** Something takes time. */
export function Spinner(props: { look?: keyof typeof rings }) {
  const t = useTheme();
  const ring = rings[props.look ?? "card"];
  return (
    <View aria-hidden {...{ dataSet: { turns: "" } }} style={{ flexShrink: 0 }}>
      <Svg width={ring.size} height={ring.size} viewBox="0 0 20 20" fill="none" strokeWidth={ring.width}>
        <Circle cx={10} cy={10} r={ring.radius} stroke={t[ring.track]} />
        <Path d={ring.part} stroke={t.ink} strokeLinecap={ring.cap} />
      </Svg>
    </View>
  );
}

/** Tells the state of something that is not in the hands of Tutti: the device, the server, or a network. */
export function Notice(props: {
  title: string;
  text?: string;
  /** "busy" is a wait that ends by itself, and "danger" is a problem that waits for the user. */
  state?: "rest" | "busy" | "danger";
  icon?: Icon;
  /** Shows the icon of a network. */
  network?: string;
  /** Uses the complete width, below the top of a page. */
  bar?: boolean;
  /** What the user can do, for example a button. */
  children?: ReactNode;
}) {
  const t = useTheme();
  const { state = "rest", icon: Mark, bar } = props;
  const danger = state === "danger";
  return (
    <View
      role={danger ? "alert" : "status"}
      style={{
        flexDirection: "row",
        // The mark of a problem stays beside the first line.
        alignItems: danger ? "flex-start" : "center",
        gap: spaces.near,
        minHeight: bar ? 60 : undefined,
        paddingVertical: bar ? 8 : 14,
        paddingLeft: bar ? 20 : spaces.side,
        paddingRight: bar ? 12 : spaces.side,
        borderRadius: bar ? 0 : t.radius,
        borderWidth: danger && !bar ? 1.5 : 0,
        borderColor: t.danger,
        backgroundColor: danger ? t.surface : bar ? t.soft : t.panel,
      }}
    >
      {state === "busy" && <Spinner look={bar ? "bar" : "card"} />}
      {danger && <ErrorMark color={t.danger} />}
      {Mark && <Mark color={t.ink} />}
      {props.network && <Net network={props.network} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T leading={bar ? 1.35 : undefined} weight={bar ? "semibold" : "medium"}>
          {props.title}
        </T>
        {props.text && (
          <T leading={bar ? 1.35 : undefined} size={sizes.text.second} muted>
            {props.text}
          </T>
        )}
      </View>
      {props.children}
    </View>
  );
}

/** A button on a bar of ink. */
function InkButton(props: {
  label: string;
  hint?: string;
  soft?: boolean;
  large?: boolean;
  /** The color of the letters behind it, for the one thing that the user wants. */
  strong?: boolean;
  /** Only its text, until the pointer is on it. */
  quiet?: boolean;
  onPress?: () => void;
}) {
  const t = useTheme();
  const { strong, large, quiet } = props;
  const rest = strong || quiet ? 0 : 0.13;
  return (
    <Touch
      role="button"
      aria-label={props.hint ?? props.label}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        minHeight: quiet ? 40 : sizes.touch,
        justifyContent: "center",
        paddingHorizontal: props.soft ? 14 : spaces.near,
        borderRadius: props.soft || large ? corners.control : corners.inner,
        // The usual color of the focus is the color of the bar.
        outlineColor: t.onInk,
        backgroundColor: mix(
          strong ? t.onInk : t.ink,
          strong ? t.ink : t.onInk,
          rest + (pressed ? 0.19 : hovered ? 0.1 : 0),
        ),
      })}
    >
      <T
        size={large || props.soft ? sizes.text.normal : sizes.text.second}
        weight="medium"
        color={strong ? t.ink : t.onInk}
      >
        {props.label}
      </T>
    </Touch>
  );
}

/** Tells what the user did, or what is open now, with the one way to end it when there is one. */
export function ActionBar(props: {
  text: string;
  action?: string;
  /** Read by a screen reader in place of the action. */
  hint?: string;
  strong?: boolean;
  /** Above the message field. */
  large?: boolean;
  quiet?: boolean;
  onPress?: () => void;
}) {
  const t = useTheme();
  const { large } = props;
  const edge = large ? 8 : 6;
  const start = large ? 18 : spaces.side;
  const space =
    large && !props.action
      ? { paddingVertical: 14, paddingHorizontal: 20 }
      : {
          minHeight: sizes.touch + 2 * edge,
          padding: edge,
          paddingLeft: start,
          paddingRight: props.action ? edge : start,
        };
  return (
    <View
      role="status"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: spaces.gap,
        ...space,
        borderRadius: t.radius,
        backgroundColor: t.ink,
      }}
    >
      <T
        size={large ? sizes.text.normal : sizes.text.second}
        color={t.onInk}
        style={{ flexGrow: 1, flexShrink: 1 }}
      >
        {props.text}
      </T>
      {props.action && (
        <InkButton
          label={props.action}
          hint={props.hint}
          strong={props.strong}
          large={large}
          quiet={props.quiet}
          onPress={props.onPress}
        />
      )}
    </View>
  );
}

/** Tells what Tutti did by itself, with the answers of the user. */
export function AnswerBar(props: {
  title: string;
  text?: string;
  answers: { label: string; onPress: () => void }[];
}) {
  const t = useTheme();
  return (
    <View
      role="status"
      style={{
        gap: 10,
        paddingHorizontal: spaces.side,
        paddingVertical: 14,
        borderRadius: 18,
        backgroundColor: t.ink,
      }}
    >
      <View>
        <T weight="semibold" color={t.onInk}>
          {props.title}
        </T>
        {props.text && <T color={t.onInk}>{props.text}</T>}
      </View>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        {props.answers.map((a) => (
          <InkButton key={a.label} soft {...a} />
        ))}
      </View>
    </View>
  );
}
