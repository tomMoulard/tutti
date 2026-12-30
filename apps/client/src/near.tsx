import {
  type ComponentRef,
  createContext,
  type ReactNode,
  type RefObject,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { type ScrollView, View } from "react-native";

// A long list draws a part only when the user comes near it. Before that, the
// part is an empty box of about the same height. A part that is drawn stays.

/** How far from the view a part is near, in pixels. */
export const margin = 1500;
/** The parts at the start of the view are drawn at once, so the list never opens empty. */
export const atOnce = 40;

type Watch = (part: Element, draw: () => void) => () => void;
const NearContext = createContext<Watch | undefined>(undefined);

/** The part in the middle of the view. It must not move when the parts above it get their heights. */
function middle(view: Element): Element | undefined {
  const box = view.getBoundingClientRect();
  const at = document.elementsFromPoint(box.left + box.width / 2, box.top + box.height / 2);
  return at.find((el) => el instanceof HTMLElement && el.dataset.part !== undefined);
}

function watcher(scroll: RefObject<ComponentRef<typeof ScrollView> | null>, onDraw: () => void): Watch {
  const waiting = new Map<Element, () => void>();
  let observer: IntersectionObserver | undefined;
  return (part, draw) => {
    const view = scroll.current?.getScrollableNode() as unknown as Element;
    observer ??= new IntersectionObserver(
      (entries) => {
        const near = entries.flatMap((e) => (e.isIntersecting ? (waiting.get(e.target) ?? []) : []));
        if (near.length === 0) return;
        const still = middle(view);
        const before = still?.getBoundingClientRect().top ?? 0;
        flushSync(() => {
          for (const show of near) show();
        });
        // At the start of the list, the user wants to see the start.
        if (still && view.scrollTop > 0) view.scrollTop += still.getBoundingClientRect().top - before;
        onDraw();
      },
      { root: view, rootMargin: `${margin}px 0px` },
    );
    waiting.set(part, draw);
    observer.observe(part);
    return () => {
      waiting.delete(part);
      observer?.unobserve(part);
    };
  };
}

/** The parts in this list look at this scroll view. */
export function NearList(props: {
  scroll: RefObject<ComponentRef<typeof ScrollView> | null>;
  /** Some parts are drawn now. */
  onDraw?: () => void;
  children: ReactNode;
}) {
  const drawn = useRef(props.onDraw);
  drawn.current = props.onDraw;
  const [watch] = useState(() =>
    typeof IntersectionObserver === "undefined" ? undefined : watcher(props.scroll, () => drawn.current?.()),
  );
  return <NearContext value={watch}>{props.children}</NearContext>;
}

/** One part of a long list. With `now`, it is drawn from the start. */
export function Near(props: { id?: string; now: boolean; height: number; children: ReactNode }) {
  const watch = useContext(NearContext);
  const [near, setNear] = useState(props.now || !watch);
  const part = useRef<ComponentRef<typeof View>>(null);
  // Messages arrive, and this part is no longer one of the last. It stays drawn.
  if (props.now && !near) setNear(true);
  useEffect(() => {
    if (near || !watch) return;
    return watch(part.current as unknown as Element, () => setNear(true));
  }, [near, watch]);
  return (
    <View
      ref={part}
      id={props.id}
      {...{ dataSet: { part: near ? "drawn" : "waits" } }}
      style={near ? undefined : { height: props.height }}
    >
      {near && props.children}
    </View>
  );
}

/** True for a part that the user cannot read yet. */
export const waits = (part: Element | null) => part instanceof HTMLElement && part.dataset.part === "waits";
