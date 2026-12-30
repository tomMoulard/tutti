import { createElement, useEffect, useRef, useState } from "react";
import { Image, Linking, Modal, Pressable, View } from "react-native";
import { errorText, files } from "./api";
import type { Attachment } from "./gen/tutti/v1/tutti_pb";
import { Back, Lock } from "./icons";
import { useTheme } from "./theme";
import { Button, ErrorText, IconButton, type Press, T } from "./ui";

/** The file that a person sent to open one time is a video. */
const isFilm = (a: Attachment) => a.mediaType.startsWith("video/");

const kind = (a: Attachment) => (isFilm(a) ? "Video" : "Photo");

// Where the user opens a file that Tutti cannot get.
const places: Record<string, { name: string; url: string }> = {
  instagram: { name: "Instagram", url: "https://www.instagram.com/direct/inbox/" },
  messenger: { name: "Messenger", url: "https://www.facebook.com/messages/" },
};

/**
 * A file that the person sent to open one time. The hub gives its content one
 * time, and this page keeps it only in the memory, until the viewer closes. No
 * other part of the client reads this file.
 */
export function OnceCard(props: { file: Attachment; network: string; from: string }) {
  const t = useTheme();
  const { file: a } = props;
  const [url, setUrl] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [gone, setGone] = useState(false);
  const [error, setError] = useState("");
  const shown = useRef<string>(undefined);
  const forget = () => {
    if (shown.current) URL.revokeObjectURL(shown.current);
    shown.current = undefined;
  };
  useEffect(() => forget, []);
  // During its own download, the hub tells this device also that the file is taken.
  const opened = (a.opened && !busy) || gone;
  const place = places[props.network];
  const open = async () => {
    if (busy) return; // A second press must not ask for it again.
    setBusy(true);
    setError("");
    try {
      const data = await (await files(`/${a.id}/open`, { method: "POST" })).blob();
      shown.current = URL.createObjectURL(data);
      setUrl(shown.current);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };
  const close = () => {
    forget();
    setUrl(undefined);
    setGone(true);
  };
  const box = {
    width: 300,
    maxWidth: "100%",
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    padding: 12,
    borderRadius: 14,
    borderWidth: 1,
    borderColor: t.edge,
  } as const;
  const line = (text: string, muted = false) => (
    <>
      <Lock color={muted ? t.muted : t.ink} />
      <T size={14} weight="medium" muted={muted} style={{ flexShrink: 1 }}>
        {text}
      </T>
    </>
  );
  return (
    <View style={{ gap: 6 }}>
      {opened && !url ? (
        <View style={[box, { backgroundColor: t.surface }]}>{line(`${kind(a)}. Opened.`, true)}</View>
      ) : a.onlyThere && !url ? (
        <View style={[box, { backgroundColor: t.surface }]}>
          {line(
            `${kind(a)}. You can open it one time, only ${place ? `on ${place.name}` : "on its network"}.`,
          )}
        </View>
      ) : (
        <Pressable
          role="button"
          aria-label={`Open the ${kind(a).toLowerCase()} one time`}
          aria-busy={busy}
          onPress={() => void open()}
          style={({ pressed, hovered }: Press) => [
            box,
            { backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.surface },
          ]}
        >
          {line(busy ? `${kind(a)}. It opens.` : `${kind(a)}. You can open it one time.`)}
        </Pressable>
      )}
      <ErrorText text={error} />
      {place && !opened && (a.onlyThere || error !== "") && (
        <View style={{ alignItems: "flex-start" }}>
          <Button
            kind="light"
            network={props.network}
            label={`Open ${place.name}`}
            onPress={() => void Linking.openURL(place.url)}
          />
        </View>
      )}
      {url && (
        <Modal animationType="fade" onRequestClose={close}>
          <View role="dialog" aria-label={kind(a)} style={{ flex: 1, backgroundColor: t.panel }}>
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: 8,
                minHeight: 68,
                paddingHorizontal: 8,
                borderBottomWidth: 1,
                borderColor: t.line,
                backgroundColor: t.surface,
              }}
            >
              <IconButton label="Close" icon={Back} onPress={close} />
              <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
                <T bold lines={1}>
                  {props.from}
                </T>
                <T size={13} muted lines={2}>
                  Tutti keeps no copy. After you close it, it is gone.
                </T>
              </View>
            </View>
            <View style={{ flex: 1, padding: 8 }}>
              {isFilm(a) ? (
                createElement("video", {
                  src: url,
                  "aria-label": kind(a),
                  controls: true,
                  autoPlay: true,
                  playsInline: true,
                  controlsList: "nodownload",
                  style: { width: "100%", height: "100%", objectFit: "contain" },
                })
              ) : (
                <Image source={{ uri: url }} resizeMode="contain" style={{ flex: 1 }} aria-label={kind(a)} />
              )}
            </View>
          </View>
        </Modal>
      )}
    </View>
  );
}
