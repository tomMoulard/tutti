import { Image, View } from "react-native";
import { type Face, useFace, usePhoto } from "../photos";
import { mix, sizes, useTheme } from "../theme";
import { Net } from "./networks";
import { T } from "./text";

function initials(name: string): string {
  if (/^\+?[\d\s().-]+$/.test(name)) return "?";
  const words = name.split(/\s+/).filter((w) => /^[\p{L}\p{N}]/u.test(w));
  const first = [...(words[0] ?? "?")][0] ?? "?";
  const last = words.length > 1 ? ([...(words.at(-1) ?? "")][0] ?? "") : "";
  return (first + last).toUpperCase();
}

/** The letters of a photo are never smaller than 12 pixels, but for the small one on a line of text. */
const lettersIn = (size: number) => (size < 32 ? size * 0.3 : Math.max(12, size * 0.3));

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
  /** The size of the letters in pixels, where the usual one does not fit. */
  letters?: number;
  group?: boolean;
  /** It is on the color of a selected row, which is almost the one of its circle. */
  selected?: boolean;
  /** It shares its place with other circles, so its color is stronger. */
  strong?: boolean;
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
        backgroundColor: props.strong
          ? t.softPressed
          : props.selected
            ? mix(t.selected, t.ink, 0.12)
            : t.tile,
        alignItems: "center",
        justifyContent: "center",
        overflow: "hidden",
      }}
    >
      {url && !props.short ? (
        <Image source={{ uri: url }} resizeMode="cover" style={{ width: size, height: size }} />
      ) : (
        <T size={(props.letters ?? lettersIn(size)) / t.scale} bold>
          {props.short ?? initials(props.name)}
        </T>
      )}
    </View>
  );
}

/** The photo of the person who wrote, with the sign of the network on its corner. */
export function SenderPhoto(props: {
  name: string;
  of?: Face;
  /** Without it, the photo has no sign. */
  network?: string;
  /** The sign shows only while the mouse is on the message. */
  onPoint?: boolean;
}) {
  const t = useTheme();
  return (
    <View>
      <Avatar name={props.name} of={props.of} size={sizes.avatar.message} letters={12} />
      {props.network && (
        <View
          {...(props.onPoint && { dataSet: { reveal: "" } })}
          style={{
            position: "absolute",
            right: -6,
            bottom: -6,
            borderWidth: 2,
            borderColor: t.surface,
            borderRadius: 7,
            backgroundColor: t.surface,
          }}
        >
          <Net network={props.network} size={18} />
        </View>
      )}
    </View>
  );
}
