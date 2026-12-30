import { once } from "node:events";
import { createServer, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";

/** Simulates Ollama, the program that runs the models. It has Phi-4 mini, and downloads nothing. */
export async function startOllama() {
  let download: ServerResponse | undefined;
  const state = { off: false };
  const server = createServer((req, res) => {
    if (state.off) return void res.destroy();
    if (req.url === "/api/tags") return void res.end('{"models": [{"name": "phi4-mini:3.8b"}]}');
    download = res;
    res.flushHeaders();
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  return {
    state,
    url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
    /** The next line about the download that runs. */
    say: (line: object) => download?.write(`${JSON.stringify(line)}\n`),
    /** Tells that the hub closed the download. */
    stopped: () => download?.closed,
    stop: () => {
      server.closeAllConnections();
      server.close();
    },
  };
}
