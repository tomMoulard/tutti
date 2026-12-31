import type { ReactNode } from "react";
import { useWindowDimensions, View } from "react-native";
import { type Icon, Next } from "../icons";
import { sizes, spaces, useTheme } from "../theme";
import { Below } from "./below";
import { Switch } from "./fields";
import { Tap } from "./press";
import { T } from "./text";

export function Row(props: { children: ReactNode; gap?: number; wrap?: boolean; end?: boolean }) {
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        justifyContent: props.end ? "flex-end" : "flex-start",
        gap: props.gap ?? spaces.gap,
        flexWrap: props.wrap === false ? "nowrap" : "wrap",
      }}
    >
      {props.children}
    </View>
  );
}

export function ListRow(props: {
  title: string;
  subtitle?: string;
  hint?: string;
  left?: ReactNode;
  icon?: Icon;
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
  const Mark = props.icon;
  const { whole } = props;
  const name = (
    <>
      {props.left}
      {Mark && <Mark color={t.ink} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium" lines={1}>
          {props.title}
        </T>
        {props.subtitle && (
          <T size={sizes.text.second} muted danger={props.danger} lines={whole ? undefined : 2}>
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
      {props.opens && <Next color={t.ink} />}
    </>
  );
  const style = {
    minHeight: props.height ?? sizes.row,
    flexDirection: "row",
    flexWrap: whole ? "wrap" : "nowrap",
    alignItems: "center",
    columnGap: spaces.near,
    rowGap: spaces.gap,
    paddingHorizontal: spaces.side,
    paddingVertical: spaces.gap,
  } as const;
  if (!props.onPress) return <View style={style}>{content}</View>;
  return (
    <Tap label={props.hint ?? props.title} selected={props.selected} onPress={props.onPress} style={style}>
      {content}
    </Tap>
  );
}

/** One option: its name on the left, and its control on the right. */
export function OptionRow(props: {
  title: string;
  subtitle?: string;
  /** Read by a screen reader when the title alone is not clear. */
  name?: string;
  left?: ReactNode;
  children: ReactNode;
}) {
  const phone = useWindowDimensions().width < 600;
  return (
    <View
      role="group"
      aria-label={props.name ?? props.title}
      style={{
        minHeight: sizes.row,
        flexDirection: "row",
        flexWrap: "wrap",
        alignContent: "center",
        alignItems: "center",
        columnGap: spaces.near,
        rowGap: spaces.gap,
        paddingHorizontal: spaces.side,
        paddingVertical: spaces.gap,
      }}
    >
      {props.left}
      {/* The title takes the free space. A control takes it only on its own line. */}
      <View style={{ flexGrow: phone ? 1000 : 1, flexShrink: 1, flexBasis: 130 }}>
        <T weight="medium">{props.title}</T>
        {props.subtitle && (
          <T size={sizes.text.second} muted>
            {props.subtitle}
          </T>
        )}
      </View>
      <Below value={phone}>{props.children}</Below>
    </View>
  );
}

export function SwitchRow(props: {
  title: string;
  subtitle?: string;
  left?: ReactNode;
  on: boolean;
  /** The option does nothing now. The subtitle tells why. */
  disabled?: boolean;
  onChange: (on: boolean) => void;
}) {
  return (
    <OptionRow title={props.title} subtitle={props.subtitle} left={props.left}>
      <Switch label={props.title} on={props.on} disabled={props.disabled} onChange={props.onChange} />
    </OptionRow>
  );
}
