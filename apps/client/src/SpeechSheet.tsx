import { useEffect, useRef, useState } from "react";
import { ScrollView, View } from "react-native";
import { useAction, useLive } from "./api";
import { sizeText } from "./files";
import type { SpeechFile } from "./gen/tutti/v1/tutti_pb";
import { Search } from "./icons";
import { usePrefs } from "./prefs";
import { getSpeech, languageName, languageNames, useKeptSpeech } from "./speech";
import { useTheme } from "./theme";
import { Button, ErrorText, Field, MenuRow, Row, Sheet, T } from "./ui";

/** The first pack for each language. */
const packsFor = (files: SpeechFile[], names: string[]) =>
  names.flatMap(
    (name) => files.find((f) => f.languages.some((code) => languageName(code) === name))?.name ?? [],
  );

/** Asks before the download of what writes a voice message as text on this device. */
export function SpeechSheet(props: {
  /** The language of one recording. Without it, the languages that the user reads. */
  language?: string;
  onClose: () => void;
  onDone?: () => void;
}) {
  const t = useTheme();
  const read = usePrefs().languages;
  const mine = useKeptSpeech() ?? [];
  const { data, error: noList } = useLive("speech files", [], (hub) => hub.listSpeechFiles({}));
  const [search, setSearch] = useState("");
  const [picked, setPicked] = useState<string[]>();
  const [part, setPart] = useState<number>();
  const { run, error, busy } = useAction();
  const stop = useRef(new AbortController());
  useEffect(() => () => stop.current.abort(), []);

  const others = (data?.files ?? []).filter((f) => !mine.some((k) => k.id === f.name));
  const packs = others.filter((f) => f.languages.length > 0);
  const start = props.language ? [props.language] : read;
  const chosen = picked ?? packsFor(packs, start);
  const wanted = others.filter((f) => f.languages.length === 0 || chosen.includes(f.name));
  const size = sizeText(wanted.reduce((sum, f) => sum + f.bytes, 0n));
  const text = search.trim().toLowerCase();
  const found = packs.filter((f) => languageNames(f.languages).toLowerCase().includes(text));
  const toggle = (name: string) =>
    setPicked(chosen.includes(name) ? chosen.filter((n) => n !== name) : [...chosen, name]);
  const get = async () => {
    setPart(0);
    await getSpeech(wanted, stop.current.signal, setPart);
    props.onDone?.();
    props.onClose();
  };
  return (
    <Sheet title="Voice messages become text here" onClose={props.onClose}>
      <T size={14}>
        This device writes the text, and the text stays on it. It needs one download, and then it also works
        without a connection. Select the languages of your voice messages.
      </T>
      <Field
        label="Search a language"
        hideLabel
        icon={Search}
        placeholder="Search a language"
        value={search}
        onChangeText={setSearch}
      />
      <ScrollView
        role="group"
        aria-label="Languages"
        style={{
          height: 260,
          marginHorizontal: -12,
          borderTopWidth: 1,
          borderBottomWidth: 1,
          borderColor: t.line,
        }}
      >
        {found.map((f) => (
          <View key={f.name} style={{ marginVertical: 2 }}>
            <MenuRow
              tall
              label={languageNames(f.languages)}
              detail={sizeText(f.bytes)}
              selected={chosen.includes(f.name)}
              onPress={() => toggle(f.name)}
            />
          </View>
        ))}
        {found.length === 0 && (
          <View role="status" style={{ paddingVertical: 24, alignItems: "center" }}>
            <T muted>{data ? "No language has this name." : "Loading"}</T>
          </View>
        )}
      </ScrollView>
      {busy && (
        <View role="status">
          <T size={14} muted>
            {part ? `Downloading, ${Math.floor(part * 100)}%` : "The computer of Tutti gets the files"}
          </T>
        </View>
      )}
      <ErrorText text={error || noList} />
      <Row end>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label={`Download ${size}`}
          disabled={busy || chosen.length === 0}
          onPress={() => void run(get)}
        />
      </Row>
    </Sheet>
  );
}
