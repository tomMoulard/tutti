import { useEffect, useRef, useState } from "react";
import { type ActionInfo, isGlobal, keysOf } from "./actions";
import type { CameraRollPhoto, LoginWindow } from "./gen/tutti/v1/tutti_pb";

/**
 * What the Android app (apps/android) gives to this page. The app is only a
 * window for the page, so it holds the few things that a page cannot do there.
 * An installed app can be older than this page: never remove a method here.
 */
export type Shell = {
  /** True while the app is on the screen. The page alone does not know it. */
  looks: () => boolean;
  notifyState: () => string;
  askToNotify: () => void;
  notify: (title: string, body: string, target: string) => void;
  /** Not in an app from before the options. They are a JSON object. The app shows one "id" one time. */
  notifyWith?: (title: string, body: string, target: string, options: string) => void;
  /**
   * Asks Firebase for the address of this phone, for the notifications while Tutti is closed. The
   * answer arrives in tuttiPush.
   */
  pushStart?: () => void;
  /** Ends this address. */
  pushStop?: () => void;
  /** The Firebase project of the app, or an empty text. */
  pushProject?: () => string;
  /**
   * The address of this phone for its own connection to the hub, with its keys, as JSON. The
   * connection brings the notifications while Tutti is closed, without Firebase.
   */
  directAddress?: () => string;
  /** The hub knows the address now, so the app connects. */
  directStart?: () => void;
  /** Ends the connection, and forgets the address. */
  directStop?: () => void;
  /** Asks for the permission to read and to send SMS. The answer arrives in tuttiSms. */
  askForSms?: () => void;
  /** Tells if the user permits it. It asks nothing. */
  mayUseSms?: () => boolean;
  /** The model of the phone. */
  phoneName?: () => string;
  /** The hub knows this secret now, so the app gives it the SMS and sends the ones of Tutti. */
  startSms?: (secret: string) => void;
  stopSms?: () => void;
  /** True when Android can hold the connection back while the phone sleeps. */
  directSleeps?: () => boolean;
  /** Asks the user to permit the connection at all times. tuttiBattery tells the end of the question. */
  askToStayAwake?: () => void;
  /** True while Do Not Disturb is on. */
  isQuiet?: () => boolean;
  /**
   * The target of the notification that the user touched, one time. After a "#" is a button.
   * Some buttons can wait in the app, so the page asks until the answer is empty.
   */
  takeTarget: () => string;
  /** Writes a file in the downloads, in parts, because a call has a limit. */
  saveStart: (name: string, type: string) => number;
  savePart: (id: number, base64: string) => void;
  saveEnd: (id: number) => unknown;
  /**
   * Starts a file in the photos of the phone. savePart and saveEnd do the rest,
   * without a word to the user, and then saveEnd tells if it worked.
   */
  photoStart?: (name: string, type: string) => number;
  colors: (background: string, dark: boolean) => void;
  /** Stops the pictures of the screen, and hides Tutti in the list of the open apps. */
  cover?: (blockScreenshots: boolean, hideInSwitcher: boolean) => void;
  /** Only in an app from before the fixed address: asks for a different address of the hub. */
  changeServer?: () => void;
  /** The hosted server and the one of the user, as JSON. */
  servers?: () => string;
  /** Opens the server at this address in place of this page. tuttiServer tells why it does not. */
  openServer?: (address: string) => void;
  /** Asks for the face, the finger, or the PIN of the phone. The answer arrives in tuttiConfirmed. */
  confirm?: () => void;
  /** Opens the settings of the app on the phone, with its permissions. */
  openSettings?: () => void;
  /** Signs a text after a face, a finger, or the PIN, with the first of the keys that the phone has. The answer arrives in tuttiSigned. */
  sign?: (keys: string, text: string, create: boolean) => void;
  /** Asks for the permission, then reads the contacts. The answer arrives in tuttiContacts. */
  readContacts?: () => void;
  /** Tells if the user permits it. It asks nothing. */
  mayReadContacts?: () => boolean;
  /** Asks for the permission, then adds a contact, a NewDeviceContact as JSON. The answer arrives in tuttiContactAdded. */
  addContact?: (contact: string) => void;
  /** What another app shared with Tutti, as JSON, or an empty text. It stays in the app until sharedEnd. */
  shared?: () => string;
  /** Asks for the part of a shared file from this byte, because a call has a limit. The answer arrives in tuttiSharedPart. */
  sharedPart?: (id: number, file: number, at: number) => void;
  /** Opens the login page of a network in a window of its own. The answer arrives in tuttiLoggedIn. */
  openLogin?: (wish: string) => void;
  /** Closes this window. No answer arrives after that. */
  closeLogin?: () => void;
  /** The app forgets what was shared. The page calls it after a chat, a cancel, and a log out. */
  sharedEnd?: (id: number) => void;
};

/** A file that Tutti cannot take has an error. The size is -1 when the other app does not tell it. */
export type SharedFile = { name: string; type: string; size: number; error?: string };
/** What another app of the phone shared: a text, a link, or files. */
export type Shared = { id: number; text: string; files: SharedFile[] };
type SharedPart = { id: number; file: number; at: number; data?: string; last?: boolean; error?: string };

/** The photo is base64. An older app does not give it. */
export type DeviceContact = { name: string; phones: string[]; emails: string[]; photo?: string };
/** The region is the country of the device. It completes the local numbers. */
export type DeviceBook = { region: string; contacts: DeviceContact[] };
type BookAnswer = Partial<DeviceBook> & { error?: string };

/** The photo is base64. */
export type NewDeviceContact = {
  firstName: string;
  lastName: string;
  phones: string[];
  emails: string[];
  photo?: string;
};
/** Nothing is added when a contact of the device has one of the addresses. */
type AddedAnswer = { added?: boolean; error?: string };

/** The address of this phone, which the hub needs to send to it. The key and the secret are base64. */
type PushAnswer = { id?: string; key?: string; auth?: string; error?: string };

/** The cookies of a login by name, an error, or nothing when the user closed the window. */
type LoginAnswer = { cookies?: Record<string, string>; error?: string };

type Signed = { publicKey?: string; signature?: string; error?: string };

/** The functions that the Android app calls. */
type Hooks = {
  tuttiBack?: () => boolean;
  tuttiOpen?: () => void;
  tuttiPermission?: () => void;
  tuttiConfirmed?: (ok: boolean) => void;
  tuttiSigned?: (answer: Signed) => void;
  tuttiPush?: (answer: PushAnswer) => void;
  tuttiBattery?: () => void;
  tuttiSms?: (allowed: boolean) => void;
  tuttiContacts?: (answer: BookAnswer) => void;
  tuttiContactAdded?: (answer: AddedAnswer) => void;
  tuttiLoggedIn?: (answer: LoginAnswer) => void;
  tuttiShared?: () => void;
  tuttiSharedPart?: (part: SharedPart) => void;
  tuttiServer?: (problem: string) => void;
  tuttiGlobalKey?: (id: string) => void;
  /** The name of the space in the Focus that is on, or an empty text. */
  tuttiFocus?: (space: string) => void;
  /** The commands whose keys the Mac did not give, with a comma between them. */
  tuttiKeysRefused?: (ids: string) => void;
};
/** What page.js of the Mac app and the iPhone app (apps/apple) gives to this page. It can be older too. */
type MacApp = {
  tuttiReadContacts?: () => Promise<BookAnswer>;
  tuttiMayReadContacts?: () => Promise<boolean>;
  tuttiAddContact?: (contact: NewDeviceContact) => Promise<AddedAnswer>;
  tuttiOpenLogin?: (wish: string) => Promise<LoginAnswer>;
  tuttiCloseLogin?: () => void;
  /** Only in the iPhone app. */
  tuttiApplePush?: { start: () => Promise<PushAnswer>; stop: () => void };
  /** Only in the iPhone app: asks for the space of its Focus. The answer arrives in tuttiFocus. */
  tuttiAskFocus?: () => void;
  /** Only in the Mac app: takes these keys from all the apps of the computer. */
  tuttiGlobalKeys?: (keys: Record<string, string>) => void;
  webkit?: { messageHandlers?: { tutti?: object } };
};
const hooks = globalThis as typeof globalThis & Hooks & MacApp & { TuttiShell?: Shell };

/** Undefined in a browser. */
export const shell = () => hooks.TuttiShell;

/** Connects the back button of the phone. back returns false on the first screen. */
export function useShell(back: () => boolean, open: (target: string) => void) {
  const now = useRef({ back, open });
  now.current = { back, open };
  useEffect(() => {
    hooks.tuttiBack = () => {
      // The newest window closes first, as it does with the Escape key.
      if (document.querySelector('[role="dialog"], [role="menu"]')) {
        document.dispatchEvent(new KeyboardEvent("keyup", { key: "Escape", bubbles: true }));
        return true;
      }
      return now.current.back();
    };
    hooks.tuttiOpen = () => {
      // The limit is for an app that gives the same target each time.
      for (let i = 0; i < 100; i++) {
        const target = shell()?.takeTarget();
        if (!target) return;
        now.current.open(target);
      }
    };
    hooks.tuttiOpen(); // The notification can start the app.
  }, []);
}

/** The Focus of the iPhone, whose filter names a space. */
export const focusSpace = {
  get ask() {
    return hooks.tuttiAskFocus;
  },
  set onChange(act: ((space: string) => void) | undefined) {
    hooks.tuttiFocus = act;
  },
};

/** True in the Mac app, whose keys also work while a different app is in front. */
export const hasGlobalKeys = () => hooks.tuttiGlobalKeys !== undefined;

let globalKeys: Record<string, string> = {};

/** Gives the global keys to the Mac app, which shows its window when the user presses one of them. */
export function useGlobalKeys(
  list: ActionInfo[],
  changed: Record<string, string>,
  onQuickMessage: () => void,
) {
  const keys = JSON.stringify(
    Object.fromEntries(list.filter(isGlobal).map((a) => [a.id, keysOf(a, changed)])),
  );
  useEffect(() => {
    globalKeys = JSON.parse(keys);
    hooks.tuttiGlobalKeys?.(globalKeys);
  }, [keys]);
  const quick = useRef(onQuickMessage);
  quick.current = onQuickMessage;
  useEffect(() => {
    hooks.tuttiGlobalKey = (id) => id === "quick-message" && quick.current();
    return () => {
      hooks.tuttiGlobalKey = undefined;
    };
  }, []);
}

/**
 * For the page that changes the keys. While the page waits for new ones, the app takes none,
 * because macOS does not give a global key to a page. Returns the commands whose keys the Mac did
 * not give.
 */
export function useGlobalKeyChoice(waits: boolean): string[] {
  const [refused, setRefused] = useState<string[]>([]);
  useEffect(() => {
    hooks.tuttiKeysRefused = (ids) => setRefused(ids.split(","));
    return () => {
      hooks.tuttiKeysRefused = undefined;
    };
  }, []);
  useEffect(() => {
    hooks.tuttiGlobalKeys?.(waits ? {} : globalKeys); // The answer is in tuttiKeysRefused.
    return () => hooks.tuttiGlobalKeys?.(globalKeys);
  }, [waits]);
  return refused;
}

/**
 * What another app shared, and how to forget it. Only the screen of a user that
 * is in calls this, so a share waits in the app behind the login and the lock.
 */
export function useShared(): [Shared | undefined, () => void] {
  const [shared, setShared] = useState<Shared>();
  useEffect(() => {
    hooks.tuttiShared = () => {
      const text = shell()?.shared?.();
      if (text) setShared(JSON.parse(text));
    };
    hooks.tuttiShared(); // The share can start the app.
    return () => {
      hooks.tuttiShared = undefined;
    };
  }, []);
  const forget = () => {
    if (shared) shell()?.sharedEnd?.(shared.id);
    setShared(undefined);
  };
  return [shared, forget];
}

/**
 * The app forgets what was shared, also when no screen took it. A user that
 * leaves must not give it to the next user of this phone.
 */
export function forgetShared() {
  const app = shell();
  const text = app?.shared?.();
  if (text) app?.sharedEnd?.(JSON.parse(text).id);
}

/** Reads one shared file from the app, one part after the other. */
export function readShared(shared: Shared, file: number): Promise<File> {
  const about = shared.files[file];
  return new Promise((done, fail) => {
    const parts: ArrayBuffer[] = [];
    let size = 0;
    const next = () => shell()?.sharedPart?.(shared.id, file, size);
    hooks.tuttiSharedPart = (part) => {
      // An answer for an older question of this page is not the next part.
      if (part.id !== shared.id || part.file !== file || part.at !== size) return;
      if (part.error) return fail(new Error(part.error));
      const bytes = fromBase64(part.data ?? "");
      parts.push(bytes.buffer);
      size += bytes.length;
      if (part.last) done(new File(parts, about?.name ?? "File", { type: about?.type }));
      else next();
    };
    next();
  });
}

export function askShellToNotify(app: Shell): Promise<string> {
  return new Promise((done) => {
    hooks.tuttiPermission = () => done(app.notifyState());
    app.askToNotify();
  });
}

export const fromBase64 = (text: string) => Uint8Array.from(atob(text), (c) => c.charCodeAt(0));

export function toBase64(bytes: Uint8Array): string {
  let text = "";
  for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(text);
}

/** A way for the notifications to the app of a phone while Tutti is closed. */
export type PhonePush = {
  by: "Firebase" | "Apple" | "connection";
  /** What the hub needs to send to this phone. */
  start: () => Promise<{ id: string; key: Uint8Array<ArrayBuffer>; auth: Uint8Array<ArrayBuffer> }>;
  /** The hub has the address, and uses only this way now. */
  saved?: () => void;
  stop: () => void;
};

/** The ways of this app, the best one first. A browser has none. */
export function phonePushes(): PhonePush[] {
  const app = shell();
  const apple = hooks.tuttiApplePush;
  const start = (ask: () => Promise<PushAnswer>) => async () => {
    const { id = "", key = "", auth = "", error } = await ask();
    if (error) throw new Error(error);
    return { id, key: fromBase64(key), auth: fromBase64(auth) };
  };
  if (apple) return [{ by: "Apple", start: start(apple.start), stop: apple.stop }];
  const ways: PhonePush[] = [];
  if (app?.pushStart) {
    const ask = () =>
      new Promise<PushAnswer>((done) => {
        hooks.tuttiPush = done;
        app.pushStart?.();
      });
    ways.push({ by: "Firebase", start: start(ask), saved: endConnection, stop: () => app.pushStop?.() });
  }
  if (app?.directAddress) {
    const ask = async () => JSON.parse(app.directAddress?.() ?? "{}");
    ways.push({ by: "connection", start: start(ask), saved: () => app.directStart?.(), stop: endConnection });
  }
  return ways;
}

/** The app ends its own connection to the hub. */
export const endConnection = () => shell()?.directStop?.();

/** The SMS of the phone that shows this page. */
export type PhoneSms = {
  name: string;
  may: () => boolean;
  /** Asks the user, and tells the answer. */
  allow: () => Promise<boolean>;
  start: (secret: string) => void;
  openSettings: () => void;
};

/** Undefined where the app cannot carry SMS. */
export function phoneSms(): PhoneSms | undefined {
  const app = shell();
  if (!app?.askForSms) return undefined;
  const allow = () =>
    new Promise<boolean>((done) => {
      hooks.tuttiSms = done;
      app.askForSms?.();
    });
  return {
    name: app.phoneName?.() ?? "",
    may: () => app.mayUseSms?.() ?? false,
    allow,
    start: (secret) => app.startSms?.(secret),
    openSettings: () => app.openSettings?.(),
  };
}

/** The app gives no SMS to the hub after this. */
export const stopSms = () => shell()?.stopSms?.();

/** The address of the hosted server, and the one that the user entered or an empty text. */
export type Servers = { hosted: string; own: string };

/** The servers that this app can open. Undefined where the page belongs to one server. */
export function servers(): Servers | undefined {
  const text = shell()?.servers?.();
  return text ? JSON.parse(text) : undefined;
}

/** The Mac app, the iPhone app, and an old Android app give each other address to the browser. */
export const opensOneServer = () => isApp() && !shell()?.openServer;

/** Leaves this page for the one of a different server. The phone app returns only with a problem. */
export async function openServer(address: string): Promise<void> {
  if (!shell()?.openServer) return location.assign(address);
  await new Promise((_, fail) => {
    hooks.tuttiServer = (problem) => fail(new Error(problem));
    shell()?.openServer?.(address);
  });
}

/** Asks Android to let the connection live while the phone sleeps. */
export function askToStayAwake(): Promise<void> {
  return new Promise((done) => {
    hooks.tuttiBattery = done;
    shell()?.askToStayAwake?.();
  });
}

export function confirmOnPhone(app: Shell): Promise<void> {
  return new Promise((done, fail) => {
    hooks.tuttiConfirmed = (ok) =>
      ok ? done() : fail(new Error("The phone did not confirm that it is you."));
    app.confirm?.();
  });
}

/** Answers a question of the hub with the key of the phone. */
export function signOnPhone(app: Shell, optionsJson: string, create: boolean): Promise<string> {
  const { keys, text } = JSON.parse(optionsJson);
  return new Promise((done, fail) => {
    hooks.tuttiSigned = ({ error, ...answer }) =>
      error ? fail(new Error(error)) : done(JSON.stringify(answer));
    app.sign?.(keys.join(), text, create);
  });
}

function readOnPhone(app: Shell): Promise<BookAnswer> {
  return new Promise((done) => {
    hooks.tuttiContacts = done;
    app.readContacts?.();
  });
}

function addOnPhone(app: Shell, contact: NewDeviceContact): Promise<AddedAnswer> {
  return new Promise((done) => {
    hooks.tuttiContactAdded = done;
    app.addContact?.(JSON.stringify(contact));
  });
}

export type AddressBook = {
  on: "phone" | "Mac";
  read: () => Promise<DeviceBook>;
  /** Tells if the user permits it, without a question. Not in an older app. */
  mayRead?: () => Promise<boolean>;
  /** Tells if the contact is new on the device. Not in an older app. */
  add?: (contact: NewDeviceContact) => Promise<boolean>;
};

/** The address book of this device. Undefined where the page cannot read it. */
export function deviceBook(): AddressBook | undefined {
  const app = shell();
  const ask = app?.readContacts ? () => readOnPhone(app) : hooks.tuttiReadContacts;
  if (!ask) return undefined;
  const read = async () => {
    const { region = "", contacts = [], error } = await ask();
    if (error) throw new Error(error);
    return { region, contacts };
  };
  const mayRead = app?.mayReadContacts
    ? async () => app.mayReadContacts?.() ?? false
    : hooks.tuttiMayReadContacts;
  const askToAdd = app?.addContact
    ? (contact: NewDeviceContact) => addOnPhone(app, contact)
    : hooks.tuttiAddContact;
  const add =
    askToAdd &&
    (async (contact: NewDeviceContact) => {
      const { added = false, error } = await askToAdd(contact);
      if (error) throw new Error(error);
      return added;
    });
  return { on: app || /iPhone/.test(navigator.userAgent) ? "phone" : "Mac", read, mayRead, add };
}

/** True in the Android, Mac, or iPhone app, also in an old one. */
export const isApp = () => Boolean(shell() ?? hooks.webkit?.messageHandlers?.tutti);

/** True in an app from before the contacts. */
export const isOldApp = () => !deviceBook() && isApp();

function openOnPhone(app: Shell, wish: string): Promise<LoginAnswer> {
  return new Promise((done) => {
    hooks.tuttiLoggedIn = done;
    app.openLogin?.(wish);
  });
}

let cancelLogin = () => {};

/** Closes the login page of a network. The user then sent nothing, also when the cookies are on their way. */
export const closeLogin = () => cancelLogin();

/**
 * Opens the login page of a network in a window of the app. It gives the headers that the hub needs,
 * or nothing when the user closed the window. Undefined where only a paste works. The headers are
 * as strong as a password, so nothing here keeps them.
 */
export function loginWindow(): ((page: LoginWindow) => Promise<string | undefined>) | undefined {
  const app = shell();
  const open = app?.openLogin ? (wish: string) => openOnPhone(app, wish) : hooks.tuttiOpenLogin;
  if (!open) return undefined;
  const close = () => (app ? app.closeLogin?.() : hooks.tuttiCloseLogin?.());
  return async ({ name, start, site, domains, needed, optional, unfinished }) => {
    const wish = { name, start, site, domains, needed, optional, unfinished };
    closeLogin();
    const cancelled = new Promise<LoginAnswer>((done) => {
      cancelLogin = () => {
        close();
        done({});
      };
    });
    const { cookies, error } = await Promise.race([open(JSON.stringify(wish)), cancelled]);
    if (error) throw new Error(error);
    if (!cookies) return undefined;
    const pairs = Object.entries(cookies).map(([key, value]) => `${key}=${value}`);
    return `Cookie: ${pairs.join("; ")}\nUser-Agent: ${navigator.userAgent}`;
  };
}

const partSize = 768 * 1024; // A multiple of 3, so each part is complete base64.

type Place = {
  createWritable: () => Promise<{ write: (data: Blob) => Promise<void>; close: () => Promise<void> }>;
};

/** The window that asks for the place of a file. Only some browsers have it. */
const placeWindow = () =>
  (globalThis as { showSaveFilePicker?: (o: { suggestedName: string }) => Promise<Place> })
    .showSaveFilePicker;

/** True where Tutti can ask for the place of a file. */
export const canAskPlace = () => !isApp() && placeWindow() !== undefined;

/** Asks for the place of a file, then puts the file there. Nothing happens when the user closes the window. */
export async function saveFileIn(data: () => Promise<Blob>, name: string) {
  const place = await placeWindow()?.({ suggestedName: name }).catch((e) => {
    if (e instanceof DOMException && e.name === "AbortError") return undefined;
    throw e;
  });
  if (!place) return;
  const content = await data();
  const file = await place.createWritable();
  await file.write(content);
  await file.close();
}

/** Gives a file to the user. The address must be a blob of this page. */
export async function saveFile(url: string, name: string) {
  const app = shell();
  if (!app) {
    const link = document.createElement("a");
    link.href = url;
    link.download = name;
    link.click();
    return;
  }
  const data = await (await fetch(url)).blob();
  await writeFile(app, app.saveStart(name, data.type), data);
}

/**
 * Puts a photo in the photos of the phone. Many networks give one name to all
 * the photos, and Android takes the same name about 30 times only. The end of the
 * ID makes each name different. Without this method, nothing happens.
 */
export async function savePhoto(app: Shell, data: Blob, photo: CameraRollPhoto) {
  const name = photo.name.replace(/(\.[^.]*)?$/, ` ${photo.attachmentId.slice(-12)}$1`);
  const saved = await writeFile(app, app.photoStart?.(name, photo.mediaType) ?? -1, data);
  if (saved === false) throw new Error("The phone cannot save this photo.");
}

async function writeFile(app: Shell, id: number, data: Blob) {
  if (id < 0) throw new Error("The phone cannot save this file.");
  for (let at = 0; at < data.size; at += partSize) {
    const bytes = new Uint8Array(await data.slice(at, at + partSize).arrayBuffer());
    app.savePart(id, toBase64(bytes));
  }
  return app.saveEnd(id);
}
