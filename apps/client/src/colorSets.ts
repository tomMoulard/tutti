import { ColorSet } from "./gen/tutti/v1/tutti_pb";

/** Tutti, then the sets in the order of the columns of the two tables. */
export const colorSets = [
  { name: "Tutti", value: ColorSet.UNSPECIFIED },
  { name: "Sepia", value: ColorSet.SEPIA },
  { name: "Ocean", value: ColorSet.OCEAN },
  { name: "Forest", value: ColorSet.FOREST },
  { name: "Rose", value: ColorSet.ROSE },
  { name: "Midnight", value: ColorSet.MIDNIGHT },
  { name: "Plum", value: ColorSet.PLUM },
  { name: "Monokai", value: ColorSet.MONOKAI },
];

const light = {
  surface: ["#FAF5EA", "#F6FAFD", "#F7FAF5", "#FEF8FA", "#F8F9FD", "#FAF8FC", "#FAFAF5"],
  panel: ["#F4EFE4", "#EFF4F8", "#F1F4EF", "#F9F2F4", "#F2F3F9", "#F5F2F7", "#F4F4EF"],
  ink: ["#3B2E20", "#1C364B", "#253826", "#522438", "#2B3969", "#49315E", "#272822"],
  muted: ["#695E50", "#506576", "#576758", "#7B5767", "#5C678D", "#736184", "#5A5A55"],
  line: ["#E1DBD0", "#DAE1E6", "#DCE1DA", "#E8DCE1", "#DDE0EA", "#E3DEE7", "#DFDFDA"],
  edge: ["#C5BDB1", "#B9C3CB", "#BCC4BB", "#CEBDC4", "#BFC3D4", "#C8C0D0", "#BFBFBA"],
  tile: ["#E3DDD2", "#DCE2E8", "#DEE3DC", "#E9DFE3", "#DFE2EB", "#E5E0E9", "#E1E1DC"],
  selected: ["#EBE5DA", "#E5EAEF", "#E6EAE4", "#F0E7EA", "#E8EAF1", "#ECE8EF", "#E9E9E4"],
  soft: ["#EBE5DA", "#E5EAEF", "#E6EAE4", "#F0E7EA", "#E8EAF1", "#ECE8EF", "#E9E9E4"],
  main: ["#664B30", "#295B86", "#3A613D", "#94395F", "#4662C2", "#8252AD", "#5A7915"],
  onMain: ["#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF"],
  signal: ["#E7B64A", "#F7CB64", "#F9D967", "#F8D377", "#F9D967", "#F7D16F", "#E6DB74"],
};

const dark: typeof light = {
  surface: ["#1E1A17", "#131D26", "#161E19", "#26171F", "#101625", "#1C1423", "#272822"],
  panel: ["#171412", "#0F171E", "#111714", "#1E1218", "#0C111D", "#16101B", "#1E1F1B"],
  ink: ["#F2F2F0", "#F2F2F0", "#F2F2F0", "#F2F2F0", "#F2F2F0", "#F2F2F0", "#F8F8F2"],
  muted: ["#AEADAB", "#ABAEAF", "#ACAEAB", "#B1ACAD", "#AAACAF", "#AEABAE", "#B5B5AF"],
  line: ["#403D3A", "#373F46", "#39403B", "#473A40", "#343945", "#3E3844", "#484943"],
  edge: ["#73706E", "#6C7277", "#6E736F", "#786F73", "#6A6E76", "#726D75", "#7B7B75"],
  tile: ["#44413E", "#3B434A", "#3E4440", "#4B3E45", "#393E4A", "#433C48", "#4D4D47"],
  selected: ["#373431", "#2E373E", "#303733", "#3E3138", "#2B303D", "#362F3C", "#40413B"],
  soft: ["#373431", "#2E373E", "#303733", "#3E3138", "#2B303D", "#362F3C", "#40413B"],
  main: ["#7B644D", "#416D93", "#507252", "#A04F71", "#4662C2", "#8252AD", "#A6E22E"],
  onMain: ["#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#272822"],
  signal: light.signal,
};

export type SetColors = Record<keyof typeof light, string>;

/** The colors of a set on a light or on a dark page, or nothing for Tutti. */
export function colorsOfSet(set: ColorSet, isDark: boolean): SetColors | undefined {
  const column = colorSets.findIndex((x) => x.value === set) - 1;
  if (column < 0) return undefined;
  const table = Object.entries(isDark ? dark : light);
  return Object.fromEntries(table.map(([name, row]) => [name, row[column]])) as SetColors;
}
