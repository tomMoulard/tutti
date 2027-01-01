import { create } from "@bufbuild/protobuf";
import {
  type ComponentRef,
  type CSSProperties,
  createContext,
  createElement,
  Fragment,
  type RefObject,
  useContext,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { Image, Platform, View, type ViewStyle } from "react-native";
import { errorText, files, isUnlocked, onLock, upload, useAction } from "./api";
import { openChooser } from "./device";
import { type Attachment, AttachmentSchema, Clear, type Message } from "./gen/tutti/v1/tutti_pb";
import { MovingPicture } from "./gifs";
import { Close, Download, File as FileIcon, Mic, Play, Redo, Stop } from "./icons";
import { keptName } from "./kept";
import {
  Button,
  ErrorText,
  IconButton,
  KeptFrame,
  LineLink,
  MediaCard,
  MediaFrame,
  PlayButton,
  T,
} from "./kit";
import { languageName } from "./languages";
import { firstName, writerOf } from "./names";
import { OnceCard } from "./Once";
import { MissingLanguage } from "./onDevice";
import { closePdf, drawPage, openPdf } from "./pdf";
import { shrink } from "./pictures";
import { useKept, usePrefs } from "./prefs";
import { SpeechSheet } from "./SpeechSheet";
import { savedFile, saveOpened } from "./saved";
import { saveFile, saveFileIn } from "./shell";
import { useVoiceText, wordsOf } from "./speech";
import { TranslationLine, TranslationOffer } from "./Translation";
import { sizes, useTheme } from "./theme";
import { dayAt } from "./time";
import { later, useTranslation, whenVisible } from "./translate";

export const maxFiles = 10;

export const isPhoto = (a: Attachment) => /^image\/(png|jpeg|gif|webp|avif)$/.test(a.mediaType);
export const isVideo = (a: Attachment) => /^video\/(mp4|webm)$/.test(a.mediaType);
export const isPdf = (a: Attachment) => a.mediaType === "application/pdf";
export const isSound = (a: Attachment) => a.voice || a.mediaType.startsWith("audio/");

/** A picture or a video that shows directly on the page, because nothing is behind it. */
export const isClear = (a: Attachment) => a.clear !== Clear.UNSPECIFIED;

/** A thin line around a clear picture that the page hides. The ink is visible on each page. */
export function useOutline(clear: Clear): ViewStyle | undefined {
  const t = useTheme();
  if (clear !== (t.dark ? Clear.DARK : Clear.LIGHT)) return;
  return { filter: `drop-shadow(0 0 1px ${t.ink}) drop-shadow(0 0 1.5px ${t.ink})` } as ViewStyle;
}

export function sizeText(bytes: bigint | number): string {
  const n = Number(bytes);
  if (n < 1000) return `${n} B`;
  if (n < 1_000_000) return `${Math.round(n / 1000)} KB`;
  if (n < 1_000_000_000) return `${(n / 1_000_000).toFixed(1)} MB`;
  return `${(n / 1_000_000_000).toFixed(n < 10_000_000_000 ? 1 : 0)} GB`;
}

const kindText = (a: Attachment) =>
  isPhoto(a) ? "Photo" : (/\.([a-z0-9]{1,5})$/i.exec(a.name)?.[1]?.toUpperCase() ?? "File");

/** For example "PDF, 1.2 MB". */
export const aboutFile = (a: Attachment) =>
  [kindText(a), a.size > 0n ? sizeText(a.size) : ""].filter(Boolean).join(", ");

/** For example "0:07". */
export const lengthText = (ms: number) => {
  const s = Math.round(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};

// An address of the browser for each file. The browser cannot load the file
// itself, because a hidden chat needs the token of the unlock.
type Urls = Map<string, Promise<string>>;
const urls: Urls = new Map();
/** The first page of each PDF, as a picture. */
const covers: Urls = new Map();
// The number of views that show each file now.
const users = new Map<string, number>();
onLock(() => {
  for (const known of [urls, covers]) {
    for (const url of known.values()) url.then(URL.revokeObjectURL, () => undefined);
    known.clear();
  }
});

/** The memory of the page gets a file back after this time without a view. */
const freeAfter = 5000;
/** A view that the user scrolled away stops to show its file after this time. */
const awayFor = 30_000;

/** A view shows the file. The result tells that it stopped. */
function hold(id: string): () => void {
  users.set(id, (users.get(id) ?? 0) + 1);
  return () => {
    const left = (users.get(id) ?? 1) - 1;
    if (left > 0) return void users.set(id, left);
    users.delete(id);
    // A view that opens at the same time, for example the complete screen, keeps the file.
    setTimeout(() => {
      const url = urls.get(id);
      if (!url || users.has(id)) return;
      urls.delete(id);
      url.then(URL.revokeObjectURL, () => undefined);
    }, freeAfter);
  };
}

export async function getFile(id: string): Promise<Blob> {
  const copy = await savedFile(id);
  if (copy) return copy;
  const secret = isUnlocked(); // It can be a file of a hidden chat.
  const file = await (await files(`/${id}`)).blob();
  if (!secret) void saveOpened(id, file).catch(() => undefined);
  return file;
}

function urlIn(known: Urls, id: string, make: () => Promise<Blob>): Promise<string> {
  const old = known.get(id);
  if (old) return old;
  const url = make().then((b) => URL.createObjectURL(b));
  known.set(id, url);
  url.catch(() => known.delete(id)); // The next try can work.
  return url;
}

const fileUrl = (id: string) => urlIn(urls, id, () => getFile(id));

/** The address for a player or a download. It can use it at any time, so it stays. */
function keptUrl(id: string) {
  users.set(id, Number.POSITIVE_INFINITY);
  return fileUrl(id);
}

const coverUrl = (id: string) =>
  urlIn(covers, id, async () => {
    const pdf = await openPdf(await getFile(id));
    try {
      return (await drawPage(pdf, 1, 640, 900)).picture;
    } finally {
      closePdf(pdf);
    }
  });

/**
 * Calls seen when the user looks at the view for a moment. A long chat shows
 * its start for an instant before it moves to its end, and a fast scroll
 * passes many files. It calls gone when the user is away from the view for a
 * long time.
 */
function whenStays(view: ComponentRef<typeof View> | null, seen: () => void, gone: () => void): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const after = (ms: number, then: () => void) => () => {
    clearTimeout(timer);
    timer = setTimeout(then, ms);
  };
  const stop = whenVisible(view, after(150, seen), after(awayFor, gone));
  return () => {
    clearTimeout(timer);
    stop();
  };
}

/**
 * The address of a file for a view. With `place`, the file loads only when the
 * user sees this place, and not for each message of a long chat. The address
 * goes away after the last view of the file, or when the user is away from the
 * place. It comes back with the user.
 */
export function useFileUrl(id: string, place?: RefObject<ComponentRef<typeof View> | null>) {
  const [state, setState] = useState<{ url?: string; error?: string }>({});
  useEffect(() => {
    let done: (() => void) | undefined;
    const load = () => {
      if (done) return; // The user came back soon.
      const mine = hold(id);
      done = mine;
      fileUrl(id).then(
        (url) => done === mine && setState({ url }),
        (e) => done === mine && setState({ error: errorText(e) }),
      );
    };
    const free = () => {
      done?.();
      done = undefined;
    };
    const stop = place
      ? whenStays(place.current, load, () => {
          if (!done) return;
          free();
          setState({});
        })
      : load();
    return () => {
      stop?.();
      free();
    };
  }, [id, place]);
  return state;
}

/** Downloads a file. `asks` lets the user select its place. */
export async function save(a: Attachment, asks: boolean) {
  if (asks) await saveFileIn(() => getFile(a.id), a.name);
  else await saveFile(await keptUrl(a.id), a.name);
}

/** What the viewer can do with the message of the file. */
export type ViewerActions = {
  from: string;
  /** Empty for a message on many networks. */
  network: string;
  /** The first name of the other person, in a chat with one person. */
  to?: string;
  onForward?: () => void;
  /** The text goes in the message field, for the user to read and to send. */
  onReply?: (text?: string) => void;
};

/** What the viewer tells about a message: who sent it, when, and where. */
export const aboutMessage = (m: Message) => ({
  from: `${writerOf(m)}, ${dayAt(m.sentAt)}`,
  network: m.network,
  to: m.fromMe || m.teamId ? undefined : firstName(m.senderName),
});

/** The files of a chat. Each message tells here what the viewer can do with it. */
export const AlbumContext = createContext<
  { actions: Map<string, ViewerActions>; open: (fileId: string) => void } | undefined
>(undefined);

/** The files of a message. */
export function Attachments(props: {
  messageId: string;
  list: Attachment[];
  viewer: ViewerActions;
  /** The text of your own message. It can be the words of the recording. */
  said: string;
  /** The language that this device translates the words of a recording into, or nothing. */
  translateInto: string;
  /** The author deleted the message, and Tutti keeps a copy. */
  kept: boolean;
  /** The message has words below its files. */
  words: boolean;
}) {
  const album = useContext(AlbumContext);
  const { messageId, viewer } = props;
  useEffect(() => {
    album?.actions.set(messageId, viewer);
  });
  const t = useTheme();
  const once = props.list.filter((a) => a.once);
  const list = props.list.filter((a) => !a.once);
  const clear = list.filter((a) => isPhoto(a) && isClear(a) && !a.gif);
  const photos = list.filter((a) => isPhoto(a) && !isClear(a) && !a.gif);
  const many = photos.length > 1;
  const Frame = props.kept ? KeptFrame : Fragment;
  return (
    <>
      {once.map((a) => (
        <OnceCard key={a.id} file={a} network={viewer.network} from={viewer.from} />
      ))}
      {clear.map((a) => (
        <Frame key={a.id}>
          <Photo
            file={a}
            most={props.words ? clearWithWords : clearAlone}
            onPress={() => album?.open(a.id)}
          />
        </Frame>
      ))}
      {photos.length > 0 && (
        <Frame>
          <View
            style={{
              width: many ? 300 : "auto",
              maxWidth: "100%",
              flexDirection: "row",
              flexWrap: "wrap",
              gap: 4,
              borderRadius: t.radius,
              overflow: "hidden",
            }}
          >
            {photos.map((a) => (
              <Photo key={a.id} file={a} most={many ? undefined : alone} onPress={() => album?.open(a.id)} />
            ))}
          </View>
        </Frame>
      )}
      {list.map((a) =>
        a.gif ? (
          <Frame key={a.id}>
            <GifFrame file={a} onOpen={() => album?.open(a.id)} />
          </Frame>
        ) : isPhoto(a) ? null : isSound(a) ? (
          <Frame key={a.id}>
            <Sound file={a} said={props.said} into={props.translateInto} />
          </Frame>
        ) : isVideo(a) && Platform.OS === "web" ? (
          <Frame key={a.id}>
            <Video file={a} onPress={() => album?.open(a.id)} />
          </Frame>
        ) : (
          <FileCard key={a.id} file={a} kept={props.kept} onPress={() => album?.open(a.id)} />
        ),
      )}
    </>
  );
}

type Size = { width: number; height: number };

/** The largest size of one picture in a chat. A clear one is smaller, because nothing is around it. */
const alone: Size = { width: 220, height: 142 };
const clearAlone: Size = { width: 170, height: 170 };
const clearWithWords: Size = { width: 120, height: 120 };

/** All of a picture, as large as the place permits. A very narrow one stays easy to press, and shows its middle part. */
function fit(picture: Size, most: Size): Size {
  const scale = Math.min(most.width / picture.width, most.height / picture.height);
  return {
    width: Math.max(sizes.touch, picture.width * scale),
    height: Math.max(sizes.touch, picture.height * scale),
  };
}

/** One of many pictures: two equal cells in each row, and a last one alone takes the row. */
const cell = { flexGrow: 1, flexBasis: "40%", height: 118 } as const;

function Photo(props: {
  file: Attachment;
  /** The largest size of a picture alone. Absent for one of many. */
  most?: Size;
  onPress: () => void;
}) {
  const { id } = props.file;
  const { most } = props;
  const place = useRef<ComponentRef<typeof View>>(null);
  const { url, error } = useFileUrl(id, place);
  const [own, setOwn] = useState<Size>();
  useEffect(() => {
    if (url) Image.getSize(url, (width, height) => setOwn({ width, height }));
  }, [url]);
  return (
    <MediaFrame
      ref={place}
      label={`Open ${props.file.name}`}
      size={most ? (own ? fit(own, most) : most) : cell}
      clear={isClear(props.file)}
      error={error}
      onPress={props.onPress}
    >
      {url && <Picture url={url} file={props.file} />}
    </MediaFrame>
  );
}

/** Fills its box with a picture. All of a clear picture shows, because it has no edge. */
function Picture(props: { url: string; file: Attachment }) {
  const outline = useOutline(props.file.clear);
  return (
    <View style={[full, outline]}>
      <Image
        source={{ uri: props.url }}
        resizeMode={isClear(props.file) ? "contain" : "cover"}
        style={full}
      />
    </View>
  );
}

/** A GIF stands still until the user plays it. A button then opens it on the complete screen. */
function GifFrame(props: { file: Attachment; onOpen: () => void }) {
  const t = useTheme();
  const place = useRef<ComponentRef<typeof View>>(null);
  const { url, error } = useFileUrl(props.file.id, place);
  const { autoplay } = usePrefs();
  const [plays, setPlays] = useState(autoplay);
  const clear = isClear(props.file);
  const outline = useOutline(props.file.clear);
  return (
    <View>
      <MediaFrame
        ref={place}
        round
        clear={clear}
        label={plays ? "Stop the GIF" : "Play the GIF"}
        size={{ width: 240, height: 150 }}
        error={error}
        onPress={() => setPlays(!plays)}
      >
        {url && (
          <View style={[full, outline]}>
            <MovingPicture url={url} video={isVideo(props.file)} clear={clear} plays={plays} />
          </View>
        )}
        <View
          style={{
            position: "absolute",
            left: 8,
            bottom: 8,
            paddingVertical: 3,
            paddingHorizontal: 8,
            borderRadius: 8,
            backgroundColor: t.ink,
          }}
        >
          <T size={12} weight="semibold" color={t.onInk}>
            {plays ? "Stop" : "Play GIF"}
          </T>
        </View>
      </MediaFrame>
      {plays && (
        <View style={{ position: "absolute", right: 8, bottom: 8 }}>
          <Button kind="light" label="Open" hint={`Open ${props.file.name}`} onPress={props.onOpen} />
        </View>
      )}
    </View>
  );
}

/** A video in the chat. A press opens it on the complete screen, with its controls. */
function Video(props: { file: Attachment; onPress: () => void }) {
  const t = useTheme();
  const place = useRef<ComponentRef<typeof View>>(null);
  const { url, error } = useFileUrl(props.file.id, place);
  const { autoplay } = usePrefs();
  const clear = isClear(props.file);
  const outline = useOutline(props.file.clear);
  return (
    <MediaFrame
      ref={place}
      round
      clear={clear}
      label={`Open ${props.file.name}`}
      size={{ width: 260, height: 180 }}
      error={error}
      onPress={props.onPress}
    >
      {url &&
        createElement("video", {
          src: `${url}#t=0.001`, // An iPhone shows no picture without a time.
          "aria-hidden": true,
          tabIndex: -1,
          playsInline: true,
          preload: "metadata",
          autoPlay: autoplay,
          muted: true, // A browser refuses a sound that nobody asked for.
          loop: true,
          style: {
            position: "absolute",
            width: "100%",
            height: "100%",
            objectFit: clear ? "contain" : "cover",
            ...outline,
          } as CSSProperties,
        })}
      {!error && !autoplay && !clear && (
        <View
          style={{
            width: 48,
            height: 48,
            borderRadius: 24,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: t.surface,
          }}
        >
          <Play color={t.ink} />
        </View>
      )}
    </MediaFrame>
  );
}

/** A file that is not a picture. A press opens it in the viewer. */
function FileCard(props: { file: Attachment; kept: boolean; onPress: () => void }) {
  const { file: a } = props;
  const { askPlace } = usePrefs();
  const [error, setError] = useState("");
  return (
    <View style={{ gap: 4, maxWidth: "100%" }}>
      <MediaCard
        label={`Open ${a.name}`}
        kept={props.kept}
        right={
          <IconButton
            label={`Download ${a.name}`}
            icon={Download}
            onPress={() => {
              setError("");
              void save(a, askPlace).catch((e) => setError(errorText(e)));
            }}
          />
        }
        onPress={props.onPress}
      >
        <FileLine file={a} />
      </MediaCard>
      <ErrorText text={error} />
    </View>
  );
}

/** A small picture of a file, with its name and its size. */
export function FileLine(props: { file: Attachment; note?: string; danger?: boolean }) {
  const t = useTheme();
  const { file: a } = props;
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 12, padding: 8 }}>
      <View
        style={{
          width: 62,
          height: 54,
          borderRadius: 9,
          borderWidth: isClear(a) ? 0 : 1,
          borderColor: t.line,
          backgroundColor: isClear(a) ? "transparent" : t.panel,
          overflow: "hidden",
        }}
      >
        <Cover file={a} />
      </View>
      <View style={{ flexShrink: 1, minWidth: 0 }}>
        <T size={14} weight="medium" lines={1}>
          {a.voice ? "Voice message" : a.name}
        </T>
        <T size={13} muted={!props.danger} danger={props.danger} lines={2}>
          {props.note ?? aboutFile(a)}
        </T>
      </View>
    </View>
  );
}

/** Fills its box with a photo, a video, the first page of a PDF, or an icon. */
export function Cover(props: { file: Attachment }) {
  const { file: a } = props;
  if (a.once) return <NoCover file={a} />; // The hub gives its content one time only.
  if (a.id && isPhoto(a)) return <PhotoCover file={a} />;
  if (a.id && isVideo(a) && Platform.OS === "web") return <VideoCover file={a} />;
  if (a.id && isPdf(a) && a.size <= maxCover && Platform.OS === "web") return <PdfCover file={a} />;
  return <NoCover file={a} />;
}

// A larger PDF loads only when the user opens it.
const maxCover = 10_000_000n;

function NoCover(props: { file: Attachment }) {
  const t = useTheme();
  const Icon = isSound(props.file) ? Mic : isVideo(props.file) ? Play : FileIcon;
  return (
    <View style={{ flex: 1, alignItems: "center", justifyContent: "center" }}>
      <Icon size={24} color={t.ink} />
    </View>
  );
}

const full = { width: "100%", height: "100%" } as const;

function PhotoCover(props: { file: Attachment }) {
  const { url } = useFileUrl(props.file.id);
  return url ? <Picture url={url} file={props.file} /> : <NoCover file={props.file} />;
}

function VideoCover(props: { file: Attachment }) {
  const { url } = useFileUrl(props.file.id);
  const outline = useOutline(props.file.clear);
  if (!url) return <NoCover file={props.file} />;
  return createElement("video", {
    src: `${url}#t=0.001`,
    "aria-hidden": true,
    tabIndex: -1,
    playsInline: true,
    preload: "metadata",
    muted: true,
    style: { ...full, objectFit: isClear(props.file) ? "contain" : "cover", ...outline } as CSSProperties,
  });
}

/** It loads when it is on the screen. A PDF with a problem keeps the icon. */
function PdfCover(props: { file: Attachment }) {
  const { id } = props.file;
  const place = useRef<ComponentRef<typeof View>>(null);
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    let gone = false;
    let cancel = () => {};
    const stop = whenVisible(place.current, () => {
      cancel = later(() =>
        coverUrl(id).then(
          (x) => {
            if (!gone) setUrl(x);
          },
          () => undefined,
        ),
      );
    });
    return () => {
      gone = true;
      stop();
      cancel();
    };
  }, [id]);
  return (
    <View ref={place} style={{ flex: 1, padding: url ? 3 : 0 }}>
      {url ? (
        <Image source={{ uri: url }} resizeMode="contain" style={full} />
      ) : (
        <NoCover file={props.file} />
      )}
    </View>
  );
}

const bars = [7, 14, 21, 11, 17, 24, 14, 7, 15, 21, 11, 7, 19, 24, 15, 9, 17, 11, 21, 11, 7];

export const speeds = [1, 1.5, 2];
/** The speed of the voice messages on this device. */
export const useVoiceSpeed = () => useKept("voice-speed", 1);

// The words that the hub wrote while this page is open. A message can be in a
// hidden chat, so a lock forgets them.
const heard = new Map<string, string>();
const wordListeners = new Set<() => void>();
let wordTurn = 0;
const wordsChanged = () => {
  wordTurn++;
  for (const tell of wordListeners) tell();
};
onLock(() => {
  heard.clear();
  wordsChanged();
});

/** The recordings whose text the user does not want to see on this device. */
const silentName = () => keptName("voice-text-hidden");
function silentOnes(): string[] {
  try {
    return JSON.parse(localStorage.getItem(silentName()) ?? "[]") as string[];
  } catch {
    return []; // The device has no such storage.
  }
}

function showWords(id: string, show: boolean) {
  const others = silentOnes().filter((x) => x !== id);
  localStorage.setItem(silentName(), JSON.stringify(show ? others : [...others, id].slice(-500)));
  wordsChanged();
}

const useWordTurn = () =>
  useSyncExternalStore(
    (tell) => {
      wordListeners.add(tell);
      return () => wordListeners.delete(tell);
    },
    () => wordTurn,
  );

const wordsIn = (a: Attachment) => a.transcript ?? heard.get(a.id);
/** True when the message has the words already, so they do not show again. */
const isSaid = (words: string, said: string) => words !== "" && words.trim() === said.trim();

/** True when the text of a recording shows below it. */
export function useShowsWords(list: Attachment[], said: string): boolean {
  useWordTurn();
  const { voiceText } = usePrefs();
  const sounds = voiceText ? list.filter(isSound) : [];
  return sounds.some((a) => {
    const words = wordsIn(a);
    return words && !isSaid(words, said) && !silentOnes().includes(a.id);
  });
}

/** The words of a recording. The hub or this device writes them when the user looks at it. */
function useTranscript(a: Attachment, said: string) {
  useWordTurn();
  const view = useRef<ComponentRef<typeof View>>(null);
  const { voiceText } = usePrefs();
  const { ready, needs, onDevice, languages } = useVoiceText();
  const [error, setError] = useState<string>();
  const [language, setLanguage] = useState("");
  const [busy, setBusy] = useState(false);
  const words = voiceText ? wordsIn(a) : undefined;
  const missing = onDevice && language !== "" && !languages.includes(language);
  const text = words !== undefined && isSaid(words, said) ? undefined : words;
  const ask = ready && words === undefined && !error && !missing;
  useEffect(() => {
    if (!ask) return;
    const stops: (() => void)[] = [];
    let gone = false;
    const job = async () => {
      try {
        const answer = await wordsOf(
          { file: a, sound: () => getFile(a.id), hubId: async () => a.id },
          onDevice,
        );
        if (gone) return;
        heard.set(a.id, answer);
        wordsChanged();
      } catch (e) {
        if (gone) return;
        if (e instanceof MissingLanguage) setLanguage(e.language);
        else setError(errorText(e));
      }
    };
    stops.push(
      whenVisible(view.current, () => {
        setBusy(true);
        stops.push(later(job));
      }),
    );
    return () => {
      gone = true;
      for (const stop of stops) stop();
      setBusy(false);
    };
  }, [ask, onDevice, a.id]);
  const offer = words === undefined && (needs || missing);
  return { view, busy, text, hidden: silentOnes().includes(a.id), error, offer, language };
}

/** Offers the download that this device needs before it can write a recording as text. */
export function SpeechOffer(props: { language: string; onDone?: () => void }) {
  const [open, setOpen] = useState(false);
  const name = props.language && languageName(props.language);
  return (
    <View style={{ alignItems: "flex-start" }}>
      {name !== "" && (
        <View style={{ paddingHorizontal: 14 }}>
          <T size={14} muted>
            This recording is in {name}.
          </T>
        </View>
      )}
      <Button
        small
        kind="inside"
        label={name ? `Get ${name} for this device` : "Write it as text on this device"}
        onPress={() => setOpen(true)}
      />
      {open && <SpeechSheet language={name} onClose={() => setOpen(false)} onDone={props.onDone} />}
    </View>
  );
}

/** The length of a recording in milliseconds, or 0 when the file does not tell it. */
async function readLength(id: string): Promise<number> {
  const free = hold(id);
  try {
    const sound = new Audio();
    sound.preload = "metadata";
    const known = new Promise((resolve, reject) => {
      sound.onloadedmetadata = resolve;
      sound.onerror = reject;
    });
    sound.src = await fileUrl(id);
    await known;
    return Number.isFinite(sound.duration) ? sound.duration * 1000 : 0;
  } finally {
    free();
  }
}

/** Some networks do not tell the length. Then the file tells it when the user sees the place. */
function useLength(file: Attachment, place: RefObject<ComponentRef<typeof View> | null>): number {
  const [length, setLength] = useState(file.durationMs);
  useEffect(() => {
    if (length > 0) return;
    // The play button tells the problem of a file that does not load.
    const read = () => void readLength(file.id).then(setLength, () => undefined);
    return whenStays(place.current, read, () => undefined);
  }, [file.id, length, place]);
  return length;
}

/** Plays a recording. The address comes at the first play. */
function usePlayer(address: () => Promise<string>, ms: number, speed: number) {
  const player = useRef<HTMLAudioElement>(null);
  const [at, setAt] = useState(0);
  const [exact, setExact] = useState(0);
  const [plays, setPlays] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => () => player.current?.pause(), []);
  useEffect(() => {
    if (player.current) player.current.playbackRate = speed;
  }, [speed]);
  const toggle = async () => {
    setError("");
    try {
      if (!player.current) {
        const p = new Audio(await address());
        p.ontimeupdate = () => setAt(p.currentTime * 1000);
        p.onloadedmetadata = () => {
          if (Number.isFinite(p.duration)) setExact(p.duration * 1000);
        };
        p.onpause = () => setPlays(false);
        p.onplay = () => setPlays(true);
        p.onended = () => setAt(0);
        player.current = p;
      }
      player.current.playbackRate = speed;
      if (player.current.paused) await player.current.play();
      else player.current.pause();
    } catch (e) {
      setError(errorText(e));
    }
  };
  return { at, total: exact || ms, plays, error, toggle };
}

/** The play button, the bars, and the time. */
function PlayLine(props: {
  player: ReturnType<typeof usePlayer>;
  play: string;
  pause: string;
  /** On the gray of a message. */
  inside?: boolean;
}) {
  const t = useTheme();
  const { at, total, plays, toggle } = props.player;
  const part = total > 0 ? at / total : 0;
  const started = plays || at > 0;
  return (
    <>
      <PlayButton
        inside={props.inside}
        plays={plays}
        label={plays ? props.pause : props.play}
        onPress={() => void toggle()}
      />
      <View
        style={{
          flex: 1,
          minWidth: 0,
          // The last lines go to a second row, out of sight, when there is no room.
          height: Math.max(...bars),
          overflow: "hidden",
          flexDirection: "row",
          flexWrap: "wrap",
          alignItems: "center",
          alignContent: "flex-start",
          columnGap: 4.5,
          rowGap: Math.max(...bars),
        }}
      >
        {bars.map((height, i) => (
          <View
            key={i}
            style={{
              width: 2.5,
              height,
              borderRadius: 2,
              // Before the first play, the complete recording has one color.
              backgroundColor: part === 0 || part > i / bars.length ? t.ink : t.strong,
            }}
          />
        ))}
      </View>
      <T size={13} muted>
        {(started || total > 0) && lengthText(started ? at : total)}
      </T>
    </>
  );
}

/** A recording, with its play button. */
function Sound(props: { file: Attachment; said: string; into: string }) {
  const t = useTheme();
  const { file: a } = props;
  const [speed, setSpeed] = useVoiceSpeed();
  const words = useTranscript(a, props.said);
  const player = usePlayer(() => keptUrl(a.id), useLength(a, words.view), speed);
  const { run, error: problem } = useAction();
  const { translation, busy, error, offer } = useTranslation(
    { id: a.id, into: props.into, text: words.text ?? "" },
    words.view,
  );
  const [original, setOriginal] = useState(false);
  const shown = !original && translation;
  const started = player.plays || player.at > 0;
  return (
    // The first box keeps the second one, and its 420, inside a narrow bubble.
    <View style={{ maxWidth: "100%" }}>
      <View ref={words.view} style={{ maxWidth: 420, borderRadius: t.radius, backgroundColor: t.soft }}>
        <View
          role="group"
          aria-label={a.voice ? "Voice message" : a.name}
          style={{
            // As wide as the text below it, or 290, but never wider than the screen permits.
            width: 290,
            minWidth: "100%",
            maxWidth: "100%",
            flexDirection: "row",
            alignItems: "center",
            gap: 8,
            padding: 6,
            paddingRight: 14,
          }}
        >
          <PlayLine inside player={player} play="Play" pause="Pause" />
          {started && (
            <LineLink
              plain
              label={`${speed}x`}
              hint={`Speed: ${speed}x`}
              onPress={() => setSpeed(speeds[(speeds.indexOf(speed) + 1) % speeds.length] ?? 1)}
            />
          )}
        </View>
        {words.busy && (
          <View aria-busy style={{ paddingHorizontal: 14, paddingBottom: 10 }}>
            <T size={14} muted>
              Writing it as text
            </T>
          </View>
        )}
        {words.offer && <SpeechOffer language={words.language} />}
        {words.text === "" && (
          <View style={{ paddingHorizontal: 14, paddingBottom: 10 }}>
            <T size={14} muted>
              No words in this recording
            </T>
          </View>
        )}
        {words.text && (
          <View style={{ alignItems: "flex-start" }}>
            {!words.hidden && (
              <View aria-busy={busy || undefined} style={{ paddingTop: 2, paddingHorizontal: 14 }}>
                <T style={{ userSelect: "text" }}>{shown ? shown.body : words.text}</T>
                <View style={{ flexDirection: "row", flexWrap: "wrap", columnGap: 8 }}>
                  {translation && (
                    <TranslationLine
                      translation={translation}
                      shown={!original}
                      onPress={() => setOriginal(!original)}
                      run={run}
                    />
                  )}
                  {offer && <TranslationOffer language={offer} into={props.into} />}
                </View>
              </View>
            )}
            <Button
              small
              kind="inside"
              label={words.hidden ? "Show text" : "Hide text"}
              onPress={() => showWords(a.id, words.hidden)}
            />
          </View>
        )}
        {(player.error || words.error || error || problem) && (
          <View style={{ paddingHorizontal: 14, paddingBottom: 10 }}>
            <ErrorText text={player.error || words.error || error || problem} />
          </View>
        )}
      </View>
    </View>
  );
}

/** How a recording leaves: the sound, the sound with its words, or only the words. */
export type SendAs = "voice" | "both" | "text";

/** A file in the composer. It has an id after the upload. */
export type Pending = {
  key: string;
  file: Attachment;
  error?: string;
  /** The part that the hub has, from 0 to 1. */
  part?: number;
  /** The file of the user, for a second try. A draft on the device does not keep it. */
  data?: Blob;
};

let nextKey = 0;
// The uploads go on while the user looks at a different chat.
type Job = { end: Promise<Partial<Pending>>; stop: () => void; onPart?: (part: number) => void };
const jobs = new Map<string, Job>();

export function stopJob(key: string) {
  jobs.get(key)?.stop();
  jobs.delete(key);
}

/** Waits for the end of an upload. It fails when the hub does not have the file. */
export async function uploadedId(p: Pending): Promise<string> {
  const id = p.file.id || (await jobs.get(p.key)?.end)?.file?.id;
  if (!id) throw new Error("no file");
  return id;
}

const isLarge = (p: Pending) => p.data !== undefined && /^image\/(png|jpeg)$/.test(p.data.type);
/** True when the user can choose the quality of a photo. */
export const canShrink = (list: Pending[]) => list.some(isLarge);

/** A photo for a slow connection. The original stays when it is the smallest. */
async function smaller(data: Blob): Promise<Blob> {
  const copy = await shrink(data, 1600, { quality: 0.8, clear: true }).catch(() => data);
  return copy.size < data.size ? copy : data;
}

function startJob(p: Pending, full: boolean): Job {
  const stop = new AbortController();
  const job: Job = {
    stop: () => stop.abort(),
    end: (async () => {
      const original = p.data as Blob;
      const data = !full && isLarge(p) ? await smaller(original) : original;
      const name = data.type === original.type ? p.file.name : p.file.name.replace(/(\.[^.]*)?$/, ".jpg");
      const query = new URLSearchParams({ name });
      if (p.file.voice) {
        query.set("voice", "true");
        query.set("duration_ms", String(p.file.durationMs));
      }
      try {
        const kept = await upload(query, data, stop.signal, (part) => job.onPart?.(part));
        const mediaType = data === original ? p.file.mediaType : data.type;
        return { file: { ...p.file, ...kept, name, mediaType, size: BigInt(data.size) } };
      } catch (e) {
        return { error: errorText(e) };
      }
    })(),
  };
  jobs.set(p.key, job);
  return job;
}

/** Uploads the files that the user selects, and keeps them for the message. */
export function useUploads(start: Pending[], startFull: boolean | undefined, startUsual: boolean) {
  const [list, setList] = useState(start);
  // The user decides for one message. Before that, the network of the message does.
  const [choice, setChoice] = useState(startFull);
  const [usual, setUsual] = useState(startUsual);
  const full = choice ?? usual;
  const change = (key: string, to: Partial<Pending>) =>
    setList((old) => old.map((p) => (p.key === key ? { ...p, ...to } : p)));
  const follow = (key: string, job: Job) => {
    job.onPart = (part) => change(key, { part });
    void job.end.then((to) => {
      if (jobs.get(key) === job) change(key, to);
    });
  };
  const run = (items: Pending[], quality = full) => {
    for (const p of items) {
      stopJob(p.key);
      follow(p.key, startJob(p, quality));
    }
  };
  const [first] = useState(() => start.filter((p) => !p.file.id && !p.error));
  const resume = useRef(follow);
  useEffect(() => {
    for (const { key } of first) {
      const job = jobs.get(key);
      if (job) resume.current(key, job);
    }
  }, [first]);
  const add = (chosen: { name: string; type: string; data: Blob }[], voiceMs?: number) => {
    const items = chosen.map(({ name, type, data }) => ({
      key: `${++nextKey}`,
      data,
      file: create(AttachmentSchema, {
        name,
        mediaType: type,
        size: BigInt(data.size),
        voice: voiceMs !== undefined,
        durationMs: Math.round(voiceMs ?? 0),
      }),
    }));
    setList((old) => [...old, ...items]);
    run(items);
  };
  /** Starts again from the files of the user. */
  const again = (some: Pending[], quality = full) => {
    const items = some.map((p): Pending => {
      const { name, type } = p.data instanceof File ? p.data : { name: p.file.name, type: p.file.mediaType };
      const size = BigInt(p.data?.size ?? 0);
      return { key: p.key, data: p.data, file: { ...p.file, id: "", name, mediaType: type, size } };
    });
    setList((old) => old.map((p) => items.find((x) => x.key === p.key) ?? p));
    run(items, quality);
  };
  return {
    list,
    setList,
    addFiles: (chosen: FileList | File[] | null) =>
      add([...(chosen ?? [])].map((f) => ({ name: f.name, type: f.type, data: f }))),
    addVoice: (data: Blob, ms: number) => {
      const type = data.type.split(";")[0] || "audio/webm";
      add([{ name: `voice.${type.split("/")[1]}`, type, data }], ms);
    },
    remove: (key: string) => {
      stopJob(key);
      setList((old) => old.filter((p) => p.key !== key));
    },
    retry: (p: Pending) => again([p]),
    /** Stops the uploads that did not end. The user can start them again. */
    stop: () => {
      for (const p of list) if (!p.file.id) jobs.get(p.key)?.stop();
    },
    full,
    setQuality: (on: boolean) => {
      setChoice(on);
      again(list.filter(isLarge), on);
    },
    /** The message goes to a network with this quality. */
    follow: (on: boolean) => {
      if (on === usual) return;
      setUsual(on);
      if (choice === undefined) again(list.filter(isLarge), on);
    },
    /** Forgets the files after they left. */
    clear: () => {
      for (const p of list) stopJob(p.key);
      setList([]);
      setChoice(undefined);
    },
  };
}

/** The upload of one file. A new file takes the place of the old one. */
export function useOneUpload() {
  const { list, clear, retry, addFiles, addVoice } = useUploads([], undefined, false);
  const file = list.at(-1);
  return {
    file,
    select: (files: FileList | null) => {
      clear();
      addFiles(files);
    },
    record: (data: Blob, ms: number) => {
      clear();
      addVoice(data, ms);
    },
    retry: () => file && retry(file),
    clear,
  };
}

/** The part of all these files that the hub has, in percent. */
export function percent(list: Pending[]): number {
  const all = list.reduce((n, p) => n + Number(p.file.size), 0);
  const there = list.reduce((n, p) => n + Number(p.file.size) * (p.file.id ? 1 : (p.part ?? 0)), 0);
  return all > 0 ? Math.floor((100 * there) / all) : 0;
}

/** Opens the file window of the browser. The phone apps do not have it yet. */
export const canPickFiles = Platform.OS === "web";

export function pickFiles(
  onPick: (files: FileList | null) => void,
  how: {
    /** The types that the user can select. */
    only?: string;
    many?: boolean;
    /** Opens the camera of a phone. */
    camera?: boolean;
  } = {},
) {
  const input = document.createElement("input");
  input.type = "file";
  input.multiple = how.many ?? false;
  input.accept = how.only ?? "";
  if (how.camera) input.setAttribute("capture", "environment");
  input.onchange = () => onPick(input.files);
  openChooser(input);
}

/** The files that leave with the next message. */
export function PendingFiles(props: {
  list: Pending[];
  /** Uses one row for each file. */
  large?: boolean;
  onRemove: (key: string) => void;
  onRetry: (p: Pending) => void;
}) {
  const { large } = props;
  if (props.list.length === 0) return null;
  return (
    <View
      role="list"
      aria-label="Files"
      style={{
        flexDirection: large ? "column" : "row",
        flexWrap: large ? "nowrap" : "wrap",
        gap: 8,
        padding: large ? 0 : 10,
      }}
    >
      {props.list.map((p) => (
        <View key={p.key} role="listitem">
          <MediaCard
            size={large ? "wide" : "fit"}
            danger={Boolean(p.error)}
            right={
              <>
                {p.error && p.data && (
                  <IconButton
                    label={`Upload ${p.file.name} again`}
                    icon={Redo}
                    onPress={() => props.onRetry(p)}
                  />
                )}
                <IconButton
                  label={`Remove ${p.file.name}`}
                  icon={Close}
                  onPress={() => props.onRemove(p.key)}
                />
              </>
            }
          >
            <PendingLine pending={p} />
          </MediaCard>
        </View>
      ))}
    </View>
  );
}

/** The picture, the name, and the size of a file, or its progress. */
export function PendingLine(props: {
  pending: Pending;
  /** The progress shows in a different place. */
  noProgress?: boolean;
}) {
  const { file: a, error, part = 0 } = props.pending;
  const about = a.voice ? lengthText(a.durationMs) : undefined;
  return (
    <FileLine
      file={a}
      danger={Boolean(error)}
      note={error ?? (a.id || props.noProgress ? about : `Uploading, ${Math.floor(part * 100)}%`)}
    />
  );
}

export const canRecord = () =>
  typeof MediaRecorder !== "undefined" && Boolean(globalThis.navigator?.mediaDevices?.getUserMedia);

/** Records the microphone until the user stops. */
export function Recorder(props: { onDone: (data?: Blob, ms?: number) => void }) {
  const t = useTheme();
  const [ms, setMs] = useState(0);
  const [error, setError] = useState("");
  const recorder = useRef<MediaRecorder>(null);
  const keep = useRef(false);
  const done = useRef(props.onDone);
  done.current = props.onDone;
  useEffect(() => {
    let timer: ReturnType<typeof setInterval>;
    let open = true;
    let stream: MediaStream | undefined;
    const stopAll = () => {
      clearInterval(timer);
      for (const track of stream?.getTracks() ?? []) track.stop();
    };
    navigator.mediaDevices.getUserMedia({ audio: true }).then(
      (s) => {
        stream = s;
        if (!open) return stopAll();
        const chunks: Blob[] = [];
        const r = new MediaRecorder(s);
        const start = Date.now();
        r.ondataavailable = (e) => chunks.push(e.data);
        r.onstop = () => {
          stopAll();
          if (keep.current) done.current(new Blob(chunks, { type: r.mimeType }), Date.now() - start);
        };
        r.start();
        recorder.current = r;
        timer = setInterval(() => setMs(Date.now() - start), 200);
      },
      () => setError("Tutti cannot use the microphone. Permit it in the browser."),
    );
    return () => {
      open = false;
      if (recorder.current?.state === "recording") recorder.current.stop();
      else stopAll();
    };
  }, []);
  return (
    <View
      role="group"
      aria-label="Recording"
      style={{ flexDirection: "row", alignItems: "center", gap: 10, padding: 8 }}
    >
      <Mic color={error ? t.muted : t.ink} />
      <View style={{ flex: 1 }}>
        {error ? <ErrorText text={error} /> : <T>Recording, {lengthText(ms)}</T>}
      </View>
      <IconButton label="Cancel the recording" icon={Close} onPress={() => props.onDone()} />
      {!error && (
        <IconButton
          solid
          round
          label="Stop the recording"
          icon={Stop}
          disabled={ms === 0}
          onPress={() => {
            keep.current = true;
            recorder.current?.stop();
          }}
        />
      )}
    </View>
  );
}

/** The recording of the user before it leaves. */
export function OwnRecording(props: {
  pending: Pending;
  onAgain: () => void;
  onDelete: () => void;
  onRetry: () => void;
}) {
  const { data, file, error } = props.pending;
  const url = useRef("");
  useEffect(() => () => URL.revokeObjectURL(url.current), []);
  const address = async () => {
    if (!data) return keptUrl(file.id);
    url.current = URL.createObjectURL(data);
    return url.current;
  };
  const player = usePlayer(address, file.durationMs, 1);
  return (
    <View>
      <View
        role="group"
        aria-label="Your recording"
        style={{ flexDirection: "row", alignItems: "center", gap: 8, padding: 6 }}
      >
        <PlayLine player={player} play="Play your recording" pause="Pause your recording" />
        <IconButton label="Record again" icon={Mic} onPress={props.onAgain} />
        <IconButton label="Delete the recording" icon={Close} onPress={props.onDelete} />
      </View>
      {error && (
        <View style={{ flexDirection: "row", alignItems: "center", paddingLeft: 14, paddingRight: 6 }}>
          <View style={{ flex: 1 }}>
            <ErrorText text={error} />
          </View>
          {data && <IconButton label="Upload the recording again" icon={Redo} onPress={props.onRetry} />}
        </View>
      )}
      <ErrorText text={player.error} />
    </View>
  );
}
