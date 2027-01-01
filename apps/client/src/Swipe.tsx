import { type ComponentRef, type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { Animated, type GestureResponderEvent, PanResponder, View, type ViewStyle } from "react-native";
import { isDragging } from "./drag";
import type { Icon } from "./icons";
import { T } from "./kit";
import { usePrefs, vibrate } from "./prefs";
import { useTheme } from "./theme";

export type SwipeSide = { label: string; icon: Icon; run: () => void };

type Props = {
  children: ReactNode;
  right?: SwipeSide;
  left?: SwipeSide;
  /** The actions of a longer move. */
  longRight?: SwipeSide;
  longLeft?: SwipeSide;
  /** True to leave the mouse alone, because it selects text here. */
  touchOnly?: boolean;
  /** Two fingers on a trackpad do the short action too. */
  trackpad?: boolean;
  /** An example stays open at this distance, so that it shows its actions. */
  rest?: number;
  /** A small example has only the short action, with its name. */
  named?: boolean;
  style?: ViewStyle;
};

const start = 10;
let swiped = false;
if (typeof document !== "undefined") {
  const next = () => {
    swiped = false;
  };
  document.addEventListener("pointerdown", next, true);
  document.addEventListener("keydown", next, true);
}
// The browser scrolls up and down only. Without this, it takes the swipe.
const vertical = { touchAction: "pan-y" } as ViewStyle;
// A mouse would select the text of the row, and a new selection ends the swipe.
const still = { userSelect: "none" } as ViewStyle;

/** The end of a swipe is also a click. True until the next press. */
export const justSwiped = () => swiped;

/**
 * Tells the browser that the page takes the moves of one finger that `mine` accepts.
 * A quick finger starts a fling in the browser, also where "touch-action" leaves the move to
 * the page and nothing scrolls. Until this fling ends, the browser reads the next tap as its
 * stop, and the tap does nothing. The browser starts no fling for a move that the page takes.
 * Returns the function that stops this.
 */
export function takeMoves(
  el: HTMLElement,
  mine: (dx: number, dy: number, from: Touch, e: TouchEvent) => boolean,
) {
  let from: Touch | undefined;
  const start = (e: TouchEvent) => {
    from = e.touches.length === 1 ? e.touches[0] : undefined;
  };
  const move = (e: TouchEvent) => {
    const at = e.touches[0];
    if (!from || !at || e.touches.length > 1 || !e.cancelable) return;
    if (mine(at.clientX - from.clientX, at.clientY - from.clientY, from, e)) e.preventDefault();
  };
  el.addEventListener("touchstart", start, { passive: true });
  el.addEventListener("touchmove", move, { passive: false });
  return () => {
    el.removeEventListener("touchstart", start);
    el.removeEventListener("touchmove", move);
  };
}

/** Moves with the finger, and runs the action of the distance at the end. */
export function Swipe(props: Props) {
  const t = useTheme();
  const { swipeDistance, longSwipe } = usePrefs();
  const { rest = 0 } = props;
  const x = useRef(new Animated.Value(rest)).current;
  useEffect(() => x.setValue(rest), [x, rest]);
  const element = useRef<ComponentRef<typeof View>>(null);
  const [width, setWidth] = useState(0);
  // The action at the present distance: 1 is short, 2 is long, below 0 is left.
  const [stage, setStage] = useState(0);
  // A wide row does not need a wide move.
  const base = Math.min(width || 344, 360);
  const short = Math.max(24, base * swipeDistance);
  const long = Math.max(short + 24, base * longSwipe);
  const stageOf = (dx: number) => {
    const side = dx > 0 ? props.right : props.left;
    const far = dx > 0 ? props.longRight : props.longLeft;
    const at = Math.abs(dx);
    return Math.sign(dx) * (far && at > long ? 2 : side && at > short ? 1 : 0);
  };
  const move = (dx: number) => {
    const limit = (side?: SwipeSide, far?: SwipeSide) => (far ? long + 40 : side ? short + 40 : 0);
    const to = Math.max(
      -limit(props.left, props.longLeft),
      Math.min(limit(props.right, props.longRight), dx),
    );
    x.setValue(to);
    const next = stageOf(to);
    if (next !== stage && next !== 0) vibrate();
    setStage(next);
  };
  const back = () => {
    Animated.timing(x, { toValue: rest, duration: 140, useNativeDriver: false }).start();
    setStage(0);
  };
  const end = (dx: number) => {
    swiped = true;
    back();
    const { right, longRight, left, longLeft } = props;
    ({ 1: right, 2: longRight, [-1]: left, [-2]: longLeft })[stageOf(dx)]?.run();
  };
  const now = { ...props, move, end, back };
  const latest = useRef(now);
  latest.current = now;
  const before = useRef(0);
  const pan = useRef(
    PanResponder.create({
      onMoveShouldSetPanResponderCapture: (e: GestureResponderEvent, g) => {
        const { type } = e.nativeEvent as typeof e.nativeEvent & { type?: string };
        const { right, longRight, left, longLeft, touchOnly } = latest.current;
        if (isDragging()) return false;
        if (touchOnly && type?.startsWith("mouse")) return false;
        // Two fingers have their own gesture.
        if (g.numberActiveTouches > 1) return false;
        if (Math.abs(g.dx) < start || Math.abs(g.dx) < 2 * Math.abs(g.dy)) return false;
        if (!(g.dx > 0 ? (right ?? longRight) : (left ?? longLeft))) return false;
        // The library counts from here, and a quick finger is already far.
        before.current = g.dx;
        return true;
      },
      onPanResponderTerminationRequest: () => false,
      onPanResponderMove: (_, g) => latest.current.move(before.current + g.dx),
      onPanResponderEnd: (_, g) => latest.current.end(before.current + g.dx),
      onPanResponderTerminate: () => latest.current.back(),
    }),
  ).current;
  useEffect(() => {
    const el = element.current as unknown as HTMLElement | null;
    if (!props.trackpad || typeof el?.addEventListener !== "function") return;
    let sum = 0;
    let done = false;
    let timer: ReturnType<typeof setTimeout>;
    const wheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaX) < 1.5 * Math.abs(e.deltaY)) return;
      e.preventDefault(); // The browser goes back to the last page with this move.
      clearTimeout(timer);
      // The trackpad still tells moves after the fingers left it.
      timer = setTimeout(() => {
        if (!done) latest.current.back();
        sum = 0;
        done = false;
      }, 160);
      if (done) return;
      sum -= e.deltaX;
      latest.current.move(sum);
      if (Math.abs(sum) < short + 30) return;
      done = true;
      latest.current.end(Math.sign(sum) * (short + 1));
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      clearTimeout(timer);
      el.removeEventListener("wheel", wheel);
    };
  }, [props.trackpad, short]);
  useEffect(() => {
    const el = element.current as unknown as HTMLElement | null;
    if (typeof el?.addEventListener !== "function") return;
    return takeMoves(el, (dx, dy) => {
      const { right, longRight, left, longLeft } = latest.current;
      if (isDragging() || Math.abs(dx) <= 2 * Math.abs(dy)) return false;
      return Boolean(dx > 0 ? (right ?? longRight) : (left ?? longLeft));
    });
  }, []);
  // The swipe of the page leaves these sides alone.
  const sides = [(props.right ?? props.longRight) && "right", (props.left ?? props.longLeft) && "left"];
  const taken = sides.filter(Boolean).join(" ");
  useEffect(() => {
    const el = element.current as unknown as HTMLElement | null;
    if (el?.dataset) el.dataset.swipe = taken;
  }, [taken]);
  // The widths of the two sides follow the finger. They are made one time.
  const widths = useMemo(
    () => ({
      right: x.interpolate({ inputRange: [0, 1000], outputRange: [0, 1000], extrapolate: "clamp" }),
      left: x.interpolate({ inputRange: [-1000, 0], outputRange: [1000, 0], extrapolate: "clamp" }),
    }),
    [x],
  );
  const mark = (side: SwipeSide | undefined, on: boolean) =>
    side && (
      <View
        style={{
          opacity: on || (rest !== 0 && stage === 0) ? 1 : 0.55,
          transform: [{ scale: on ? 1.15 : 1 }],
        }}
      >
        <side.icon color={t.onInk} />
      </View>
    );
  const panel = (right: boolean) => {
    const near = right ? props.right : props.left;
    const far = right ? props.longRight : props.longLeft;
    if (!near && !far) return null;
    const mine = right ? stage : -stage;
    return (
      <Animated.View
        aria-hidden
        style={{
          position: "absolute",
          top: 0,
          bottom: 0,
          [right ? "left" : "right"]: 0,
          width: right ? widths.right : widths.left,
          overflow: "hidden",
          borderRadius: rest ? 0 : Math.min(14, t.radius),
          backgroundColor: t.ink,
        }}
      >
        <View
          style={{
            flex: 1,
            flexDirection: right ? "row" : "row-reverse",
            alignItems: "center",
            gap: rest ? 18 : 16,
            paddingHorizontal: rest ? 20 : 18,
          }}
        >
          {mark(near, mine === 1)}
          {props.named && near && stage === 0 ? (
            <T size={14} weight="medium" color={t.onInk} lines={1} style={{ marginLeft: -10 }}>
              {near.label}
            </T>
          ) : (
            mark(far, mine === 2)
          )}
        </View>
      </Animated.View>
    );
  };
  return (
    <View
      ref={element}
      onLayout={(e) => setWidth(e.nativeEvent.layout.width)}
      style={[props.style, vertical, !props.touchOnly && still]}
      {...pan.panHandlers}
    >
      {panel(true)}
      {panel(false)}
      <Animated.View style={{ transform: [{ translateX: x }] }}>{props.children}</Animated.View>
    </View>
  );
}
