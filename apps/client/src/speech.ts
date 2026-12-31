import { api, isUnlocked, orSaved } from "./api";
import type { Attachment, Settings } from "./gen/tutti/v1/tutti_pb";
import { canRun, type Kept, MissingLanguage, packs, program } from "./onDevice";
import { usePrefs } from "./prefs";
import { savedFile, smallKeeper, wordsName } from "./saved";

// This device writes a voice message as text itself, with the program TinyASR
// and one pack for some languages. The text stays here. speech.worker.ts does
// the work.

export type Job = { files: Kept[]; languages: string[]; sound: Float32Array };
export type Answer = { text: string } | { missing: string };

const rate = 16000;
const maxSeconds = 600; // As at the hub: only the start of a longer recording gets a text.
// The browser reads a complete recording, and needs much more memory for it than the file has.
const maxBytes = 20_000_000;
const maxMs = 30 * 60_000;

export const speechPacks = packs("tutti-speech");
const tinyasr = program<Job, Answer>(() => new Worker(new URL("./speech.worker", import.meta.url)));

export const canHear = () => canRun("OfflineAudioContext");

/** The options for voice messages, as this device and its hub can follow them. */
export function possibleVoice(s: Settings, hubCan: boolean): Settings {
  const deviceCan = canHear();
  return {
    ...s,
    noVoiceText: s.noVoiceText || !(hubCan || deviceCan),
    voiceTextOnDevice: deviceCan && (s.voiceTextOnDevice || !hubCan),
  };
}

/** Where a voice message becomes text now, and if this device still needs the download for it. */
export function useVoiceText() {
  const { voiceText, voiceOnDevice } = usePrefs();
  const mine = speechPacks.useKept();
  const needs = voiceText && voiceOnDevice && mine !== undefined && !mine.some((f) => f.languages.length > 0);
  const ready = voiceText && (!voiceOnDevice || (mine !== undefined && !needs));
  return { ready, needs, onDevice: voiceOnDevice, languages: mine?.flatMap((f) => f.languages) ?? [] };
}

export async function removeSpeech() {
  await tinyasr.stop();
  await speechPacks.clear();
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
  const answer = await tinyasr.ask({
    files: await speechPacks.all(),
    languages: await allLanguages(),
    sound,
  });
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
  const list = await orSaved((hub) => hub.listDeviceFiles({})).catch(() => {
    throw new NotHere("This device cannot find the language without a connection.");
  });
  return [...new Set(list.speech.flatMap((f) => f.languages))];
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
