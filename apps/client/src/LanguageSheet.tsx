import { useState } from "react";
import { ScrollView } from "react-native";
import { Search } from "./icons";
import { Button, Field, Picker, PickItem, Sheet, T } from "./kit";
import { languages, ownName } from "./languages";

type Choice = { label: string; detail?: string; value: string };

type List = {
  /** The name of the sheet. */
  title: string;
  /** The choices that are not a language. */
  first?: Choice[];
  selected: string[];
  onPick: (value: string) => void;
};

/** A button with the present choice. It opens the list of the languages. */
export function LanguageSelect(
  props: List & {
    /** The name of the button. */
    label: string;
    /** The present choice. */
    text: string;
  },
) {
  const { label, text, ...list } = props;
  const [open, setOpen] = useState(false);
  return (
    <>
      <Picker label={`${label}: ${text}`} opens="dialog" text={text} onPress={() => setOpen(true)} />
      {open && <LanguageSheet {...list} onClose={() => setOpen(false)} />}
    </>
  );
}

/** The list of the languages, with a search. */
export function LanguageSheet(props: List & { onClose: () => void }) {
  const { first = [], selected, onPick, onClose } = props;
  const [search, setSearch] = useState("");
  const text = search.trim().toLowerCase();
  const names = [...new Set([...languages.map((l) => l.name), ...selected])].filter(
    (name) => !first.some((x) => x.value === name),
  );
  const found = [...first, ...names.map((name): Choice => ({ label: ownName(name), value: name }))].filter(
    (x) => `${x.label} ${x.value}`.toLowerCase().includes(text),
  );
  return (
    <Sheet
      title={props.title}
      openFooter
      onClose={onClose}
      footer={<Button wide kind="solid" label="Done" onPress={onClose} />}
    >
      <Field
        label="Search a language"
        hideLabel
        low
        icon={Search}
        placeholder="Search a language"
        value={search}
        onChangeText={setSearch}
      />
      {/* Eight rows. The sheet keeps its height during a search. */}
      <ScrollView role="group" aria-label="Languages" style={{ height: 384 }}>
        {found.map((x) => (
          <PickItem
            key={x.value}
            label={x.label}
            detail={x.detail}
            selected={selected.includes(x.value)}
            onPress={() => onPick(x.value)}
          />
        ))}
        {found.length === 0 && (
          <T muted style={{ paddingVertical: 18, paddingHorizontal: 8 }}>
            No language has this name.
          </T>
        )}
      </ScrollView>
    </Sheet>
  );
}
