import { type ReactNode, useState } from "react";
import { ScrollView, type TextStyle, useWindowDimensions, View } from "react-native";
import { Check, type Icon, Search } from "../icons";
import { sizes, spaces, useTheme } from "../theme";
import { Field } from "./fields";
import { MenuRow } from "./menus";
import { Tap } from "./press";
import { T } from "./text";

export type PickRow = {
  id: string;
  label: string;
  detail: string;
  /** Read by a screen reader in place of the label. */
  hint?: string;
  /** More words that the search finds. */
  also?: string;
  /** A list that has all its height shows it only in a search, so that the page below stays near. */
  rare?: boolean;
  style?: () => TextStyle;
};

/** One row of a list in a sheet. Only a check shows that it is selected. */
export function PickItem(props: {
  label: string;
  detail?: string;
  hint?: string;
  /** For a label that shows its own font. It is larger. */
  labelStyle?: TextStyle;
  high?: boolean;
  selected: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  return (
    <Tap
      kind="list"
      label={props.hint ?? props.label}
      corner="control"
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={{
        minHeight: props.high ? pickHeight : 48,
        flexDirection: "row",
        alignItems: "center",
        gap: spaces.near,
        paddingVertical: spaces.tight,
        paddingHorizontal: spaces.gap,
      }}
    >
      <View style={{ flex: 1, minWidth: 0 }}>
        <T
          size={props.labelStyle ? 18 : undefined}
          weight="medium"
          lines={1}
          // A name in Arabic starts on the side of the others.
          style={{ textAlign: "left", ...props.labelStyle }}
        >
          {props.label}
        </T>
        {props.detail && (
          <T size={sizes.text.small} muted lines={1}>
            {props.detail}
          </T>
        )}
      </View>
      {props.selected && <Check color={t.ink} />}
    </Tap>
  );
}

const pickHeight = 56;

const GraySearch: Icon = (props) => <Search {...props} color={useTheme().muted} />;

/** The rows that a list draws first. More of them come near its end. */
const atOnce = 60;

/** The height of a long list that is alone in a sheet. */
const aloneHeight = { phone: 440, dialog: 480 };

/** A long list with a search. The user selects one row or more. */
export function PickList(props: {
  label: string;
  /** The label of the search field. */
  search: string;
  rows: PickRow[];
  selected: string[];
  /** Shown when the search finds no row. */
  none: string | ((search: string) => string);
  onPick: (id: string) => void;
  /** Between the search and the list, for example a filter. */
  filter?: ReactNode;
  /** On a page, the list is a card. On a phone, it has all its height, and the page scrolls. */
  card?: boolean;
  /** The sheet has only the list, so it is higher and has no lines around it. */
  alone?: boolean;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const whole = phone && props.card;
  const alone = aloneHeight[phone ? "phone" : "dialog"];
  const [search, setSearch] = useState("");
  const [most, setMost] = useState(atOnce);
  const text = search.trim().toLowerCase();
  const found = props.rows.filter((r) =>
    text ? `${r.label} ${r.also ?? ""}`.toLowerCase().includes(text) : !(whole && r.rare),
  );
  const list = (
    <>
      <Field
        label={props.search}
        hideLabel
        icon={props.card ? Search : GraySearch}
        low={!props.card && !props.alone}
        placeholder={props.search}
        value={search}
        onChangeText={setSearch}
      />
      {props.filter}
      <ScrollView
        role="group"
        aria-label={props.label}
        scrollEventThrottle={100}
        contentContainerStyle={props.card && { paddingVertical: 6 }}
        onScroll={({ nativeEvent: { contentOffset, contentSize, layoutMeasurement } }) => {
          const left = contentSize.height - contentOffset.y - layoutMeasurement.height;
          if (left < layoutMeasurement.height) setMost((n) => Math.min(n, found.length) + atOnce);
        }}
        style={{
          borderColor: t.line,
          ...(props.card
            ? {
                maxHeight: whole ? undefined : 514,
                borderWidth: 1,
                borderRadius: t.radius,
                paddingHorizontal: 6,
              }
            : props.alone
              ? { maxHeight: alone, minHeight: Math.min(alone, props.rows.length * pickHeight) }
              : {
                  // From one side of the sheet to the other. A search does not move the buttons below it.
                  height: 314,
                  // Nearer to the search and to the next part than the gap of the sheet.
                  marginTop: -4,
                  marginBottom: -2,
                  marginHorizontal: phone ? -16 : -20,
                  paddingHorizontal: phone ? 4 : 8,
                  borderTopWidth: 1,
                  borderBottomWidth: 1,
                }),
        }}
      >
        {found.slice(0, most).map((r) => {
          const row = {
            label: r.label,
            detail: r.detail,
            hint: r.hint,
            labelStyle: r.style?.(),
            selected: props.selected.includes(r.id),
            onPress: () => props.onPick(r.id),
          };
          if (props.alone) return <PickItem key={r.id} high {...row} />;
          return (
            <View key={r.id} style={!r.style && { marginTop: 2, marginBottom: props.card ? 2 : 0 }}>
              <MenuRow
                {...row}
                pale={!props.card}
                height={r.style || (!props.card && r.detail) ? 60 : undefined}
              />
            </View>
          );
        })}
        {found.length === 0 && (
          <View
            role="status"
            style={
              props.alone
                ? { paddingVertical: 18, paddingHorizontal: 8 }
                : { paddingVertical: 24, alignItems: "center" }
            }
          >
            <T muted>{typeof props.none === "string" ? props.none : props.none(search.trim())}</T>
          </View>
        )}
      </ScrollView>
    </>
  );
  return props.card ? <View style={{ gap: 12 }}>{list}</View> : list;
}
