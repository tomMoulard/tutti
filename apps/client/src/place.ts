import { download } from "./api";
import type { Message, Place } from "./gen/tutti/v1/tutti_pb";
import { howLong } from "./time";

export type Point = { latitude: number; longitude: number };
export type Pixel = { x: number; y: number };

/** The side of one picture of the map, in pixels. */
export const tileSide = 256;
export const maxZoom = 19;
/** The scale of the streets around a place. */
export const streets = 16;
// The map has no poles.
const limit = 85.0511;
const radian = Math.PI / 180;

/** The pixel of a point, on the map of the complete world in one scale. */
export function pixelOf(p: Point, zoom: number): Pixel {
  const side = tileSide * 2 ** zoom;
  const latitude = Math.max(-limit, Math.min(limit, p.latitude)) * radian;
  return {
    x: ((p.longitude + 180) / 360) * side,
    y: ((1 - Math.asinh(Math.tan(latitude)) / Math.PI) / 2) * side,
  };
}

export function pointOf(p: Pixel, zoom: number): Point {
  const side = tileSide * 2 ** zoom;
  const part = (v: number) => Math.max(0, Math.min(1, v / side));
  return {
    latitude: Math.atan(Math.sinh(Math.PI * (1 - 2 * part(p.y)))) / radian,
    longitude: part(p.x) * 360 - 180,
  };
}

const maxTiles = 300;
const tiles = new Map<string, Promise<string>>();

/** Gets one picture of the map from the hub. The map site does not see this device. */
export function loadTile(path: string): Promise<string> {
  const known = tiles.get(path);
  if (known) return known;
  const next = download(`/map/${path}`)
    .then((r) => r.blob())
    .then((data) => URL.createObjectURL(data));
  tiles.set(path, next);
  next.catch(() => tiles.delete(path)); // The next try can work.
  const [oldest] = tiles;
  if (oldest && tiles.size > maxTiles) {
    tiles.delete(oldest[0]);
    void oldest[1].then(URL.revokeObjectURL, () => undefined);
  }
  return next;
}

/** The meters between two points. */
export function metersBetween(a: Point, b: Point): number {
  const half = (from: number, to: number) => Math.sin(((to - from) * radian) / 2) ** 2;
  const h =
    half(a.latitude, b.latitude) +
    Math.cos(a.latitude * radian) * Math.cos(b.latitude * radian) * half(a.longitude, b.longitude);
  return 2 * 6371000 * Math.asin(Math.sqrt(Math.min(1, h)));
}

/** For example "200 m", or "3.4 km". */
export function distance(meters: number): string {
  if (meters < 1000) return `${Math.round(meters / 10) * 10} m`;
  return `${(meters / 1000).toFixed(meters < 10_000 ? 1 : 0)} km`;
}

/** The size of the circle where the device is, for example "10 m". */
export const accuracyOf = (p: Place) => (p.accuracy > 0 ? `${Math.max(1, Math.round(p.accuracy))} m` : "");

/** A place in a few words. Undefined for each other message. */
export function placeWords(m: Message): string | undefined {
  if (m.live) return "Live location";
  return m.place && (m.place.name || m.place.address || "Location");
}

/** For example "1 hour" or "45 min". */
export function timeLeft(ms: number): string {
  const minutes = Math.max(1, Math.round(ms / 60_000));
  if (minutes % 60) return howLong(minutes * 60);
  return minutes === 60 ? "1 hour" : `${minutes / 60} hours`;
}

/** The address that shows the way to a place in the map app of the device. */
export function directionsTo({ latitude, longitude }: Point): string {
  const at = `${latitude},${longitude}`;
  if (/android/i.test(navigator.userAgent)) return `geo:0,0?q=${at}`;
  if (/mac|iphone|ipad/i.test(navigator.userAgent)) return `https://maps.apple.com/?daddr=${at}`;
  return `https://www.openstreetmap.org/directions?to=${at}`;
}

/** The address that shows a street in the map app of the device. */
export function searchMap(address: string): string {
  const query = encodeURIComponent(address);
  if (/android/i.test(navigator.userAgent)) return `geo:0,0?q=${query}`;
  if (/mac|iphone|ipad/i.test(navigator.userAgent)) return `https://maps.apple.com/?q=${query}`;
  return `https://www.openstreetmap.org/search?query=${query}`;
}

export type Fix = Point & { accuracy: number };
const fixOf = ({ coords: c }: GeolocationPosition): Fix => ({
  latitude: c.latitude,
  longitude: c.longitude,
  accuracy: c.accuracy,
});
const exact: PositionOptions = { enableHighAccuracy: true, timeout: 20_000, maximumAge: 10_000 };

/** The position of this device. The browser asks the user one time. */
export const whereAmI = () =>
  new Promise<Fix>((done, fail) => {
    navigator.geolocation.getCurrentPosition((p) => done(fixOf(p)), fail, exact);
  });

/** Tells each new position of this device, or undefined when the device cannot see it. */
export function followMe(tell: (at: Fix | undefined) => void): () => void {
  const id = navigator.geolocation.watchPosition(
    (p) => tell(fixOf(p)),
    () => tell(undefined),
    exact,
  );
  return () => navigator.geolocation.clearWatch(id);
}
