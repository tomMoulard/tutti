import { Code, ConnectError, createClient, type Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { useCallback, useEffect, useRef, useState } from "react";
import { ChangeKind, TuttiService } from "./gen/tutti/v1/tutti_pb";

// The token stays in memory only, so a reload locks the hidden chats.
let unlockToken = "";

const addUnlock: Interceptor = (next) => (req) => {
  if (unlockToken) req.header.set("Tutti-Unlock", unlockToken);
  return next(req);
};

// The hub serves this page, so its address is the address of the page.
const baseUrl = typeof location === "undefined" ? "http://127.0.0.1:7800" : location.origin;
export const api = createClient(TuttiService, createConnectTransport({ baseUrl, interceptors: [addUnlock] }));

type Listener = (kind: ChangeKind) => void;
const listeners = new Set<Listener>();

function notify(kind: ChangeKind) {
  for (const l of listeners) l(kind);
}

export function setUnlockToken(token: string) {
  unlockToken = token;
  notify(ChangeKind.READY);
}

export function errorText(e: unknown): string {
  return ConnectError.from(e).rawMessage;
}

let started = false;

/** Listens to the hub for ever. After a disconnect, all the data loads again. */
export function startEvents() {
  if (started) return;
  started = true;
  void (async () => {
    for (;;) {
      try {
        for await (const e of api.subscribe({})) notify(e.kind);
      } catch {
        // The hub stopped or the network failed. Try again below.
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
