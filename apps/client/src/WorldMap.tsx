import { type ComponentRef, type ReactNode, useEffect, useRef, useState } from "react";
import { type GestureResponderEvent, Image, Linking, type NativeTouchEvent, View } from "react-native";
import Svg, { Circle, Path } from "react-native-svg";
import { Minus, Plus } from "./icons";
import { Avatar, IconButton, T } from "./kit";
import { loadTile, maxZoom, type Pixel, type Point, pixelOf, pointOf, streets, tileSide } from "./place";
import { corners, useTheme } from "./theme";

/** A place has a pin. A live location has a dot, or the photo of the other person. */
export type Marker = Point & { live?: boolean; person?: { id: string; name: string } };

type Size = { width: number; height: number };
type Look = { center: Point; zoom: number };

/** The line around a map, because its streets have the color of the page. It adds 2 pixels to the height. */
export function MapFrame(props: { children: ReactNode }) {
  const t = useTheme();
  return (
    <View style={{ borderRadius: corners.menu, borderWidth: 1, borderColor: t.edge, overflow: "hidden" }}>
      {props.children}
    </View>
  );
}

/** The view that has all the markers. Without a marker, it is the world. */
function viewOf(markers: Marker[], size: Size): Look {
  const [first, second] = markers;
  if (!first) return { center: { latitude: 30, longitude: 5 }, zoom: 1 };
  if (!second) return { center: first, zoom: streets };
  for (let zoom = streets; ; zoom--) {
    const [a, b] = [pixelOf(first, zoom), pixelOf(second, zoom)];
    const fits = Math.abs(a.x - b.x) < size.width - 80 && Math.abs(a.y - b.y) < size.height - 60;
    if (fits || zoom === 1)
      return { center: pointOf({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }, zoom), zoom };
  }
}

/** The place of the map at the top left, on the map of the world. */
function cornerOf({ center, zoom }: Look, size: Size): Pixel {
  const { x, y } = pixelOf(center, zoom);
  return { x: x - size.width / 2, y: y - size.height / 2 };
}

/** True when the map shows the complete pin of a place. */
function shows(look: Look, size: Size, place: Point): boolean {
  const at = pixelOf(place, look.zoom);
  const corner = cornerOf(look, size);
  const [x, y] = [at.x - corner.x, at.y - corner.y];
  return x >= pinSide / 2 && x <= size.width - pinSide / 2 && y >= pinSide && y <= size.height;
}

/** The map of OpenStreetMap, through the hub. With `moves`, the user moves it. */
export function WorldMap(props: {
  label: string;
  markers: Marker[];
  height: number;
  /** The position is old. */
  pale?: boolean;
  moves?: boolean;
  /** Shows a button for more and one for less detail. */
  buttons?: boolean;
  /** The user selected a point. */
  onPick?: (p: Point) => void;
}) {
  const t = useTheme();
  const [width, setWidth] = useState(0);
  const [moved, setMoved] = useState<Partial<Look>>({});
  const drag = useRef<{ from: Pixel; center: Pixel; far: boolean }>(undefined);
  const pinch = useRef<{ gap: number; zoom: number }>(undefined);
  const size = { width, height: props.height };
  const [known, setKnown] = useState(props.markers);
  if (namesOf(known) !== namesOf(props.markers)) {
    setKnown(props.markers);
    const before = { ...viewOf(known, size), ...moved };
    const stays = props.onPick && known.length > 0 && props.markers.every((m) => shows(before, size, m));
    // A place outside the map comes to the middle. The scale of the user stays.
    setMoved(stays ? before : moved.zoom ? { zoom: moved.zoom } : {});
  }
  const view = { ...viewOf(props.markers, size), ...moved };
  const { zoom } = view;
  const center = pixelOf(view.center, zoom);
  const corner = cornerOf(view, size);

  const zoomTo = (to: number) => setMoved({ ...moved, zoom: Math.max(1, Math.min(maxZoom, to)) });
  const surface = useWheel((by) => zoomTo(zoom + by), props.moves);
  const grab = (e: NativeTouchEvent, far: boolean) => {
    drag.current = { from: { x: e.pageX, y: e.pageY }, center, far };
  };
  const onMove = ({ nativeEvent: e }: GestureResponderEvent) => {
    const [a, b] = e.touches;
    if (a && b) {
      const gap = Math.hypot(a.pageX - b.pageX, a.pageY - b.pageY);
      pinch.current ??= { gap, zoom };
      return zoomTo(pinch.current.zoom + Math.round(Math.log2(gap / pinch.current.gap)));
    }
    // The finger that stays moves the map from here.
    if (pinch.current) grab(e, true);
    pinch.current = undefined;
    const d = drag.current;
    if (!d) return;
    const by = { x: e.pageX - d.from.x, y: e.pageY - d.from.y };
    d.far ||= Math.hypot(by.x, by.y) > 5;
    if (d.far) setMoved({ zoom, center: pointOf({ x: d.center.x - by.x, y: d.center.y - by.y }, zoom) });
  };
  const onLift = ({ nativeEvent: e }: GestureResponderEvent) => {
    if (drag.current?.far === false && !pinch.current && props.onPick) {
      const point = pointOf({ x: corner.x + e.locationX, y: corner.y + e.locationY }, zoom);
      // The map stays below the finger, also when it had no place before.
      setKnown([point]);
      setMoved(view);
      props.onPick(point);
    }
    drag.current = undefined;
    pinch.current = undefined;
  };
  return (
    <View
      role="group"
      aria-label={props.label}
      onLayout={(e) => setWidth(e.nativeEvent.layout.width)}
      style={{ height: props.height, overflow: "hidden", backgroundColor: t.soft }}
    >
      <View
        ref={surface}
        aria-hidden
        {...(props.moves && {
          onStartShouldSetResponder: () => true,
          onResponderTerminationRequest: () => false,
          onResponderGrant: ({ nativeEvent: e }: GestureResponderEvent) => grab(e, false),
          onResponderMove: onMove,
          onResponderRelease: onLift,
        })}
        style={{
          position: "absolute",
          inset: 0,
          opacity: props.pale ? 0.45 : 1,
          ...(props.moves && ({ touchAction: "none", cursor: "pointer" } as object)),
        }}
      >
        {width > 0 && <Tiles corner={corner} size={size} zoom={zoom} />}
        {props.markers.map((m, i) => {
          const p = pixelOf(m, zoom);
          return (
            <Sign key={i} marker={m} large={props.moves} at={{ x: p.x - corner.x, y: p.y - corner.y }} />
          );
        })}
      </View>
      {props.buttons && (
        <View style={{ position: "absolute", top: 8, right: 8, gap: 4 }}>
          {[
            { label: "Show more detail", icon: Plus, by: 1 },
            { label: "Show a larger part", icon: Minus, by: -1 },
          ].map((b) => (
            <View key={b.label} style={{ borderRadius: 12, backgroundColor: t.surface }}>
              <IconButton label={b.label} icon={b.icon} onPress={() => zoomTo(zoom + b.by)} />
            </View>
          ))}
        </View>
      )}
      <T
        size={11}
        onPress={() => void Linking.openURL("https://www.openstreetmap.org/copyright")}
        style={{
          position: "absolute",
          right: 0,
          bottom: 0,
          paddingHorizontal: 5,
          paddingVertical: 1,
          borderTopLeftRadius: 6,
          backgroundColor: t.surface,
        }}
      >
        © OpenStreetMap contributors
      </T>
    </View>
  );
}

const namesOf = (points: Point[]) => points.map((p) => `${p.latitude},${p.longitude}`).join();

/** The turn of a wheel for one step. A touchpad gives many small turns. */
const wheelStep = 60;

/** Tells each step of the wheel above a map, in place of a move of the page. */
function useWheel(tell: (by: number) => void, on = false) {
  const place = useRef<ComponentRef<typeof View>>(null);
  const latest = useRef(tell);
  latest.current = tell;
  useEffect(() => {
    const el = place.current as unknown as HTMLElement | null;
    if (!el || !on) return;
    let turn = 0;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      turn += e.deltaY;
      if (Math.abs(turn) < wheelStep) return;
      latest.current(turn > 0 ? -1 : 1);
      turn = 0;
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [on]);
  return place;
}

function Tiles(props: { corner: Pixel; size: Size; zoom: number }) {
  const { corner, size, zoom } = props;
  const count = 2 ** zoom;
  const range = (from: number, length: number) => {
    const first = Math.max(0, Math.floor(from / tileSide));
    const last = Math.min(count - 1, Math.floor((from + length) / tileSide));
    return Array.from({ length: Math.max(0, last - first + 1) }, (_, i) => first + i);
  };
  return range(corner.x, size.width).flatMap((x) =>
    range(corner.y, size.height).map((y) => (
      <Tile
        key={`${zoom}/${x}/${y}`}
        path={`${zoom}/${x}/${y}`}
        left={x * tileSide - corner.x}
        top={y * tileSide - corner.y}
      />
    )),
  );
}

function Tile(props: { path: string; left: number; top: number }) {
  const [uri, setUri] = useState<string>();
  useEffect(() => {
    let current = true;
    loadTile(props.path).then(
      (u) => current && setUri(u),
      () => undefined, // The place stays empty. The marker still shows.
    );
    return () => {
      current = false;
    };
  }, [props.path]);
  if (!uri) return null;
  return (
    <Image
      source={{ uri }}
      style={{
        position: "absolute",
        left: props.left,
        top: props.top,
        width: tileSide,
        height: tileSide,
        pointerEvents: "none",
      }}
    />
  );
}

/** The map is light in each theme, so the pin is dark in each one. */
const pin = { fill: "#18191B", line: "#FFFFFF" };
/** The side of the pin, on a map that the user moves. */
const pinSide = 34;

function Sign(props: { marker: Marker; at: Pixel; large?: boolean }) {
  const t = useTheme();
  const { marker: m, at } = props;
  const box = (width: number, height: number, up = height / 2) =>
    ({
      position: "absolute",
      left: at.x - width / 2,
      top: at.y - up,
      width,
      height,
      pointerEvents: "none",
    }) as const;
  if (m.person) {
    const { id, name } = m.person;
    const shadow = `0 2px 6px ${t.shadow}`;
    return (
      <View
        style={[box(44, 44), { padding: 3, borderRadius: 22, backgroundColor: t.surface, boxShadow: shadow }]}
      >
        <Avatar name={name} of={{ case: "personId", value: id }} size={38} />
      </View>
    );
  }
  if (m.live) {
    return (
      <View style={box(72, 72)}>
        <Svg width={72} height={72}>
          <Circle cx={36} cy={36} r={36} fill={t.ink} fillOpacity={0.12} />
          <Circle cx={36} cy={36} r={9} fill={t.ink} stroke={t.surface} strokeWidth={4} />
        </Svg>
      </View>
    );
  }
  const side = props.large ? pinSide : 30;
  return (
    <View {...{ dataSet: { pin: true } }} style={box(side, side, side)}>
      <Svg width={side} height={side} viewBox="0 0 34 34">
        <Path
          d="M17 33S5 21.5 5 13.5a12 12 0 0 1 24 0C29 21.5 17 33 17 33z"
          fill={pin.fill}
          stroke={pin.line}
          strokeWidth={1.5}
        />
        <Circle cx={17} cy={13.5} r={4.5} fill={pin.line} />
      </Svg>
    </View>
  );
}
