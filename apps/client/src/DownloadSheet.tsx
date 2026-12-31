import { useEffect, useRef, useState } from "react";
import { View } from "react-native";
import { useAction } from "./api";
import { sizeText } from "./files";
import type { DeviceFile } from "./gen/tutti/v1/tutti_pb";
import { Button, ErrorText, PickList, type PickRow, Sheet, SheetButtons, T } from "./kit";
import type { Packs } from "./onDevice";

/** Asks before the download of a program and the packs for some languages, and tells its size. */
export function DownloadSheet(props: {
  title: string;
  about: string;
  packs: Packs;
  /** A row for each language. Undefined while the hub did not tell them yet. */
  rows?: PickRow[];
  selected: string[];
  onSelect: (selected: string[]) => void;
  /** The files that this device needs for the selected rows. */
  files: DeviceFile[];
  error?: string;
  onClose: () => void;
  onDone?: () => void;
}) {
  const { rows, selected, files } = props;
  const [part, setPart] = useState<number>();
  const { run, error, busy } = useAction();
  const stop = useRef(new AbortController());
  useEffect(() => () => stop.current.abort(), []);
  const size = sizeText(files.reduce((sum, f) => sum + f.bytes, 0n));
  const toggle = (id: string) =>
    props.onSelect(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]);
  const get = async () => {
    setPart(0);
    await props.packs.get(files, stop.current.signal, setPart);
    props.onDone?.();
    props.onClose();
  };
  return (
    <Sheet title={props.title} onClose={props.onClose}>
      <T size={14}>{props.about}</T>
      <PickList
        label="Languages"
        search="Search a language"
        none={rows ? "No language has this name." : "Loading"}
        rows={rows ?? []}
        selected={selected}
        onPick={toggle}
      />
      {busy && (
        <View role="status">
          <T size={14} muted>
            {part ? `Downloading, ${Math.floor(part * 100)}%` : "The computer of Tutti gets the files"}
          </T>
        </View>
      )}
      <ErrorText text={error || props.error} />
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label={selected.length > 0 ? `Download ${size}` : "Download"}
          disabled={busy || selected.length === 0}
          onPress={() => void run(get)}
        />
      </SheetButtons>
    </Sheet>
  );
}
