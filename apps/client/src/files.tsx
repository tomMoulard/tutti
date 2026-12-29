import { create } from "@bufbuild/protobuf";
import { type ComponentRef, createElement, useEffect, useRef, useState } from "react";
import { Image, Modal, Platform, Pressable, ScrollView, useWindowDimensions, View } from "react-native";
import { api, errorText, files, isUnlocked, onLock } from "./api";
import { type Attachment, AttachmentSchema } from "./gen/tutti/v1/tutti_pb";
import { Close, Download, File as FileIcon, Forward, Mic, Pause, Play, Reply, Stop } from "./icons";
import { useKept, usePrefs } from "./prefs";
import { savedFile, saveOpened } from "./saved";
import { saveFile } from "./shell";
import { useTheme } from "./theme";
import { later, whenVisible } from "./translate";
import { ErrorText, IconButton, type Press, T } from "./ui";

export const maxFiles = 10;

const isPhoto = (a: Attachment) => /^image\/(png|jpeg|gif|webp|avif)$/.test(a.mediaType);
const isVideo = (a: Attachment) => /^video\/(mp4|webm)$/.test(a.mediaType);
const isSound = (a: Attachment) => a.voice || a.mediaType.startsWith("audio/");

export function sizeText(bytes: bigint | number): string {
  const n = Number(bytes);
  if (n < 1000) return `${n} B`;
  if (n < 1_000_000) return `${Math.round(n / 1000)} KB`;
  return `${(n / 1_000_000).toFixed(1)} MB`;
}

const kindText = (a: Attachment) =>
  isPhoto(a) ? "Photo" : (/\.([a-z0-9]{1,5})$/i.exec(a.name)?.[1]?.toUpperCase() ?? "File");

const length = (ms: number) => {
  const s = Math.round(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};

// An address of the browser for each file. The browser cannot load the file
// itself, because a hidden chat needs the token of the unlock.
const urls = new Map<string, Promise<string>>();
onLock(() => {
  for (const url of urls.values()) url.then(URL.revokeObjectURL, () => undefined);
  urls.clear();
});

async function getFile(id: string): Promise<Blob> {
  const copy = await savedFile(id);
  if (copy) return copy;
  const secret = isUnlocked(); // It can be a file of a hidden chat.
  const file = await (await files(`/${id}`)).blob();
  if (!secret) void saveOpened(id, file).catch(() => undefined);
  return file;
}

function fileUrl(id: string): Promise<string> {
  const known = urls.get(id);
  if (known) return known;
  const url = getFile(id).then((b) => URL.createObjectURL(b));
  urls.set(id, url);
  url.catch(() => urls.delete(id)); // The next try can work.
  return url;
}

function useFileUrl(id: string) {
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

async function save(a: Attachment) {
  await saveFile(await fileUrl(a.id), a.name);
}

/** What the viewer can do with the message of the file. */
export type ViewerActions = { from: string; onForward?: () => void; onReply?: () => void };

/** The files of a message. */
export function Attachments(props: { list: Attachment[]; viewer: ViewerActions }) {
  const [open, setOpen] = useState<string>();
  const photos = props.list.filter(isPhoto);
  return (
    <>
      {photos.length > 0 && (
        <View
          style={{ flexDirection: "row", flexWrap: "wrap", gap: 3, borderRadius: 14, overflow: "hidden" }}
        >
          {photos.map((a) => (
            <Photo key={a.id} file={a} small={photos.length > 1} onPress={() => setOpen(a.id)} />
          ))}
        </View>
      )}
      {props.list.map((a) =>
        isPhoto(a) ? null : isSound(a) ? (
          <Sound key={a.id} file={a} />
        ) : isVideo(a) && Platform.OS === "web" ? (
          <Video key={a.id} file={a} />
        ) : (
          <FileCard key={a.id} file={a} />
        ),
      )}
      {open && <Viewer photos={photos} open={open} setOpen={setOpen} {...props.viewer} />}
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

/** A video, with the controls of the browser. */
function Video(props: { file: Attachment }) {
  const t = useTheme();
  const { url, error } = useFileUrl(props.file.id);
  const { autoplay } = usePrefs();
  return (
    <View style={{ gap: 4 }}>
      {url &&
        createElement("video", {
          src: url,
          "aria-label": props.file.name,
          controls: true,
          playsInline: true,
          preload: "metadata",
          autoPlay: autoplay,
          muted: autoplay, // A browser refuses a sound that nobody asked for.
          loop: autoplay,
          style: { width: 300, maxWidth: "100%", maxHeight: 360, borderRadius: t.radius, background: t.tile },
        })}
      <ErrorText text={error} />
    </View>
  );
}

function FileCard(props: { file: Attachment }) {
  const t = useTheme();
  const { file: a } = props;
  const [error, setError] = useState("");
  return (
    <View style={{ gap: 4 }}>
      <Pressable
        role="button"
        aria-label={`Save ${a.name}`}
        onPress={() => {
          setError("");
          void save(a).catch((e) => setError(errorText(e)));
        }}
        style={({ pressed, hovered }: Press) => ({
          width: 270,
          maxWidth: "100%",
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          padding: 8,
          paddingRight: 14,
          borderRadius: 14,
          borderWidth: 1,
          borderColor: t.edge,
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.surface,
        })}
      >
        <Tile />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T size={14} weight="medium" lines={1}>
            {a.name}
          </T>
          <T size={13} muted>
            {[kindText(a), a.size > 0n ? sizeText(a.size) : ""].filter(Boolean).join(", ")}
          </T>
        </View>
        <Download color={t.ink} />
      </Pressable>
      <ErrorText text={error} />
    </View>
  );
}

function Tile() {
  const t = useTheme();
  return (
    <View
      style={{
        width: 42,
        height: 42,
        borderRadius: 9,
        borderWidth: 1,
        borderColor: t.line,
        backgroundColor: t.panel,
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      <FileIcon color={t.ink} />
    </View>
  );
}

const bars = [5, 9, 13, 8, 16, 11, 18, 12, 7, 14, 10, 16, 8, 12, 6, 10, 14, 7, 11, 5];

/** A recording, with its play button. */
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

/** One photo on the complete screen. */
function Viewer(
  props: ViewerActions & { photos: Attachment[]; open: string; setOpen: (id?: string) => void },
) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { photos } = props;
  const at = Math.max(
    0,
    photos.findIndex((p) => p.id === props.open),
  );
  const a = photos[at];
  const close = () => props.setOpen(undefined);
  const then = (f?: () => void) =>
    f &&
    (() => {
      close();
      f();
    });
  const reply = then(props.onReply);
  const forward = then(props.onForward);
  useEffect(() => {
    if (typeof document === "undefined") return;
    const onKey = (e: KeyboardEvent) => {
      const by = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
      const next = photos[(at + by + photos.length) % photos.length];
      if (by && next) props.setOpen(next.id);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });
  if (!a) return null;
  return (
    <Modal animationType="fade" onRequestClose={close}>
      <View role="dialog" aria-label={a.name} style={{ flex: 1, backgroundColor: t.panel }}>
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 4,
            minHeight: 68,
            paddingLeft: 20,
            paddingRight: 12,
            borderBottomWidth: 1,
            borderColor: t.line,
            backgroundColor: t.surface,
          }}
        >
          <View style={{ flex: 1, minWidth: 0 }}>
            <T bold lines={1}>
              {a.name}
            </T>
            <T size={13} muted lines={1}>
              {props.from}
            </T>
          </View>
          {reply && <IconButton label="Reply" icon={Reply} onPress={reply} />}
          {forward && <IconButton label="Forward" icon={Forward} onPress={forward} />}
          <IconButton label="Save the file" icon={Download} onPress={() => void save(a)} />
          <IconButton label="Close" icon={Close} onPress={close} />
        </View>
        <View style={{ flex: 1, padding: phone ? 8 : 32 }}>
          <Large file={a} />
        </View>
        {photos.length > 1 && (
          <ScrollView horizontal style={{ flexGrow: 0 }} contentContainerStyle={{ gap: 8, padding: 12 }}>
            {photos.map((p) => (
              <View
                key={p.id}
                style={{
                  borderWidth: 2,
                  borderColor: p.id === a.id ? t.ink : "transparent",
                  borderRadius: 4,
                }}
              >
                <Photo file={p} small onPress={() => props.setOpen(p.id)} />
              </View>
            ))}
          </ScrollView>
        )}
      </View>
    </Modal>
  );
}

function Large(props: { file: Attachment }) {
  const { url, error } = useFileUrl(props.file.id);
  if (error) return <ErrorText text={error} />;
  return url ? (
    <Image source={{ uri: url }} resizeMode="contain" style={{ flex: 1 }} aria-label={props.file.name} />
  ) : null;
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

export function pickFiles(onPick: (files: FileList | null) => void, only = "") {
  const input = document.createElement("input");
  input.type = "file";
  input.multiple = only === "";
  input.accept = only;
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
            maxWidth: 260,
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            padding: 6,
            borderRadius: 14,
            borderWidth: 1,
            borderColor: p.error ? t.danger : t.edge,
          }}
        >
          {isPhoto(p.file) && p.file.id ? <Thumb file={p.file} /> : <Tile />}
          <View style={{ flexShrink: 1, minWidth: 0 }}>
            <T size={14} weight="medium" lines={1}>
              {p.file.voice ? "Voice message" : p.file.name}
            </T>
            <T size={13} muted={!p.error} danger={Boolean(p.error)} lines={2}>
              {p.error ??
                (!p.file.id ? "Uploading" : p.file.voice ? length(p.file.durationMs) : sizeText(p.file.size))}
            </T>
          </View>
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

function Thumb(props: { file: Attachment }) {
  const { url } = useFileUrl(props.file.id);
  return (
    <View style={{ width: 42, height: 42, borderRadius: 9, overflow: "hidden" }}>
      {url && <Image source={{ uri: url }} style={{ width: 42, height: 42 }} />}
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
