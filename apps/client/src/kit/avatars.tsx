import { Image, View } from "react-native";
import { type Face, useFace, usePhoto } from "../photos";
import { sizes, useTheme } from "../theme";
import { T } from "./text";

function initials(name: string): string {
  if (/^\+?[\d\s().-]+$/.test(name)) return "?";
  const words = name.split(/\s+/).filter((w) => /^[\p{L}\p{N}]/u.test(w));
  const first = [...(words[0] ?? "?")][0] ?? "?";
  const last = words.length > 1 ? ([...(words.at(-1) ?? "")][0] ?? "") : "";
  return (first + last).toUpperCase();
}

/**
 * A circle for a person, and a rounded square for a team. It has the initials
 * when there is no photo, or until the photo loads.
 */
export function Avatar(props: {
  name: string;
  /** Who has the photo. */
  of?: Face;
  /** The photo of a contact that has no chat. */
  photo?: string;
  /** In place of the first letters. */
  short?: string;
  size?: number;
  /** The size of the letters in pixels, where the circle is too small for its usual ones. */
  letters?: number;
  group?: boolean;
  /** On a selected row, the usual background is not visible. */
  selected?: boolean;
}) {
  const t = useTheme();
  const size = props.size ?? sizes.avatar.chat;
  const face = useFace(props.of);
  const url = usePhoto(props.photo) ?? face;
  return (
    <View
      aria-hidden
      style={{
        width: size,
        height: size,
        borderRadius: props.group ? size * 0.26 : size / 2,
        backgroundColor: props.selected ? t.surface : t.tile,
        alignItems: "center",
        justifyContent: "center",
        overflow: "hidden",
      }}
    >
      {url && !props.short ? (
        <Image source={{ uri: url }} resizeMode="cover" style={{ width: size, height: size }} />
      ) : (
        <T size={(props.letters ?? size * 0.3) / t.scale} bold>
          {props.short ?? initials(props.name)}
        </T>
      )}
    </View>
  );
}
