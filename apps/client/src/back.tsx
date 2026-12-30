import { type RefObject, useEffect, useRef, useState } from "react";
import { View } from "react-native";
import { Back } from "./icons";
import { usePrefs, vibrate } from "./prefs";
import { useTheme } from "./theme";

type Way = RefObject<(() => void) | undefined>;
// The ways back on the screen. The last one is the newest page.
const ways: Way[] = [];
const newest = () => ways.findLast((w) => w.current);

/** Tells how a page closes. Its back button and the gestures do the same. */
export function useBack(run: (() => void) | undefined) {
  const way = useRef(run);
  way.current = run;
  // A way that starts later is newer than the pages that are open already.
  const on = Boolean(run);
  useEffect(() => {
    if (!on) return;
    ways.push(way);
    return () => void ways.splice(ways.indexOf(way), 1);
  }, [on]);
}

/** Closes the newest page. It returns false on a first page, where it does nothing. */
export function goBack() {
  const way = newest()?.current;
  way?.();
  return Boolean(way);
}

/** True for a place that needs a move to the side for itself. */
function taken(target: EventTarget | null, right: boolean): boolean {
  for (let at = target as HTMLElement | null; at; at = at.parentElement) {
    if (at.matches("input, textarea, [role=dialog], [role=menu]")) return true;
    if (at.dataset.swipe?.includes(right ? "right" : "left")) return true;
    if (at.scrollWidth > at.clientWidth && /auto|scroll/.test(getComputedStyle(at).overflowX)) return true;
  }
  return false;
}

/** An open chat goes back with the two sides. */
const inChat = () => document.querySelector("[role=log]") !== null;

/** A finger that moves to the side goes back, where no chat or message takes it. */
export function BackSwipe() {
  const t = useTheme();
  const { swipeDistance, pageSwipe, swapSides } = usePrefs();
  // How far the finger is, from 0 to 1. The page goes back at 1.
  const [part, setPart] = useState(0);
  const [toRight, setToRight] = useState(true);
  const latest = useRef({ swipeDistance, right: !swapSides });
  latest.current = { swipeDistance, right: !swapSides };
  useEffect(() => {
    if (!pageSwipe || typeof document === "undefined") return;
    let from: Touch | undefined;
    let sure = false;
    let right = true;
    let now = 0;
    const show = (to: number) => {
      if (to >= 1 && now < 1) vibrate();
      now = to;
      setPart(to);
    };
    let touched: EventTarget | null = null;
    const stop = () => {
      touched?.removeEventListener("touchmove", move as EventListener);
      touched?.removeEventListener("touchend", end);
      touched?.removeEventListener("touchcancel", stop);
      touched = null;
      from = undefined;
      sure = false;
      show(0);
    };
    const start = (e: TouchEvent) => {
      stop();
      const free =
        e.touches.length === 1 && newest() && !document.querySelector("[role=dialog], [role=menu]");
      if (!free || !e.target) return;
      from = e.touches[0];
      // If the page changes below the finger, only the old element gets the rest.
      touched = e.target;
      touched.addEventListener("touchmove", move as EventListener, { passive: false });
      touched.addEventListener("touchend", end);
      touched.addEventListener("touchcancel", stop);
    };
    const move = (e: TouchEvent) => {
      const at = e.touches[0];
      if (!from || !at) return;
      if (e.touches.length > 1) return stop();
      if (!sure) right = at.clientX > from.clientX;
      const dx = (at.clientX - from.clientX) * (right ? 1 : -1);
      const dy = Math.abs(at.clientY - from.clientY);
      if (!sure) {
        if (Math.max(dx, dy) < 10) return;
        if (dx < 2 * dy) return stop(); // The page scrolls.
        if (!touched || taken(touched, right)) return stop();
        if (right !== latest.current.right && !inChat()) return stop();
        setToRight(right);
        sure = true;
      }
      if (e.cancelable) e.preventDefault(); // The browser would take the finger.
      const enough = Math.max(24, Math.min(innerWidth, 360) * latest.current.swipeDistance);
      show(Math.max(0, Math.min(1, dx / enough)));
    };
    const end = () => {
      const go = sure && now >= 1;
      stop();
      if (go) goBack();
    };
    document.addEventListener("touchstart", start, { passive: true });
    return () => {
      document.removeEventListener("touchstart", start);
      stop();
    };
  }, [pageSwipe]);
  if (part === 0) return null;
  return (
    <View
      aria-hidden
      style={{
        position: "absolute",
        top: "45%",
        [toRight ? "left" : "right"]: part * 60 - 48,
        width: 48,
        height: 48,
        borderRadius: 24,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: part >= 1 ? t.ink : t.surface,
        boxShadow: `0 2px 12px ${t.shadow}`,
        pointerEvents: "none",
      }}
    >
      <Back color={part >= 1 ? t.onInk : t.ink} />
    </View>
  );
}
