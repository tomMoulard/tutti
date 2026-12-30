import { execFile, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { createServer } from "node:net";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import { type BrowserContext, test as base, expect, type Page } from "@playwright/test";
import { goCoverage, record } from "./coverage.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const run = promisify(execFile);

// biome-ignore lint/suspicious/noExplicitAny: the tests read free JSON.
type Json = any;
type Call = (method: string, body?: object) => Promise<Json>;

export type { Json };
export type Hub = {
  url: string;
  /** The process of the hub, for a test that stops it. */
  pid: number;
  call: Call;
  sent: () => Promise<string[]>;
  /** Logs in all the pages of a context as the first user. */
  logIn: (context: BrowserContext) => Promise<void>;
  /** Changes the database of this hub, for a chat with thousands of messages. */
  sql: (statement: string) => Promise<unknown>;
};

/** The first user of each hub. */
export const user = { name: "Tom", password: "Long-password-1" };

function sql(statement: string, database = "tutti") {
  const to = ["-U", "tutti", "-d", database, "-v", "ON_ERROR_STOP=1", "-qc", statement];
  return run("docker", ["compose", "exec", "-T", "postgres", "psql", ...to], { cwd: root });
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

/** Starts the simulated mail server, for a hub with real accounts. */
export async function startMailServer(address = "me@example.com") {
  const server = spawn(resolve(root, "bin/cover/mailserver"), [address], {
    env: { ...process.env, GOCOVERDIR: goCoverage },
    stdio: ["ignore", "pipe", "inherit"],
  });
  const [line] = await once(server.stdout, "data");
  const login: { address: string; password: string; imap: string; smtp: string; google: string } = JSON.parse(
    String(line),
  );
  return { ...login, stop: () => server.kill("SIGTERM") };
}

/**
 * Gives each test its own hub, with the example data and simulated networks.
 * With simulated: false, the hub is empty and accepts real accounts. With
 * signedIn: false, the hub has no user.
 */
export const test = base.extend<{
  hub: Hub;
  simulated: boolean;
  signedIn: boolean;
  bridges: string;
  web: string;
  freeTranslation: boolean;
  voiceText: boolean;
  split: boolean;
  google: boolean;
  mail: Awaited<ReturnType<typeof startMailServer>> | undefined;
}>({
  simulated: [true, { option: true }],
  signedIn: [true, { option: true }],
  // The folder of the programs for the networks that are not in the hub.
  bridges: ["", { option: true }],
  web: ["apps/client/dist-cover", { option: true }],
  freeTranslation: [false, { option: true }],
  // Voice messages get a text from the programs of internal/hubtest/voice.
  voiceText: [false, { option: true }],
  // One address for the page and one for the API, as on the internet.
  split: [false, { option: true }],
  // The hub has a registration at a simulated Google, with a mail server.
  google: [false, { option: true }],
  mail: async ({ google }, use) => {
    const mail = google ? await startMailServer() : undefined;
    await use(mail);
    mail?.stop();
  },
  // Automatic, so that a test with only a page also has a hub.
  hub: [
    async (
      { page, simulated, signedIn, bridges, web, freeTranslation, voiceText, split, mail },
      use,
      info,
    ) => {
      const db = `e2e_${randomUUID().replaceAll("-", "")}`;
      await sql(`CREATE DATABASE ${db}`);
      const addr = `127.0.0.1:${await freePort()}`;
      // The two names are one site for a browser, as the names of one domain.
      const place = (name: string) => `http://${name}.tutti.localhost:${addr.split(":")[1]}`;
      const args = [
        ...(simulated ? ["-fake", "-seed"] : []),
        "-web",
        web,
        "-answer-after",
        "500ms",
        "-addr",
        addr,
        "-key-file",
        info.outputPath("secret.key"),
        "-bridges",
        resolve(root, "e2e", bridges),
      ];
      const env = {
        ...process.env,
        GOCOVERDIR: goCoverage,
        TUTTI_DATABASE_URL: `postgres://tutti:tutti@127.0.0.1:55433/${db}?pool_max_conns=8`,
        ...(voiceText && {
          PATH: `${resolve(root, "internal/hubtest/voice")}:${process.env.PATH}`,
          TUTTI_WHISPER_MODEL: resolve(root, "internal/hubtest/voice/whisper-cli"),
        }),
        ...(mail && {
          TUTTI_GOOGLE_ID: "id",
          TUTTI_GOOGLE_SECRET: "secret",
          TUTTI_GOOGLE_SIMULATED: JSON.stringify({
            AuthURL: `${mail.google}/auth`,
            TokenURL: `${mail.google}/token`,
            IMAP: mail.imap,
            SMTP: mail.smtp,
          }),
        }),
        ...(split && { TUTTI_APP_URL: place("app"), TUTTI_API_URL: place("api") }),
        TUTTI_TRANSLATE_URL: freeTranslation ? `http://${addr}/fake` : "",
      };
      const hub = spawn(resolve(root, "bin/cover/hub"), args, {
        cwd: root,
        env,
        stdio: ["ignore", "ignore", "pipe"],
      });
      let log = "";
      hub.stderr.on("data", (d) => {
        log += d;
      });
      // From the start: a hub that stops during the test tells its end one
      // time only. A hub that did not start has no code.
      const exit: Promise<(number | null)[]> = once(hub, "exit").catch(() => [null]);
      const url = `http://${addr}`;
      const save = record(page);
      let cookie = "";
      const call: Call = async (method, body = {}) => {
        const service = [
          "Receive",
          "EditReceived",
          "DeleteReceived",
          "CreateGroup",
          "AddAccount",
          "SetBehavior",
          "ListSent",
          "ReceiveCall",
          "MissCall",
          "ReactReceived",
          "EditReceived",
          "ReadReceived",
          "TypeReceived",
          "ListSignals",
          "SetProfilePhoto",
        ].includes(method)
          ? "FakeService"
          : ["SetUp", "LogIn", "GetSession"].includes(method)
            ? "UserService"
            : "TuttiService";
        const res = await fetch(`${url}/tutti.v1.${service}/${method}`, {
          method: "POST",
          headers: { "Content-Type": "application/json", Cookie: cookie },
          body: JSON.stringify(body),
        });
        cookie = res.headers.get("set-cookie")?.split(";")[0] ?? cookie;
        if (!res.ok) throw new Error(`${method}: ${await res.text()}`);
        return res.json();
      };
      const sent = async () =>
        ((await call("ListSent")).messages ?? []).map((m: Json) => `${m.network}:${m.body}`);
      const logIn = async (context: BrowserContext) => {
        const [name = "", value = ""] = cookie.split("=");
        // Some tests open the hub with its name.
        const places = [url, url.replace("127.0.0.1", "localhost")];
        await context.addCookies(places.map((u) => ({ name, value, url: u })));
      };
      try {
        await expect
          .poll(
            () =>
              call("GetSession").then(
                () => true,
                () => false,
              ),
            // The hub answers after some hundred milliseconds, so ask often.
            { timeout: 15_000, intervals: [50] },
          )
          .toBe(true);
        if (signedIn) {
          await call("SetUp", user);
          await logIn(page.context());
          // Each simulated network gives its example events alone. The last
          // one of Slack is a reply in a thread, after the chat exists.
          const last = async () =>
            !simulated || JSON.stringify(await call("ListThreads")).includes("Here is the first page");
          await expect
            .poll(async () => ((await last()) ? ((await call("ListChats")).chats?.length ?? 0) : -1), {
              timeout: 15_000,
              intervals: [50],
            })
            .toBe(simulated ? 12 : 0);
        }
        await page.goto(split ? place("app") : url);
        await use({ url, pid: hub.pid ?? 0, call, sent, logIn, sql: (statement) => sql(statement, db) });
      } finally {
        await save();
        if (hub.exitCode === null && hub.signalCode === null) hub.kill("SIGTERM");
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
/** The open sheet. The window around it is a dialog too, but it has no name. */
export const dialog = (page: Page) => page.locator('[role="dialog"][aria-label]');
export const messages = (page: Page) => page.getByRole("log", { name: "Messages" });

/** Opens one page of the settings. */
export async function openSettings(page: Page, name: string) {
  await button(page, "Settings").click();
  await button(page, name).click();
}

/** Expects that the next message goes to this network. */
export const expectTarget = (page: Page, label: string) =>
  expect(button(page, `Next message: ${label}`)).toBeVisible();

/** Selects the network of the next message. */
export async function sendWith(page: Page, label: string) {
  await page.getByRole("button", { name: /^Next message: / }).click();
  await button(page, `Send with ${label}`).click();
  await expectTarget(page, label);
}

/** Merges two example persons that have the same name and opens the chat. */
export async function openMerged(page: Page, name: string) {
  await openSettings(page, "People");
  const card = page.getByRole("region", { name: `Same person: ${name}` });
  await card.getByRole("button", { name: "Merge", exact: true }).click();
  await expect(card).toHaveCount(0);
  await button(page, "Chats").click();
  await page.getByRole("button", { name: new RegExp(`^${name}, .* and `) }).click();
}

/** Opens the page of one network. */
export async function openNetwork(page: Page, label: string) {
  await openSettings(page, "Networks");
  await page.getByRole("button", { name: new RegExp(`^${label}\\. `) }).click();
}

/** Disconnects an account on the page of its network. */
export async function disconnect(page: Page, name: string) {
  await button(page, `Options for ${name}`).click();
  await button(page, "Disconnect").click();
  await expect(button(page, `Options for ${name}`)).toHaveCount(0);
}
