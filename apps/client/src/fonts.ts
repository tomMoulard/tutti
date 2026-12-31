import { AtkinsonHyperlegibleNext_400Regular } from "@expo-google-fonts/atkinson-hyperlegible-next/400Regular";
import { AtkinsonHyperlegibleNext_500Medium } from "@expo-google-fonts/atkinson-hyperlegible-next/500Medium";
import { AtkinsonHyperlegibleNext_600SemiBold } from "@expo-google-fonts/atkinson-hyperlegible-next/600SemiBold";
import { Geist_400Regular } from "@expo-google-fonts/geist/400Regular";
import { Geist_500Medium } from "@expo-google-fonts/geist/500Medium";
import { Geist_600SemiBold } from "@expo-google-fonts/geist/600SemiBold";
import { JetBrainsMono_400Regular } from "@expo-google-fonts/jetbrains-mono/400Regular";
import { JetBrainsMono_500Medium } from "@expo-google-fonts/jetbrains-mono/500Medium";
import { JetBrainsMono_600SemiBold } from "@expo-google-fonts/jetbrains-mono/600SemiBold";
import { Lora_400Regular } from "@expo-google-fonts/lora/400Regular";
import { Lora_500Medium } from "@expo-google-fonts/lora/500Medium";
import { Lora_600SemiBold } from "@expo-google-fonts/lora/600SemiBold";
import { Nunito_400Regular } from "@expo-google-fonts/nunito/400Regular";
import { Nunito_500Medium } from "@expo-google-fonts/nunito/500Medium";
import { Nunito_600SemiBold } from "@expo-google-fonts/nunito/600SemiBold";
import { type FontSource, isLoaded, loadAsync } from "expo-font";
import { useEffect, useState } from "react";
import type { TextStyle } from "react-native";
import { download } from "./api";
import { codeFont, textFont } from "./theme";

export type Weight = "regular" | "medium" | "semibold";

export const deviceFont = "Font of the device";

// These fonts are a part of the app. Each weight has a file.
const included: Record<string, Record<Weight, FontSource>> = {
  [textFont]: { regular: Geist_400Regular, medium: Geist_500Medium, semibold: Geist_600SemiBold },
  Lora: { regular: Lora_400Regular, medium: Lora_500Medium, semibold: Lora_600SemiBold },
  Nunito: { regular: Nunito_400Regular, medium: Nunito_500Medium, semibold: Nunito_600SemiBold },
  [codeFont]: {
    regular: JetBrainsMono_400Regular,
    medium: JetBrainsMono_500Medium,
    semibold: JetBrainsMono_600SemiBold,
  },
  "Atkinson Hyperlegible Next": {
    regular: AtkinsonHyperlegibleNext_400Regular,
    medium: AtkinsonHyperlegibleNext_500Medium,
    semibold: AtkinsonHyperlegibleNext_600SemiBold,
  },
};
export const includedFonts = Object.keys(included);
export const isIncluded = (name: string) => name === deviceFont || name in included;

const weights = { regular: "400", medium: "500", semibold: "600" } as const;
/** The name of a font for the browser. Each font of the app has one for each weight. */
const familyOf = (name: string, weight: Weight) => `${name.replaceAll(" ", "")}_${weight}`;
const sampleOf = (name: string) => `Sample of ${name}`;
/** A text has the first font until its own one is here. */
const orFirst = (family: string) => `"${family}", ${textFont}_regular, system-ui`;

/** The look of a text. The font arrives when the first text needs it. */
export function fontStyle(name: string, weight: Weight = "regular"): TextStyle {
  if (name === deviceFont) return { fontFamily: "system-ui", fontWeight: weights[weight] };
  void loadFont(name);
  if (name in included) return { fontFamily: orFirst(familyOf(name, weight)) };
  return { fontFamily: orFirst(name), fontWeight: weights[weight] };
}

/** The look of the name of a font, without the complete font. */
export function sampleStyle(name: string): TextStyle {
  if (isIncluded(name)) return fontStyle(name);
  void once(sampleOf(name), () => add(sampleOf(name), "sample", name));
  return { fontFamily: orFirst(sampleOf(name)) };
}

const loads = new Map<string, Promise<void>>();
const nextTry = 60_000;

/** Loads a thing one time. After an error, a later text tries again. */
function once(key: string, load: () => Promise<void>): Promise<void> {
  const known = loads.get(key);
  if (known) return known;
  // Without the file, the first font is good enough.
  const now = load().catch(() => void setTimeout(() => loads.delete(key), nextTry));
  loads.set(key, now);
  return now;
}

const loadFont = (name: string) =>
  once(name, async () => {
    const files = included[name];
    if (files)
      return loadAsync(
        Object.fromEntries(Object.entries(files).map(([w, file]) => [familyOf(name, w as Weight), file])),
      );
    await Promise.all([add(name, "regular", name), add(name, "bold", name)]);
  });

/** Gives the browser a file of the hub. A font without a bold file has an empty one. */
async function add(family: string, cut: "regular" | "bold" | "sample", name: string) {
  const path = `/fonts/${cut}/${encodeURIComponent(name)}`;
  // Without a connection, the copy of the device is good enough.
  const answer = await download(path).catch(() => download(path, { cache: "force-cache" }));
  const file = await answer.arrayBuffer();
  if (file.byteLength === 0) return;
  const face = new FontFace(family, file, { weight: weights[cut === "bold" ? "semibold" : "regular"] });
  document.fonts.add(await face.load());
}

/** Shows a new file of the user. The page can have an older one with the same name. */
export function addOwnFont(name: string): Promise<void> {
  const families = [name, sampleOf(name)];
  for (const family of families) loads.delete(family);
  for (const face of [...document.fonts])
    if (families.includes(face.family.replaceAll('"', ""))) document.fonts.delete(face);
  return loadFont(name);
}

/** Tells when the first screen can show its texts. A font of the hub can arrive later. */
export function useFont(name: string): boolean {
  const first = name in included ? name : textFont;
  const [ready, setReady] = useState(() => name === deviceFont || isLoaded(familyOf(first, "regular")));
  useEffect(() => {
    let current = true;
    void loadFont(first).then(() => current && setReady(true));
    return () => {
      current = false;
    };
  }, [first]);
  return ready;
}
