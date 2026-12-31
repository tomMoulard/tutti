import { useState } from "react";
import { View } from "react-native";
import { useLive } from "./api";
import { DownloadSheet } from "./DownloadSheet";
import { sizeText } from "./files";
import { type Run, TranslationMenu } from "./InPlace";
import { LineLink, T, useAnchor } from "./kit";
import { codeOf, languageName, languages, pairsBetween } from "./languages";
import type { Translated } from "./translate";
import { translationPacks } from "./translateHere";

/** Tells that a text is a translation, and brings the original back. It opens the options of the translations. */
export function TranslationLine(props: {
  translation: Translated;
  /** The team of the message. */
  teamId?: string;
  shown: boolean;
  onPress: () => void;
  /** Translates this message again. */
  onInto?: (language: string) => unknown;
  run: Run;
}) {
  const menu = useAnchor();
  const { from } = props.translation;
  const about = props.shown ? `Translated${from ? ` from ${from}` : ""}` : from ? `In ${from}` : "Original";
  return (
    <>
      <View ref={menu.ref}>
        <LineLink plain muted label={about} hint={`${about}. Options`} onPress={menu.open} />
      </View>
      {menu.anchor && <TranslationMenu {...props} anchor={menu.anchor} onClose={menu.close} />}
      <LineLink label={props.shown ? "Show original" : "Translate"} onPress={props.onPress} />
    </>
  );
}

/** Offers the download that this device needs before it can translate a text. */
export function TranslationOffer(props: { language: string; into: string }) {
  const [open, setOpen] = useState(false);
  const name = languageName(props.language);
  return (
    <>
      <T size={13} muted>
        In {name}
      </T>
      <LineLink label={`Get ${name} for this device`} onPress={() => setOpen(true)} />
      {open && <TranslationSheet {...props} onClose={() => setOpen(false)} />}
    </>
  );
}

/** Asks before the download of what translates messages on this device. */
export function TranslationSheet(props: {
  /** The code of the language of one message. */
  language?: string;
  into: string;
  onClose: () => void;
  onDone?: () => void;
}) {
  const mine = translationPacks.useKept() ?? [];
  const { data, error } = useLive("device files", [], (hub) => hub.listDeviceFiles({}));
  const [selected, setSelected] = useState(props.language ? [props.language] : []);

  const into = codeOf(props.into);
  const others = (data?.translation ?? []).filter((f) => !mine.some((k) => k.id === f.name));
  const packsFor = (codes: string[]) => {
    const pairs = codes.flatMap((code) => pairsBetween(code, into));
    return others.filter((f) => pairs.includes(f.languages.join("-")));
  };
  const rows = languages.flatMap(({ code, name, own }) => {
    const packs = code === into ? [] : packsFor([code]);
    const size = sizeText(packs.reduce((sum, f) => sum + f.bytes, 0n));
    return packs.length > 0 ? { id: code, label: name, also: own, detail: size } : [];
  });
  return (
    <DownloadSheet
      title={`Translate into ${props.into} here`}
      about="This device translates, and your messages stay on it. It needs one download for each language, and then it also works without a connection. Select the languages of your messages."
      packs={translationPacks}
      rows={data && rows}
      selected={selected}
      onSelect={setSelected}
      files={[...others.filter((f) => f.languages.length === 0), ...packsFor(selected)]}
      error={error}
      onClose={props.onClose}
      onDone={props.onDone}
    />
  );
}
