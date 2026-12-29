import { type ReactNode, useContext, useEffect, useState } from "react";
import { Image, Linking, Pressable, useWindowDimensions, View } from "react-native";
import { Album } from "./Album";
import { useLive } from "./api";
import { ForwardSheet } from "./Forward";
import { AlbumContext, aboutMessage, Cover, isPdf, isPhoto, isSound, isVideo } from "./files";
import { type Attachment, ChangeKind, type Message, type Network } from "./gen/tutti/v1/tutti_pb";
import { Globe } from "./icons";
import { hasLink, useLinkPreview } from "./LinkCard";
import { useTheme } from "./theme";
import { Button, ErrorText, type Press, Section, T } from "./ui";

/** The files and the links that the user and a person sent to each other, the newest first. */
export function FilesAndLinks(props: {
  personId: string;
  networks: Network[];
  onReply: (m: Message, text?: string) => void;
}) {
  const { personId } = props;
  const [limit, setLimit] = useState(12);
  const [forward, setForward] = useState<Message[]>();
  const { data, error } = useLive(`files/${personId}/${limit}`, [ChangeKind.CHAT], (hub) =>
    hub.listFiles({ personId, limit }),
  );
  const messages = data?.messages ?? [];
  return (
    <View style={{ width: "100%" }}>
      <Section title="Files and links">
        <ErrorText text={error} />
        {data && messages.length === 0 && <T muted>No files and no links yet.</T>}
        <Album messages={messages}>
          <View
            role="list"
            aria-label="Files and links"
            style={{ flexDirection: "row", flexWrap: "wrap", margin: -4 }}
          >
            {messages.flatMap((m) => [
              ...m.attachments
                .filter((a) => !isSound(a))
                .map((a) => (
                  <FileTile
                    key={a.id}
                    file={a}
                    message={m}
                    onForward={() => setForward([m])}
                    onReply={(text) => props.onReply(m, text)}
                  />
                )),
              hasLink(m) && <LinkTile key={m.id} message={m} />,
            ])}
          </View>
        </Album>
        {data?.hasMore && (
          <View style={{ alignItems: "flex-start" }}>
            <Button label="Show more" hint="Show more files and links" onPress={() => setLimit(limit + 48)} />
          </View>
        )}
      </Section>
      {forward && (
        <ForwardSheet messages={forward} networks={props.networks} onClose={() => setForward(undefined)} />
      )}
    </View>
  );
}

function Tile(props: {
  role: "button" | "link";
  label: string;
  /** Below a tile that has no picture. */
  name?: string;
  onPress: () => void;
  children: ReactNode;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  return (
    <View role="listitem" style={{ width: phone ? "50%" : "25%", padding: 4 }}>
      <Pressable
        role={props.role}
        aria-label={props.label}
        onPress={props.onPress}
        style={({ pressed, hovered }: Press) => ({
          height: 94,
          borderRadius: 12,
          borderWidth: 1,
          borderColor: t.line,
          overflow: "hidden",
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.panel,
        })}
      >
        <View style={{ flex: 1 }}>{props.children}</View>
        {props.name && (
          <T size={13} muted lines={1} style={{ textAlign: "center", padding: 8, paddingTop: 0 }}>
            {props.name}
          </T>
        )}
      </Pressable>
    </View>
  );
}

function FileTile(props: {
  file: Attachment;
  message: Message;
  onForward: () => void;
  onReply: (text?: string) => void;
}) {
  const album = useContext(AlbumContext);
  const { file: a, message: m, onForward, onReply } = props;
  useEffect(() => {
    album?.actions.set(m.id, { ...aboutMessage(m), onForward, onReply });
  });
  const seen = isPhoto(a) || isVideo(a) || isPdf(a);
  return (
    <Tile
      role="button"
      label={`Open ${a.name}`}
      name={seen ? undefined : a.name}
      onPress={() => album?.open(a.id)}
    >
      <Cover file={a} />
    </Tile>
  );
}

function LinkTile(props: { message: Message }) {
  const t = useTheme();
  const { place, preview } = useLinkPreview(props.message);
  const found = /https?:\/\/[^\s<>"`]+/i.exec(props.message.body)?.[0].replace(/[.,;:!?'*_)\]]+$/, "") ?? "";
  const url = preview?.url ?? found;
  const site = /^https?:\/\/([^/?#]+)/i.exec(url)?.[1] ?? url;
  return (
    <Tile
      role="link"
      label={preview ? `${preview.title}, ${preview.site}` : site}
      name={preview?.picture ? undefined : (preview?.title ?? site)}
      onPress={() => void Linking.openURL(url)}
    >
      <View ref={place} style={{ flex: 1, alignItems: "center", justifyContent: "center" }}>
        {preview?.picture ? (
          <Image
            source={{ uri: preview.picture }}
            resizeMode="cover"
            style={{ width: "100%", height: "100%" }}
          />
        ) : (
          <Globe color={t.ink} />
        )}
      </View>
    </Tile>
  );
}
