import { Code, ConnectError, createClient, type Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { useCallback, useEffect, useRef, useState } from "react";
import { ChangeKind, type SubscribeResponse, TuttiService } from "./gen/tutti/v1/tutti_pb";
import { UserService } from "./gen/tutti/v1/users_pb";

// The token stays in memory only, so a reload locks the hidden chats.
let unlockToken = "";

const addUnlock: Interceptor = (next) => (req) => {
  if (unlockToken) req.header.set("Tutti-Unlock", unlockToken);
  return next(req).catch((e) => {
    checkSession(e);
    throw e;
  });
};

/**
 * Loads the page again when the session ended, for example after a new
 * password on a different device. The page then asks for the login, and
 * nothing of the user stays in its memory.
 */
function checkSession(e: unknown) {
  if (ConnectError.from(e).code === Code.Unauthenticated) location.reload();
}

// The hub serves this page, so its address is the address of the page.
const baseUrl = typeof location === "undefined" ? "http://127.0.0.1:7800" : location.origin;
/** Reads or writes a file. It uses the same address and token as the API. */
export const files = (path: string, init?: RequestInit) => download(`/files${path}`, init);

export async function download(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  if (unlockToken) headers.set("Tutti-Unlock", unlockToken);
  const r = await fetch(`${baseUrl}${path}`, { ...init, headers });
  if (r.status === 401) location.reload();
  if (!r.ok) throw new Error((await r.text()).trim());
  return r;
}

export const api = createClient(TuttiService, createConnectTransport({ baseUrl, interceptors: [addUnlock] }));
/** The accounts. A visitor without a session can call it. */
export const users = createClient(UserService, createConnectTransport({ baseUrl }));

type Listener = (kind: ChangeKind) => void;
const listeners = new Set<Listener>();

function notify(kind: ChangeKind) {
  for (const l of listeners) l(kind);
}

const lockListeners = new Set<() => void>();
/** Runs when the hidden chats lock, to forget their content. */
export const onLock = (forget: () => void) => void lockListeners.add(forget);

export function setUnlockToken(token: string) {
  unlockToken = token;
  if (!token) for (const forget of lockListeners) forget();
  notify(ChangeKind.READY);
}

let lastSave: Promise<unknown> = Promise.resolve();
/** Runs the saves one after the other, so an old value never arrives last. */
export function inOrder<T>(save: () => Promise<T>): Promise<T> {
  const next = lastSave.then(save, save);
  lastSave = next;
  return next;
}

export function errorText(e: unknown): string {
  return ConnectError.from(e).rawMessage;
}

export type Writer = { name: string; network: string };
const writers = new Map<string, Writer & { end: number }>();
const typingListeners = new Set<() => void>();

function setWriter(id: string, writer?: Writer) {
  if (writer) writers.set(id, { ...writer, end: Date.now() + 6000 });
  else if (!writers.delete(id)) return;
  for (const l of typingListeners) l();
}

/** The person who writes in one of these chats now. */
export function useWriter(ids: string[]): Writer | undefined {
  const [, again] = useState(0);
  const now = ids.map((id) => writers.get(id)).find((w) => w && w.end > Date.now());
  useEffect(() => {
    const listener = () => again((n) => n + 1);
    typingListeners.add(listener);
    return () => {
      typingListeners.delete(listener);
    };
  }, []);
  useEffect(() => {
    if (!now) return;
    const timer = setTimeout(() => again((n) => n + 1), Math.max(0, now.end - Date.now()) + 50);
    return () => clearTimeout(timer);
  }, [now]);
  return now;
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
  void (async () => {
    for (let first = true; ; first = false) {
      try {
        let again = !first;
        for await (const e of api.subscribe({})) {
          if (again) onReconnect();
          again = false;
          const chat = e.personId || e.teamId;
          if (e.typing) {
            setWriter(chat, e.typing.name ? { name: e.typing.name, network: e.typing.network } : undefined);
            continue;
          }
          if (e.pictureWanted) {
            givePicture(e.pictureWanted);
            continue;
          }
          if (e.notification) showNotification(e);
          else notify(e.kind);
        }
      } catch (e) {
        // The hub stopped or the network failed. Try again below.
        checkSession(e);
      }
      await new Promise((r) => setTimeout(r, 1000));
    }
  })();
}

type Loaded<T> = { key: string; data?: T; error?: string };

/**
 * Loads data, and loads it again when the hub reports one of the kinds. When
 * key changes, data is undefined until the new data arrives. Thus a component
 * never mixes the data of one filter with a different filter.
 */
export function useLive<T>(key: string, kinds: ChangeKind[], load: () => Promise<T>) {
  const [state, setState] = useState<Loaded<T>>({ key });
  const latest = useRef({ key, kinds, load, turn: 0 });
  latest.current.key = key;
  latest.current.kinds = kinds;
  latest.current.load = load;

  const reload = useCallback(async () => {
    const turn = ++latest.current.turn;
    const forKey = latest.current.key;
    let next: Loaded<T>;
    try {
      next = { key: forKey, data: await latest.current.load() };
    } catch (e) {
      next = { key: forKey, error: errorText(e) };
      // Keep the old data on a network failure, but not for a locked chat.
      if (ConnectError.from(e).code !== Code.PermissionDenied) {
        setState((old) =>
          turn === latest.current.turn ? { ...next, data: old.key === forKey ? old.data : undefined } : old,
        );
        return;
      }
    }
    setState((old) => (turn === latest.current.turn ? next : old));
  }, []);

  // A new key needs new data.
  useEffect(() => {
    void reload();
    const listener: Listener = (kind) => {
      if (kind === ChangeKind.READY || latest.current.kinds.includes(kind)) void reload();
    };
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  }, [key, reload]);

  const current = state.key === key ? state : { key };
  return { data: current.data, error: current.error, reload };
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
