import { type CSSProperties, createContext, createElement, useEffect, useRef, useState } from "react";
import { type DimensionValue, View } from "react-native";
import { api, download, useAction } from "./api";
import type { Gif } from "./gen/tutti/v1/tutti_pb";
import { FindGif, type Icon } from "./icons";
import { ErrorText, Field, PictureChoice, T } from "./kit";
import { useTheme } from "./theme";

const GraySearch: Icon = (props) => <FindGif {...props} size={20} color={useTheme().muted} />;

/** True when the hub has a key for the search. */
export const HasGifs = createContext(false);

const fills: CSSProperties = { position: "absolute", width: "100%", height: "100%" };

/** Draws the first picture of a GIF. A browser has no other way to stop it. */
function Still(props: { url: string; style: CSSProperties }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const image = new Image();
    image.onload = () => {
      const el = canvas.current;
      if (!el) return;
      el.width = image.naturalWidth;
      el.height = image.naturalHeight;
      el.getContext("2d")?.drawImage(image, 0, 0);
    };
    image.src = props.url;
  }, [props.url]);
  return createElement("canvas", { ref: canvas, "aria-hidden": true, style: props.style });
}

/** A GIF that moves only while the user wants it. A network can give it as a video without sound. */
export function MovingPicture(props: {
  url: string;
  video?: boolean;
  /** It has no background, so all of it shows. */
  clear?: boolean;
  plays: boolean;
}) {
  const { url, plays } = props;
  const style: CSSProperties = { ...fills, objectFit: props.clear ? "contain" : "cover" };
  const video = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    if (plays) void video.current?.play().catch(() => undefined);
    else video.current?.pause();
  }, [plays]);
  if (props.video) {
    return createElement("video", {
      ref: video,
      src: `${url}#t=0.001`, // An iPhone shows no picture without a time.
      "aria-hidden": true,
      tabIndex: -1,
      playsInline: true,
      muted: true,
      loop: true,
      preload: "metadata",
      style,
    });
  }
  return plays ? createElement("img", { src: url, alt: "", style }) : <Still url={url} style={style} />;
}

const contentOf = (g: Gif, full = false) =>
  download(`/gifs/${g.id}${full ? "?full" : ""}`).then((r) => r.blob());

/** The GIF as a file that the hub can send. */
export async function gifFile(g: Gif): Promise<File> {
  return new File([await contentOf(g, true)], `${g.title || "GIF"}.gif`, { type: "image/gif" });
}

function Choice(props: { gif: Gif; on: boolean; onPress: () => void }) {
  const { gif, on } = props;
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    let gone = false;
    let made = "";
    contentOf(gif).then(
      (data) => {
        if (gone) return;
        made = URL.createObjectURL(data);
        setUrl(made);
      },
      () => undefined, // The tile keeps its name.
    );
    return () => {
      gone = true;
      if (made) URL.revokeObjectURL(made);
    };
  }, [gif]);
  return (
    <PictureChoice label={gif.title || "GIF"} on={on} onPress={props.onPress}>
      {url && <MovingPicture url={url} plays={on} />}
    </PictureChoice>
  );
}

/**
 * Finds a GIF. The hub asks the service, so the service does not see this device.
 * A second press on the same GIF takes the choice back.
 */
export function GifSearch({ picked, onPick }: { picked?: Gif; onPick: (g?: Gif) => void }) {
  const [text, setText] = useState("");
  const [found, setFound] = useState<Gif[]>();
  const { run, error } = useAction();
  const find = useRef(run);
  find.current = run;
  useEffect(() => {
    let old = false;
    const timer = setTimeout(
      () =>
        void find.current(async () => {
          const { gifs } = await api.findGifs({ query: text });
          if (!old) setFound(gifs);
        }),
      text ? 400 : 0,
    );
    return () => {
      old = true;
      clearTimeout(timer);
    };
  }, [text]);
  return (
    <>
      <Field
        low
        hideLabel
        icon={GraySearch}
        label="Search GIFs"
        placeholder="Search GIFs"
        value={text}
        onChangeText={setText}
      />
      <ErrorText text={error} />
      {found?.length === 0 ? (
        <T size={14} muted>
          No GIF for these words.
        </T>
      ) : (
        <View role="group" aria-label="GIFs" style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
          {found?.map((g) => {
            const on = g.id === picked?.id;
            return (
              <View key={g.id} style={{ width: "calc(50% - 4px)" as DimensionValue }}>
                <Choice gif={g} on={on} onPress={() => onPick(on ? undefined : g)} />
              </View>
            );
          })}
        </View>
      )}
      <T size={14} muted>
        Tap one to play it. Nothing is sent yet.
      </T>
    </>
  );
}
