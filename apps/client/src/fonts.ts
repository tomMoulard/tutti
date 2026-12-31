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
import { Font } from "./gen/tutti/v1/tutti_pb";

export type Weight = "regular" | "medium" | "semibold";
type Family = { name: string; files: Record<Weight, FontSource> };

// The files are a part of the app, so no other server learns that you use it.
const geist: Family = {
  name: "Geist",
  files: { regular: Geist_400Regular, medium: Geist_500Medium, semibold: Geist_600SemiBold },
};
const families: Partial<Record<Font, Family>> = {
  [Font.SERIF]: {
    name: "Lora",
    files: { regular: Lora_400Regular, medium: Lora_500Medium, semibold: Lora_600SemiBold },
  },
  [Font.ROUND]: {
    name: "Nunito",
    files: { regular: Nunito_400Regular, medium: Nunito_500Medium, semibold: Nunito_600SemiBold },
  },
  [Font.MONO]: {
    name: "JetBrainsMono",
    files: {
      regular: JetBrainsMono_400Regular,
      medium: JetBrainsMono_500Medium,
      semibold: JetBrainsMono_600SemiBold,
    },
  },
  [Font.READABLE]: {
    name: "AtkinsonHyperlegible",
    files: {
      regular: AtkinsonHyperlegibleNext_400Regular,
      medium: AtkinsonHyperlegibleNext_500Medium,
      semibold: AtkinsonHyperlegibleNext_600SemiBold,
    },
  },
};

export const fontOptions = [
  { label: "Geist", value: Font.GEIST },
  { label: "Font of the device", value: Font.SYSTEM },
  { label: "Serif", value: Font.SERIF },
  { label: "Round", value: Font.ROUND },
  { label: "Monospace", value: Font.MONO },
  { label: "Easy to read", value: Font.READABLE },
];

const systemWeights = { regular: "400", medium: "500", semibold: "600" } as const;

/** Each of our fonts has one file for each weight, so a weight is a family. */
export function fontStyle(font: Font, weight: Weight = "regular"): TextStyle {
  if (font === Font.SYSTEM) return { fontFamily: "system-ui", fontWeight: systemWeights[weight] };
  return { fontFamily: `${(families[font] ?? geist).name}_${weight}` };
}

/** Loads a font, and tells when the app can show it. */
export function useFont(font: Font): boolean {
  const { name, files } = families[font] ?? geist;
  const [ready, setReady] = useState<string>();
  useEffect(() => {
    let current = true;
    const done = () => current && setReady(name);
    // Without the file, the font of the device is good enough.
    loadAsync(Object.fromEntries(Object.entries(files).map(([w, file]) => [`${name}_${w}`, file]))).then(
      done,
      done,
    );
    return () => {
      current = false;
    };
  }, [name, files]);
  return font === Font.SYSTEM || ready === name || isLoaded(`${name}_regular`);
}

/** The font of a code, a command, and a file. */
export const mono = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";
