import type { Kept, Problem } from "./onDevice";
import type { Answer, Job } from "./speech";

// Writes recordings as text with TinyASR. The program is in WebAssembly, and
// its functions take addresses in its own memory.

type Program = {
  memory: WebAssembly.Memory;
  tinyasr_alloc: (size: number) => number;
  tinyasr_dealloc: (at: number, size: number) => void;
  tinylid_load: (model: number, size: number) => number;
  tinylid_set_vad: (finder: number, detector: number, size: number) => number;
  /** Finds which of the languages is spoken. It gives 1, or 0 without words. */
  tinylid_detect: (
    finder: number,
    sound: number,
    samples: number,
    languages: number,
    language: number,
    size: number,
    sure: number,
  ) => number;
  tinyasr_load: (
    pack: number,
    size: number,
    detector: number,
    detectorSize: number,
    problem: number,
    problemSize: number,
  ) => number;
  tinyasr_free: (pack: number) => void;
  tinyasr_file_new: (
    pack: number,
    language: number,
    beam: number,
    problem: number,
    problemSize: number,
  ) => number;
  tinyasr_file_push: (file: number, sound: number, samples: number) => void;
  tinyasr_file_finish: (file: number) => void;
  /** The next words as JSON, or 0 at the end. */
  tinyasr_file_next: (file: number) => number;
  tinyasr_file_free: (file: number) => void;
};
type Word = { text: string; join?: boolean };

const finderSamples = 60 * 16000; // It listens to 30 seconds of speech at most.
const sureEnough = 0.5;
const textSize = 512;

let program: Program;
let finder = 0;
let detector: Uint8Array;
let loaded = { id: "", pack: 0 };

const bytes = () => new Uint8Array(program.memory.buffer);

function textAt(at: number): string {
  const all = bytes();
  return new TextDecoder().decode(all.slice(at, all.indexOf(0, at)));
}

/** Copies data to the memory of the program for one call. */
function lend<T>(data: Uint8Array, use: (at: number, size: number) => T): T {
  const at = program.tinyasr_alloc(data.length);
  bytes().set(data, at);
  try {
    return use(at, data.length);
  } finally {
    program.tinyasr_dealloc(at, data.length);
  }
}

const lendText = <T>(text: string, use: (at: number) => T) =>
  lend(new TextEncoder().encode(`${text}\0`), use);

/** Calls a function of the program that gives 0 and a text when it fails. */
function must(call: (problem: number, size: number) => number): number {
  return lend(new Uint8Array(textSize), (problem, size) => {
    const result = call(problem, size);
    if (!result) throw new Error(textAt(problem));
    return result;
  });
}

const stored = (files: Kept[], name: string) => {
  const file = files.find((f) => f.id === name);
  if (!file) throw new Error(`${name} is not here`);
  return file.data;
};

const unpacked = async (file: Blob) =>
  new Uint8Array(
    await new Response(file.stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer(),
  );

async function start(files: Kept[]) {
  const code = await stored(files, "tinyasr.wasm").arrayBuffer();
  const env = { now: () => performance.now() / 1000 };
  const { instance } = await WebAssembly.instantiate(code, { env });
  detector = await unpacked(stored(files, "silero_vad.onnx.gz"));
  const model = await unpacked(stored(files, "tinylid.bin.gz"));
  program = instance.exports as Program;
  finder = lend(model, program.tinylid_load);
  lend(detector, (at, size) => program.tinylid_set_vad(finder, at, size));
}

/** Keeps one pack in the memory, because each one needs about 60 MB. */
async function load({ id, data }: Kept): Promise<number> {
  if (loaded.id === id) return loaded.pack;
  const content = await unpacked(data);
  if (loaded.id) program.tinyasr_free(loaded.pack);
  loaded = { id: "", pack: 0 };
  const pack = lend(content, (at, size) =>
    lend(detector, (vad, vadSize) =>
      must((problem, room) => program.tinyasr_load(at, size, vad, vadSize, problem, room)),
    ),
  );
  loaded = { id, pack };
  return pack;
}

/** The spoken language, one of these. Undefined for a recording without words. */
function languageOf(sound: number, samples: number, languages: string[]) {
  return lendText(languages.join(","), (list) =>
    lend(new Uint8Array(4 + textSize), (sure) => {
      const code = sure + 4;
      const count = Math.min(samples, finderSamples);
      if (program.tinylid_detect(finder, sound, count, list, code, textSize, sure) !== 1) return undefined;
      return { code: textAt(code), sure: new DataView(program.memory.buffer).getFloat32(sure, true) };
    }),
  );
}

function textOf(pack: number, language: string, sound: number, samples: number): string {
  const file = lendText(language, (code) =>
    must((problem, room) => program.tinyasr_file_new(pack, code, 0, problem, room)),
  );
  program.tinyasr_file_push(file, sound, samples);
  program.tinyasr_file_finish(file);
  let text = "";
  for (let at = program.tinyasr_file_next(file); at; at = program.tinyasr_file_next(file))
    for (const word of JSON.parse(textAt(at)) as Word[]) text += (word.join ? "" : " ") + word.text;
  program.tinyasr_file_free(file);
  return text.trim();
}

async function write({ files, languages, sound }: Job): Promise<Answer> {
  if (!program) await start(files);
  const samples = sound.length;
  const at = program.tinyasr_alloc(sound.byteLength);
  bytes().set(new Uint8Array(sound.buffer), at);
  try {
    const mine = files.flatMap((f) => f.languages);
    let found = languageOf(at, samples, languages);
    // A guess must not ask for a download.
    if (found && found.sure < sureEnough && !mine.includes(found.code)) found = languageOf(at, samples, mine);
    if (!found) return { text: "" };
    const { code } = found;
    const pack = files.find((f) => f.languages.includes(code));
    return pack ? { text: textOf(await load(pack), code, at, samples) } : { missing: code };
  } finally {
    program.tinyasr_dealloc(at, sound.byteLength);
  }
}

globalThis.onmessage = async ({ data }: MessageEvent<Job>) => {
  const answer = await write(data).catch((e): Problem => ({ problem: String(e) }));
  globalThis.postMessage(answer);
};
