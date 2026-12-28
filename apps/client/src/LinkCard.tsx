import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Image, Linking, Pressable, View } from "react-native";
import { api, onLock } from "./api";
import type { LinkPreview, Message } from "./gen/tutti/v1/tutti_pb";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";
import { type Press, T } from "./ui";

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

/** The page of the first link of a message. It loads when it is on the screen. */
export function LinkCard(props: { message: Message }) {
  const t = useTheme();
  const { linkPreviews } = usePrefs();
  const { id, body, network } = props.message;
  const [preview, setPreview] = useState<Shown>();
  const place = useRef<ComponentRef<typeof View>>(null);
  const wanted = linkPreviews && network !== "email" && /https?:\/\/\S/i.test(body);
  useEffect(() => {
    if (!wanted) return setPreview(undefined);
    let current = true;
    const start = () =>
      load(id).then(
        (p) => current && setPreview(p),
        () => undefined,
      );
    const el = place.current as unknown as Element | null;
    if (typeof IntersectionObserver === "undefined" || !el) {
      void start();
      return () => {
        current = false;
      };
    }
    const seen = new IntersectionObserver((entries) => {
      if (!entries.some((e) => e.isIntersecting)) return;
      seen.disconnect();
      void start();
    });
    seen.observe(el);
    return () => {
      current = false;
      seen.disconnect();
    };
  }, [id, wanted]);
  if (!wanted) return null;
  return (
    <View ref={place} style={{ minHeight: 1, maxWidth: "100%" }}>
      {preview && (
        <Pressable
          role="link"
          aria-label={`${preview.title}, ${preview.site}`}
          onPress={() => void Linking.openURL(preview.url)}
          style={({ pressed, hovered }: Press) => ({
            width: 340,
            maxWidth: "100%",
            overflow: "hidden",
            borderRadius: t.radius,
            borderWidth: 1,
            borderColor: t.edge,
            backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.surface,
          })}
        >
          {preview.picture && (
            <Image
              source={{ uri: preview.picture }}
              resizeMode="cover"
              style={{ width: "100%", height: 160 }}
            />
          )}
          <View style={{ paddingHorizontal: 14, paddingVertical: 10, gap: 2 }}>
            <T size={14} weight="medium" lines={2}>
              {preview.title}
            </T>
            {preview.description !== "" && (
              <T size={13} muted lines={2}>
                {preview.description}
              </T>
            )}
            <T size={13} muted lines={1}>
              {preview.site}
            </T>
          </View>
        </Pressable>
      )}
    </View>
  );
}
