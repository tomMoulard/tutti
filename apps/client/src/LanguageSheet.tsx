import { useState } from "react";
import { View } from "react-native";
import { Search } from "./icons";
import { languages, ownName } from "./languages";
import { Button, Field, MenuRow, SelectButton, Sheet, T } from "./ui";

type Choice = { label: string; detail?: string; value: string };

/** A button with the present choice. It opens the list of the languages, which has a search. */
export function LanguageSelect(props: {
  /** The name of the button. */
  label: string;
  /** The name of the sheet. */
  title: string;
  /** The present choice. */
  text: string;
  /** The choices that are not a language. */
  first?: Choice[];
  selected: string[];
  onPick: (value: string) => void;
}) {
  const { first = [], selected, onPick } = props;
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const close = () => {
    setOpen(false);
    setSearch("");
  };
  const text = search.trim().toLowerCase();
  const names = [...new Set([...languages.map((l) => l.name), ...selected])].filter(
    (name) => !first.some((x) => x.value === name),
  );
  const found = [...first, ...names.map((name): Choice => ({ label: ownName(name), value: name }))].filter(
    (x) => `${x.label} ${x.value}`.toLowerCase().includes(text),
  );
  return (
    <>
      <SelectButton
        label={`${props.label}: ${props.text}`}
        opens="dialog"
        text={props.text}
        onPress={() => setOpen(true)}
      />
      {open && (
        <Sheet
          title={props.title}
          onClose={close}
          footer={<Button wide kind="solid" label="Done" onPress={close} />}
        >
          <Field
            label="Search a language"
            hideLabel
            icon={Search}
            placeholder="Search a language"
            value={search}
            onChangeText={setSearch}
          />
          {/* The sheet keeps its height during a search. */}
          <View role="group" aria-label="Languages" style={{ minHeight: 320 }}>
            {found.map((x) => (
              <MenuRow
                key={x.value}
                label={x.label}
                detail={x.detail}
                selected={selected.includes(x.value)}
                onPress={() => onPick(x.value)}
              />
            ))}
            {found.length === 0 && (
              <T size={14} muted style={{ padding: 10 }}>
                No language has this name.
              </T>
            )}
          </View>
        </Sheet>
      )}
    </>
  );
}
