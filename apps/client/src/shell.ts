import { useEffect, useRef, useState } from "react";
import type { CameraRollPhoto } from "./gen/tutti/v1/tutti_pb";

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
  /** Asks for the face, the finger, or the PIN of the phone. The answer arrives in tuttiConfirmed. */
  confirm?: () => void;
  /** Signs a text after a face, a finger, or the PIN, with the first of the keys that the phone has. The answer arrives in tuttiSigned. */
  sign?: (keys: string, text: string, create: boolean) => void;
  /** Asks for the permission, then reads the contacts. The answer arrives in tuttiContacts. */
  readContacts?: () => void;
  /** What another app shared with Tutti, as JSON, or an empty text. It stays in the app until sharedEnd. */
  shared?: () => string;
  /** Asks for the part of a shared file from this byte, because a call has a limit. The answer arrives in tuttiSharedPart. */
  sharedPart?: (id: number, file: number, at: number) => void;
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

/** The address of this phone at Firebase or at Apple. The key and the secret are base64. */
type PushAnswer = { id?: string; key?: string; auth?: string; error?: string };

type Signed = { publicKey?: string; signature?: string; error?: string };

/** The functions that the Android app calls. */
type Hooks = {
  tuttiBack?: () => boolean;
  tuttiOpen?: () => void;
  tuttiPermission?: () => void;
  tuttiConfirmed?: (ok: boolean) => void;
  tuttiSigned?: (answer: Signed) => void;
  tuttiPush?: (answer: PushAnswer) => void;
  tuttiContacts?: (answer: BookAnswer) => void;
  tuttiShared?: () => void;
  tuttiSharedPart?: (part: SharedPart) => void;
};
/** What page.js of the Mac app and the iPhone app (apps/apple) gives to this page. It can be older too. */
type MacApp = {
  tuttiReadContacts?: () => Promise<BookAnswer>;
  /** Only in the iPhone app. */
  tuttiApplePush?: { start: () => Promise<PushAnswer>; stop: () => void };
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

const fromBase64 = (text: string) => Uint8Array.from(atob(text), (c) => c.charCodeAt(0));

/** The service that brings the notifications to an app of a phone while Tutti is closed. */
export type PhonePush = {
  by: "Firebase" | "Apple";
  /** What the hub needs to send to this phone. */
  start: () => Promise<{ id: string; key: Uint8Array<ArrayBuffer>; auth: Uint8Array<ArrayBuffer> }>;
  stop: () => void;
};

/** Undefined in a browser, and in an app that has no such service. */
export function phonePush(): PhonePush | undefined {
  const app = shell();
  const apple = hooks.tuttiApplePush;
  if (!app?.pushStart && !apple) return undefined;
  const ask = (): Promise<PushAnswer> =>
    apple?.start() ??
    new Promise((done) => {
      hooks.tuttiPush = done;
      app?.pushStart?.();
    });
  const start = async () => {
    const { id = "", key = "", auth = "", error } = await ask();
    if (error) throw new Error(error);
    return { id, key: fromBase64(key), auth: fromBase64(auth) };
  };
  return { by: apple ? "Apple" : "Firebase", start, stop: () => (apple ? apple.stop() : app?.pushStop?.()) };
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

/** Reads the address book of this device. Undefined where the page cannot do it. */
export function deviceBook(): { on: "phone" | "Mac"; read: () => Promise<DeviceBook> } | undefined {
  const app = shell();
  const ask = app?.readContacts ? () => readOnPhone(app) : hooks.tuttiReadContacts;
  if (!ask) return undefined;
  const read = async () => {
    const { region = "", contacts = [], error } = await ask();
    if (error) throw new Error(error);
    return { region, contacts };
  };
  return { on: app || /iPhone/.test(navigator.userAgent) ? "phone" : "Mac", read };
}

/** True in an app from before the contacts. */
export const isOldApp = () => !deviceBook() && Boolean(shell() ?? hooks.webkit?.messageHandlers?.tutti);

const partSize = 768 * 1024; // A multiple of 3, so each part is complete base64.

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
    let text = "";
    for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i + 8192));
    app.savePart(id, btoa(text));
  }
  return app.saveEnd(id);
}
