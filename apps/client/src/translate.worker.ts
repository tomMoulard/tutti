import eld from "eld/small";
import { languages, pairsBetween } from "./languages";
import type { Kept, Problem } from "./onDevice";
import type { Answer, Job } from "./translateHere";

// Translates messages with Bergamot, the program of Firefox. Its script reads
// the program in WebAssembly, and its objects live in the memory of the program
// until somebody deletes them.

type Held = { delete: () => void };
type List<T> = Held & { push_back: (item: T) => void };
type Memory = Held & { getByteArrayView: () => Uint8Array };
type Model = Held;
type Results = Held & { get: (at: number) => { getTranslatedText: () => string } };
type Options = { qualityScores: boolean; alignment: boolean; html: boolean };
type Service = {
  translate: (model: Model, texts: List<string>, options: List<Options>) => Results;
  translateViaPivoting: (first: Model, second: Model, texts: List<string>, options: List<Options>) => Results;
};
type Bergamot = {
  AlignedMemory: new (size: number, alignment: number) => Memory;
  AlignedMemoryList: new () => List<Memory>;
  VectorString: new () => List<string>;
  VectorResponseOptions: new () => List<Options>;
  BlockingService: new (options: { cacheSize: number }) => Service;
  TranslationModel: new (
    from: string,
    into: string,
    config: string,
    model: Memory,
    shortlist: Memory,
    words: List<Memory>,
    quality: null,
  ) => Model;
};
declare function importScripts(address: string): void;
declare function loadBergamot(start: {
  INITIAL_MEMORY: number;
  wasmBinary: ArrayBuffer;
  print: () => void;
  onAbort: () => void;
  onRuntimeInitialized: () => void;
}): Bergamot;

// The values of Firefox, but with less memory for the work: a message is much
// shorter than a page, and is ready in less than half of the time.
const config = `
beam-size: 1
normalize: 1.0
word-penalty: 0
max-length-break: 128
mini-batch-words: 1024
workspace: 16
max-length-factor: 2.0
skip-cost: true
cpu-threads: 0
quiet: true
quiet-translation: true
gemm-precision: int8shiftAlphaAll
alignment: soft
`;
const startMemory = 41_943_040;
/** A new model removes the others when there are this many, because each one needs about 90 MB. */
const manyModels = 2;

let bergamot: Bergamot;
let service: Service;
const models = new Map<string, Model>();

const pairOf = (file: Kept) => file.languages.join("-");
/** For example "model", "lex", or "vocab". */
const kindOf = (file: Kept) => file.id.split(".")[0];

async function start(files: Kept[]) {
  const stored = (name: string) => {
    const file = files.find((f) => f.id === name);
    if (!file) throw new Error(`${name} is not here`);
    return file.data;
  };
  const wasmBinary = await stored("bergamot-translator.wasm").arrayBuffer();
  // Safari and Firefox refuse a script without this type.
  const type = "text/javascript";
  const script = URL.createObjectURL(new Blob([stored("bergamot-translator.js")], { type }));
  importScripts(script);
  URL.revokeObjectURL(script);
  bergamot = await new Promise<Bergamot>((done, fail) => {
    const program = loadBergamot({
      INITIAL_MEMORY: startMemory,
      wasmBinary,
      print: () => undefined,
      onAbort: () => fail(new Error("the program does not start")),
      onRuntimeInitialized: () => queueMicrotask(() => done(program)),
    });
  });
  service = new bergamot.BlockingService({ cacheSize: 0 });
}

/** Copies a file to the memory of the program. */
async function memoryOf(file: Kept | undefined, alignment: number): Promise<Memory> {
  if (!file) throw new Error("a part of the pack is not here");
  const content = await new Response(
    file.data.stream().pipeThrough(new DecompressionStream("gzip")),
  ).arrayBuffer();
  const memory = new bergamot.AlignedMemory(content.byteLength, alignment);
  memory.getByteArrayView().set(new Uint8Array(content));
  return memory;
}

async function load(pair: string, files: Kept[]): Promise<Model> {
  const pack = files.filter((f) => pairOf(f) === pair);
  const part = (kind: string) => pack.find((f) => kindOf(f) === kind);
  const words = new bergamot.AlignedMemoryList();
  // Two languages with different letters have a list of words each.
  const lists = part("vocab") ? [part("vocab")] : [part("srcvocab"), part("trgvocab")];
  for (const list of lists) words.push_back(await memoryOf(list, 64));
  const model = await memoryOf(part("model"), 256);
  const shortlist = await memoryOf(part("lex"), 64);
  const [from = "", into = ""] = pair.split("-");
  return new bergamot.TranslationModel(from, into, config, model, shortlist, words, null);
}

async function modelsFor(pairs: string[], files: Kept[]): Promise<Model[]> {
  if (models.size >= manyModels)
    for (const [pair, model] of models) {
      if (pairs.includes(pair)) continue;
      model.delete();
      models.delete(pair);
    }
  const found: Model[] = [];
  for (const pair of pairs) {
    const model = models.get(pair) ?? (await load(pair, files));
    models.set(pair, model);
    found.push(model);
  }
  return found;
}

function run([first, second]: Model[], text: string): string {
  if (!first) throw new Error("no model");
  const texts = new bergamot.VectorString();
  const options = new bergamot.VectorResponseOptions();
  texts.push_back(text);
  options.push_back({ qualityScores: false, alignment: true, html: false });
  try {
    const results = second
      ? service.translateViaPivoting(first, second, texts, options)
      : service.translate(first, texts, options);
    const translated = results.get(0).getTranslatedText();
    results.delete();
    return translated;
  } finally {
    texts.delete();
    options.delete();
  }
}

/** The program can add spaces to a link, or change its capital letters. */
function withLinks(translated: string, original: string): string {
  let text = translated;
  for (const link of new Set(original.match(/\bhttps?:\/\/\S*[^\s.,;:!?)]/g))) {
    const letters = [...link].map((c) => c.replace(/[\\^$.*+?()[\]{}|/-]/, "\\$&"));
    text = text.replace(new RegExp(letters.join("\\s*"), "gi"), () => link);
  }
  return text;
}

const known: string[] = languages.map((l) => l.code);

/** The code of the language, or nothing. A guess is good enough only when the user asked. */
function languageOf(text: string, asked: boolean): string {
  const found = eld.detect(text);
  if (found.isReliable()) return known.includes(found.language) ? found.language : "";
  if (!asked) return "";
  return Object.keys(found.getScores()).find((code) => known.includes(code)) ?? "";
}

async function translate({ files, text, into, read }: Job): Promise<Answer> {
  const from = languageOf(text, read === undefined);
  if (!from || read?.includes(from) || (read && from === into)) return { body: "", from };
  if (from === into) return { body: text, from };
  const pairs = pairsBetween(from, into);
  const isHere = (pair: string) => files.some((f) => kindOf(f) === "model" && pairOf(f) === pair);
  if (!pairs.every(isHere)) return { missing: from };
  if (!bergamot) await start(files);
  return { body: withLinks(run(await modelsFor(pairs, files), text), text), from };
}

// The links and the addresses tell nothing about the language.
eld.enableTextCleanup(true);
globalThis.onmessage = async ({ data }: MessageEvent<Job>) => {
  const answer = await translate(data).catch((e): Problem => ({ problem: String(e) }));
  globalThis.postMessage(answer);
};
