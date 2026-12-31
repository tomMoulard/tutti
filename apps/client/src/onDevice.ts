import { useEffect, useSyncExternalStore } from "react";
import { download } from "./api";
import type { DeviceFile } from "./gen/tutti/v1/tutti_pb";
import { languageName } from "./languages";
import { shelf } from "./shelf";

// What this device does by itself, without the hub: it writes a voice message
// as text (speech.ts), and it translates a message (translateHere.ts). Each of
// the two needs a program and packs for its languages. The hub gives these
// files one time, and they stay here.

/** A part of a program, or a pack with its languages. The ID is its name at the hub. */
export type Kept = { id: string; languages: string[]; data: Blob };
export type Problem = { problem: string };

const restAfter = 60_000;

/** The smallest program that needs SIMD, which an old browser does not have. */
const simd = Uint8Array.of(
  ...[0, 97, 115, 109, 1, 0, 0, 0, 1, 5, 1, 96, 0, 1, 123, 3, 2, 1, 0, 10, 10, 1, 8, 0, 65, 0, 253, 15, 253],
  ...[98, 11],
);

/** True when this device has the memory for a program, and these functions too. */
export function canRun(...functions: string[]): boolean {
  const { deviceMemory = 4 } = (globalThis.navigator ?? {}) as { deviceMemory?: number };
  const all = ["Worker", "DecompressionStream", "indexedDB", "WebAssembly", ...functions];
  return deviceMemory >= 2 && all.every((f) => f in globalThis) && WebAssembly.validate(simd);
}

/** This device needs a pack for this language first. */
export class MissingLanguage extends Error {
  constructor(readonly language: string) {
    super(`This device has no pack for ${languageName(language)}.`);
  }
}

/** The files of one program on this device. */
export function packs(database: string) {
  const files = shelf<Kept>(database, "files");
  let kept: Kept[] | undefined;
  const listeners = new Set<() => void>();
  const whenChanged = (tell: () => void) => {
    listeners.add(tell);
    return () => void listeners.delete(tell);
  };
  async function look() {
    kept = await files.all().catch(() => []);
    for (const tell of listeners) tell();
  }
  return {
    all: files.all,
    whenChanged,
    /** The files of this device. Undefined until it has looked. */
    useKept(): Kept[] | undefined {
      useEffect(() => {
        if (!kept) void look();
      }, []);
      return useSyncExternalStore(whenChanged, () => kept);
    },
    /**
     * Gets files from the hub. The packs come after the program, and the
     * largest file of a pack comes last, so a device with it has the others too.
     */
    async get(list: DeviceFile[], signal: AbortSignal, onPart: (part: number) => void) {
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
      const inOrder = list.toSorted(
        (a, b) => a.languages.length - b.languages.length || Number(a.bytes - b.bytes),
      );
      try {
        for (const { name, languages } of inOrder) {
          const { body } = await download(`/device/${name}`, { signal });
          const data = await new Response(body?.pipeThrough(count())).blob();
          await files.put({ id: name, languages, data });
        }
      } finally {
        await look(); // The files before a problem stay.
      }
    },
    async clear() {
      await files.clear();
      await look();
    },
  };
}
export type Packs = ReturnType<typeof packs>;

/** A program in a worker. It does one job at a time, and rests after the last one. */
export function program<Job, Answer extends object>(start: () => Worker) {
  let worker: Worker | undefined;
  let rest: ReturnType<typeof setTimeout> | undefined;
  let turn: Promise<unknown> = Promise.resolve();

  /** Gives the memory of the program back, 100 MB or more. */
  function stop() {
    worker?.terminate();
    worker = undefined;
  }

  return {
    ask(job: Job): Promise<Answer | Problem> {
      const answer = turn.then(async () => {
        clearTimeout(rest);
        worker ??= start();
        const w = worker;
        const result = await new Promise<Answer | Problem>((done) => {
          w.onmessage = (e: MessageEvent<Answer | Problem>) => done(e.data);
          w.onerror = (e) => done({ problem: e.message });
          w.postMessage(job);
        });
        if ("problem" in result) stop();
        else rest = setTimeout(stop, restAfter); // More work can come.
        return result;
      });
      turn = answer.catch(() => undefined);
      return answer;
    },
    async stop() {
      await turn;
      stop();
    },
  };
}
