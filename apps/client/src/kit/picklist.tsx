import { type ReactNode, useState } from "react";
import { ScrollView, type TextStyle, useWindowDimensions, View } from "react-native";
import { Search } from "../icons";
import { useTheme } from "../theme";
import { Field } from "./fields";
import { MenuRow } from "./menus";
import { T } from "./text";

export type PickRow = {
  id: string;
  label: string;
  detail: string;
  /** More words that the search finds. */
  also?: string;
  style?: () => TextStyle;
};

/** The rows that a list draws first. More of them come near its end. */
const atOnce = 60;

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
  /** On a page, the list is a card. */
  card?: boolean;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const [search, setSearch] = useState("");
  const [most, setMost] = useState(atOnce);
  const text = search.trim().toLowerCase();
  const found = props.rows.filter((r) => `${r.label} ${r.also ?? ""}`.toLowerCase().includes(text));
  return (
    <>
      <Field
        label={props.search}
        hideLabel
        low={!props.card}
        icon={Search}
        placeholder={props.search}
        value={search}
        onChangeText={setSearch}
      />
      {props.filter}
      <ScrollView
        role="group"
        aria-label={props.label}
        scrollEventThrottle={100}
        onScroll={({ nativeEvent: { contentOffset, contentSize, layoutMeasurement } }) => {
          const left = contentSize.height - contentOffset.y - layoutMeasurement.height;
          if (left < layoutMeasurement.height) setMost((n) => Math.min(n, found.length) + atOnce);
        }}
        style={{
          borderColor: t.line,
          ...(props.card
            ? { maxHeight: 514, borderWidth: 1, borderRadius: t.radius, paddingHorizontal: 6 }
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
        {found.slice(0, most).map((r) => (
          <View key={r.id} style={{ marginTop: 2, marginBottom: props.card ? 2 : 0 }}>
            <MenuRow
              label={r.label}
              detail={r.detail}
              labelStyle={r.style?.()}
              selected={props.selected.includes(r.id)}
              height={!props.card && r.detail ? 60 : undefined}
              onPress={() => props.onPick(r.id)}
            />
          </View>
        ))}
        {found.length === 0 && (
          <View role="status" style={{ paddingVertical: 24, alignItems: "center" }}>
            <T muted>{typeof props.none === "string" ? props.none : props.none(search.trim())}</T>
          </View>
        )}
      </ScrollView>
    </>
  );
}
