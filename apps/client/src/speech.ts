import { useEffect, useSyncExternalStore } from "react";
import { api, download, isUnlocked, orSaved } from "./api";
import type { Attachment, Settings, SpeechFile } from "./gen/tutti/v1/tutti_pb";
import { usePrefs } from "./prefs";
import { savedFile, smallKeeper, wordsName } from "./saved";
import { shelf } from "./shelf";

// This device writes a voice message as text itself, with the program TinyASR
// and one pack for some languages. The hub gives the files one time, and they
// stay here. The text stays here too. speech.worker.ts does the work.

/** A part of the program, or a pack with its languages. The ID is its name at the hub. */
export type Kept = { id: string; languages: string[]; data: Blob };
export type Job = { files: Kept[]; languages: string[]; sound: Float32Array };
export type Answer = { text: string } | { missing: string } | { problem: string };

const rate = 16000;
const maxSeconds = 600; // As at the hub: only the start of a longer recording gets a text.
// The browser reads a complete recording, and needs much more memory for it than the file has.
const maxBytes = 20_000_000;
const maxMs = 30 * 60_000;
const restAfter = 60_000;

/** The smallest program that needs SIMD, which an old browser does not have. */
const simd = Uint8Array.of(
  ...[0, 97, 115, 109, 1, 0, 0, 0, 1, 5, 1, 96, 0, 1, 123, 3, 2, 1, 0, 10, 10, 1, 8, 0, 65, 0, 253, 15, 253],
  ...[98, 11],
);

/** True when this device has the functions and the memory for it. */
export function canHear(): boolean {
  const { deviceMemory = 4 } = (globalThis.navigator ?? {}) as { deviceMemory?: number };
  const functions = ["Worker", "DecompressionStream", "OfflineAudioContext", "indexedDB", "WebAssembly"];
  return deviceMemory >= 2 && functions.every((f) => f in globalThis) && WebAssembly.validate(simd);
}

/** The options for voice messages, as this device and its hub can follow them. */
export function possibleVoice(s: Settings, hubCan: boolean): Settings {
  const deviceCan = canHear();
  return {
    ...s,
    noVoiceText: s.noVoiceText || !(hubCan || deviceCan),
    voiceTextOnDevice: deviceCan && (s.voiceTextOnDevice || !hubCan),
  };
}

const names = new Intl.DisplayNames("en", { type: "language" });
/** For example "Norwegian" for the code "no-Bokmål". */
export const languageName = (code: string) => names.of(code.split("-")[0] ?? code) ?? code;
export const languageNames = (codes: string[]) => [...new Set(codes.map(languageName))].join(", ");

const files = shelf<Kept>("tutti-speech", "files");
let kept: Kept[] | undefined;
const listeners = new Set<() => void>();

async function look() {
  kept = await files.all().catch(() => []);
  for (const tell of listeners) tell();
}

/** The files of this device. Undefined until it has looked. */
export function useKeptSpeech(): Kept[] | undefined {
  useEffect(() => {
    if (!kept) void look();
  }, []);
  return useSyncExternalStore(
    (tell) => {
      listeners.add(tell);
      return () => listeners.delete(tell);
    },
    () => kept,
  );
}

/** Where a voice message becomes text now, and if this device still needs the download for it. */
export function useVoiceText() {
  const { voiceText, voiceOnDevice } = usePrefs();
  const mine = useKeptSpeech();
  const needs = voiceText && voiceOnDevice && mine !== undefined && !mine.some((f) => f.languages.length > 0);
  const ready = voiceText && (!voiceOnDevice || (mine !== undefined && !needs));
  return { ready, needs, onDevice: voiceOnDevice, languages: mine?.flatMap((f) => f.languages) ?? [] };
}

/** Gets files from the hub, the packs last, so a device with a pack has the program too. */
export async function getSpeech(list: SpeechFile[], signal: AbortSignal, onPart: (part: number) => void) {
  const total = list.reduce((sum, f) => sum + Number(f.bytes), 0);
  let done = 0;
  const count = () =>
    new TransformStream<Uint8Array, Uint8Array>({
      transform(piece, to) {
        done += piece.length;
        onPart(done / total);
        to.enqueue(piece);
      },
    });
  try {
    for (const { name, languages } of list.toSorted((a, b) => a.languages.length - b.languages.length)) {
      const { body } = await download(`/speech/${name}`, { signal });
      const data = await new Response(body?.pipeThrough(count())).blob();
      await files.put({ id: name, languages, data });
    }
  } finally {
    await look(); // The files before a problem stay.
  }
}

export async function removeSpeech() {
  await turn;
  stop();
  await files.clear();
  await look();
}

/** The recording is in a language without a pack on this device. */
export class MissingLanguage extends Error {
  constructor(readonly language: string) {
    super(`This recording is in ${languageName(language)}. This device has no pack for it.`);
  }
}

/** This device cannot do it, but the hub possibly can. */
class NotHere extends Error {}
const tooLong = () => new NotHere("This recording is too long for this device.");

type Recording = {
  file: Attachment;
  sound: () => Promise<Blob>;
  /** The ID at the hub, which a recording of the user gets after its upload. */
  hubId: () => Promise<string>;
};

/**
 * The words of a recording. The hub writes them when the device cannot read
 * the recording, for example a type of sound that its browser does not know.
 */
export async function wordsOf(recording: Recording, onDevice: boolean): Promise<string> {
  const atHub = async () => (await api.transcribeFile({ fileId: await recording.hubId() })).text;
  if (!onDevice) return atHub();
  try {
    return await wordsHere(recording);
  } catch (e) {
    if (!(e instanceof NotHere)) throw e;
    return atHub().catch(() => {
      throw e;
    });
  }
}

/** The device keeps the words as a small file, but never the ones of a hidden chat or of a timed message. */
async function wordsHere({ file, sound }: Recording): Promise<string> {
  const keep = file.id && !isUnlocked() ? smallKeeper() : undefined;
  const name = wordsName(file.id);
  const before = await savedFile(name);
  if (before) return before.text();
  if (file.durationMs > maxMs) throw tooLong();
  const text = await write(await sound());
  void keep?.(name, new Blob([text]));
  return text;
}

async function write(recording: Blob): Promise<string> {
  const sound = await soundOf(recording);
  const answer = await inWorker({ files: await files.all(), languages: await allLanguages(), sound });
  if ("missing" in answer) throw new MissingLanguage(answer.missing);
  if ("problem" in answer) {
    console.warn("A voice message has no text:", answer.problem);
    throw new NotHere("This device cannot write this recording as text.");
  }
  return sound.length < maxSeconds * rate || !answer.text ? answer.text : `${answer.text} [...]`;
}

/**
 * The languages of all the packs. The program always finds one of the languages
 * that it gets, so with only the ones of this device, French becomes bad English.
 */
async function allLanguages(): Promise<string[]> {
  const list = await orSaved((hub) => hub.listSpeechFiles({})).catch(() => {
    throw new NotHere("This device cannot find the language without a connection.");
  });
  return [...new Set(list.files.flatMap((f) => f.languages))];
}

/** The sound as the program wants it: one channel, 16,000 numbers for each second. */
async function soundOf(recording: Blob): Promise<Float32Array> {
  if (recording.size > maxBytes) throw tooLong();
  const all = await new OfflineAudioContext(1, 1, rate)
    .decodeAudioData(await recording.arrayBuffer())
    .catch(() => {
      throw new NotHere("This browser cannot read this recording.");
    });
  const start = new OfflineAudioContext(1, Math.min(all.length, maxSeconds * rate), rate);
  const source = start.createBufferSource();
  source.buffer = all;
  source.connect(start.destination);
  source.start();
  return (await start.startRendering()).getChannelData(0);
}

let worker: Worker | undefined;
let rest: ReturnType<typeof setTimeout> | undefined;
let turn: Promise<unknown> = Promise.resolve();

/** Gives the memory of the program back, about 100 MB. */
function stop() {
  worker?.terminate();
  worker = undefined;
}

/** One recording at a time. The program stays for some time, because more can come. */
function inWorker(job: Job): Promise<Answer> {
  const answer = turn.then(async () => {
    clearTimeout(rest);
    worker ??= new Worker(new URL("./speech.worker", import.meta.url));
    const w = worker;
    const result = await new Promise<Answer>((done) => {
      w.onmessage = (e: MessageEvent<Answer>) => done(e.data);
      w.onerror = (e) => done({ problem: e.message });
      w.postMessage(job);
    });
    if ("problem" in result) stop();
    else rest = setTimeout(stop, restAfter);
    return result;
  });
  turn = answer.catch(() => undefined);
  return answer;
}
