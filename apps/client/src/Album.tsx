import {
  type ComponentRef,
  createElement,
  type ReactNode,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  Animated,
  Image,
  Modal,
  PanResponder,
  Pressable,
  ScrollView,
  useWindowDimensions,
  View,
  type ViewStyle,
} from "react-native";
import { AskPanel, canAsk, type Turn } from "./AskFile";
import { errorText } from "./api";
import {
  AlbumContext,
  aboutMessage,
  Cover,
  isPdf,
  isPhoto,
  isSound,
  isVideo,
  save,
  useFileUrl,
  type ViewerActions,
} from "./files";
import type { Attachment, Message } from "./gen/tutti/v1/tutti_pb";
import { Back, Bot, Download, Forward } from "./icons";
import { NoPreview, PdfPages } from "./Preview";
import { usePrefs } from "./prefs";
import { takeMoves } from "./Swipe";
import { useTheme } from "./theme";
import { Button, ErrorText, IconButton, Net, T } from "./ui";

type Picture = { file: Attachment; message: Message };

/** Shows the files of these messages on the complete screen, one after the other. */
export function Album(props: { messages: Message[]; children: ReactNode }) {
  const [open, setOpen] = useState<string>();
  const actions = useRef(new Map<string, ViewerActions>()).current;
  const album = useMemo(() => ({ actions, open: setOpen }), [actions]);
  const pictures = open
    ? props.messages.flatMap((m) =>
        m.deleted
          ? []
          : m.attachments.filter((a) => !isSound(a) && !a.once).map((file) => ({ file, message: m })),
      )
    : [];
  const at = pictures.findIndex((p) => p.file.id === open);
  const message = pictures[at]?.message;
  // A list can draw only its first messages, and the viewer also shows the others.
  const viewer = message && (actions.get(message.id) ?? aboutMessage(message));
  return (
    <AlbumContext.Provider value={album}>
      {props.children}
      {viewer && <Viewer pictures={pictures} at={at} setOpen={setOpen} {...viewer} />}
    </AlbumContext.Provider>
  );
}

function Viewer(props: ViewerActions & { pictures: Picture[]; at: number; setOpen: (id?: string) => void }) {
  const t = useTheme();
  const { width } = useWindowDimensions();
  const phone = width < 600;
  const { pictures, at } = props;
  const thumb = useRef<ComponentRef<typeof View>>(null);
  const [error, setError] = useState("");
  const [asks, setAsks] = useState(false);
  // The questions about each file, until the viewer closes.
  const [turns, setTurns] = useState<Record<string, Turn[]>>({});
  const a = pictures[at]?.file;
  const close = () => props.setOpen(undefined);
  const { onReply, onForward } = props;
  const reply = (text?: string) => {
    close();
    onReply?.(text);
  };
  const go = (by: number) => {
    const next = pictures[at + by];
    if (next) props.setOpen(next.file.id);
  };
  useEffect(() => {
    if (typeof document === "undefined") return;
    const onKey = (e: KeyboardEvent) => {
      // The arrows move the time of a video, and the cursor of a text.
      if (e.target instanceof HTMLElement && e.target.matches("video, input, textarea")) return;
      if (e.key === "ArrowRight") go(1);
      if (e.key === "ArrowLeft") go(-1);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });
  useEffect(() => {
    const el = thumb.current as unknown as HTMLElement | null;
    el?.scrollIntoView?.({ block: "nearest", inline: "center" });
    setError("");
  }, [a?.id]);
  if (!a) return null;
  const ask = canAsk(a) && (
    <Button
      kind="light"
      icon={Bot}
      label="Ask"
      hint="Ask about this file"
      wide={phone}
      open={asks}
      onPress={() => setAsks(!asks)}
    />
  );
  const answer = onReply && <Button label="Reply with this" wide={phone} onPress={() => reply()} />;
  const panel = asks && canAsk(a) && (
    <AskPanel
      key={a.id}
      file={a}
      others={pictures.map((p) => p.file).filter((f) => f.id !== a.id)}
      to={props.to}
      turns={turns[a.id] ?? []}
      onTurn={(turn) => setTurns((old) => ({ ...old, [a.id]: [...(old[a.id] ?? []), turn] }))}
      onDraft={onReply && reply}
      onClose={() => setAsks(false)}
    />
  );
  const beside = width >= 1000;
  return (
    <Modal animationType="fade" onRequestClose={close}>
      <View
        role="dialog"
        aria-label={a.name}
        style={{ flex: 1, flexDirection: "row", backgroundColor: t.panel }}
      >
        {/* The file keeps its place below a panel that covers it. */}
        <View style={{ flex: 1, minWidth: 0, display: panel && !beside ? "none" : "flex" }}>
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: phone ? 4 : 10,
              minHeight: 68,
              paddingVertical: 10,
              paddingLeft: phone ? 4 : 16,
              paddingRight: phone ? 8 : 20,
              borderBottomWidth: 1,
              borderColor: t.line,
              backgroundColor: t.surface,
            }}
          >
            <IconButton label="Back" icon={Back} onPress={close} />
            <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
              <T bold size={17} lines={1} style={{ letterSpacing: 17 * t.scale * -0.01 }}>
                {a.name}
              </T>
              <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                {props.network !== "" && <Net network={props.network} />}
                <T size={13} muted lines={1} style={{ flexShrink: 1 }}>
                  {props.from}
                </T>
              </View>
            </View>
            {onForward && (
              <IconButton
                label={phone ? "Forward" : "Send to someone else"}
                icon={Forward}
                onPress={() => {
                  close();
                  onForward();
                }}
              />
            )}
            <IconButton
              label="Download"
              icon={Download}
              onPress={() => {
                setError("");
                void save(a).catch((e) => setError(errorText(e)));
              }}
            />
            {!phone && ask}
            {!phone && answer}
          </View>
          {error !== "" && (
            <View style={{ padding: 12 }}>
              <ErrorText text={error} />
            </View>
          )}
          <Pages pictures={pictures} at={at} go={go} />
          <View
            style={{
              borderTopWidth: 1,
              borderColor: t.line,
              backgroundColor: t.surface,
              display: pictures.length > 1 || phone ? "flex" : "none",
            }}
          >
            {phone && (ask || answer) && (
              <View style={{ flexDirection: "row", gap: 8, padding: 16, paddingTop: 12, paddingBottom: 0 }}>
                {ask && <View style={{ flex: 1 }}>{ask}</View>}
                {answer && <View style={{ flex: 1 }}>{answer}</View>}
              </View>
            )}
            {pictures.length > 1 ? (
              <ScrollView
                horizontal
                style={{ flexGrow: 0 }}
                contentContainerStyle={{
                  gap: 10,
                  paddingHorizontal: 16,
                  paddingTop: 14,
                  // A phone has the bar of its system here.
                  paddingBottom: phone ? 34 : 14,
                  flexGrow: 1,
                  justifyContent: "center",
                }}
              >
                {pictures.map(({ file }) => (
                  <Pressable
                    key={file.id}
                    ref={file.id === a.id ? thumb : undefined}
                    role="button"
                    aria-label={`Open ${file.name}`}
                    onPress={() => props.setOpen(file.id)}
                    style={{
                      width: 84,
                      height: 64,
                      borderWidth: 2,
                      borderColor: file.id === a.id ? t.ink : t.line,
                      borderRadius: 12,
                      overflow: "hidden",
                      backgroundColor: t.surface,
                    }}
                  >
                    <Cover file={file} />
                  </Pressable>
                ))}
              </ScrollView>
            ) : (
              <View style={{ height: 34 }} />
            )}
          </View>
        </View>
        {panel && (
          <View
            style={{ width: beside ? 380 : "100%", borderLeftWidth: beside ? 1 : 0, borderColor: t.line }}
          >
            {panel}
          </View>
        )}
      </View>
    </Modal>
  );
}

// The browser keeps the zoom with two fingers. The moves to the side are for the pages.
const pages = { touchAction: "pan-y pinch-zoom", userSelect: "none", overflow: "hidden" } as ViewStyle;

/** False for a finger that the pages leave alone. `y` is where it went down. */
const forPages = (target: unknown, y: number) => {
  // One finger moves a large picture.
  if ((globalThis.visualViewport?.scale ?? 1) > 1.01) return false;
  if (typeof HTMLVideoElement !== "undefined" && target instanceof HTMLVideoElement) {
    // The controls of a video are at the bottom, and one of them moves the time.
    if (y > target.getBoundingClientRect().bottom - 80) return false;
  }
  return true;
};

/** The picture follows the finger, with its neighbors at the two sides. */
function Pages(props: { pictures: Picture[]; at: number; go: (by: number) => void }) {
  const t = useTheme();
  const { pictures, at } = props;
  const phone = useWindowDimensions().width < 600;
  const { swipeDistance } = usePrefs();
  const [width, setWidth] = useState(0);
  const x = useRef(new Animated.Value(0)).current;
  const element = useRef<ComponentRef<typeof View>>(null);
  const shown = useRef({ at, width: 0 });
  const slide = () =>
    Animated.timing(x, { toValue: -at * width, duration: 180, useNativeDriver: false }).start();
  useLayoutEffect(() => {
    const before = shown.current;
    shown.current = { at, width };
    // Only a neighbor is on the screen during the move.
    if (before.width === width && Math.abs(before.at - at) === 1) slide();
    else {
      x.stopAnimation();
      x.setValue(-at * width);
    }
  }, [at, width]);
  const move = (dx: number) => {
    const free = pictures[at + (dx < 0 ? 1 : -1)];
    x.setValue(-at * width + (free ? dx : dx / 4)); // The first and the last picture hold back.
  };
  const end = (dx: number, speed: number) => {
    const by = dx < 0 ? 1 : -1;
    const enough = Math.max(24, Math.min(width, 360) * swipeDistance);
    const quick = Math.abs(speed) > 0.4 && speed < 0 === dx < 0;
    if (pictures[at + by] && (Math.abs(dx) > enough || quick)) props.go(by);
    else slide();
  };
  const latest = useRef({ move, end, slide, go: props.go });
  latest.current = { move, end, slide, go: props.go };
  const before = useRef(0);
  const pan = useRef(
    PanResponder.create({
      onMoveShouldSetPanResponderCapture: (e, g) => {
        // Two fingers zoom.
        if (g.numberActiveTouches > 1 || !forPages(e.target, g.y0)) return false;
        if (Math.abs(g.dx) < 10 || Math.abs(g.dx) < 1.5 * Math.abs(g.dy)) return false;
        before.current = g.dx; // The library counts from here.
        return true;
      },
      onPanResponderTerminationRequest: () => false,
      onPanResponderMove: (_, g) => latest.current.move(before.current + g.dx),
      onPanResponderEnd: (_, g) => latest.current.end(before.current + g.dx, g.vx),
      onPanResponderTerminate: () => latest.current.slide(),
    }),
  ).current;
  useEffect(() => {
    const el = element.current as unknown as HTMLElement | null;
    if (typeof el?.addEventListener !== "function") return;
    let sum = 0;
    let done = false;
    let timer: ReturnType<typeof setTimeout>;
    // Two fingers on a trackpad. One move goes to one picture.
    const wheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaX) < 1.5 * Math.abs(e.deltaY)) return;
      e.preventDefault(); // The browser goes back to the last page with this move.
      clearTimeout(timer);
      timer = setTimeout(() => {
        sum = 0;
        done = false;
      }, 160);
      sum += e.deltaX;
      if (done || Math.abs(sum) < 60) return;
      done = true;
      latest.current.go(Math.sign(sum));
    };
    el.addEventListener("wheel", wheel, { passive: false });
    const give = takeMoves(
      el,
      (dx, dy, from, e) => Math.abs(dx) > 1.5 * Math.abs(dy) && forPages(e.target, from.clientY),
    );
    return () => {
      clearTimeout(timer);
      el.removeEventListener("wheel", wheel);
      give();
    };
  }, []);
  return (
    <View
      ref={element}
      onLayout={(e) => setWidth(e.nativeEvent.layout.width)}
      style={[{ flex: 1, backgroundColor: t.soft }, pages]}
      {...pan.panHandlers}
    >
      <Animated.View style={{ flex: 1, transform: [{ translateX: x }] }}>
        {width > 0 &&
          pictures.map(
            ({ file }, i) =>
              Math.abs(i - at) <= 1 && (
                <View
                  key={file.id}
                  aria-hidden={i !== at}
                  style={{
                    position: "absolute",
                    top: 0,
                    bottom: 0,
                    left: i * width,
                    width,
                    padding: phone ? 16 : 36,
                  }}
                >
                  {isVideo(file) ? (
                    <Player file={file} on={i === at} />
                  ) : isPhoto(file) ? (
                    <Large file={file} />
                  ) : isPdf(file) ? (
                    <PdfPages file={file} />
                  ) : (
                    <NoPreview file={file} />
                  )}
                </View>
              ),
          )}
      </Animated.View>
    </View>
  );
}

/** A video with the controls of the browser. It stops when a different page shows. */
function Player(props: { file: Attachment; on: boolean }) {
  const { url, error } = useFileUrl(props.file.id);
  const video = useRef<HTMLVideoElement>(null);
  const { on } = props;
  useEffect(() => {
    // A browser can refuse to start it. The user then presses the play button.
    if (on) video.current?.play().catch(() => undefined);
    else video.current?.pause();
  }, [on, url]);
  if (error) return <ErrorText text={error} />;
  return url
    ? createElement("video", {
        ref: video,
        src: url,
        "aria-label": props.file.name,
        controls: true,
        playsInline: true,
        style: { width: "100%", height: "100%", objectFit: "contain" },
      })
    : null;
}

function Large(props: { file: Attachment }) {
  const { url, error } = useFileUrl(props.file.id);
  if (error) return <ErrorText text={error} />;
  return url ? (
    <Image source={{ uri: url }} resizeMode="contain" style={{ flex: 1 }} aria-label={props.file.name} />
  ) : null;
}
