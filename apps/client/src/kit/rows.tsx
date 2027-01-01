import { type ReactNode, useId, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { onlyTouch } from "../device";
import { Down, type Icon, Next, Up } from "../icons";
import { foldedTitle } from "../options";
import { sizes, spaces, useTheme } from "../theme";
import { Below } from "./below";
import { Card } from "./cards";
import { CheckBox, Switch } from "./fields";
import { useLineHeight } from "./lined";
import { Tap, Touch } from "./press";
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
  /** A button after the row. A press on it does not open the row. */
  beside?: ReactNode;
  selected?: boolean;
  /** The row deletes something. */
  deletes?: boolean;
  /** The subtitle tells a problem. */
  danger?: boolean;
  /** The title is as strong as the one of a card. */
  bold?: boolean;
  /** Shows an arrow, because the row opens something. */
  opens?: boolean;
  /** For a row that opens something below it. */
  expanded?: boolean;
  /** Shows the complete subtitle. The controls on the right go below it when they leave no space for a word. */
  whole?: boolean;
  height?: number;
  /** In a card that is inside another card: less high, with less space at its sides. */
  inner?: boolean;
  onPress?: () => void;
}) {
  const t = useTheme();
  const line = useLineHeight();
  const Mark = props.icon;
  const { whole, inner } = props;
  const space = inner || props.height ? 6 : spaces.gap;
  const name = (
    <>
      {props.left}
      {Mark && <Mark color={props.deletes ? t.danger : t.ink} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight={props.bold ? "semibold" : "medium"} danger={props.deletes} lines={props.opens ? 2 : 1}>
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
      {props.expanded !== undefined && (props.expanded ? <Up color={t.ink} /> : <Down color={t.ink} />)}
    </>
  );
  const style = {
    minHeight: props.height ?? (inner ? 52 : sizes.row),
    flexDirection: "row",
    flexWrap: whole ? "wrap" : "nowrap",
    alignItems: "center",
    columnGap: spaces.near,
    rowGap: spaces.gap,
    paddingHorizontal: inner ? spaces.near : spaces.side,
    paddingTop: space + line,
    paddingBottom: space,
  } as const;
  const row = props.onPress ? (
    <Tap
      kind="row"
      label={props.hint ?? props.title}
      selected={props.selected}
      aria-expanded={props.expanded}
      onPress={props.onPress}
      style={style}
    >
      {content}
    </Tap>
  ) : (
    <View role="group" aria-label={props.title} style={style}>
      {content}
    </View>
  );
  if (!props.beside) return row;
  return (
    <View style={{ flexDirection: "row", alignItems: "center", paddingRight: spaces.gap }}>
      <View style={{ flex: 1, minWidth: 0 }}>{row}</View>
      {props.beside}
    </View>
  );
}

/** What few people change. It stays closed until the user, or the search of the settings, opens it. */
export function Folded(props: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Card>
        <ListRow title={foldedTitle} expanded={open} onPress={() => setOpen(!open)} />
      </Card>
      {open && props.children}
    </>
  );
}

/** A page or a question above the chats, with a number of what is new there. The number makes it strong. */
export function PlaceRow(props: {
  label: string;
  icon: Icon;
  /** It is the open page. */
  on?: boolean;
  count?: number;
  /** In place of the number, in gray. */
  note?: string;
  /** Strong without a number, for what happens now. */
  bold?: boolean;
  /** For a row that opens something below it. */
  expanded?: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 820;
  const Mark = props.icon;
  const newsId = useId();
  const news = props.note ?? (props.count ? `${props.count} new` : undefined);
  return (
    <Tap
      kind="list"
      corner="inner"
      label={props.label}
      aria-current={props.on ? "page" : undefined}
      aria-expanded={props.expanded}
      opened={props.expanded}
      aria-describedby={news && newsId}
      onPress={props.onPress}
      style={{
        minHeight: phone || onlyTouch() ? sizes.touch : 36,
        flexDirection: "row",
        alignItems: "center",
        gap: spaces.near,
        paddingHorizontal: spaces.near,
      }}
    >
      <Mark color={t.ink} />
      <T weight={props.count || props.bold ? "semibold" : "regular"} lines={1} style={{ flex: 1 }}>
        {props.label}
      </T>
      {news && (
        <View id={newsId} aria-label={news}>
          <T size={sizes.text.small} weight={props.note ? "regular" : "semibold"} muted={Boolean(props.note)}>
            {props.note ?? props.count}
          </T>
        </View>
      )}
    </Tap>
  );
}

/** A row that the user checks. Its own control comes after it, in the same color. */
export function CheckRow(props: {
  title: string;
  subtitle?: string;
  /** Read by a screen reader in place of the title. */
  hint?: string;
  left?: ReactNode;
  on: boolean;
  /** The subtitle tells why. */
  disabled?: boolean;
  /** Higher, with a larger subtitle, where the row has no control of its own. */
  high?: boolean;
  /** Without this, the user cannot change the row. */
  onPress?: () => void;
  children?: ReactNode;
}) {
  const t = useTheme();
  const { on, disabled } = props;
  const [over, setOver] = useState(false);
  return (
    <View
      onPointerEnter={(e) => setOver(e.nativeEvent.pointerType === "mouse")}
      onPointerLeave={() => setOver(false)}
      style={{
        flexDirection: "row",
        alignItems: "center",
        paddingRight: spaces.near,
        backgroundColor: !disabled && (on || over) ? t.soft : "transparent",
      }}
    >
      <Touch
        role="checkbox"
        aria-label={props.hint ?? props.title}
        aria-checked={on}
        disabled={disabled || !props.onPress}
        onPress={props.onPress}
        style={() => ({
          flex: 1,
          minWidth: 0,
          minHeight: props.high ? 64 : sizes.row,
          flexDirection: "row",
          alignItems: "center",
          gap: spaces.near,
          paddingLeft: 14,
          paddingRight: spaces.gap,
          paddingVertical: spaces.gap,
          opacity: disabled ? 0.6 : 1,
        })}
      >
        <CheckBox on={on} />
        {props.left}
        <View style={{ flex: 1, minWidth: 0 }}>
          <T leading={1.29} weight="medium" lines={1}>
            {props.title}
          </T>
          {props.subtitle && (
            <T leading={1.29} size={props.high ? sizes.text.second : sizes.text.small} muted>
              {props.subtitle}
            </T>
          )}
        </View>
      </Touch>
      {props.children}
    </View>
  );
}

type Choices<V> = {
  /** Read by a screen reader. */
  label: string;
  value?: V;
  options: { title: string; text: string; value: V }[];
  onChange: (value: V) => void;
};

/** Two or more answers to one question, each with what it does. */
export function ChoiceCards<V>(props: Choices<V>) {
  return (
    <View role="radiogroup" aria-label={props.label} style={{ gap: spaces.gap }}>
      {props.options.map((o) => {
        const on = o.value === props.value;
        return (
          <Tap
            key={o.title}
            role="radio"
            kind="card"
            corner="card"
            edge="thin"
            label={`${o.title}. ${o.text}`}
            selected={on}
            onPress={() => props.onChange(o.value)}
            style={{
              flexDirection: "row",
              gap: spaces.near,
              minHeight: 64,
              paddingVertical: 12,
              paddingHorizontal: 14,
            }}
          >
            <DotRadio on={on} />
            <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
              <T bold leading={1.3} size={sizes.text.small}>
                {o.title}
              </T>
              <T leading={1.3} size={sizes.text.second} muted>
                {o.text}
              </T>
            </View>
          </Tap>
        );
      })}
    </View>
  );
}

/** The same answers as the rows of one card, for a sheet that asks more than this. */
export function ChoiceRows<V>(props: Choices<V>) {
  return (
    <View role="radiogroup" aria-label={props.label}>
      <Card>
        {props.options.map((o) => {
          const on = o.value === props.value;
          return (
            <Tap
              key={o.title}
              role="radio"
              label={`${o.title}. ${o.text}`}
              aria-checked={on}
              onPress={() => props.onChange(o.value)}
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: spaces.near,
                minHeight: sizes.row - 1, // The line of the card is a part of the row.
                paddingVertical: spaces.gap,
                paddingHorizontal: spaces.side,
              }}
            >
              <Radio on={on} />
              <View style={{ flex: 1, minWidth: 0 }}>
                <T weight="medium">{o.title}</T>
                <T size={sizes.text.second} muted>
                  {o.text}
                </T>
              </View>
            </Tap>
          );
        })}
      </Card>
    </View>
  );
}

/** A thin ring with a dot, beside the first line of a card. */
function DotRadio(props: { on: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 20,
        height: 20,
        marginTop: 1,
        borderRadius: 10,
        borderWidth: 1.5,
        borderColor: props.on ? t.ink : t.edge,
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      {props.on && <View style={{ width: 10, height: 10, borderRadius: 5, backgroundColor: t.ink }} />}
    </View>
  );
}

function Radio(props: { on: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 22,
        height: 22,
        borderRadius: 11,
        borderWidth: props.on ? 7 : 1.5,
        borderColor: props.on ? t.ink : t.strong,
        backgroundColor: t.surface,
      }}
    />
  );
}

/** One option: its name on the left, and its control on the right. */
export function OptionRow(props: {
  title: string;
  subtitle?: string;
  /** Read by a screen reader when the title alone is not clear. */
  name?: string;
  left?: ReactNode;
  /** Puts a wide control below the title. */
  below?: boolean;
  /** Outside a card: its title and its control end where the other parts end. */
  bare?: boolean;
  children: ReactNode;
}) {
  const phone = useWindowDimensions().width < 600;
  const line = useLineHeight();
  const space = props.bare ? 0 : props.below ? 14 : spaces.gap;
  return (
    <View
      role="group"
      aria-label={props.name ?? props.title}
      style={{
        minHeight: props.bare ? sizes.touch : sizes.row,
        flexDirection: "row",
        flexWrap: "wrap",
        alignContent: "center",
        alignItems: "center",
        columnGap: spaces.near,
        rowGap: props.below ? 10 : spaces.gap,
        paddingHorizontal: props.bare ? 0 : spaces.side,
        paddingTop: space + line,
        paddingBottom: space,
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
      {props.below ? (
        <View style={{ width: "100%", gap: 10 }}>{props.children}</View>
      ) : (
        <Below value={phone}>{props.children}</Below>
      )}
    </View>
  );
}

/** One thing to know: its name on the left, and its value beside it. */
export function FactRow(props: { name: string; value: string }) {
  return (
    <View
      style={{
        minHeight: 56,
        flexDirection: "row",
        alignItems: "center",
        gap: spaces.near,
        paddingHorizontal: spaces.side,
        paddingVertical: spaces.gap,
      }}
    >
      <T muted style={{ width: 118 }}>
        {props.name}
      </T>
      <T weight="medium" style={{ flex: 1 }}>
        {props.value}
      </T>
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
  /** Outside a card. */
  bare?: boolean;
  onChange: (on: boolean) => void;
}) {
  return (
    <OptionRow title={props.title} subtitle={props.subtitle} left={props.left} bare={props.bare}>
      <View
        style={{ minHeight: props.bare ? 0 : sizes.touch, justifyContent: "center", paddingHorizontal: 2 }}
      >
        <Switch label={props.title} on={props.on} disabled={props.disabled} onChange={props.onChange} />
      </View>
    </OptionRow>
  );
}
