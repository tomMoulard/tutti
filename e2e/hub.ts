import { execFile, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { createServer } from "node:net";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import { test as base, expect, type Page } from "@playwright/test";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const run = promisify(execFile);

// biome-ignore lint/suspicious/noExplicitAny: the tests read free JSON.
type Json = any;
type Call = (method: string, body?: object) => Promise<Json>;

export type { Json };
export type Hub = { url: string; call: Call; sent: () => Promise<string[]> };

function sql(statement: string) {
  return run("docker", ["compose", "exec", "-T", "postgres", "psql", "-U", "tutti", "-qc", statement], {
    cwd: root,
  });
}

async function freePort(): Promise<number> {
  const server = createServer().listen(0, "127.0.0.1");
  await once(server, "listening");
  const address = server.address();
  server.close();
  await once(server, "close");
  if (!address || typeof address === "string") throw new Error("no port");
  return address.port;
}

/** Gives each test its own hub, with the example data and simulated networks. */
export const test = base.extend<{ hub: Hub }>({
  // Automatic, so that a test with only a page also has a hub.
  hub: [
    async ({ page }, use, info) => {
      const db = `e2e_${randomUUID().replaceAll("-", "")}`;
      await sql(`CREATE DATABASE ${db}`);
      const addr = `127.0.0.1:${await freePort()}`;
      const args = [
        "-fake",
        "-seed",
        "-owner",
        "Tom",
        "-answer-after",
        "500ms",
        "-addr",
        addr,
        "-key-file",
        info.outputPath("secret.key"),
      ];
      const env = {
        ...process.env,
        TUTTI_DATABASE_URL: `postgres://tutti:tutti@127.0.0.1:55433/${db}?pool_max_conns=8`,
      };
      const hub = spawn(resolve(root, "bin/hub"), args, {
        cwd: root,
        env,
        stdio: ["ignore", "ignore", "pipe"],
      });
      let log = "";
      hub.stderr.on("data", (d) => {
        log += d;
      });
      const url = `http://${addr}`;
      const call: Call = async (method, body = {}) => {
        const service = ["Receive", "CreateGroup", "SetBehavior", "ListSent", "ReceiveCall"].includes(method)
          ? "FakeService"
          : "TuttiService";
        const res = await fetch(`${url}/tutti.v1.${service}/${method}`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        });
        if (!res.ok) throw new Error(`${method}: ${await res.text()}`);
        return res.json();
      };
      const sent = async () =>
        ((await call("ListSent")).messages ?? []).map((m: Json) => `${m.network}:${m.body}`);
      try {
        await expect
          .poll(async () => (await call("ListChats").catch(() => ({ chats: [] }))).chats?.length ?? 0, {
            timeout: 15_000,
          })
          .toBe(12);
        await page.goto(url);
        await use({ url, call, sent });
      } finally {
        const exit = once(hub, "exit");
        hub.kill("SIGTERM");
        const [code] = await exit;
        await sql(`DROP DATABASE ${db} WITH (FORCE)`);
        if (info.status !== info.expectedStatus) await info.attach("hub.log", { body: log });
        expect(code, log).toBe(0);
      }
    },
    { auto: true },
  ],
});

export { expect };

export const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name, exact: true });
export const messages = (page: Page) => page.getByRole("log", { name: "Messages" });

/** Merges two example persons that have the same name and opens the chat. */
export async function openMerged(page: Page, name: string) {
  const card = page.getByRole("region", { name: "Same person?" });
  for (;;) {
    await expect(card).toBeVisible();
    const mine = await card.getByText(name).count();
    const text = await card.innerText();
    await card.getByRole("button", { name: mine ? "Merge" : "Not the same" }).click();
    await expect(async () =>
      expect((await card.count()) === 0 || (await card.innerText()) !== text).toBe(true),
    ).toPass();
    if (mine) break;
  }
  await page.getByRole("button", { name: new RegExp(`^${name}, .* and `) }).click();
}
