// The protocol of internal/connector/bridge for a simulated program.
let last = 0;
const answers = new Map();
const write = (line) => process.stdout.write(`${JSON.stringify(line)}\n`);

/** Gives an event to the hub. The next event waits for its answer, as in the real program. */
export const event = (type, data) =>
  new Promise((done) => {
    answers.set(++last, done);
    write({ id: last, method: "event", data: { type, data } });
  });

/** Shows a step of a login. The answer is the code of the user, after the step "code". */
export const step = (data) =>
  new Promise((done) => {
    answers.set(++last, done);
    write({ id: last, method: "step", data });
  });

/** Answers the hub with these methods. An error of `login`, or with the kind "login", is a refused login. */
export function serve(methods) {
  let rest = "";
  process.stdin.on("data", (chunk) => {
    const lines = (rest + chunk).split("\n");
    rest = lines.pop();
    for (const line of lines) {
      const { id, method, data } = JSON.parse(line);
      if (!method) {
        answers.get(id)?.(data);
        continue;
      }
      const run = methods[method] ?? (async () => {});
      run(data).then(
        (result) => write({ id, data: result ?? null }),
        (e) => write({ id, error: e.message, kind: e.kind ?? (method === "login" ? "login" : "") }),
      );
    }
  });
  process.stdin.on("end", () => process.exit(0));
}

/** The rest of the time of `run`: until the hub stops the program. */
export const forever = () => new Promise(() => {});
