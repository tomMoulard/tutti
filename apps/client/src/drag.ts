import { type RefObject, useEffect, useRef } from "react";

type Point = { x: number; y: number };

export type Grab = {
  /** Runs when the pointer moved enough. */
  onStart: (from: Point) => void;
  onMove: (at: Point, from: Point) => void;
  /** Runs at the end. The place is absent when the user cancelled. */
  onEnd: (at?: Point) => void;
  /**
   * True for a row that also scrolls and swipes. Only a mouse that moves up or
   * down takes it.
   */
  row?: boolean;
};

let active = false;
/** True while something moves with the pointer, so that no swipe starts. */
export const isDragging = () => active;

const enough = 8;
const edge = 48; // The list scrolls when the pointer is this near to its end.

function scrollerOf(e: Element | null): Element | null {
  for (let at = e; at; at = at.parentElement) {
    if (at.scrollHeight > at.clientHeight && /auto|scroll/.test(getComputedStyle(at).overflowY)) return at;
  }
  return null;
}

/** Lets the pointer move an element. Give the ref to a View. */
export function useGrab<V>(grab: Grab | undefined): RefObject<V | null> {
  const ref = useRef<V>(null);
  const latest = useRef(grab);
  latest.current = grab;
  const on = grab !== undefined;
  useEffect(() => {
    // On the web, the ref of a View is its element.
    const element = ref.current as unknown as HTMLElement | null;
    if (!on || !element?.addEventListener) return;
    let stop = () => {};
    const down = (e: PointerEvent) => {
      const row = latest.current?.row;
      if (e.button !== 0 || (row && e.pointerType !== "mouse")) return;
      stop = follow(element, e, () => latest.current, row);
    };
    element.addEventListener("pointerdown", down);
    return () => {
      element.removeEventListener("pointerdown", down);
      stop();
    };
  }, [on]);
  return ref;
}

function follow(element: HTMLElement, first: PointerEvent, grab: () => Grab | undefined, row?: boolean) {
  const from = { x: first.clientX, y: first.clientY };
  let at = from;
  let moving = false;
  let frame = 0;
  const scroller = scrollerOf(element);
  const scroll = () => {
    const box = scroller?.getBoundingClientRect();
    if (box && at.y < box.top + edge) scroller?.scrollBy(0, -8);
    else if (box && at.y > box.bottom - edge) scroller?.scrollBy(0, 8);
    frame = requestAnimationFrame(scroll);
  };
  const move = (e: PointerEvent) => {
    if (e.pointerId !== first.pointerId) return;
    at = { x: e.clientX, y: e.clientY };
    if (!moving) {
      const [dx, dy] = [Math.abs(at.x - from.x), Math.abs(at.y - from.y)];
      if (Math.max(dx, dy) < enough) return;
      if (row && dx > dy) return end(); // This is a swipe.
      moving = active = true;
      document.body.style.userSelect = "none";
      getSelection()?.removeAllRanges();
      if (scroller) frame = requestAnimationFrame(scroll);
      grab()?.onStart(from);
    }
    grab()?.onMove(at, from);
  };
  const end = (to?: Point) => {
    removeEventListener("pointermove", move);
    removeEventListener("pointerup", up);
    removeEventListener("pointercancel", cancel);
    removeEventListener("keydown", key, true);
    cancelAnimationFrame(frame);
    if (!moving) return;
    moving = active = false;
    document.body.style.userSelect = "";
    // The button that goes up is also a click on the row. Ignore it.
    const ignore = (e: Event) => {
      e.stopPropagation();
      e.preventDefault();
    };
    addEventListener("click", ignore, true);
    setTimeout(() => removeEventListener("click", ignore, true));
    grab()?.onEnd(to);
  };
  const up = (e: PointerEvent) => e.pointerId === first.pointerId && end({ x: e.clientX, y: e.clientY });
  const cancel = () => end();
  const key = (e: KeyboardEvent) => {
    if (e.key !== "Escape" || !moving) return;
    e.stopPropagation();
    // A dialog closes when the key goes up, and it must stay open here.
    const ignoreUp = (up: Event) => up.stopPropagation();
    addEventListener("keyup", ignoreUp, { capture: true, once: true });
    end();
  };
  addEventListener("pointermove", move);
  addEventListener("pointerup", up);
  addEventListener("pointercancel", cancel);
  addEventListener("keydown", key, true);
  return () => end();
}

/** The part of the ID after the prefix, for the element below the pointer. */
export function idBelow(at: Point, prefix: string): string | undefined {
  const found = document.elementFromPoint(at.x, at.y)?.closest(`[id^="${prefix}"]`);
  return found?.id.slice(prefix.length);
}
