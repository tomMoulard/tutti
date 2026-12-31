import { type ComponentProps, useContext, useEffect, useState } from "react";
import { Image, Linking, useWindowDimensions, View } from "react-native";
import { Album } from "./Album";
import { type ChatId, idOf, useLive } from "./api";
import { ForwardSheet } from "./Forward";
import { AlbumContext, aboutMessage, Cover, isClear, isPdf, isPhoto, isSound, isVideo } from "./files";
import { type Attachment, ChangeKind, type Message, type Network } from "./gen/tutti/v1/tutti_pb";
import { Globe } from "./icons";
import { Button, ErrorText, MediaTile, Section, T } from "./kit";
import { firstLink, hasLink, useLinkPreview } from "./LinkCard";
import { useTheme } from "./theme";

/** The files and the links of a chat, the newest first. */
export function FilesAndLinks(props: {
  id: ChatId;
  networks: Network[];
  onReply: (m: Message, text?: string) => void;
  onMessage: (m: Message) => void;
}) {
  const { id } = props;
  const [limit, setLimit] = useState(12);
  const [forward, setForward] = useState<Message[]>();
  const { data, error } = useLive(`files/${idOf(id)}/${limit}`, [ChangeKind.CHAT], (hub) =>
    hub.listFiles({ ...id, limit }),
  );
  const messages = data?.messages ?? [];
  return (
    <View style={{ width: "100%" }}>
      <Section title="Files and links">
        <ErrorText text={error} />
        {data && messages.length === 0 && <T muted>No files and no links yet.</T>}
        <Album messages={messages} onShow={props.onMessage}>
          <View
            role="list"
            aria-label="Files and links"
            style={{ flexDirection: "row", flexWrap: "wrap", margin: -4 }}
          >
            {messages.flatMap((m) => [
              ...m.attachments
                .filter((a) => !isSound(a) && !a.once)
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
        <ForwardSheet
          messages={forward}
          from={idOf(props.id)}
          networks={props.networks}
          onClose={() => setForward(undefined)}
        />
      )}
    </View>
  );
}

function Tile(props: ComponentProps<typeof MediaTile>) {
  const phone = useWindowDimensions().width < 600;
  return (
    <View role="listitem" style={{ width: phone ? `${100 / 3}%` : "25%", padding: 4 }}>
      <MediaTile {...props} />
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
      clear={isClear(a)}
      onPress={() => album?.open(a.id)}
    >
      <Cover file={a} />
    </Tile>
  );
}

function LinkTile(props: { message: Message }) {
  const t = useTheme();
  const { place, preview } = useLinkPreview(props.message);
  const url = preview?.url ?? firstLink(props.message.body);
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
