/** How large a file is on the complete screen, and how far its middle moved. */
export type Zoom = { scale: number; x: number; y: number };
export type Point = { x: number; y: number };
export type Size = { width: number; height: number };

export const atRest: Zoom = { scale: 1, x: 0, y: 0 };
const largest = 5;

const between = (value: number, end: number) => Math.min(Math.max(value, -end), end);

/** Moves the file. Its edges stay outside the middle of the screen. */
export function moved(z: Zoom, by: Point, { width, height }: Size): Zoom {
  const room = (z.scale - 1) / 2;
  return { scale: z.scale, x: between(z.x + by.x, room * width), y: between(z.y + by.y, room * height) };
}

/** Changes the size, and keeps the point below the finger at its place. */
export function zoomed(z: Zoom, wanted: number, point: Point, size: Size): Zoom {
  const scale = Math.min(Math.max(wanted, 1), largest);
  const by = scale / z.scale;
  const [x, y] = [point.x - (point.x - z.x) * by, point.y - (point.y - z.y) * by];
  return moved({ scale, x, y }, { x: 0, y: 0 }, size);
}
