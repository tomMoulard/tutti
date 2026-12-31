import { useEffect, useState } from "react";
import { api, errorText, onPictureWanted } from "./api";
import { shelf } from "./shelf";

// The background pictures stay on the devices of the user. The hub knows only
// their names, and passes a picture between two devices that are online.

type Stored = { id: string; type: string; data: ArrayBuffer; used: number };

const maxStored = 200;
const maxSide = 2560;
const memory = new Map<string, Stored>(); // For a browser without a store.

const pictures = shelf<Stored>("tutti-pictures", "pictures");

/** Removes the pictures of this device. */
export async function forgetPictures() {
  memory.clear();
  await pictures.clear();
}

async function keep(id: string, type: string, data: ArrayBuffer) {
  const picture = { id, type, data, used: Date.now() };
  memory.set(id, picture);
  await pictures.put(picture);
  // The browser does not remove the only copy when the disk is nearly full.
  // It can ask the user first, so do not wait for the answer.
  if (typeof navigator !== "undefined") void navigator.storage?.persist?.().catch(() => undefined);
  const all = await pictures.all();
  for (const old of all.sort((a, b) => b.used - a.used).slice(maxStored)) {
    await pictures.remove(old.id);
  }
}

async function find(id: string): Promise<Stored | undefined> {
  const picture = memory.get(id) ?? (await pictures.get(id).catch(() => undefined));
  if (!picture) return undefined;
  memory.set(id, picture);
  picture.used = Date.now();
  void pictures.put(picture).catch(() => undefined);
  return picture;
}

/**
 * Makes a JPEG copy with a limit for its longest side. It has no place and no
 * date of the photo. With `clear`, a picture with clear parts becomes a PNG,
 * because a JPEG has none.
 */
export async function shrink(
  file: Blob,
  side: number,
  { quality = 0.85, square = false, clear = false } = {},
): Promise<Blob> {
  const image = await createImageBitmap(file).catch(() => {
    throw new Error("Tutti cannot read this picture. Select a PNG, JPEG, GIF, WebP, or AVIF picture.");
  });
  const short = Math.min(image.width, image.height);
  const [width, height] = square ? [short, short] : [image.width, image.height];
  const part = Math.min(1, side / Math.max(width, height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(width * part));
  canvas.height = Math.max(1, Math.round(height * part));
  const pen = canvas.getContext("2d");
  let type = "image/jpeg";
  if (pen) {
    const [x, y] = [(image.width - width) / 2, (image.height - height) / 2];
    pen.drawImage(image, x, y, width, height, 0, 0, canvas.width, canvas.height);
    if (clear && hasClearParts(pen, canvas)) type = "image/png";
    else {
      pen.globalCompositeOperation = "destination-over";
      pen.fillStyle = "#FFFFFF";
      pen.fillRect(0, 0, canvas.width, canvas.height);
    }
  }
  image.close();
  const copy = await new Promise<Blob | null>((done) => canvas.toBlob(done, type, quality));
  if (!copy) throw new Error("Tutti cannot read this picture.");
  return copy;
}

function hasClearParts(pen: CanvasRenderingContext2D, { width, height }: HTMLCanvasElement): boolean {
  const { data } = pen.getImageData(0, 0, width, height);
  for (let i = 3; i < data.length; i += 4) if ((data[i] ?? 255) < 128) return true;
  return false;
}

/** Keeps a picture on this device and returns its ID. The new copy fits on a screen. */
export async function savePicture(file: Blob): Promise<string> {
  const copy = await shrink(file, maxSide);
  const id = [...crypto.getRandomValues(new Uint8Array(16))]
    .map((x) => x.toString(16).padStart(2, "0"))
    .join("");
  await keep(id, copy.type, await copy.arrayBuffer());
  return id;
}

onPictureWanted((id) => {
  void find(id)
    .then((p) => p && api.givePicture({ pictureId: id, data: new Uint8Array(p.data) }))
    .catch(() => undefined); // The other device asks again.
});

// One request for each picture, for all the places that show it.
const asked = new Map<string, Promise<void>>();

function ask(id: string): Promise<void> {
  const known = asked.get(id);
  if (known) return known;
  const request = api
    .getPicture({ pictureId: id })
    .then(({ data }) => keep(id, "image/jpeg", new Uint8Array(data).buffer))
    .finally(() => asked.delete(id));
  asked.set(id, request);
  return request;
}

const urls = new Map<string, string>();

function urlOf(p: Stored): string {
  const url = urls.get(p.id) ?? URL.createObjectURL(new Blob([p.data], { type: p.type }));
  urls.set(p.id, url);
  return url;
}

/** The address of a picture, or `missing` while only a different device has it. */
export function usePicture(id: string): { url?: string; missing?: boolean } {
  const [state, setState] = useState<{ id: string; url?: string; missing?: boolean }>({ id });
  useEffect(() => {
    if (!id) return;
    let current = true;
    void (async () => {
      while (current) {
        const p = await find(id);
        if (!current) return;
        setState(p ? { id, url: urlOf(p) } : { id, missing: true });
        if (p) return;
        // The request waits in the hub, until a device with the picture comes.
        const error = await ask(id).then(
          () => "",
          (e) => errorText(e),
        );
        if (error) await new Promise((r) => setTimeout(r, 2000));
      }
    })();
    return () => {
      current = false;
    };
  }, [id]);
  return state.id === id ? state : {};
}
