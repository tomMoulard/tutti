import { type ComponentRef, type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View, type ViewStyle } from "react-native";
import { AskPanel, canAsk, type Turn } from "./AskFile";
import { errorText } from "./api";
import { useBack } from "./back";
import { AlbumContext, aboutMessage, Cover, isSound, isVideo, save, type ViewerActions } from "./files";
import { type Attachment, type Message, ViewerAction } from "./gen/tutti/v1/tutti_pb";
import { Bot, Chats, Download, Forward, More, PlayOver, Reply } from "./icons";
import { ActionSheet, Button, ErrorText, FullScreen, Header, IconButton, Net, Row, T, Thumb } from "./kit";
import { longPages } from "./Preview";
import { usePrefs } from "./prefs";
import { Stage } from "./Stage";
import { useTheme } from "./theme";
import { playOrPause, skip, VideoBar } from "./VideoBar";
import { atRest, type Size, type Zoom, zoomed } from "./zoom";

/** How far a key moves the pages of a PDF, in heights of the screen. */
const pageKeys: Record<string, number> = {
  ArrowDown: 0.1,
  ArrowUp: -0.1,
  PageDown: 0.9,
  PageUp: -0.9,
  " ": 0.9,
};

type Picture = { file: Attachment; message: Message };

/** Shows the files of these messages on the complete screen, one after the other. */
export function Album(props: {
  messages: Message[];
  /** Goes from a file to its message. */
  onShow?: (m: Message) => void;
  children: ReactNode;
}) {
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
  const { onShow } = props;
  return (
    <AlbumContext.Provider value={album}>
      {props.children}
      {viewer && (
        <Viewer
          pictures={pictures}
          at={at}
          setOpen={setOpen}
          onShow={onShow && (() => onShow(message))}
          {...viewer}
        />
      )}
    </AlbumContext.Provider>
  );
}

/** The space above and below a file on a large screen. */
const largeSpace = 125;

/** The middle of a file, for the keys that change its size. */
const middle = { x: 0, y: 0 };

function Viewer(
  props: ViewerActions & {
    pictures: Picture[];
    at: number;
    setOpen: (id?: string) => void;
    onShow?: () => void;
  },
) {
  const t = useTheme();
  const { askPlace } = usePrefs();
  const { width, height } = useWindowDimensions();
  const phone = width < 600;
  const { pictures, at } = props;
  const thumb = useRef<ComponentRef<typeof View>>(null);
  const [error, setError] = useState("");
  const [asks, setAsks] = useState(false);
  // The questions about each file, until the viewer closes.
  const [turns, setTurns] = useState<Record<string, Turn[]>>({});
  const [bare, setBare] = useState(false);
  const [menu, setMenu] = useState(false);
  const [sized, setSized] = useState<{ id: string; zoom: Zoom }>();
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const pages = useRef<ComponentRef<typeof ScrollView>>(null);
  const [size, setSize] = useState<Size>({ width: 0, height: 0 });
  // The same space above and below keeps the file in the middle, so it stays there without the buttons.
  const [top, setTop] = useState(0);
  const [bottom, setBottom] = useState(0);
  const space = Math.max(top, bottom, phone || height < 640 ? 0 : largeSpace);
  const a = pictures[at]?.file;
  // Each file starts in its own size.
  const zoom = sized && sized.id === a?.id ? sized.zoom : atRest;
  const setZoom = (zoom: Zoom) => a && setSized({ id: a.id, zoom });
  const zoomBy = (by: number) => setZoom(zoomed(zoom, zoom.scale * by, middle, size));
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
  const flip = () => setBare(!bare);
  const asking = asks && a !== undefined && canAsk(a);
  const hideQuestions = () => setAsks(false);
  // One step back closes only what is newest on the screen.
  const inside = bare ? flip : asking ? hideQuestions : undefined;
  useBack(inside);
  /** Tells if the pages took the key. */
  const scrolled = (key: string) => {
    const by = pageKeys[key];
    const el = longPages(pages.current);
    if (!by || !el) return false;
    el.scrollBy(0, by * el.clientHeight);
    return true;
  };
  const keys: Record<string, () => void> = {
    Enter: flip,
    h: flip,
    " ": () => (video ? playOrPause(video) : flip()),
    m: () => setMenu(true),
    "+": () => zoomBy(1.5),
    "=": () => zoomBy(1.5),
    "-": () => zoomBy(1 / 1.5),
    j: () => video && skip(video, -10),
    l: () => video && skip(video, 10),
  };
  useEffect(() => {
    if (typeof document === "undefined") return;
    const onKey = (e: KeyboardEvent) => {
      // The arrows move the time of a video, and the cursor of a text.
      if (e.target instanceof HTMLElement && e.target.matches("video, input, textarea")) return;
      const onButton = e.target instanceof HTMLElement && e.target.matches("button, [role=button]");
      if (menu || !a || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === "ArrowRight") return go(1);
      if (e.key === "ArrowLeft") return go(-1);
      if (onButton && (e.key === "Enter" || e.key === " ")) return;
      if (scrolled(e.key)) return e.preventDefault();
      const does = keys[e.key];
      if (!does) return;
      e.preventDefault();
      does();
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
  const forward =
    onForward &&
    (() => {
      close();
      onForward();
    });
  const download = () => {
    setError("");
    void save(a, askPlace).catch((e) => setError(errorText(e)));
  };
  const ask = canAsk(a) && !pictures[at]?.message.authorDeleted && (
    <Button
      kind="light"
      space="roomy"
      icon={Bot}
      iconSize={18}
      label="Ask"
      hint="Ask about this file"
      wide={phone}
      expanded={asks}
      onPress={() => setAsks(!asks)}
    />
  );
  const answer = onReply && (
    <Button space="roomy" label="Reply with this" wide={phone} onPress={() => reply()} />
  );
  const panel = asking && (
    <AskPanel
      key={a.id}
      file={a}
      others={pictures.map((p) => p.file).filter((f) => f.id !== a.id)}
      to={props.to}
      turns={turns[a.id] ?? []}
      onTurn={(turn) => setTurns((old) => ({ ...old, [a.id]: [...(old[a.id] ?? []), turn] }))}
      onDraft={onReply && reply}
      onClose={hideQuestions}
    />
  );
  const { onShow } = props;
  const show =
    onShow &&
    (() => {
      close();
      onShow();
    });
  const actions = [
    forward && { title: "Forward", icon: Forward, run: forward },
    onReply && { title: "Reply with this", icon: Reply, run: () => reply() },
    { title: "Download", icon: Download, run: download },
    show && { title: "Show in the chat", icon: Chats, run: show },
  ].filter((x) => x !== undefined);
  const gestures: Partial<Record<ViewerAction, () => void>> = {
    [ViewerAction.BUTTONS]: flip,
    [ViewerAction.CLOSE]: close,
    [ViewerAction.MENU]: () => setMenu(true),
    [ViewerAction.DOWNLOAD]: download,
    [ViewerAction.FORWARD]: forward,
    [ViewerAction.REPLY]: onReply && (() => reply()),
  };
  const beside = width >= 1000;
  return (
    <FullScreen title={a.name} onClose={inside ?? close}>
      <View style={{ flex: 1, flexDirection: "row" }}>
        {/* The file keeps its place below a panel that covers it. */}
        <View style={{ flex: 1, minWidth: 0, display: panel && !beside && !bare ? "none" : "flex" }}>
          <Stage
            files={pictures.map((p) => p.file)}
            at={at}
            bare={bare}
            space={space}
            size={size}
            onSize={setSize}
            zoom={zoom}
            onZoom={setZoom}
            video={video}
            onVideo={setVideo}
            pages={pages}
            go={go}
            onAction={(action) => gestures[action]?.()}
          />
          {bare && <ShowButtons onPress={flip} />}
          <Over edge="top" hidden={bare} onHeight={setTop}>
            <Header
              title={a.name}
              start={phone ? 4 : 16}
              onBack={close}
              below={
                <Row gap={6} wrap={false}>
                  {props.network !== "" && <Net network={props.network} />}
                  <T size={13} muted lines={1} style={{ flexShrink: 1 }}>
                    {props.from}
                  </T>
                </Row>
              }
            >
              {forward && <IconButton label="Forward" icon={Forward} onPress={forward} />}
              <IconButton label="Download" icon={Download} onPress={download} />
              {!phone && ask}
              {!phone && answer}
            </Header>
            {error !== "" && (
              <View style={{ padding: 12, backgroundColor: t.surface }}>
                <ErrorText text={error} />
              </View>
            )}
          </Over>
          <Over edge="bottom" hidden={bare} onHeight={setBottom}>
            {(pictures.length > 1 || phone || video) && (
              <View style={{ borderTopWidth: 1, borderColor: t.line, backgroundColor: t.surface }}>
                {video && <VideoBar key={a.id} video={video} />}
                {phone && (ask || answer) && (
                  <View
                    style={{ flexDirection: "row", gap: 8, padding: 16, paddingTop: 12, paddingBottom: 0 }}
                  >
                    {ask && <View style={{ flex: 1 }}>{ask}</View>}
                    {answer && <View style={{ flex: 1 }}>{answer}</View>}
                  </View>
                )}
                {pictures.length > 1 ? (
                  <ScrollView
                    horizontal
                    style={{ flexGrow: 0 }}
                    contentContainerStyle={{
                      gap: phone ? 8 : 10,
                      paddingHorizontal: 16,
                      paddingTop: 12,
                      // A phone has the bar of its system here.
                      paddingBottom: phone ? 34 : 14,
                      flexGrow: 1,
                      justifyContent: "center",
                    }}
                  >
                    {pictures.map(({ file }) => (
                      <Thumb
                        key={file.id}
                        ref={file.id === a.id ? thumb : undefined}
                        label={`Open ${file.name}`}
                        on={file.id === a.id}
                        onPress={() => props.setOpen(file.id)}
                      >
                        <Cover file={file} />
                        {isVideo(file) && <VideoSign />}
                      </Thumb>
                    ))}
                  </ScrollView>
                ) : (
                  <View style={{ height: 34 }} />
                )}
              </View>
            )}
          </Over>
        </View>
        {panel && (
          <View
            style={{
              // It keeps the question that the user writes.
              display: bare ? "none" : "flex",
              width: beside ? 380 : "100%",
              borderLeftWidth: beside ? 1 : 0,
              borderColor: t.line,
            }}
          >
            {panel}
          </View>
        )}
      </View>
      {menu && <ActionSheet title="All actions" actions={actions} onClose={() => setMenu(false)} />}
    </FullScreen>
  );
}

/** The buttons above or below the file. Hidden, they keep their height, and the keyboard passes them. */
function Over(props: {
  edge: "top" | "bottom";
  hidden: boolean;
  onHeight: (height: number) => void;
  children: ReactNode;
}) {
  const { hidden } = props;
  return (
    <View
      onLayout={(e) => props.onHeight(e.nativeEvent.layout.height)}
      style={[
        { position: "absolute", left: 0, right: 0, [props.edge]: 0, opacity: hidden ? 0 : 1 },
        {
          visibility: hidden ? "hidden" : "visible",
          transitionProperty: "opacity, visibility",
          transitionDuration: "160ms",
        } as ViewStyle,
      ]}
    >
      {props.children}
    </View>
  );
}

/** The way back for a keyboard and a screen reader. For the eye, the file is alone. */
const ShowButtons = (props: { onPress: () => void }) => (
  <View style={{ position: "absolute", top: 0, left: 0, zIndex: 1, opacity: 0 }}>
    <IconButton label="Show the buttons" icon={More} onPress={props.onPress} />
  </View>
);

/** Tells that a small picture is a video. */
function VideoSign() {
  const t = useTheme();
  return (
    <View style={{ position: "absolute", inset: 0, alignItems: "center", justifyContent: "center" }}>
      <PlayOver size={22} color={t.ink} />
    </View>
  );
}
