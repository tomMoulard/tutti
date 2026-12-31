import { useState } from "react";
import { ScrollView, View } from "react-native";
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
};

/** A long list in a sheet, with a search. The user selects one row or more. */
export function PickList(props: {
  label: string;
  /** The label of the search field. */
  search: string;
  rows: PickRow[];
  selected: string[];
  /** Shown when the search finds no row. */
  none: string;
  onPick: (id: string) => void;
}) {
  const t = useTheme();
  const [search, setSearch] = useState("");
  const text = search.trim().toLowerCase();
  const found = props.rows.filter((r) => `${r.label} ${r.also ?? ""}`.toLowerCase().includes(text));
  return (
    <>
      <Field
        label={props.search}
        hideLabel
        icon={Search}
        placeholder={props.search}
        value={search}
        onChangeText={setSearch}
      />
      <ScrollView
        role="group"
        aria-label={props.label}
        style={{
          maxHeight: 312,
          marginHorizontal: -12,
          borderTopWidth: 1,
          borderBottomWidth: 1,
          borderColor: t.line,
        }}
      >
        {found.map((r) => (
          <View key={r.id} style={{ marginVertical: 2 }}>
            <MenuRow
              tall
              label={r.label}
              detail={r.detail}
              selected={props.selected.includes(r.id)}
              onPress={() => props.onPick(r.id)}
            />
          </View>
        ))}
        {found.length === 0 && (
          <View role="status" style={{ paddingVertical: 24, alignItems: "center" }}>
            <T muted>{props.none}</T>
          </View>
        )}
      </ScrollView>
    </>
  );
}
