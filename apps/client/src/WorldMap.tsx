import { type ReactNode, useEffect, useRef, useState } from "react";
import { type GestureResponderEvent, Image, Linking, View } from "react-native";
import Svg, { Circle, Path } from "react-native-svg";
import { Minus, Plus } from "./icons";
import { Avatar, IconButton, T } from "./kit";
import { loadTile, maxZoom, type Pixel, type Point, pixelOf, pointOf, streets, tileSide } from "./place";
import { corners, useTheme } from "./theme";

/** A place has a pin. A live location has a dot, or the photo of the other person. */
export type Marker = Point & { live?: boolean; person?: { id: string; name: string } };

type Size = { width: number; height: number };
type Look = { center: Point; zoom: number };

/** The line around a map, because its streets have the color of the page. */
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

/** The map of OpenStreetMap, through the hub. With `moves`, the user moves it. */
export function WorldMap(props: {
  label: string;
  markers: Marker[];
  height: number;
  /** The position is old. */
  pale?: boolean;
  moves?: boolean;
  /** The user selected a point. */
  onPick?: (p: Point) => void;
}) {
  const t = useTheme();
  const [width, setWidth] = useState(0);
  const [moved, setMoved] = useState<Partial<Look>>({});
  const drag = useRef<{ from: Pixel; center: Pixel; far: boolean }>(undefined);
  const size = { width, height: props.height };
  const view = { ...viewOf(props.markers, size), ...moved };
  const { zoom } = view;
  const center = pixelOf(view.center, zoom);
  const corner = { x: center.x - width / 2, y: center.y - props.height / 2 };
  const at = props.markers.map((m) => `${m.latitude},${m.longitude}`).join();
  // A new place comes to the middle. The scale of the user stays.
  useEffect(() => setMoved(({ zoom }) => (zoom ? { zoom } : {})), [at]);

  const onMove = ({ nativeEvent: e }: GestureResponderEvent) => {
    const d = drag.current;
    if (!d) return;
    const by = { x: e.pageX - d.from.x, y: e.pageY - d.from.y };
    d.far ||= Math.hypot(by.x, by.y) > 5;
    if (d.far) setMoved({ zoom, center: pointOf({ x: d.center.x - by.x, y: d.center.y - by.y }, zoom) });
  };
  const onLift = ({ nativeEvent: e }: GestureResponderEvent) => {
    if (drag.current?.far === false)
      props.onPick?.(pointOf({ x: corner.x + e.locationX, y: corner.y + e.locationY }, zoom));
    drag.current = undefined;
  };
  const zoomBy = (by: number) => setMoved({ ...moved, zoom: Math.max(1, Math.min(maxZoom, zoom + by)) });
  return (
    <View
      role="group"
      aria-label={props.label}
      onLayout={(e) => setWidth(e.nativeEvent.layout.width)}
      style={{ height: props.height, overflow: "hidden", backgroundColor: t.soft }}
    >
      <View
        aria-hidden
        {...(props.moves && {
          onStartShouldSetResponder: () => true,
          onResponderTerminationRequest: () => false,
          onResponderGrant: ({ nativeEvent: e }: GestureResponderEvent) => {
            drag.current = { from: { x: e.pageX, y: e.pageY }, center, far: false };
          },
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
          return <Sign key={i} marker={m} at={{ x: p.x - corner.x, y: p.y - corner.y }} />;
        })}
      </View>
      {props.moves && (
        <View style={{ position: "absolute", top: 8, right: 8, gap: 4 }}>
          {[
            { label: "Show more detail", icon: Plus, by: 1 },
            { label: "Show a larger part", icon: Minus, by: -1 },
          ].map((b) => (
            <View key={b.label} style={{ borderRadius: 12, backgroundColor: t.surface }}>
              <IconButton label={b.label} icon={b.icon} onPress={() => zoomBy(b.by)} />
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

function Sign(props: { marker: Marker; at: Pixel }) {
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
  return (
    <View style={box(30, 36, 34)}>
      <Svg width={30} height={36} viewBox="0 0 30 36">
        <Path
          d="M15 34S3 22.5 3 13.5a12 12 0 0 1 24 0C27 22.5 15 34 15 34z"
          fill={t.ink}
          stroke={t.surface}
          strokeWidth={1.5}
        />
        <Circle cx={15} cy={13.5} r={4} fill={t.surface} />
      </Svg>
    </View>
  );
}
