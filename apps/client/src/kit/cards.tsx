import { Children, isValidElement, type ReactNode } from "react";
import { View, type ViewStyle } from "react-native";
import { Info } from "../icons";
import { sizes, spaces, useTheme } from "../theme";
import { Lined } from "./lined";
import { Net } from "./networks";
import { T } from "./text";

/** A title, a line of help, and one card. */
export function Section(props: {
  title?: string;
  /** Shows the icon of a network beside the title. */
  network?: string;
  /** A text. A part of it can be a link. */
  note?: ReactNode;
  /** In a sheet, the title stands nearer to its card. */
  near?: boolean;
  children: ReactNode;
}) {
  return (
    <View style={{ gap: props.near ? spaces.gap : 10 }}>
      {(props.title || props.note) && (
        <View style={{ gap: 2 }}>
          {props.title && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: spaces.gap }}>
              {props.network && <Net network={props.network} />}
              <T bold heading style={{ flexShrink: 1 }}>
                {props.title}
              </T>
            </View>
          )}
          {props.note && (
            <T size={sizes.text.second} muted>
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
export function Card(props: {
  children: ReactNode;
  padded?: boolean;
  /** On a page where the cards are the content, and not a form. */
  strong?: boolean;
  /** Each line has its own pixel between two rows. */
  lineRoom?: boolean;
  style?: ViewStyle;
}) {
  const t = useTheme();
  const box: ViewStyle = {
    backgroundColor: t.surface,
    borderRadius: t.radius,
    borderWidth: props.strong ? 2 : 1,
    borderColor: t.line,
    overflow: "hidden",
  };
  if (props.padded)
    return <View style={[box, { padding: spaces.side, gap: 14 }, props.style]}>{props.children}</View>;
  return (
    <View style={[box, props.style]}>
      {Children.toArray(props.children).map((child, i) => (
        <View
          key={isValidElement(child) ? child.key : i}
          style={{ paddingTop: props.lineRoom && i > 0 ? 1 : 0 }}
        >
          <Lined.Provider value={i > 0 && !props.lineRoom}>{child}</Lined.Provider>
          {i > 0 && <RowLine />}
        </View>
      ))}
    </View>
  );
}

/** The line above a row. It is in the height of the row. */
function RowLine() {
  const t = useTheme();
  return (
    <View
      style={{
        position: "absolute",
        top: 0,
        left: 0,
        right: 0,
        height: 1,
        pointerEvents: "none",
        backgroundColor: t.line,
      }}
    />
  );
}

/** Something to know before a choice. */
export function InfoBox(props: { text: string }) {
  const t = useTheme();
  return (
    <View
      style={{
        flexDirection: "row",
        gap: 10,
        paddingVertical: 12,
        paddingHorizontal: 14,
        borderRadius: t.radius,
        backgroundColor: t.panel,
      }}
    >
      <Info color={t.ink} />
      <T size={sizes.text.second} style={{ flex: 1 }}>
        {props.text}
      </T>
    </View>
  );
}
