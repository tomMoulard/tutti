import {
  create,
  type DescMessage,
  fromBinary,
  type Message as Proto,
  toBinary,
  toJsonString,
} from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type Transport } from "@connectrpc/connect";
import type {
  Chat,
  GetPersonChatRequest,
  GetPersonChatResponse,
  GetTeamChatRequest,
  ListChatsRequest,
  ListNetworksRequest,
  ListNetworksResponse,
  Message,
} from "./gen/tutti/v1/tutti_pb";
import { GetPersonChatResponseSchema, GetTeamChatResponseSchema } from "./gen/tutti/v1/tutti_pb";
import { keptName, setLastUser } from "./kept";

// This device keeps the last answers of the hub and the files that the user
// opened. A screen shows them at once, and also without a connection. A hidden
// chat never comes here: nothing is kept while the hidden chats are open.

const stores = ["answers", "files"] as const;
// The size and the last use of each file, so that nothing reads or writes a
// file to know them. They have their own database: a new store in the first one
// must wait until each window with an older page is closed.
const sizes = "sizes";
type Store = (typeof stores)[number] | typeof sizes;
type Saved = { data: Uint8Array; at: number };
type SavedFile = { type: string; data: ArrayBuffer; used: number };
type Size = { size: number; used: number };
// The chats of the last list, to know when a chat leaves it.
const lastList = "chats";

const maxFile = 25_000_000;
const maxFiles = 300_000_000;
/** A chat with fewer messages than this is a part of it, for example a preview. */
export const completeChat = 200;

const opened = new Map<string, { name: string; db: Promise<IDBDatabase> }>();
// An answer from before a removal must not come back after it.
let turn = 0;

function database(kind: "saved" | typeof sizes): Promise<IDBDatabase> {
  const name = keptName(kind);
  const old = opened.get(kind);
  if (old?.name === name) return old.db;
  const db = new Promise<IDBDatabase>((resolve, reject) => {
    const r = indexedDB.open(name, 1);
    r.onupgradeneeded = () => {
      for (const s of kind === sizes ? [sizes] : stores) r.result.createObjectStore(s);
    };
    r.onsuccess = () => {
      // A different page wants to change or remove the database, and waits for this one.
      r.result.onversionchange = () => {
        r.result.close();
        if (opened.get(kind)?.name === name) opened.delete(kind);
      };
      resolve(r.result);
    };
    r.onerror = () => reject(r.error);
  });
  opened.set(kind, { name, db });
  return db;
}

async function inStore<T>(
  store: Store,
  mode: IDBTransactionMode,
  use: (s: IDBObjectStore) => IDBRequest<T>,
): Promise<T | undefined> {
  if (typeof indexedDB === "undefined") return undefined;
  const db = await database(store === sizes ? sizes : "saved");
  const r = use(db.transaction(store, mode).objectStore(store));
  return new Promise((resolve, reject) => {
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error);
  });
}

const offName = "keep-nothing";
/** The user can turn it off for a device that other people use. */
export const keepsData = () =>
  typeof localStorage !== "undefined" && localStorage.getItem(keptName(offName)) === null;

/** Removes all the messages and files of the user from this device. */
export async function forgetSaved() {
  turn++;
  had.clear();
  written.clear();
  for (const s of [...stores, sizes] as const)
    await inStore(s, "readwrite", (x) => x.clear()).catch(() => undefined);
}

/** Removes all that another person must not find here after the log out. */
export async function forgetUser() {
  await forgetSaved();
  if (typeof localStorage !== "undefined") {
    localStorage.removeItem(keptName("drafts"));
    localStorage.removeItem(keptName("presses"));
    localStorage.removeItem(keptName("outbox"));
  }
  setLastUser();
}

export async function setKeepsData(on: boolean) {
  if (on) localStorage.removeItem(keptName(offName));
  else localStorage.setItem(keptName(offName), "1");
  if (!on) await forgetSaved();
}

// What a screen reads. An answer that is not here has a secret, or no use later.
const plain = new Set([
  "GetSettings",
  "ListNetworks",
  "ListTopics",
  "ListSpaces",
  "ListChats",
  "ListSections",
  "ListActivity",
  "ListPhotos",
  "ListCalls",
  "ListWorkflows",
  "ListRuns",
  "ListThreads",
  "ListMerges",
  "ListCalendars",
  "ListEvents",
  "GetThread",
  "ListDeviceFiles",
]);

/** True for the chats of the open space. A search asks for the ones of a different space, or of all of them. */
export const asksOpenSpace = (r: ListChatsRequest) => !r.allSpaces && !r.spaceId;

/** The name of an answer. Undefined for an answer that the device does not keep. */
function keyOf(schema: DescMessage, method: string, input: Proto, writes: boolean): string | undefined {
  // The answer to a search has the chats of the closed spaces.
  if (method === "ListChats" && !asksOpenSpace(input as ListChatsRequest)) return undefined;
  if (method === "ListNetworks" && (input as ListNetworksRequest).spaceId) return undefined;
  if (plain.has(method)) return `${method}/${toJsonString(schema, input)}`;
  if (method === "GetPersonChat") {
    const r = input as GetPersonChatRequest;
    const part = r.networks.length > 0 || r.topicId !== "" || r.withoutTopic || r.limit < completeChat;
    return writes && (part || !rows?.has(r.personId)) ? undefined : `${method}/${r.personId}`;
  }
  if (method === "GetTeamChat") {
    const r = input as GetTeamChatRequest;
    const part = r.onlyTeamIds.length > 0 || r.limit < completeChat;
    return writes && (part || !rows?.has(r.teamId)) ? undefined : `${method}/${r.teamId}`;
  }
  return undefined;
}

type Method = { name: string; input: DescMessage; output: DescMessage };

// What the device wrote for each name in this visit: a sum of the bytes, and
// the time. The hub gives the same answer many times, and one write is enough.
const written = new Map<string, { sum: string; at: number }>();
const hour = 3600_000;

/** A short sum of bytes. Two different answers have the same sum one time in billions. */
function sumOf(data: Uint8Array): string {
  let a = 0x811c9dc5;
  let b = 0;
  for (const x of data) {
    a = Math.imul(a ^ x, 0x01000193);
    b = (Math.imul(b, 31) + x) | 0;
  }
  return `${data.length}.${a}.${b}`;
}

/** The position of a live location is gone after its end, so this device keeps none. */
function withoutLive(answer: Proto): Proto {
  const { messages, pinned } = answer as Partial<GetPersonChatResponse>;
  if (!messages) return answer;
  const still = (all: Message[]) => all.map((m) => (m.live ? { ...m, place: undefined } : m));
  return { ...answer, messages: still(messages), ...(pinned && { pinned: still(pinned) }) } as Proto;
}

/** Prepares to keep an answer. The result keeps it, if nothing was removed since. */
export function keeper(method: Method, input: Proto): ((answer: Proto) => void) | undefined {
  if (!keepsData()) return undefined;
  const key = keyOf(method.input, method.name, input, true);
  if (!key) return undefined;
  const now = turn;
  return (answer) => {
    // The first screen of a new user must not come back later.
    const empty = method.name === "ListNetworks" && (answer as ListNetworksResponse).networks.length === 0;
    if (now !== turn || empty) return;
    const saved: Saved = { data: toBinary(method.output, withoutLive(answer)), at: Date.now() };
    const sum = sumOf(saved.data);
    const last = written.get(key);
    // The date of a chat tells that its copy is young, so it does not get old here.
    if (last?.sum === sum && saved.at - last.at < hour) return;
    written.set(key, { sum, at: saved.at });
    void inStore("answers", "readwrite", (s) => s.put(saved, key)).catch(() => void written.delete(key));
  };
}

/** True when a chat of this device has all that the list of the hub tells. */
function isNew(answer: Proto, input: { limit: number }): boolean {
  const a = answer as Proto & { messages: Message[]; hasMore: boolean };
  const request = input as GetPersonChatRequest | GetTeamChatRequest;
  // The copy is from before the assistant made this topic.
  if (
    "topicId" in request &&
    request.topicId &&
    !(answer as GetPersonChatResponse).topics.some((t) => t.id === request.topicId)
  )
    return false;
  const row = rows?.get("personId" in request ? request.personId : request.teamId);
  if (!row?.lastAt || (a.hasMore && a.messages.length < request.limit)) return false;
  const at = timestampMs(row.lastAt);
  // The list also counts the replies of a thread, which the chat does not show.
  const same = (m: Message) =>
    [m.sentAt, m.thread?.lastAt].some((x) => x !== undefined && timestampMs(x) === at);
  // The list does not count the answer to only one person of an email, nor a
  // removed first message of a thread. A chat can end with them.
  const person = "personId" in request;
  const last = a.messages.findLast(
    (m) => same(m) || !((person && m.teamId !== "") || (m.deleted && m.thread)),
  );
  // A newer last message on the device is a message that the list has no more.
  if (!last || !same(last)) return false;
  // The user can have read a part of the chat after the copy. Only the rest of a long chat can
  // hold more new messages than the copy.
  const unread = a.messages.filter((m) => m.unread).length;
  return unread === row.unread || (a.hasMore && unread > 0 && unread < row.unread);
}

/** Removes the messages whose time ended, as the hub does. The device can be without a connection. */
function dropExpired(answer: Proto): boolean {
  const a = answer as Proto & { messages?: Message[]; pinned?: Message[] };
  const stays = (m: Message) => m.keepsCopy || !m.expiresAt || timestampMs(m.expiresAt) > Date.now();
  let dropped = false;
  for (const name of ["messages", "pinned"] as const) {
    const all = a[name];
    if (!Array.isArray(all) || all.every(stays)) continue;
    a[name] = all.filter(stays);
    dropped = true;
  }
  return dropped;
}

/** The name of the small file with the words of a recording. */
export const wordsName = (fileId: string) => `words-${fileId}`;

// The files of the messages that delete themselves, and the words of their
// recordings. The device keeps no copy of them: nobody tells it later that such
// a file must go away.
const timedFiles = new Set<string>();

/** Finds these files in an answer, before a screen shows it. A copy from before the timer goes away. */
export function forgetTimedFiles(answer: Proto) {
  const { messages, pinned } = answer as Proto & { messages?: unknown; pinned?: unknown };
  // In the answer about the space, the messages are a number.
  const items = [messages, pinned].filter((x): x is Proto[] => Array.isArray(x)).flat();
  for (const item of items) {
    // A search gives each message with its chat.
    const m = ("message" in item ? item.message : item) as Partial<Message> | undefined;
    if (!m?.timerSeconds) continue;
    for (const id of (m.attachments ?? []).flatMap((a) => [a.id, wordsName(a.id)])) {
      if (timedFiles.has(id)) continue;
      timedFiles.add(id);
      for (const store of ["files", sizes] as const)
        void inStore(store, "readwrite", (s) => s.delete(id)).catch(() => undefined);
    }
  }
}

/** Applies the filter of a chat, as the hub does. */
function filtered(answer: Proto, input: Proto): Proto {
  if (answer.$typeName === GetPersonChatResponseSchema.typeName) {
    const a = answer as ReturnType<typeof create<typeof GetPersonChatResponseSchema>>;
    const { networks, topicId, withoutTopic } = input as GetPersonChatRequest;
    if (networks.length > 0) {
      a.messages = a.messages.filter((m) => networks.includes(m.network));
      if (!networks.includes(a.defaultNetwork)) a.defaultNetwork = networks[0] ?? "";
    }
    if (topicId || withoutTopic) a.messages = a.messages.filter((m) => m.topicId === topicId);
  }
  if (answer.$typeName === GetTeamChatResponseSchema.typeName) {
    const a = answer as ReturnType<typeof create<typeof GetTeamChatResponseSchema>>;
    const only = (input as GetTeamChatRequest).onlyTeamIds;
    if (only.length > 0) {
      a.messages = a.messages.filter((m) => only.includes(m.teamId));
      if (!only.includes(a.defaultTeamId)) a.defaultTeamId = only[0] ?? "";
    }
  }
  return answer;
}

/**
 * Answers each call from this device. It has the same methods as the hub. A
 * chat with new messages must open at the first one, so without `old` the
 * device gives only a chat that is complete.
 */
export const savedTransport = (old: boolean): Transport => ({
  async unary(method, _signal, _timeout, _header, input) {
    const request = create(method.input, input);
    const key = keepsData() ? keyOf(method.input, method.name, request, false) : undefined;
    const saved = key && (await inStore<Saved | undefined>("answers", "readonly", (s) => s.get(key)));
    const answer = saved ? fromBinary(method.output, saved.data) : undefined;
    if (answer) forgetTimedFiles(answer); // Also the ones of a message that goes away now.
    if (key && saved && answer && dropExpired(answer))
      void inStore("answers", "readwrite", (s) =>
        s.put({ ...saved, data: toBinary(method.output, answer) } satisfies Saved, key),
      ).catch(() => undefined);
    const isChat = method.name === "GetPersonChat" || method.name === "GetTeamChat";
    if (!answer || (isChat && !old && !isNew(answer, request as unknown as { limit: number })))
      throw new ConnectError("This device has no copy of it.", Code.NotFound);
    const message = filtered(answer, request) as ReturnType<typeof create<typeof method.output>>;
    const none = new Headers();
    return { stream: false, service: method.parent, method, header: none, trailer: none, message };
  },
  stream() {
    return Promise.reject(new ConnectError("a device has no stream", Code.Unimplemented));
  },
});

/**
 * Removes the chats that left the list, for example a chat that the user hid.
 * The lists, the threads, and the files can have a part of it too, also when
 * the device has no copy of the chat itself.
 */
async function forgetOthers(chats: Chat[]) {
  const ids = new Set(chats.filter((c) => !c.flags?.hidden).map((c) => c.target.value ?? ""));
  const keys = ((await inStore("answers", "readonly", (s) => s.getAllKeys())) ?? []).map(String);
  const before = (await inStore<string[] | undefined>("answers", "readonly", (s) => s.get(lastList))) ?? [];
  const isChat = (k: string) => /^Get(Person|Team)Chat\//.test(k);
  const left =
    before.some((id) => !ids.has(id)) || keys.some((k) => isChat(k) && !ids.has(k.split("/")[1] ?? ""));
  if (left) {
    turn++;
    written.clear();
    for (const k of keys) {
      const stays = isChat(k) ? ids.has(k.split("/")[1] ?? "") : !/^(GetThread|List)/.test(k);
      if (!stays) await inStore("answers", "readwrite", (s) => s.delete(k));
    }
    await inStore("files", "readwrite", (s) => s.clear());
    await inStore(sizes, "readwrite", (s) => s.clear());
  }
  if (left || before.length !== ids.size)
    await inStore("answers", "readwrite", (s) => s.put([...ids], lastList));
}

const maxChats = 100;
const day = 24 * 3600_000;
// The chats of the last list that the hub gave.
let rows: Map<string, Chat> | undefined;
// The state of each chat when it was saved. An event removes it.
const had = new Map<string, string>();
// The chats that an event named. The copy of such a chat is old, also when
// its last message and its number of new messages did not change.
const changed = new Set<string>();
let timer: ReturnType<typeof setTimeout> | undefined;
let works = false;
// A list arrived during the work.
let again = false;

const stateOf = (c: Chat) => `${c.lastAt?.seconds}.${c.lastAt?.nanos}/${c.unread}`;

/** The hub tells that a chat changed. */
export function chatChanged(id: string) {
  had.delete(id);
  changed.add(id);
}

/**
 * Gets the list of the hub. Without the hidden chats in it, the device then
 * gets the newest chats, one after the other, before the user opens them.
 */
export function chatsAre(chats: Chat[], unlocked: boolean, load: (c: Chat) => Promise<unknown>) {
  rows = new Map(chats.map((c) => [c.target.value ?? "", c]));
  if (!keepsData() || typeof indexedDB === "undefined") return;
  if (unlocked) {
    if (chats.some((c) => c.flags?.hidden)) void forgetOthers(chats).catch(() => undefined);
    return;
  }
  // The screen comes first.
  clearTimeout(timer);
  timer = setTimeout(() => void keepChats(load), 1500);
}

async function keepChats(load: (c: Chat) => Promise<unknown>) {
  again = works;
  if (works) return;
  works = true;
  try {
    await forgetOthers([...(rows?.values() ?? [])]);
    const next = () =>
      [...(rows?.entries() ?? [])]
        .filter(([, c]) => c.lastAt)
        .slice(0, maxChats)
        .find(([id, c]) => had.get(id) !== stateOf(c));
    for (let n = next(); n && keepsData(); n = next()) {
      const [id, c] = n;
      // Only the first look after a start can trust the copy of an earlier visit.
      const known = had.has(id) || changed.has(id) ? undefined : await savedChat(c);
      had.set(id, stateOf(c));
      changed.delete(id);
      if (!known) await load(c);
    }
  } catch {
    had.clear(); // The connection failed. The next list starts it again.
  } finally {
    works = false;
  }
  // A chat can be gone from the list that arrived during the work.
  if (again) await keepChats(load);
}

/** True when a chat from an earlier visit is complete. */
async function savedChat(c: Chat): Promise<boolean> {
  const { case: kind, value = "" } = c.target;
  const [name, schema] =
    kind === "teamId"
      ? (["GetTeamChat", GetTeamChatResponseSchema] as const)
      : (["GetPersonChat", GetPersonChatResponseSchema] as const);
  const s = await inStore<Saved | undefined>("answers", "readonly", (x) => x.get(`${name}/${value}`));
  if (!s || Date.now() - s.at > day) return false;
  const request = kind === "teamId" ? { teamId: value, limit: 0 } : { personId: value, limit: 0 };
  return isNew(fromBinary(schema as DescMessage, s.data), request);
}

const noteSize = (id: string, size: number, used = Date.now()) =>
  inStore(sizes, "readwrite", (s) => s.put({ size, used } satisfies Size, id)).catch(() => undefined);

/** The file from this device. */
export async function savedFile(id: string): Promise<Blob | undefined> {
  if (!keepsData()) return undefined;
  const now = turn;
  const f = await inStore<SavedFile | undefined>("files", "readonly", (s) => s.get(id)).catch(
    () => undefined,
  );
  if (!f || now !== turn) return undefined;
  void noteSize(id, f.data.byteLength);
  return new Blob([f.data], { type: f.type });
}

/**
 * Prepares to keep small files. The result keeps one, if nothing was removed
 * since. The next file that the user opens limits the space.
 */
export function smallKeeper() {
  const now = turn;
  return async (id: string, small: Blob) => {
    const data = await small.arrayBuffer();
    if (now !== turn || timedFiles.has(id) || !keepsData()) return;
    const file: SavedFile = { type: small.type, data, used: Date.now() };
    await inStore("files", "readwrite", (s) => s.put(file, id)).catch(() => undefined);
    await noteSize(id, data.byteLength);
  };
}

/** Keeps a file that the user opened. The oldest files make place for it. */
export async function saveOpened(id: string, file: Blob) {
  if (!keepsData() || file.size > maxFile) return;
  const now = turn;
  const data = await file.arrayBuffer();
  if (now !== turn || timedFiles.has(id)) return;
  await inStore("files", "readwrite", (s) => s.put({ type: file.type, data, used: Date.now() }, id));
  await noteSize(id, data.byteLength);
  await makePlace();
}

let place: Promise<void> = Promise.resolve();
let waits = false;

/** Limits the space, one run at a time. One run is for all the files that came before it starts. */
function makePlace(): Promise<void> {
  if (waits) return place;
  waits = true;
  place = place
    .then(() => {
      waits = false;
      return limitFiles();
    })
    .catch(() => undefined);
  return place;
}

/** Removes the files that were used the longest time ago, until the others are in the limit. */
async function limitFiles() {
  const ids = ((await inStore("files", "readonly", (s) => s.getAllKeys())) ?? []).map(String);
  const known = new Map<string, Size>();
  const store = (await database(sizes)).transaction(sizes).objectStore(sizes);
  const keys = store.getAllKeys();
  const values = store.getAll() as IDBRequest<Size[]>;
  await new Promise((resolve, reject) => {
    values.onsuccess = resolve;
    values.onerror = () => reject(values.error);
  });
  keys.result.forEach((k, i) => {
    const size = values.result[i];
    if (size) known.set(String(k), size);
  });
  // A file from an earlier version of the page has no size. It is read one time.
  for (const id of ids) {
    if (known.has(id)) continue;
    const f = await inStore<SavedFile | undefined>("files", "readonly", (s) => s.get(id));
    if (!f) continue;
    known.set(id, { size: f.data.byteLength, used: f.used });
    await noteSize(id, f.data.byteLength, f.used);
  }
  const here = new Set(ids);
  let total = 0;
  for (const [id, f] of [...known].sort((a, b) => b[1].used - a[1].used)) {
    if (here.has(id)) total += f.size;
    if (here.has(id) && total <= maxFiles) continue;
    await inStore("files", "readwrite", (s) => s.delete(id));
    await inStore(sizes, "readwrite", (s) => s.delete(id));
  }
}
