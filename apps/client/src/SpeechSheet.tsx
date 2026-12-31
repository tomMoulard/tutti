import { useEffect, useRef, useState } from "react";
import { View } from "react-native";
import { useAction, useLive } from "./api";
import { sizeText } from "./files";
import type { SpeechFile } from "./gen/tutti/v1/tutti_pb";
import { usePrefs } from "./prefs";
import { getSpeech, languageName, languageNames, useKeptSpeech } from "./speech";
import { Button, ErrorText, PickList, Row, Sheet, T } from "./ui";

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
  const read = usePrefs().languages;
  const mine = useKeptSpeech() ?? [];
  const { data, error: noList } = useLive("speech files", [], (hub) => hub.listSpeechFiles({}));
  const [picked, setPicked] = useState<string[]>();
  const [part, setPart] = useState<number>();
  const { run, error, busy } = useAction();
  const stop = useRef(new AbortController());
  useEffect(() => () => stop.current.abort(), []);

  const others = (data?.files ?? []).filter((f) => !mine.some((k) => k.id === f.name));
  const packs = others.filter((f) => f.languages.length > 0);
  const here = mine.flatMap((k) => k.languages).map(languageName);
  const start = props.language ? [props.language] : read.filter((name) => !here.includes(name));
  const chosen = picked ?? packsFor(packs, start);
  const wanted = others.filter((f) => f.languages.length === 0 || chosen.includes(f.name));
  const size = sizeText(wanted.reduce((sum, f) => sum + f.bytes, 0n));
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
      <PickList
        label="Languages"
        search="Search a language"
        none={data ? "No language has this name." : "Loading"}
        rows={packs.map((f) => ({
          id: f.name,
          label: languageNames(f.languages),
          detail: sizeText(f.bytes),
        }))}
        selected={chosen}
        onPick={toggle}
      />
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
          label={chosen.length > 0 ? `Download ${size}` : "Download"}
          disabled={busy || chosen.length === 0}
          onPress={() => void run(get)}
        />
      </Row>
    </Sheet>
  );
}
