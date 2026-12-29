import { useEffect, useState } from "react";
import { api, errorText, onPictureWanted } from "./api";

// The background pictures stay on the devices of the user. The hub knows only
// their names, and passes a picture between two devices that are online.

type Stored = { id: string; type: string; data: ArrayBuffer; used: number };

const maxStored = 200;
const maxSide = 2560;
const memory = new Map<string, Stored>(); // For a browser without a store.

let opened: Promise<IDBDatabase> | undefined;

function database(): Promise<IDBDatabase> {
  opened ??= new Promise((resolve, reject) => {
    const r = indexedDB.open("tutti-pictures", 1);
    r.onupgradeneeded = () => r.result.createObjectStore("pictures", { keyPath: "id" });
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error);
  });
  return opened;
}

async function inStore<T>(
  mode: IDBTransactionMode,
  use: (s: IDBObjectStore) => IDBRequest<T>,
): Promise<T | undefined> {
  if (typeof indexedDB === "undefined") return undefined;
  const store = (await database()).transaction("pictures", mode).objectStore("pictures");
  const r = use(store);
  return new Promise((resolve, reject) => {
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error);
  });
}

/** Removes the pictures of this device. */
export async function forgetPictures() {
  memory.clear();
  await inStore("readwrite", (s) => s.clear());
}

async function keep(id: string, type: string, data: ArrayBuffer) {
  const picture = { id, type, data, used: Date.now() };
  memory.set(id, picture);
  await inStore("readwrite", (s) => s.put(picture));
  // The browser does not remove the only copy when the disk is nearly full.
  // It can ask the user first, so do not wait for the answer.
  if (typeof navigator !== "undefined") void navigator.storage?.persist?.().catch(() => undefined);
  const all = (await inStore<Stored[]>("readonly", (s) => s.getAll())) ?? [];
  for (const old of all.sort((a, b) => b.used - a.used).slice(maxStored)) {
    await inStore("readwrite", (s) => s.delete(old.id));
  }
}

async function find(id: string): Promise<Stored | undefined> {
  const picture =
    memory.get(id) ??
    (await inStore<Stored | undefined>("readonly", (s) => s.get(id)).catch(() => undefined));
  if (!picture) return undefined;
  memory.set(id, picture);
  picture.used = Date.now();
  void inStore("readwrite", (s) => s.put(picture)).catch(() => undefined);
  return picture;
}

/** Makes a JPEG copy with a limit for its longest side. It has no place and no date of the photo. */
export async function shrink(file: Blob, side: number, quality = 0.85): Promise<Blob> {
  const image = await createImageBitmap(file).catch(() => {
    throw new Error("Tutti cannot read this picture. Select a PNG, JPEG, GIF, WebP, or AVIF picture.");
  });
  const part = Math.min(1, side / Math.max(image.width, image.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(image.width * part));
  canvas.height = Math.max(1, Math.round(image.height * part));
  const pen = canvas.getContext("2d");
  if (pen) {
    pen.fillStyle = "#FFFFFF"; // A JPEG has no transparent parts.
    pen.fillRect(0, 0, canvas.width, canvas.height);
    pen.drawImage(image, 0, 0, canvas.width, canvas.height);
  }
  image.close();
  const copy = await new Promise<Blob | null>((done) => canvas.toBlob(done, "image/jpeg", quality));
  if (!copy) throw new Error("Tutti cannot read this picture.");
  return copy;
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
