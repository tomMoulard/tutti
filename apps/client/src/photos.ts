import { createContext, useContext, useEffect, useMemo, useSyncExternalStore } from "react";
import { api, isUnlocked, onLock, useLive } from "./api";
import { ChangeKind, type Chat } from "./gen/tutti/v1/tutti_pb";
import { savedFile, smallKeeper } from "./saved";

// The photos of the persons and the groups. A photo never changes, so its ID is
// enough to know it. A changed photo has a new ID.

export type Face = Pick<Chat, "target">["target"] | { case: "personId"; value: string };

const keyOf = (of: Face) => `${of.case}/${of.value}`;
const none = new Map<string, string>();
/** The ID of the photo of each person and group. */
export const PhotosContext = createContext<Map<string, string>>(none);

/** Loads which photo each person has. A new photo arrives without a reload. */
export function usePhotoIds(): Map<string, string> {
  const { data } = useLive("photos", [ChangeKind.PHOTO, ChangeKind.DIRECTORY], (hub) => hub.listPhotos({}));
  return useMemo(() => new Map(data?.photos.map((p) => [keyOf(p.target), p.photoId])), [data]);
}

/** The address of the photo of a person or a group. Undefined means the initials. */
export function useFace(of?: Face): string | undefined {
  return usePhoto(usePhotoIdOf()(of));
}

/** Finds the ID of the photo of a person or a group. Undefined means the initials. */
export function usePhotoIdOf() {
  const ids = useContext(PhotosContext);
  return (of?: Face) => of && ids.get(keyOf(of));
}

const most = 20; // Photos in one request.
const urls = new Map<string, string>();
const wanted = new Set<string>();
const listeners = new Set<() => void>();
// An answer from before a lock must not come back after it.
let turn = 0;

function show(id: string, photo: Blob) {
  urls.set(id, URL.createObjectURL(photo));
  for (const l of listeners) l();
}

onLock(() => {
  turn++;
  for (const url of urls.values()) URL.revokeObjectURL(url);
  urls.clear();
  for (const l of listeners) l();
});

function want(id: string, wait = 0) {
  const waits = wanted.size > 0;
  wanted.add(id);
  if (waits) return;
  // All the photos of one screen go in one request.
  setTimeout(() => {
    const ids = [...wanted];
    wanted.clear();
    for (let i = 0; i < ids.length; i += most) void load(ids.slice(i, i + most));
  }, wait);
}

async function load(ids: string[]) {
  const now = turn;
  const missing: string[] = [];
  for (const id of ids) {
    const copy = await savedFile(id);
    if (now !== turn) return;
    if (copy) show(id, copy);
    else missing.push(id);
  }
  if (missing.length === 0) return;
  try {
    // With the hidden chats open, a photo can be the one of a hidden chat.
    const keep = isUnlocked() ? undefined : smallKeeper();
    const { photos } = await api.getPhotos({ photoIds: missing });
    if (now !== turn) return;
    for (const p of photos) {
      const photo = new Blob([new Uint8Array(p.data)]);
      show(p.id, photo);
      void keep?.(p.id, photo);
    }
  } catch {
    // Without a connection, the initials stay until the hub answers.
    if (now === turn) for (const id of missing) want(id, 5000);
  }
}

const listen = (l: () => void) => {
  listeners.add(l);
  return () => listeners.delete(l);
};

/** The address of a photo. Undefined until it is here. */
export function usePhoto(id?: string): string | undefined {
  const url = useSyncExternalStore(listen, () => (id ? urls.get(id) : undefined));
  // A lock stops each load, so the photos on the screen start again.
  const now = useSyncExternalStore(listen, () => turn);
  useEffect(() => {
    if (id && !url && now === turn) want(id);
  }, [id, url, now]);
  return url;
}
