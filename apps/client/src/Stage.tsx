import {
  type ComponentRef,
  type CSSProperties,
  createElement,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  Animated,
  type GestureResponderEvent,
  Image,
  PanResponder,
  type ScrollView,
  View,
  type ViewStyle,
} from "react-native";
import { ignoreLift } from "./device";
import { isPdf, isPhoto, isVideo, useFileUrl, useOutline } from "./files";
import { type Attachment, Clear, ViewerAction } from "./gen/tutti/v1/tutti_pb";
import { ErrorText, T } from "./kit";
import { longPages, NoPreview, PdfPages } from "./Preview";
import { usePrefs } from "./prefs";
import { takeMoves } from "./Swipe";
import { useTheme } from "./theme";
import { skip } from "./VideoBar";
import { atRest, moved, type Point, type Size, type Zoom, zoomed } from "./zoom";

/** The largest width of a file while the buttons show. */
const widest = 900;

const still = { userSelect: "none", overflow: "hidden" } as ViewStyle;
const allTouches = { touchAction: "none" } as ViewStyle;
// The browser scrolls the pages of a PDF.
const notUpAndDown = { touchAction: "pan-y" } as ViewStyle;

const isSide = (dx: number, dy: number) => Math.abs(dx) > 1.5 * Math.abs(dy);

/** What the fingers do now. */
type Move =
  | { kind: "none" }
  | { kind: "side" }
  | { kind: "down" }
  | { kind: "over" }
  | { kind: "pan"; from: Zoom; top: number }
  | { kind: "pinch"; from: Zoom; distance: number; center: Point };

type Actions = {
  go: (by: number) => void;
  /** Does what a gesture asks, when it is not about the size or the time of the file. */
  onAction: (action: ViewerAction) => void;
};

/**
 * The open file, with its neighbors at the two sides. It follows the fingers:
 * they change the file, close it, make it larger, or go back and on in a video.
 */
export function Stage(
  props: Actions & {
    files: Attachment[];
    at: number;
    /** The buttons are hidden, and the file has the complete screen. */
    bare: boolean;
    /** The space above and below the file, where the buttons are. */
    space: number;
    /** The size of this part of the screen, which it measures. */
    size: Size;
    onSize: (size: Size) => void;
    zoom: Zoom;
    onZoom: (zoom: Zoom) => void;
    video: HTMLVideoElement | null;
    /** Gets the player of the open file. */
    onVideo: (video: HTMLVideoElement | null) => void;
    /** Gets the pages of the open file, when it is a PDF. */
    pages: RefObject<ComponentRef<typeof ScrollView> | null>;
  },
) {
  const t = useTheme();
  const { files, at, bare, size, zoom, pages } = props;
  const { onViewer, swipeDistance, times } = usePrefs();
  const { width } = size;
  const x = useRef(new Animated.Value(0)).current;
  const y = useRef(new Animated.Value(0)).current;
  const element = useRef<ComponentRef<typeof View>>(null);
  const shown = useRef({ at, width: 0 });
  const [skipped, setSkipped] = useState<{ by: number }>();
  const open = files[at];
  const space = bare ? 0 : props.space;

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
  useEffect(() => {
    if (!skipped) return;
    const timer = setTimeout(() => setSkipped(undefined), 700);
    return () => clearTimeout(timer);
  }, [skipped]);

  const moveSide = (dx: number) => {
    const free = files[at + (dx < 0 ? 1 : -1)];
    x.setValue(-at * width + (free ? dx : dx / 4)); // The first and the last file hold back.
  };
  const endSide = (dx: number, speed: number) => {
    const by = dx < 0 ? 1 : -1;
    const enough = Math.max(24, Math.min(width, 360) * swipeDistance);
    const quick = Math.abs(speed) > 0.4 && speed < 0 === dx < 0;
    if (files[at + by] && (Math.abs(dx) > enough || quick)) props.go(by);
    else slide();
  };
  const endDown = (dy: number) => {
    if (dy > 90) props.onAction(onViewer.down);
    Animated.timing(y, { toValue: 0, duration: 180, useNativeDriver: false }).start();
  };
  /** A place of the screen, counted from the middle of the file. */
  const fromMiddle = (pageX: number, pageY: number): Point => {
    const box = (element.current as unknown as HTMLElement).getBoundingClientRect();
    return { x: pageX - box.left - box.width / 2, y: pageY - box.top - box.height / 2 };
  };
  const act = (action: ViewerAction, point: Point) => {
    if (action === ViewerAction.ZOOM)
      return props.onZoom(zoom.scale > 1 ? atRest : zoomed(zoom, 2.5, point, size));
    if (action !== ViewerAction.SKIP) return props.onAction(action);
    const by = point.x < 0 ? -10 : 10;
    if (props.video) skip(props.video, by);
    setSkipped({ by });
  };
  const doubleTap = (point: Point) =>
    open && act(isVideo(open) ? onViewer.doubleVideo : onViewer.doublePhoto, point);

  /** The element with the pages of a PDF, when the open file is one. */
  const scroller = () => pages.current as unknown as HTMLElement | null;
  /** True while a move up or down is for the pages of a PDF. */
  const scrolls = () => zoom.scale === 1 && longPages(pages.current) !== undefined;
  /** Moves a large file. At its edge, the pages of a PDF scroll from `top`. */
  const pan = (from: Zoom, top: number, by: Point) => {
    const next = moved(from, by, size);
    props.onZoom(next);
    const el = scroller();
    if (el) el.scrollTop = top + (next.y - from.y - by.y) / from.scale;
  };

  const move = useRef<Move>({ kind: "none" });
  const holds = useRef<ReturnType<typeof setTimeout>>(undefined);
  const firstTap = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(
    () => () => {
      clearTimeout(holds.current);
      clearTimeout(firstTap.current);
    },
    [],
  );
  const start = () => {
    move.current = { kind: "none" };
    (element.current as unknown as HTMLElement).focus({ preventScroll: true });
    clearTimeout(holds.current);
    holds.current = setTimeout(() => {
      if (move.current.kind !== "none") return;
      move.current = { kind: "over" };
      ignoreLift();
      props.onAction(onViewer.hold);
    }, times.hold);
  };
  const follow = (e: GestureResponderEvent, dx: number, dy: number) => {
    const [a, b] = e.nativeEvent.touches;
    const now = move.current;
    if (a && b) {
      clearTimeout(holds.current);
      if (!onViewer.zoom) {
        move.current = { kind: "over" };
        return slide();
      }
      const distance = Math.hypot(a.pageX - b.pageX, a.pageY - b.pageY);
      const center = fromMiddle((a.pageX + b.pageX) / 2, (a.pageY + b.pageY) / 2);
      if (now.kind !== "pinch") {
        move.current = { kind: "pinch", from: zoom, distance, center };
        slide();
        return;
      }
      const by = { x: center.x - now.center.x, y: center.y - now.center.y };
      const scale = (now.from.scale * distance) / Math.max(now.distance, 1);
      props.onZoom(moved(zoomed(now.from, scale, now.center, size), by, size));
      return;
    }
    if (now.kind === "none" && Math.hypot(dx, dy) > 10) {
      clearTimeout(holds.current);
      const closes = dy > 0 && onViewer.down !== ViewerAction.NONE && !scrolls();
      if (zoom.scale > 1) move.current = { kind: "pan", from: zoom, top: scroller()?.scrollTop ?? 0 };
      else if (isSide(dx, dy)) move.current = { kind: onViewer.side ? "side" : "over" };
      else move.current = { kind: closes ? "down" : "over" };
    }
    if (move.current.kind === "side") moveSide(dx);
    if (move.current.kind === "down") y.setValue(Math.max(0, dy));
    if (move.current.kind === "pan") pan(move.current.from, move.current.top, { x: dx, y: dy });
  };
  const end = (e: GestureResponderEvent, dx: number, dy: number, speed: number) => {
    clearTimeout(holds.current);
    const { kind } = move.current;
    if (kind === "side") endSide(dx, speed);
    if (kind === "down") endDown(dy);
    if (kind === "pinch" && zoom.scale < 1.05) props.onZoom(atRest);
    if (kind !== "none") return;
    const point = fromMiddle(e.nativeEvent.pageX, e.nativeEvent.pageY);
    if (firstTap.current) {
      clearTimeout(firstTap.current);
      firstTap.current = undefined;
      return doubleTap(point);
    }
    // One press waits, because it can be the first one of two.
    firstTap.current = setTimeout(() => {
      firstTap.current = undefined;
      latest.current.onAction(onViewer.tap);
    }, times.tap);
  };
  const wheel = (e: WheelEvent) => {
    if (e.ctrlKey && onViewer.zoom) {
      const next = zoomed(
        zoom,
        zoom.scale * Math.exp(-e.deltaY / 100),
        fromMiddle(e.clientX, e.clientY),
        size,
      );
      props.onZoom(next.scale < 1.05 ? atRest : next);
    } else if (zoom.scale > 1) pan(zoom, scroller()?.scrollTop ?? 0, { x: -e.deltaX, y: -e.deltaY });
    else return false;
    return true;
  };

  const calls = {
    ...props,
    onViewer,
    scrolls,
    start,
    follow,
    end,
    wheel,
    stop: () => {
      clearTimeout(holds.current);
      slide();
      endDown(0);
    },
  };
  const latest = useRef(calls);
  latest.current = calls;
  const fingers = useRef(
    PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: () => latest.current.start(),
      onPanResponderMove: (e, g) => latest.current.follow(e, g.dx, g.dy),
      onPanResponderRelease: (e, g) => latest.current.end(e, g.dx, g.dy, g.vx),
      onPanResponderTerminate: () => latest.current.stop(),
    }),
  ).current;
  useEffect(() => {
    const el = element.current as unknown as HTMLElement | null;
    if (typeof el?.addEventListener !== "function") return;
    let sum = 0;
    let done = false;
    let timer: ReturnType<typeof setTimeout>;
    // Two fingers on a trackpad. One move goes to one file.
    const onWheel = (e: WheelEvent) => {
      if (latest.current.wheel(e)) return e.preventDefault();
      if (e.ctrlKey || !isSide(e.deltaX, e.deltaY)) return;
      e.preventDefault(); // The browser goes back to the last page with this move.
      clearTimeout(timer);
      timer = setTimeout(() => {
        sum = 0;
        done = false;
      }, 160);
      sum += e.deltaX;
      if (!latest.current.onViewer.side) return;
      if (done || Math.abs(sum) < 60) return;
      done = true;
      latest.current.go(Math.sign(sum));
    };
    // The right button of a mouse does the same as a long press.
    const onContextMenu = (e: MouseEvent) => {
      e.preventDefault();
      latest.current.onAction(latest.current.onViewer.hold);
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("contextmenu", onContextMenu);
    const give = takeMoves(el, (dx, dy) => isSide(dx, dy) || !latest.current.scrolls());
    return () => {
      clearTimeout(timer);
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("contextmenu", onContextMenu);
      give();
    };
  }, []);

  // Black is the best place for a picture, but a dark picture without a background disappears there.
  const empty = open?.clear === Clear.DARK ? "#FFFFFF" : "#000000";
  return (
    <View
      ref={element}
      role="group"
      tabIndex={0}
      aria-label={
        onViewer.tap === ViewerAction.BUTTONS
          ? `${open?.name}. Select to ${bare ? "show" : "hide"} the buttons`
          : open?.name
      }
      onLayout={(e) => props.onSize(e.nativeEvent.layout)}
      style={[
        { flex: 1, backgroundColor: bare ? empty : t.soft, outlineOffset: -4 },
        still,
        open && isPdf(open) && zoom.scale === 1 ? notUpAndDown : allTouches,
      ]}
      {...fingers.panHandlers}
    >
      <Animated.View style={{ flex: 1, transform: [{ translateX: x }, { translateY: y }] }}>
        {width > 0 &&
          files.map(
            (file, i) =>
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
                    alignItems: "center",
                    ...(i === at && {
                      transform: [{ translateX: zoom.x }, { translateY: zoom.y }, { scale: zoom.scale }],
                    }),
                  }}
                >
                  {isPdf(file) ? (
                    <PdfPages
                      ref={i === at ? pages : undefined}
                      file={file}
                      widest={bare ? width : widest}
                      space={space}
                    />
                  ) : (
                    <View
                      style={{
                        flex: 1,
                        width: "100%",
                        maxWidth: bare ? undefined : widest,
                        paddingVertical: space,
                      }}
                    >
                      {isVideo(file) ? (
                        <Player file={file} on={i === at} bare={bare} onVideo={props.onVideo} />
                      ) : isPhoto(file) ? (
                        <Large file={file} bare={bare} />
                      ) : (
                        <NoPreview file={file} />
                      )}
                    </View>
                  )}
                </View>
              ),
          )}
      </Animated.View>
      {skipped && <Skipped by={skipped.by} />}
    </View>
  );
}

/** Tells a jump in a video, on the side of the finger. */
function Skipped(props: { by: number }) {
  return (
    <View
      role="status"
      style={{
        position: "absolute",
        top: "50%",
        [props.by < 0 ? "left" : "right"]: 24,
        marginTop: -20,
        paddingHorizontal: 14,
        height: 40,
        justifyContent: "center",
        borderRadius: 20,
        backgroundColor: "rgba(0, 0, 0, 0.7)",
        pointerEvents: "none",
      }}
    >
      <T size={14} weight="medium" color="#FFFFFF">
        {props.by < 0 ? "10 seconds back" : "10 seconds on"}
      </T>
    </View>
  );
}

/** A video. Its controls are in the bar below it. It stops when a different file shows. */
function Player(props: {
  file: Attachment;
  on: boolean;
  bare: boolean;
  onVideo: (video: HTMLVideoElement | null) => void;
}) {
  const { url, error } = useFileUrl(props.file.id);
  const video = useRef<HTMLVideoElement>(null);
  const outline = useOutline(props.file.clear);
  const { on, onVideo } = props;
  useEffect(() => {
    if (!on) return video.current?.pause();
    onVideo(video.current);
    // A browser can refuse to start it. The user then presses the play button.
    video.current?.play().catch(() => undefined);
    return () => onVideo(null);
  }, [on, url, onVideo]);
  if (error) return <ErrorText text={error} />;
  return url
    ? createElement("video", {
        ref: video,
        src: url,
        "aria-label": props.file.name,
        playsInline: true,
        style: {
          width: "100%",
          height: "100%",
          objectFit: "contain",
          ...(!props.bare && outline),
        } as CSSProperties,
      })
    : null;
}

function Large(props: { file: Attachment; bare: boolean }) {
  const { url, error } = useFileUrl(props.file.id);
  const outline = useOutline(props.file.clear);
  if (error) return <ErrorText text={error} />;
  return url ? (
    <View style={[{ flex: 1 }, !props.bare && outline]}>
      <Image source={{ uri: url }} resizeMode="contain" style={{ flex: 1 }} aria-label={props.file.name} />
    </View>
  ) : null;
}
