import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Image, Linking, View } from "react-native";
import { api, onLock } from "./api";
import type { LinkPreview, Message } from "./gen/tutti/v1/tutti_pb";
import { MediaCard, T } from "./kit";
import { usePrefs } from "./prefs";
import { whenVisible } from "./translate";

type Shown = LinkPreview & { picture?: string };

// The previews of this session, so that a scroll does not load them again.
const known = new Map<string, Promise<Shown | undefined>>();
onLock(() => {
  for (const p of known.values()) {
    void p.then(
      (x) => x?.picture && URL.revokeObjectURL(x.picture),
      () => undefined,
    );
  }
  known.clear();
});

function load(messageId: string) {
  const old = known.get(messageId);
  if (old) return old;
  const next = api.getLinkPreview({ messageId }).then(({ preview: p }) => {
    if (!p) return undefined;
    const picture =
      p.image.length > 0
        ? URL.createObjectURL(new Blob([p.image as Uint8Array<ArrayBuffer>], { type: p.imageType }))
        : undefined;
    return { ...p, picture };
  });
  known.set(messageId, next);
  next.catch(() => known.delete(messageId)); // The next try can work.
  return next;
}

const address = /https?:\/\/\S/i;
/** True when a message has a link that Tutti can show. An email has too many of them. */
export const hasLink = (m: Message) =>
  m.network !== "email" && !m.deleted && !m.held && !m.notice && address.test(m.body);

/** The first address of a text. FindLink in internal/core/link.go has the same rules for its end. */
export function firstLink(text: string): string {
  let found = /https?:\/\/[^\s<>"`]+/i.exec(text)?.[0] ?? "";
  const extra = (open: string, close: string) =>
    found.endsWith(close) && found.split(close).length > found.split(open).length;
  while (/[.,;:!?'*_]$/.test(found) || extra("(", ")") || extra("[", "]")) found = found.slice(0, -1);
  return found;
}

/** The page of the first link of a message. It loads when the place is on the screen. */
export function useLinkPreview(message: Message) {
  const { linkPreviews } = usePrefs();
  const { id } = message;
  const [preview, setPreview] = useState<Shown>();
  const place = useRef<ComponentRef<typeof View>>(null);
  const wanted = linkPreviews && hasLink(message);
  useEffect(() => {
    if (!wanted) return setPreview(undefined);
    let current = true;
    const stop = whenVisible(place.current, () => {
      load(id).then(
        (p) => current && setPreview(p),
        () => undefined,
      );
    });
    return () => {
      current = false;
      stop();
    };
  }, [id, wanted]);
  return { place, preview, wanted };
}

/** A text without the address at its end, when the card above it has the page. */
export function withoutLink(text: string, preview: LinkPreview | undefined): string {
  if (!preview?.url || !text.endsWith(preview.url)) return text;
  // A message that is only an address keeps it, because the user acts on its bubble.
  return text.slice(0, -preview.url.length).trimEnd() || text;
}

/** The page of the first link, above its message. */
export function LinkCard(props: ReturnType<typeof useLinkPreview>) {
  const { place, preview, wanted } = props;
  if (!wanted) return null;
  return (
    // Before the page is here, it takes no space above the text.
    <View ref={place} style={preview ? { maxWidth: "100%" } : { position: "absolute", width: 1, height: 1 }}>
      {preview && (
        <MediaCard
          role="link"
          label={`${preview.title}, ${preview.site}`}
          onPress={() => void Linking.openURL(preview.url)}
        >
          {preview.picture && (
            <Image
              source={{ uri: preview.picture }}
              resizeMode="cover"
              style={{ width: "100%", height: 118 }}
            />
          )}
          <View style={{ paddingHorizontal: 14, paddingVertical: 11 }}>
            <T size={14} weight="medium" lines={2}>
              {preview.title}
            </T>
            <T size={13} muted lines={1}>
              {preview.site}
            </T>
          </View>
        </MediaCard>
      )}
    </View>
  );
}
