import type { MessageInitShape } from "@bufbuild/protobuf";
import { durationFromMs, durationMs } from "@bufbuild/protobuf/wkt";
import { StepKind, type WorkflowStep, type WorkflowStepSchema } from "./gen/tutti/v1/tutti_pb";

const hour = 3600_000;

/** One step in the editor. The time to wait is a text, because the user types it. */
export type Step = {
  kind: StepKind;
  text: string;
  otherwise: string;
  goOn: boolean;
  /** Hours. */
  wait: string;
  times: number;
  /** The file that it sends. */
  fileId: string;
  fileName: string;
  /** The steps inside this one. */
  yes: Step[];
  no: Step[];
  again: Step[];
};

export type Branch = "yes" | "no" | "again";
/** The place of a step: "2" is the third step, and "2/no/0" is the first step of its branch. */
export type Place = string;

export const newStep = (kind: StepKind): Step => ({
  kind,
  text: "",
  otherwise: "",
  goOn: false,
  wait: "24",
  times: 3,
  fileId: "",
  fileName: "",
  yes: [],
  no: [],
  again: [],
});

export const toStep = (s: WorkflowStep): Step => ({
  kind: s.kind,
  text: s.text,
  otherwise: s.otherwise,
  goOn: s.goOn,
  wait: String(s.wait ? durationMs(s.wait) / hour : 24),
  times: s.times || 3,
  fileId: s.fileId,
  fileName: s.fileName,
  yes: s.yesSteps.map(toStep),
  no: s.noSteps.map(toStep),
  again: s.steps.map(toStep),
});

export const fromStep = (s: Step): MessageInitShape<typeof WorkflowStepSchema> => ({
  kind: s.kind,
  text: s.text,
  otherwise: s.no.length > 0 || s.goOn ? "" : s.otherwise,
  goOn: s.goOn,
  wait: s.kind === StepKind.WAIT ? durationFromMs(Number(s.wait) * hour) : undefined,
  times: s.kind === StepKind.REPEAT ? s.times : 0,
  fileId: s.fileId,
  yesSteps: s.yes.map(fromStep),
  noSteps: s.no.map(fromStep),
  steps: s.again.map(fromStep),
});

/** The list that holds a place, and the position in it. */
function split(place: Place): { list: Place; at: number } {
  const cut = place.lastIndexOf("/");
  return { list: place.slice(0, Math.max(0, cut)), at: Number(place.slice(cut + 1)) };
}

/** The steps of a branch such as "2/no". An empty place is the complete list. */
export function listAt(steps: Step[], list: Place): Step[] {
  let now = steps;
  const parts = list ? list.split("/") : [];
  for (let i = 0; i < parts.length; i += 2) now = now[Number(parts[i])]?.[parts[i + 1] as Branch] ?? [];
  return now;
}

export function stepAt(steps: Step[], place: Place): Step | undefined {
  const { list, at } = split(place);
  return listAt(steps, list)[at];
}

/** Replaces one list of steps. */
export function withList(steps: Step[], list: Place, change: (old: Step[]) => Step[]): Step[] {
  if (!list) return change(steps);
  const [first, branch, ...rest] = list.split("/");
  return steps.map((s, i) =>
    i === Number(first)
      ? { ...s, [branch as Branch]: withList(s[branch as Branch], rest.join("/"), change) }
      : s,
  );
}

export const place = (list: Place, at: number | string): Place => (list ? `${list}/${at}` : String(at));

export const change = (steps: Step[], to: Place, what: Partial<Step>) => {
  const { list, at } = split(to);
  return withList(steps, list, (old) => old.map((s, i) => (i === at ? { ...s, ...what } : s)));
};

export function remove(steps: Step[], from: Place) {
  const { list, at } = split(from);
  return withList(steps, list, (old) => old.toSpliced(at, 1));
}

/** Moves a step in its list. It returns the new place too. */
export function move(steps: Step[], from: Place, by: number): [Step[], Place] {
  const { list, at } = split(from);
  const moved = withList(steps, list, (old) => {
    const s = old[at];
    return s ? old.toSpliced(at, 1).toSpliced(at + by, 0, s) : old;
  });
  return [moved, place(list, at + by)];
}

export const count = (steps: Step[]): number =>
  steps.reduce((n, s) => n + 1 + count(s.yes) + count(s.no) + count(s.again), 0);

const files = [StepKind.PICTURE, StepKind.VIDEO, StepKind.VOICE];
export const sendsFile = (kind: StepKind) => files.includes(kind);

/** Something goes to the chat, or the user calls it. */
export const writesToChat = (kind: StepKind) =>
  kind === StepKind.MESSAGE || kind === StepKind.CALL || sendsFile(kind);

/** True when one of the steps writes to the chat, also from inside another step. */
export const writes = (steps: Step[]): boolean =>
  steps.some((s) => writesToChat(s.kind) || writes(s.yes) || writes(s.no) || writes(s.again));

/** The step does not know yet what to do. */
export function isEmpty(s: Step): boolean {
  if (sendsFile(s.kind)) return !s.fileId;
  return s.kind !== StepKind.CALENDAR && s.kind !== StepKind.WAIT && !s.text.trim();
}

/** The number of steps around a place. */
export const depth = (list: Place) => (list ? list.split("/").length / 2 : 0);

/** The first step that is not complete, and what it needs. */
export function problem(steps: Step[], list: Place = ""): [Place, string] | undefined {
  for (const [i, s] of steps.entries()) {
    const here = place(list, i);
    if (isEmpty(s)) return [here, sendsFile(s.kind) ? "Select the file." : "Complete this step."];
    if (s.kind === StepKind.WAIT && !(Number(s.wait) > 0)) return [here, "Enter the time to wait."];
    if (s.kind === StepKind.REPEAT) {
      if (s.again.length === 0) return [here, "Add a step to the repeat."];
      if (writes(s.again) && !s.again.some((x) => x.kind === StepKind.WAIT)) {
        return [here, "A repeat that writes a message must also wait for the answer."];
      }
    }
    for (const branch of ["yes", "no", "again"] as const) {
      const inside = problem(s[branch], place(here, branch));
      if (inside) return inside;
    }
  }
}

export const canMove = (steps: Step[], from: Place) => {
  const { list, at } = split(from);
  return { up: at > 0, down: at < listAt(steps, list).length - 1 };
};

/** The place for a step that comes after the selected one. */
export const after = (from: Place): [Place, number] => {
  const { list, at } = split(from);
  return [list, at + 1];
};
