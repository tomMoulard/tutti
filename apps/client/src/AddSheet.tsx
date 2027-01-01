import { View } from "react-native";
import type { Extra } from "./AddToChat";
import { useExtras } from "./AttachSheet";
import { pickFiles } from "./files";
import { Camera, Clock, Draft, Emoji, File as FileIcon, GifTile, type Icon, MapPin, Picture } from "./icons";
import { Sheet, T, TileButton } from "./kit";

type Tile = { label: string; icon: Icon; run: () => void };

const columns = 5;

/** All that a message on a phone can have, or be, apart from its text. */
export function AddSheet(props: {
  /** Undefined when the message cannot have files. */
  onFiles?: (files: FileList | null) => void;
  onEmoji: () => void;
  /** A GIF, a poll, or an event. */
  onExtra: (x: Extra) => void;
  onLocation: () => void;
  onLater: () => void;
  /** Undefined when the user stopped the assistant. */
  onDraft?: () => void;
  onClose: () => void;
}) {
  const { onFiles, onDraft } = props;
  const extras = useExtras();
  const tiles: Tile[] = [
    ...(onFiles
      ? [
          {
            label: "Photo",
            icon: Picture,
            run: () => pickFiles(onFiles, { only: "image/*", many: true }),
          },
          { label: "Camera", icon: Camera, run: () => pickFiles(onFiles, { only: "image/*", camera: true }) },
          { label: "File", icon: FileIcon, run: () => pickFiles(onFiles, { many: true }) },
        ]
      : []),
    { label: "Emoji", icon: Emoji, run: props.onEmoji },
    ...extras.map((x) => ({
      label: x.label,
      icon: x.id === "gif" ? GifTile : x.icon,
      run: () => props.onExtra(x.id),
    })),
    { label: "Location", icon: MapPin, run: props.onLocation },
    { label: "Later", icon: Clock, run: props.onLater },
    ...(onDraft ? [{ label: "Draft", icon: Draft, run: onDraft }] : []),
  ];
  const rows = [tiles.slice(0, columns), tiles.slice(columns)].filter((row) => row.length > 0);
  return (
    <Sheet title="Add" onClose={props.onClose}>
      <View style={{ gap: 6 }}>
        {rows.map((row) => (
          <View key={row[0]?.label} style={{ flexDirection: "row", gap: 6 }}>
            {row.map((tile) => (
              <TileButton
                key={tile.label}
                high
                icon={tile.icon}
                label={tile.label}
                onPress={() => {
                  props.onClose();
                  tile.run();
                }}
              />
            ))}
            {/* The tiles of a short row are as wide as the other ones. */}
            {Array.from({ length: columns - row.length }, (_, i) => (
              <View key={`empty ${tiles.length + i}`} style={{ flex: 1 }} />
            ))}
          </View>
        ))}
      </View>
      {onFiles && (
        <T size={14} muted>
          Photo, file and camera show what you send before it goes.
        </T>
      )}
    </Sheet>
  );
}
