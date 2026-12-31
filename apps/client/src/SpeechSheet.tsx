import { useState } from "react";
import { useLive } from "./api";
import { DownloadSheet } from "./DownloadSheet";
import { sizeText } from "./files";
import type { DeviceFile } from "./gen/tutti/v1/tutti_pb";
import { languageName, languageNames } from "./languages";
import { usePrefs } from "./prefs";
import { speechPacks } from "./speech";

/** The first pack for each language. */
const packsFor = (files: DeviceFile[], names: string[]) =>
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
  const mine = speechPacks.useKept() ?? [];
  const { data, error } = useLive("device files", [], (hub) => hub.listDeviceFiles({}));
  const [picked, setPicked] = useState<string[]>();

  const others = (data?.speech ?? []).filter((f) => !mine.some((k) => k.id === f.name));
  const packs = others.filter((f) => f.languages.length > 0);
  const here = mine.flatMap((k) => k.languages).map(languageName);
  const start = props.language ? [props.language] : read.filter((name) => !here.includes(name));
  const chosen = picked ?? packsFor(packs, start);
  return (
    <DownloadSheet
      title="Voice messages become text here"
      about="This device writes the text, and the text stays on it. It needs one download, and then it also works without a connection. Select the languages of your voice messages."
      packs={speechPacks}
      rows={
        data &&
        packs.map((f) => ({ id: f.name, label: languageNames(f.languages), detail: sizeText(f.bytes) }))
      }
      selected={chosen}
      onSelect={setPicked}
      files={others.filter((f) => f.languages.length === 0 || chosen.includes(f.name))}
      error={error}
      onClose={props.onClose}
      onDone={props.onDone}
    />
  );
}
