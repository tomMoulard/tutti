import { type DescMessage, equals, type MessageShape } from "@bufbuild/protobuf";
import { Code, ConnectError, createClient, type Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { draftChatsAre } from "./drafts";
import {
  ChangeKind,
  type Chat,
  type ListChatsRequest,
  type ListChatsResponse,
  type SubscribeResponse,
  TuttiService,
  type Typing,
} from "./gen/tutti/v1/tutti_pb";
import { UserService } from "./gen/tutti/v1/users_pb";
import {
  asksOpenSpace,
  chatChanged,
  chatsAre,
  completeChat,
  forgetTimedFiles,
  forgetUser,
  keeper,
  savedTransport,
} from "./saved";
import { closeLogin, endConnection, forgetShared } from "./shell";

// The token stays in memory only, so a reload locks the hidden chats.
let unlockToken = "";
export const isUnlocked = () => unlockToken !== "";

const addUnlock: Interceptor = (next) => async (req) => {
  const token = unlockToken;
  if (token) req.header.set("Tutti-Unlock", token);
  // An answer with a hidden chat never stays on the device. The options have no
  // chat, and the next start needs them to lock the screen.
  const secret = token && req.method.name !== "GetSettings";
  const keep = secret || req.stream ? undefined : keeper(req.method, req.message);
  try {
    const res = await next(req);
    if (!res.stream) {
      if (req.method.name === "ListChats" && asksOpenSpace(req.message as ListChatsRequest))
        listed(res.message as ListChatsResponse, token !== "");
      forgetTimedFiles(res.message);
      keep?.(res.message);
    }
    return res;
  } catch (e) {
    checkSession(e);
    throw e;
  }
};

function listed({ chats, spaceId }: ListChatsResponse, unlocked: boolean) {
  const ids = (of: Chat[]) => of.map((c) => c.target.value ?? "");
  draftChatsAre(ids(chats), unlocked ? ids(chats.filter((c) => c.flags?.hidden)) : undefined, spaceId);
  chatsAre(chats, unlocked, (c) => {
    const limit = Math.max(completeChat, c.unread + 50);
    if (c.target.case === "teamId") return api.getTeamChat({ teamId: c.target.value, limit });
    return api.getPersonChat({ personId: c.target.value ?? "", limit });
  });
}

/**
 * Loads the page again when the session ended, for example after a new
 * password on a different device. The page then asks for the login, and
 * nothing of the user stays in its memory or on the device.
 */
function checkSession(e: unknown) {
  if (ConnectError.from(e).code === Code.Unauthenticated) void leave();
}

/** Ends the use of this device. The new page forgets all the data of the user. */
export async function leave() {
  // The Android app is not the page: a share that waits there is of this user too.
  forgetShared();
  endConnection();
  closeLogin();
  await forgetUser();
  location.reload();
}

/**
 * True when the hub did not answer. The hub uses the same code for a network
 * that does not answer, but then it also gives a text.
 */
export function isUnreachable(e: unknown): boolean {
  const { cause, code, rawMessage } = ConnectError.from(e);
  return (code === Code.Unavailable && rawMessage.startsWith("HTTP ")) || (cause ?? e) instanceof TypeError;
}

// The hub serves this page, so its address is the address of the page. On the
// internet, the API has its own address, and the hub writes it in the page.
const apiMeta = () => document.querySelector<HTMLMetaElement>('meta[name="tutti-api"]')?.content;
/** The address of the API, also for a different program. */
export const baseUrl =
  typeof location === "undefined" ? "http://127.0.0.1:7800" : (apiMeta() ?? location.origin);
/** Sends the session also to an API with its own address. */
const send: typeof fetch = (to, init) => fetch(to, { ...init, credentials: "include" });
/** Reads a file. It uses the same address and token as the API. */
export const files = (path: string, init?: RequestInit) => download(`/files${path}`, init);

export async function download(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  if (unlockToken) headers.set("Tutti-Unlock", unlockToken);
  const r = await send(`${baseUrl}${path}`, { ...init, headers });
  if (r.status === 401) void leave();
  if (!r.ok) throw new Error((await r.text()).trim());
  return r;
}

/**
 * Gives a file to the hub, and returns its ID. It tells which part of the file
 * is there, from 0 to 1. The function fetch cannot tell this.
 */
export function upload(
  query: URLSearchParams,
  data: Blob,
  signal: AbortSignal,
  onPart: (part: number) => void,
): Promise<string> {
  return new Promise((done, fail) => {
    if (signal.aborted) throw new Error("Stopped.");
    const r = new XMLHttpRequest();
    r.open("POST", `${baseUrl}/files?${query}`);
    r.withCredentials = true;
    r.setRequestHeader("Content-Type", data.type || "application/octet-stream");
    if (unlockToken) r.setRequestHeader("Tutti-Unlock", unlockToken);
    r.upload.onprogress = (e) => onPart(e.total > 0 ? e.loaded / e.total : 0);
    r.onload = () => {
      if (r.status === 401) void leave();
      if (r.status === 200) done((JSON.parse(r.responseText) as { id: string }).id);
      else fail(new Error(r.responseText.trim()));
    };
    r.onerror = () => fail(new TypeError("no connection"));
    r.onabort = () => fail(new Error("Stopped."));
    signal.addEventListener("abort", () => r.abort());
    r.send(data);
  });
}

export const api = createClient(
  TuttiService,
  createConnectTransport({ baseUrl, fetch: send, interceptors: [addUnlock] }),
);
type Hub = typeof api;
const saved: Hub = createClient(TuttiService, savedTransport(false));
const savedOld: Hub = createClient(TuttiService, savedTransport(true));
/** The answer of the hub. Without it, the copy of this device. */
export const orSaved = <T>(load: (hub: Hub) => Promise<T>) => load(api).catch(() => load(savedOld));
/** The accounts. A visitor without a session can call it. */
export const users = createClient(UserService, createConnectTransport({ baseUrl, fetch: send }));

/** What changed. An event that names no chat can be about each of them. */
export type Change = { kind: ChangeKind; personId: string; teamId: string };
type Listener = (change: Change) => void;
const listeners = new Set<Listener>();

function notify(kind: ChangeKind, personId = "", teamId = "") {
  for (const l of listeners) l({ kind, personId, teamId });
}

/**
 * False when a change is only in the chat of a different person. A change
 * with a team can show in the chat of each of its people, so it counts.
 */
export const changesPerson = (personId: string) => (c: Change) =>
  c.kind !== ChangeKind.CHAT || c.teamId !== "" || c.personId === "" || c.personId === personId;

/** The chat with a person, or the one of any of its teams. */
export type ChatId = { personId: string } | { teamId: string };
export const idOf = (chat: ChatId) => ("personId" in chat ? chat.personId : chat.teamId);

/** Loads all that the screen shows again. */
export const refresh = () => notify(ChangeKind.READY);

const lockListeners = new Set<() => void>();
/** Runs when the hidden chats lock, to forget their content. */
export const onLock = (forget: () => void) => void lockListeners.add(forget);

export function setUnlockToken(token: string) {
  unlockToken = token;
  if (!token) for (const forget of lockListeners) forget();
  refresh();
}

/** Makes a queue: each work starts after the end of the one before. */
export function makeQueue() {
  let last: Promise<unknown> = Promise.resolve();
  return <T>(work: () => Promise<T>): Promise<T> => {
    const next = last.then(work, work);
    last = next.catch(() => undefined);
    return next;
  };
}
/** Runs the saves one after the other, so an old value never arrives last. */
export const inOrder = makeQueue();

export function errorText(e: unknown): string {
  return isUnreachable(e) ? "Tutti cannot reach the hub." : ConnectError.from(e).rawMessage;
}

export type Writer = { identityId: string; name: string; network: string; end: number };
const writers = new Map<string, Writer[]>();
const typingListeners = new Set<(id: string) => void>();

/** A person writes in a chat now. Without a name, the message of the person arrived. */
function setWriter(chat: string, { identityId, name, network }: Typing) {
  const now = Date.now();
  const others = (writers.get(chat) ?? []).filter((w) => w.identityId !== identityId && w.end > now);
  writers.set(chat, name ? [...others, { identityId, name, network, end: now + 10_000 }] : others);
  for (const l of typingListeners) l(chat);
}

/** The people who write in one of these chats now. Without a connection, nobody does. */
export function useWriters(ids: string[]): Writer[] {
  const [, again] = useState(0);
  const isOffline = useOffline();
  const now = ids.flatMap((id) => writers.get(id) ?? []).filter((w) => w.end > Date.now());
  const mine = useRef(ids);
  mine.current = ids;
  useEffect(() => {
    // A person who writes in a different chat changes nothing on this screen.
    const listener = (id: string) => {
      if (mine.current.includes(id)) again((n) => n + 1);
    };
    typingListeners.add(listener);
    return () => {
      typingListeners.delete(listener);
    };
  }, []);
  const end = now.length > 0 ? Math.min(...now.map((w) => w.end)) : undefined;
  useEffect(() => {
    if (!end) return;
    const timer = setTimeout(() => again((n) => n + 1), Math.max(0, end - Date.now()) + 50);
    return () => clearTimeout(timer);
  }, [end]);
  return isOffline ? [] : now;
}

let showNotification: (e: SubscribeResponse) => void = () => undefined;
/** Sets what happens with a notification of the hub. */
export const onNotification = (show: typeof showNotification) => {
  showNotification = show;
};

let givePicture: (id: string) => void = () => undefined;
/** Sets what happens when a different device wants a picture. */
export const onPictureWanted = (give: typeof givePicture) => {
  givePicture = give;
};

let offline = false;
let lost: ReturnType<typeof setTimeout> | undefined;
const offlineListeners = new Set<() => void>();

/** The hub answers, or it does not. A short pause does not count. */
function reaches(yes: boolean) {
  const set = (to: boolean) => {
    lost = undefined;
    if (offline === to) return;
    offline = to;
    for (const l of offlineListeners) l();
  };
  if (yes) {
    clearTimeout(lost);
    set(false);
  } else if (!offline) lost ??= setTimeout(() => set(true), 1500);
}

/** True while the hub does not answer. */
export const useOffline = () =>
  useSyncExternalStore(
    (l) => {
      offlineListeners.add(l);
      return () => offlineListeners.delete(l);
    },
    () => offline,
  );

let started = false;
let onReconnect: () => void = () => undefined;
/** Sets what happens when the hub answers again, for example after a restart. */
export const afterReconnect = (run: typeof onReconnect) => {
  onReconnect = run;
};

/** Listens to the hub for ever. After a disconnect, all the data loads again. */
export function startEvents() {
  if (started) return;
  started = true;
  // A device that loses its network keeps the old connection for a long time.
  let stream = new AbortController();
  if (typeof window !== "undefined") window.addEventListener?.("offline", () => stream.abort());
  void (async () => {
    for (let first = true; ; first = false) {
      try {
        let again = !first;
        stream = new AbortController();
        for await (const e of api.subscribe({}, { signal: stream.signal })) {
          reaches(true);
          if (again) onReconnect();
          again = false;
          const chat = e.personId || e.teamId;
          if (e.typing) {
            setWriter(chat, e.typing);
            continue;
          }
          if (e.pictureWanted) {
            givePicture(e.pictureWanted);
            continue;
          }
          if (e.notification) {
            try {
              showNotification(e);
            } catch {
              // A browser that cannot show it must not close the connection.
            }
          } else {
            if (e.kind === ChangeKind.CHAT) chatChanged(chat);
            notify(e.kind, e.personId, e.teamId);
          }
        }
      } catch (e) {
        // The hub stopped or the network failed. Try again below.
        checkSession(e);
      }
      reaches(false);
      await new Promise((r) => setTimeout(r, 1000));
    }
  })();
}

type Loaded<T> = { key: string; data?: T; error?: string; old?: boolean };

/**
 * Loads data, and loads it again when the hub reports one of the kinds. When
 * key changes, data is undefined until the new data arrives. Thus a component
 * never mixes the data of one filter with a different filter.
 *
 * The data of this device shows first. An old chat shows only when the hub does
 * not answer, because a chat opens at its first new message.
 *
 * Many events can arrive while the hub answers. They start one more load when
 * the answer is there, and not one load each. With `wants`, a screen ignores
 * the changes that it does not show.
 */
export function useLive<T>(
  key: string,
  kinds: ChangeKind[],
  load: (hub: Hub) => Promise<T>,
  wants?: (change: Change) => boolean,
) {
  const [state, setState] = useState<Loaded<T>>({ key });
  const latest = useRef({
    key,
    kinds,
    load,
    wants,
    turn: 0,
    shown: undefined as string | undefined,
    open: false,
    // The key of the load that the hub did not answer yet.
    busy: undefined as string | undefined,
    late: false,
  });
  latest.current.key = key;
  latest.current.kinds = kinds;
  latest.current.load = load;
  latest.current.wants = wants;

  const reload = useCallback(async () => {
    const turn = ++latest.current.turn;
    const forKey = latest.current.key;
    let next: Loaded<T>;
    const { load: get } = latest.current;
    let answered = false;
    // The hidden chats locked, and what the screen has was loaded while they
    // were open. The copy of the device, which never has a hidden chat, takes
    // its place at once. Without a copy, it goes away when the hub is slow or
    // does not answer.
    const open = isUnlocked();
    const stale = latest.current.open && !open;
    if (stale) {
      latest.current.open = false;
      latest.current.shown = undefined;
    }
    const drop = () => {
      if (stale && !answered && turn === latest.current.turn && latest.current.shown !== forKey)
        setState({ key: forKey });
    };
    const show = async (from: Hub, old = false) => {
      const data = await get(from).catch(() => undefined);
      if (data === undefined || answered || turn !== latest.current.turn) return;
      if (latest.current.shown === forKey) return;
      latest.current.shown = forKey;
      setState({ key: forKey, data, old });
    };
    if (latest.current.shown !== forKey) void show(saved);
    const slow = setTimeout(() => void show(savedOld, true).then(drop), 1500);
    latest.current.busy = forKey;
    latest.current.late = false;
    // The events that arrived during this load get one load together.
    const free = () => {
      if (turn !== latest.current.turn) return;
      latest.current.busy = undefined;
      if (latest.current.late && latest.current.key === forKey) void reload();
    };
    try {
      next = { key: forKey, data: await get(api) };
      if (turn === latest.current.turn) {
        latest.current.shown = forKey;
        latest.current.open = open;
      }
    } catch (e) {
      if (isUnreachable(e)) await show(savedOld, true);
      drop();
      const has = latest.current.shown === forKey;
      // The page tells one time that there is no connection.
      next = { key: forKey, error: has && isUnreachable(e) ? undefined : errorText(e) };
      // Keep the old data on a network failure, but not for a locked chat, or
      // for a chat of a space that the user closed.
      if (![Code.PermissionDenied, Code.FailedPrecondition].includes(ConnectError.from(e).code)) {
        setState((old) =>
          turn === latest.current.turn
            ? { ...next, ...(old.key === forKey && { data: old.data, old: old.old }) }
            : old,
        );
        free();
        return;
      }
      latest.current.shown = undefined;
    } finally {
      answered = true;
      clearTimeout(slow);
    }
    setState((old) => (turn === latest.current.turn ? next : old));
    free();
  }, []);

  // A new key needs new data.
  useEffect(() => {
    void reload();
    const listener: Listener = (change) => {
      const { kinds: mine, wants: cares, busy } = latest.current;
      if (change.kind !== ChangeKind.READY) {
        if (!mine.includes(change.kind) || cares?.(change) === false) return;
        // The answer on its way can be older than this event.
        if (busy === latest.current.key) {
          latest.current.late = true;
          return;
        }
      }
      void reload();
    };
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
      latest.current.late = false;
    };
  }, [key, reload]);

  const current = state.key === key ? state : { key };
  return { data: current.data, error: current.error, old: current.old ?? false, reload };
}

/**
 * Gives the answer from before when the new one says the same. The hub sends
 * many answers again with no change, and a component that gets the same object
 * does not render again.
 */
export function useSame<S extends DescMessage>(
  schema: S,
  next: MessageShape<S> | undefined,
): MessageShape<S> | undefined {
  const [last, setLast] = useState(next);
  if (next === last) return last;
  if (next && last && equals(schema, next, last)) return last;
  setLast(next);
  return next;
}

/** Runs an action and keeps its error text for the screen. */
export function useAction() {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const run = useCallback(async (action: () => Promise<unknown>): Promise<boolean> => {
    setBusy(true);
    setError("");
    try {
      await action();
      return true;
    } catch (e) {
      setError(errorText(e));
      return false;
    } finally {
      setBusy(false);
    }
  }, []);
  return { run, error, busy };
}
