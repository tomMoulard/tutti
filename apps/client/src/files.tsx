import { create } from "@bufbuild/protobuf";
import {
  type ComponentRef,
  createContext,
  createElement,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { Image, Platform, Pressable, View } from "react-native";
import { api, errorText, files, isUnlocked, onLock } from "./api";
import { type Attachment, AttachmentSchema, type Message } from "./gen/tutti/v1/tutti_pb";
import { Close, Download, File as FileIcon, Mic, Pause, Play, Stop } from "./icons";
import { closePdf, drawPage, openPdf } from "./pdf";
import { useKept, usePrefs } from "./prefs";
import { savedFile, saveOpened } from "./saved";
import { saveFile } from "./shell";
import { useTheme } from "./theme";
import { dayAt } from "./time";
import { later, whenVisible } from "./translate";
import { ErrorText, IconButton, type Press, T } from "./ui";

export const maxFiles = 10;

export const isPhoto = (a: Attachment) => /^image\/(png|jpeg|gif|webp|avif)$/.test(a.mediaType);
export const isVideo = (a: Attachment) => /^video\/(mp4|webm)$/.test(a.mediaType);
export const isPdf = (a: Attachment) => a.mediaType === "application/pdf";
export const isSound = (a: Attachment) => a.voice || a.mediaType.startsWith("audio/");

export function sizeText(bytes: bigint | number): string {
  const n = Number(bytes);
  if (n < 1000) return `${n} B`;
  if (n < 1_000_000) return `${Math.round(n / 1000)} KB`;
  return `${(n / 1_000_000).toFixed(1)} MB`;
}

const kindText = (a: Attachment) =>
  isPhoto(a) ? "Photo" : (/\.([a-z0-9]{1,5})$/i.exec(a.name)?.[1]?.toUpperCase() ?? "File");

/** For example "PDF, 1.2 MB". */
export const aboutFile = (a: Attachment) =>
  [kindText(a), a.size > 0n ? sizeText(a.size) : ""].filter(Boolean).join(", ");

const length = (ms: number) => {
  const s = Math.round(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};

// An address of the browser for each file. The browser cannot load the file
// itself, because a hidden chat needs the token of the unlock.
type Urls = Map<string, Promise<string>>;
const urls: Urls = new Map();
/** The first page of each PDF, as a picture. */
const covers: Urls = new Map();
onLock(() => {
  for (const known of [urls, covers]) {
    for (const url of known.values()) url.then(URL.revokeObjectURL, () => undefined);
    known.clear();
  }
});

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

const coverUrl = (id: string) =>
  urlIn(covers, id, async () => {
    const pdf = await openPdf(await getFile(id));
    try {
      return (await drawPage(pdf, 1, 640, 900)).picture;
    } finally {
      closePdf(pdf);
    }
  });

export function useFileUrl(id: string) {
  const [state, setState] = useState<{ url?: string; error?: string }>({});
  useEffect(() => {
    let current = true;
    fileUrl(id).then(
      (url) => current && setState({ url }),
      (e) => current && setState({ error: errorText(e) }),
    );
    return () => {
      current = false;
    };
  }, [id]);
  return state;
}

export async function save(a: Attachment) {
  await saveFile(await fileUrl(a.id), a.name);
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

/** The first name of a sender. A telephone number has spaces, but no first name. */
const firstName = (name: string) => (/\p{L}/u.test(name) ? name.split(" ")[0] : name);

/** What the viewer tells about a message: who sent it, when, and where. */
export const aboutMessage = (m: Message) => ({
  from: `${m.fromMe ? "You" : m.senderName}, ${dayAt(m.sentAt)}`,
  network: m.network,
  to: m.fromMe || m.teamId ? undefined : firstName(m.senderName),
});

/** The files of a chat. Each message tells here what the viewer can do with it. */
export const AlbumContext = createContext<
  { actions: Map<string, ViewerActions>; open: (fileId: string) => void } | undefined
>(undefined);

/** The files of a message. */
export function Attachments(props: { messageId: string; list: Attachment[]; viewer: ViewerActions }) {
  const album = useContext(AlbumContext);
  const { messageId, viewer } = props;
  useEffect(() => {
    album?.actions.set(messageId, viewer);
  });
  const photos = props.list.filter(isPhoto);
  return (
    <>
      {photos.length > 0 && (
        <View
          style={{ flexDirection: "row", flexWrap: "wrap", gap: 3, borderRadius: 14, overflow: "hidden" }}
        >
          {photos.map((a) => (
            <Photo key={a.id} file={a} small={photos.length > 1} onPress={() => album?.open(a.id)} />
          ))}
        </View>
      )}
      {props.list.map((a) =>
        isPhoto(a) ? null : isSound(a) ? (
          <Sound key={a.id} file={a} />
        ) : isVideo(a) && Platform.OS === "web" ? (
          <Video key={a.id} file={a} onPress={() => album?.open(a.id)} />
        ) : (
          <FileCard key={a.id} file={a} onPress={() => album?.open(a.id)} />
        ),
      )}
    </>
  );
}

function Photo(props: { file: Attachment; small: boolean; onPress: () => void }) {
  const t = useTheme();
  const { url, error } = useFileUrl(props.file.id);
  const width = props.small ? 150 : 260;
  return (
    <Pressable
      role="button"
      aria-label={`Open ${props.file.name}`}
      onPress={props.onPress}
      style={{
        width,
        height: props.small ? 120 : 180,
        backgroundColor: t.tile,
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      {url && <Image source={{ uri: url }} resizeMode="cover" style={{ width: "100%", height: "100%" }} />}
      {error && (
        <View style={{ padding: 10 }}>
          <ErrorText text={error} />
        </View>
      )}
    </Pressable>
  );
}

/** A video in the chat. A press opens it on the complete screen, with its controls. */
function Video(props: { file: Attachment; onPress: () => void }) {
  const t = useTheme();
  const { url, error } = useFileUrl(props.file.id);
  const { autoplay } = usePrefs();
  return (
    <Pressable
      role="button"
      aria-label={`Open ${props.file.name}`}
      onPress={props.onPress}
      style={{
        width: 260,
        height: 180,
        borderRadius: 14,
        overflow: "hidden",
        backgroundColor: t.tile,
        alignItems: "center",
        justifyContent: "center",
      }}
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
          style: { position: "absolute", width: "100%", height: "100%", objectFit: "cover" },
        })}
      {error ? (
        <View style={{ padding: 10 }}>
          <ErrorText text={error} />
        </View>
      ) : (
        !autoplay && (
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
        )
      )}
    </Pressable>
  );
}

/** A file that is not a picture. A press opens it in the viewer. */
function FileCard(props: { file: Attachment; onPress: () => void }) {
  const t = useTheme();
  const { file: a } = props;
  const [error, setError] = useState("");
  return (
    <View style={{ gap: 4 }}>
      <View
        style={{
          width: 300,
          maxWidth: "100%",
          flexDirection: "row",
          alignItems: "center",
          paddingRight: 6,
          borderRadius: 14,
          borderWidth: 1,
          borderColor: t.edge,
          backgroundColor: t.surface,
        }}
      >
        <Pressable
          role="button"
          aria-label={`Open ${a.name}`}
          onPress={props.onPress}
          style={({ pressed, hovered }: Press) => ({
            flex: 1,
            minWidth: 0,
            padding: 8,
            borderRadius: 13,
            backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
          })}
        >
          <FileLine file={a} />
        </Pressable>
        <IconButton
          label={`Download ${a.name}`}
          icon={Download}
          onPress={() => {
            setError("");
            void save(a).catch((e) => setError(errorText(e)));
          }}
        />
      </View>
      <ErrorText text={error} />
    </View>
  );
}

/** A small picture of a file, with its name and its size. */
export function FileLine(props: { file: Attachment; note?: string; danger?: boolean }) {
  const t = useTheme();
  const { file: a } = props;
  return (
    <View style={{ flexShrink: 1, minWidth: 0, flexDirection: "row", alignItems: "center", gap: 12 }}>
      <View
        style={{
          width: 60,
          height: 52,
          borderRadius: 9,
          borderWidth: 1,
          borderColor: t.line,
          backgroundColor: t.panel,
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
      <Icon color={t.ink} />
    </View>
  );
}

const full = { width: "100%", height: "100%" } as const;

function PhotoCover(props: { file: Attachment }) {
  const { url } = useFileUrl(props.file.id);
  return url ? (
    <Image source={{ uri: url }} resizeMode="cover" style={full} />
  ) : (
    <NoCover file={props.file} />
  );
}

function VideoCover(props: { file: Attachment }) {
  const { url } = useFileUrl(props.file.id);
  if (!url) return <NoCover file={props.file} />;
  return createElement("video", {
    src: `${url}#t=0.001`,
    "aria-hidden": true,
    tabIndex: -1,
    playsInline: true,
    preload: "metadata",
    muted: true,
    style: { ...full, objectFit: "cover" },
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

const bars = [5, 9, 13, 8, 16, 11, 18, 12, 7, 14, 10, 16, 8, 12, 6, 10, 14, 7, 11, 5];

export const speeds = [1, 1.5, 2];
/** The speed of the voice messages on this device. */
export const useVoiceSpeed = () => useKept("voice-speed", 1);

/** The words of a recording. The hub writes them when the user looks at it. */
function useTranscript(a: Attachment) {
  const view = useRef<ComponentRef<typeof View>>(null);
  const { voiceText } = usePrefs();
  const [result, setResult] = useState<{ text?: string; error?: string }>();
  const [busy, setBusy] = useState(false);
  const ask = voiceText && a.transcript === undefined && !result;
  useEffect(() => {
    if (!ask) return;
    const stops: (() => void)[] = [];
    let gone = false;
    const job = async () => {
      try {
        const { text } = await api.transcribeFile({ fileId: a.id });
        if (!gone) setResult({ text });
      } catch (e) {
        if (!gone) setResult({ error: errorText(e) });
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
  }, [ask, a.id]);
  return { view, busy, text: voiceText ? (a.transcript ?? result?.text) : undefined, error: result?.error };
}

/** A recording, with its play button. */
function Sound(props: { file: Attachment }) {
  const t = useTheme();
  const { file: a } = props;
  const player = useRef<HTMLAudioElement>(null);
  const [at, setAt] = useState(0);
  const [total, setTotal] = useState(a.durationMs);
  const [plays, setPlays] = useState(false);
  const [error, setError] = useState("");
  const [speed, setSpeed] = useVoiceSpeed();
  const words = useTranscript(a);
  const faster = () => {
    const next = speeds[(speeds.indexOf(speed) + 1) % speeds.length] ?? 1;
    setSpeed(next);
    if (player.current) player.current.playbackRate = next;
  };
  useEffect(() => () => player.current?.pause(), []);
  const toggle = async () => {
    setError("");
    try {
      if (!player.current) {
        const p = new Audio(await fileUrl(a.id));
        p.ontimeupdate = () => setAt(p.currentTime * 1000);
        p.onloadedmetadata = () => {
          if (Number.isFinite(p.duration)) setTotal(p.duration * 1000);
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
  const Icon = plays ? Pause : Play;
  return (
    <View ref={words.view} style={{ gap: 4, maxWidth: 420 }}>
      <View
        role="group"
        aria-label={a.voice ? "Voice message" : a.name}
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          padding: 6,
          paddingRight: 14,
          borderRadius: t.radius,
          backgroundColor: t.soft,
        }}
      >
        <Pressable
          role="button"
          aria-label={plays ? "Pause" : "Play"}
          onPress={() => void toggle()}
          style={({ hovered }: Press) => ({
            width: 38,
            height: 38,
            borderRadius: 11,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: hovered ? t.hover : t.surface,
          })}
        >
          <Icon color={t.ink} />
        </Pressable>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 2.5 }}>
          {bars.map((height, i) => (
            <View
              key={i}
              style={{
                width: 3,
                height,
                borderRadius: 2,
                backgroundColor: total > 0 && at / total > i / bars.length ? t.ink : t.strong,
              }}
            />
          ))}
        </View>
        <T size={13} muted>
          {length(plays || at > 0 ? at : total)}
        </T>
        <Pressable role="button" aria-label={`Speed: ${speed}x`} onPress={faster} hitSlop={8}>
          <T size={13} weight="medium">
            {speed}x
          </T>
        </Pressable>
      </View>
      {words.busy && (
        <View aria-busy>
          <T size={14} muted>
            Writing it as text
          </T>
        </View>
      )}
      {words.text !== undefined && (
        <T size={14} muted style={{ userSelect: "text" }}>
          {words.text ? `In text: “${words.text}”` : "No words in this recording"}
        </T>
      )}
      <ErrorText text={error || (words.error ?? "")} />
    </View>
  );
}

/** A file in the composer. It has an id after the upload. */
export type Pending = { key: string; file: Attachment; error?: string };

let nextKey = 0;

/** Uploads the files that the user selects, and keeps them for the message. */
/** Gives a file to the hub, and returns its ID. */
async function uploadFile(data: Blob, query: URLSearchParams): Promise<string> {
  const answer = await files(`?${query}`, {
    method: "POST",
    body: data,
    headers: { "Content-Type": data.type || "application/octet-stream" },
  });
  return ((await answer.json()) as { id: string }).id;
}

export function useUploads(start: Pending[]) {
  const [list, setList] = useState(start);
  const add = (chosen: { name: string; type: string; size: number; data: Blob }[], voiceMs?: number) => {
    const items = chosen.map((c) => ({
      c,
      key: `${++nextKey}`,
      file: create(AttachmentSchema, {
        name: c.name,
        mediaType: c.type,
        size: BigInt(c.size),
        voice: voiceMs !== undefined,
        durationMs: Math.round(voiceMs ?? 0),
      }),
    }));
    setList((old) => [...old, ...items.map(({ key, file }) => ({ key, file }))]);
    for (const { c, key, file } of items) {
      const query = new URLSearchParams({ name: c.name });
      if (file.voice) {
        query.set("voice", "true");
        query.set("duration_ms", String(file.durationMs));
      }
      uploadFile(c.data, query).then(
        (id) => setList((old) => old.map((p) => (p.key === key ? { ...p, file: { ...p.file, id } } : p))),
        (e) => setList((old) => old.map((p) => (p.key === key ? { ...p, error: errorText(e) } : p))),
      );
    }
  };
  return {
    list,
    setList,
    ready: list.every((p) => p.file.id),
    addFiles: (chosen: FileList | File[] | null) =>
      add([...(chosen ?? [])].map((f) => ({ name: f.name, type: f.type, size: f.size, data: f }))),
    addVoice: (data: Blob, ms: number) => {
      const type = data.type.split(";")[0] || "audio/webm";
      const name = `voice.${type.split("/")[1]}`;
      add([{ name, type, size: data.size, data }], ms);
    },
    remove: (key: string) => setList((old) => old.filter((p) => p.key !== key)),
  };
}

/** Opens the file window of the browser. The phone apps do not have it yet. */
export const canPickFiles = Platform.OS === "web";

export function pickFiles(onPick: (files: FileList | null) => void, only = "", camera = false) {
  const input = document.createElement("input");
  input.type = "file";
  input.multiple = only === "";
  input.accept = only;
  if (camera) input.setAttribute("capture", "environment");
  input.onchange = () => onPick(input.files);
  input.click();
}

/** The files that leave with the next message. */
export function PendingFiles(props: { list: Pending[]; onRemove: (key: string) => void }) {
  const t = useTheme();
  if (props.list.length === 0) return null;
  return (
    <View
      role="list"
      aria-label="Files"
      style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, padding: 10 }}
    >
      {props.list.map((p) => (
        <View
          key={p.key}
          role="listitem"
          style={{
            maxWidth: 300,
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            padding: 6,
            borderRadius: 14,
            borderWidth: 1,
            borderColor: p.error ? t.danger : t.edge,
          }}
        >
          <FileLine
            file={p.file}
            danger={Boolean(p.error)}
            note={
              p.error ?? (!p.file.id ? "Uploading" : p.file.voice ? length(p.file.durationMs) : undefined)
            }
          />
          <IconButton
            label={`Remove ${p.file.name}`}
            icon={Close}
            size={36}
            onPress={() => props.onRemove(p.key)}
          />
        </View>
      ))}
    </View>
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
      <View style={{ flex: 1 }}>{error ? <ErrorText text={error} /> : <T>Recording, {length(ms)}</T>}</View>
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
