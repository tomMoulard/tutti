import type { ComponentRef, ReactNode, Ref } from "react";
import { useWindowDimensions, View, type ViewStyle } from "react-native";
import { Pause, PlayFull } from "../icons";
import { corners, sizes, spaces, type Theme, useTheme } from "../theme";
import { Tap, Touch } from "./press";
import { ErrorText, T } from "./text";

/** The line around something that its author deleted, and that Tutti keeps. */
const keptEdge = (t: Theme) => ({ borderWidth: 1.5, borderStyle: "dashed", borderColor: t.strong }) as const;

/** Around a picture or a recording that Tutti keeps. */
export function KeptFrame(props: { children: ReactNode }) {
  const t = useTheme();
  return (
    <View style={{ ...keptEdge(t), maxWidth: "100%", borderRadius: t.radius, overflow: "hidden" }}>
      {props.children}
    </View>
  );
}

/** The frame of a file or of a page in a message. A press opens it. */
export function MediaCard(
  props: {
    /** A button beside it, for example the download. */
    right?: ReactNode;
    /** Without this, the card has one width in all the messages. "fit" is as wide as its content. */
    size?: "fit" | "wide";
    /** Something is wrong with the file. */
    danger?: boolean;
    /** Its author deleted it, and Tutti keeps a copy. */
    kept?: boolean;
    children: ReactNode;
  } & (
    | { label: string; role?: "button" | "link"; busy?: boolean; onPress: () => void }
    | { onPress?: undefined }
  ),
) {
  const t = useTheme();
  const { right, size, children } = props;
  const inside = {
    flexGrow: size === "fit" ? 0 : 1,
    flexShrink: 1,
    minWidth: 0,
    overflow: "hidden",
  } as const;
  return (
    <View
      style={{
        width: size ? "auto" : 300,
        maxWidth: size === "fit" ? 300 : "100%",
        flexDirection: "row",
        alignItems: "center",
        paddingRight: right ? spaces.gap : 0,
        borderRadius: t.radius,
        borderWidth: 1,
        borderColor: props.danger ? t.danger : t.line,
        ...(props.kept && keptEdge(t)),
        backgroundColor: t.surface,
      }}
    >
      {props.onPress ? (
        <Tap
          label={props.label}
          role={props.role ?? "button"}
          aria-busy={props.busy}
          corner="frame"
          onPress={props.onPress}
          style={inside}
        >
          {children}
        </Tap>
      ) : (
        <View style={inside}>{children}</View>
      )}
      {right}
    </View>
  );
}

/** A photo or a video in a message. A press opens it on the complete screen. */
export function MediaFrame(props: {
  ref?: Ref<ComponentRef<typeof View>>;
  label: string;
  size: Pick<ViewStyle, "width" | "height" | "flexGrow" | "flexBasis">;
  /** Has the corners of a message. Many photos share the corners of their group. */
  round?: boolean;
  /** Its content has no background, so it shows directly on the page. */
  clear?: boolean;
  error?: string;
  onPress: () => void;
  children?: ReactNode;
}) {
  const t = useTheme();
  return (
    <Touch
      ref={props.ref}
      role="button"
      aria-label={props.label}
      onPress={props.onPress}
      style={() => ({
        ...props.size,
        borderRadius: props.round ? t.radius : 0,
        overflow: props.clear ? "visible" : "hidden",
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.clear ? "transparent" : t.tile,
      })}
    >
      {props.children}
      {props.error && (
        <View style={{ padding: 10 }}>
          <ErrorText text={props.error} />
        </View>
      )}
    </Touch>
  );
}

/** One of many files or pages, in a grid. */
export function MediaTile(props: {
  label: string;
  role: "button" | "link";
  /** Below a tile that has no picture. */
  name?: string;
  /** Its content has no background, so the tile has none. */
  clear?: boolean;
  onPress: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const { clear } = props;
  return (
    <Touch
      role={props.role}
      aria-label={props.label}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        height: 92,
        borderRadius: corners.control,
        borderWidth: 1,
        borderColor: clear ? "transparent" : t.line,
        overflow: "hidden",
        backgroundColor: pressed ? t.pressed : hovered ? t.soft : clear ? "transparent" : t.panel,
      })}
    >
      <View style={{ flex: 1 }}>{props.children}</View>
      {props.name && (
        <T
          size={sizes.text.small}
          muted
          lines={1}
          style={{ textAlign: "center", padding: spaces.gap, paddingTop: 0 }}
        >
          {props.name}
        </T>
      )}
    </Touch>
  );
}

/** One of many pictures that the user selects from. It is gray until its picture arrives. */
export function PictureChoice(props: {
  label: string;
  on: boolean;
  onPress: () => void;
  children?: ReactNode;
}) {
  const t = useTheme();
  return (
    <Touch
      role="button"
      aria-label={props.label}
      aria-pressed={props.on}
      onPress={props.onPress}
      style={() => ({
        height: 100,
        borderRadius: corners.bar,
        borderWidth: 2,
        borderColor: props.on ? t.ink : "transparent",
        overflow: "hidden",
        backgroundColor: props.children ? "transparent" : t.soft,
      })}
    >
      {props.children}
    </Touch>
  );
}

/** One file of the row below the open file. */
export function Thumb(props: {
  ref?: Ref<ComponentRef<typeof View>>;
  label: string;
  /** This file is open. */
  on: boolean;
  onPress: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  return (
    <Touch
      ref={props.ref}
      role="button"
      aria-label={props.label}
      onPress={props.onPress}
      style={() => ({
        width: phone ? 62 : 84,
        height: phone ? 52 : 64,
        borderWidth: 2,
        borderColor: props.on ? t.ink : t.line,
        borderRadius: corners.control,
        overflow: "hidden",
        backgroundColor: t.surface,
      })}
    >
      {props.children}
    </Touch>
  );
}

/** Starts and stops a recording. */
export function PlayButton(props: {
  label: string;
  plays: boolean;
  /** On the gray of a message. */
  inside?: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const Mark = props.plays ? Pause : PlayFull;
  const look = props.inside ? { rest: t.surface, over: t.tile } : { rest: t.soft, over: t.hover };
  return (
    <Touch
      role="button"
      aria-label={props.label}
      onPress={props.onPress}
      style={({ pressed, hovered }) => ({
        width: sizes.touch,
        height: sizes.touch,
        borderRadius: sizes.touch / 2,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: pressed ? t.softPressed : hovered ? look.over : look.rest,
      })}
    >
      <Mark color={t.ink} />
    </Touch>
  );
}
