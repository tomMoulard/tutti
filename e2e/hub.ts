import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { cp } from "node:fs/promises";
import { createServer } from "node:net";
import { dirname, resolve } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import {
  type BrowserContext,
  test as base,
  expect as baseExpect,
  type Locator,
  type Page,
} from "@playwright/test";
import { startAppleLogin } from "./apple.ts";
import { goCoverage, record } from "./coverage.ts";
import { startOllama } from "./ollama.ts";
import { startApple, startFirebase } from "./push.ts";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");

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

/**
 * One connection to Postgres for all the tests of a worker. A new
 * "docker compose exec" for each statement takes some hundred milliseconds.
 * After an error the connection is closed, and Playwright starts a new worker
 * after each failed test.
 */
export function openDatabase(name = "tutti") {
  const args = ["compose", "exec", "-T", "postgres", "psql", "-U", "tutti", "-d", name];
  const psql = spawn("docker", [...args, "-qAt", "-v", "ON_ERROR_STOP=1"], { cwd: root, stdio: "pipe" });
  let problems = "";
  psql.stderr.on("data", (d) => {
    problems += d;
  });
  // A write after the end is an error too. The end tells the cause.
  psql.stdin.on("error", () => undefined);
  const end = once(psql, "close").then(
    () => undefined,
    (e) => {
      problems += e;
    },
  );
  let lines: string[] = [];
  let answered = (_: string[]) => {};
  createInterface({ input: psql.stdout }).on("line", (line) => {
    if (line !== "tutti: done") return void lines.push(line);
    answered(lines);
    lines = [];
  });
  return {
    /** Runs one statement and gives its lines. One call at a time. */
    async sql(statement: string) {
      const answer = new Promise<string[]>((done) => {
        answered = done;
      });
      psql.stdin.write(`${statement};\n\\echo tutti: done\n`);
      const out = await Promise.race([answer, end]);
      if (!out) throw new Error(`the test database: ${problems}`);
      return out;
    },
    async close() {
      psql.stdin.end();
      await end;
    },
  };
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
  const login: {
    address: string;
    password: string;
    imap: string;
    smtp: string;
    google: string;
    zulip: string;
    irc: string;
    bluesky: string;
    blueskyHandle: string;
    blueskyPassword: string;
  } = JSON.parse(String(line));
  return { ...login, stop: () => server.kill("SIGTERM") };
}

/** The options that the tests start with. */
const plain = JSON.stringify({ enterIsSend: true, autoLockMinutes: 5 });

/**
 * Gives each test its own hub, with the example data and simulated networks.
 * With simulated: false, the hub is empty and accepts real accounts. With
 * signedIn: false, the hub has no user. With startValues: true, the user has
 * the options of a new user. One of them holds each message for five seconds.
 */
export const test = base.extend<
  {
    hub: Hub;
    simulated: boolean;
    signedIn: boolean;
    startValues: boolean;
    bridges: string;
    web: string;
    freeTranslation: boolean;
    voiceText: boolean;
    deviceFiles: boolean;
    split: boolean;
    serverApps: boolean;
    google: boolean;
    mail: Awaited<ReturnType<typeof startMailServer>> | undefined;
    withFirebase: boolean;
    firebase: Awaited<ReturnType<typeof startFirebase>> | undefined;
    withOllama: boolean;
    ollama: Awaited<ReturnType<typeof startOllama>> | undefined;
    withApple: boolean;
    apple: Awaited<ReturnType<typeof startApple>> | undefined;
    withAppleLogin: boolean;
    appleLogin: Awaited<ReturnType<typeof startAppleLogin>> | undefined;
  },
  { sql: ReturnType<typeof openDatabase>["sql"] }
>({
  sql: [
    // biome-ignore lint/correctness/noEmptyPattern: Playwright reads the names of the parameters.
    async ({}, use) => {
      const database = openDatabase();
      await use(database.sql);
      await database.close();
    },
    { scope: "worker" },
  ],
  simulated: [true, { option: true }],
  signedIn: [true, { option: true }],
  startValues: [false, { option: true }],
  // The folder of the programs for the networks that are not in the hub.
  bridges: ["", { option: true }],
  web: ["apps/client/dist-cover", { option: true }],
  freeTranslation: [false, { option: true }],
  // Voice messages get a text from the programs of internal/hubtest/voice.
  voiceText: [false, { option: true }],
  // The hub has the simulated files that write a voice message as text on a device, and translate a message.
  deviceFiles: [false, { option: true }],
  // One address for the page and one for the API, as on the internet.
  split: [false, { option: true }],
  // The server has its own app at Telegram and at Microsoft.
  serverApps: [false, { option: true }],
  // The hub has a registration at a simulated Google, with a mail server.
  google: [false, { option: true }],
  mail: async ({ google }, use) => {
    const mail = google ? await startMailServer() : undefined;
    await use(mail);
    mail?.stop();
  },
  // The hub has an account at a simulated Firebase.
  withFirebase: [false, { option: true }],
  firebase: async ({ withFirebase }, use) => {
    const firebase = withFirebase ? await startFirebase() : undefined;
    await use(firebase);
    firebase?.stop();
  },
  // The computer of the hub has a simulated Ollama.
  withOllama: [false, { option: true }],
  ollama: async ({ withOllama }, use) => {
    const ollama = withOllama ? await startOllama() : undefined;
    await use(ollama);
    ollama?.stop();
  },
  // The hub has a key of a simulated Apple.
  withApple: [false, { option: true }],
  apple: async ({ withApple }, use) => {
    const apple = withApple ? await startApple() : undefined;
    await use(apple);
    apple?.stop();
  },
  // The hub has a registration at a simulated Apple, for the login.
  withAppleLogin: [false, { option: true }],
  appleLogin: async ({ withAppleLogin }, use) => {
    const apple = withAppleLogin ? await startAppleLogin() : undefined;
    await use(apple);
    apple?.stop();
  },
  // Automatic, so that a test with only a page also has a hub.
  hub: [
    async (
      {
        page,
        sql,
        simulated,
        signedIn,
        startValues,
        bridges,
        web,
        freeTranslation,
        voiceText,
        deviceFiles,
        split,
        serverApps,
        mail,
        firebase,
        ollama,
        apple,
        appleLogin,
      },
      use,
      info,
    ) => {
      const db = `e2e_${randomUUID().replaceAll("-", "")}`;
      await sql(`CREATE DATABASE ${db}`);
      if (deviceFiles) await cp(resolve(root, "e2e/device"), info.outputPath("speech"), { recursive: true });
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
        ...(serverApps && {
          TUTTI_TELEGRAM_ID: "12345",
          TUTTI_TELEGRAM_HASH: "0123456789abcdef",
          TUTTI_TEAMS_ID: "00000000-0000-0000-0000-000000000000",
        }),
        ...firebase?.env,
        ...apple?.env,
        ...appleLogin?.env,
        ...(split && { TUTTI_APP_URL: place("app"), TUTTI_API_URL: place("api") }),
        // A hub with real accounts must not find the Ollama of this computer.
        TUTTI_OLLAMA_URL: ollama?.url ?? (simulated ? "" : "http://127.0.0.1:9"),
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
      // Few tests change the database of their hub, so the first one opens it.
      let own: ReturnType<typeof openDatabase> | undefined;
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
          "MoveReceived",
          "ReceiveCall",
          "MissCall",
          "ReactReceived",
          "EditReceived",
          "ReadReceived",
          "TypeReceived",
          "ListSignals",
          "SetProfilePhoto",
          "SetPeerTimer",
          "BlockElsewhere",
          "SetPresence",
          "AnswerReceived",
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
        if (!startValues) {
          // The psql of the worker goes to this database and back, which is faster than a new one.
          await sql(
            `\\c ${db}\nALTER TABLE settings ALTER COLUMN options SET DEFAULT '${plain}';
            UPDATE settings SET options = '${plain}';\n\\c tutti\nSELECT 1`,
          );
        }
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
        await use({
          url,
          pid: hub.pid ?? 0,
          call,
          sent,
          logIn,
          sql: (statement) => {
            own ??= openDatabase(db);
            return own.sql(statement);
          },
        });
      } finally {
        await save();
        if (hub.exitCode === null && hub.signalCode === null) hub.kill("SIGTERM");
        const [code] = await exit;
        await own?.close();
        await sql(`DROP DATABASE ${db} WITH (FORCE)`);
        if (info.status !== info.expectedStatus) await info.attach("hub.log", { body: log });
        expect(code, log).toBe(0);
      }
    },
    { auto: true },
  ],
});

export const expect = baseExpect.extend({
  /** For the width of a text. Linux and a Mac give the same letters a slightly different width. */
  toBeAbout(received: number | undefined, expected: number) {
    const pass = received !== undefined && Math.abs(received - expected) <= 2.5;
    return { pass, message: () => `${received} is not about ${expected}` };
  },
});

/** What a button of the lock says on the computer of the test. */
export const deviceKey = /^Use (Touch ID|Windows Hello|your fingerprint|your face, finger, or PIN)$/;
/** Closes the hidden chats from the page "Privacy and data". */
export const lockAgain = "Lock the hidden chats again";

/** Sets the first passphrase on the page "Privacy and data", and opens the hidden chats. */
export async function setPassphrase(page: Page, passphrase: string) {
  await page.getByLabel("New passphrase", { exact: true }).fill(passphrase);
  await page.getByLabel("New passphrase again").fill(passphrase);
  await button(page, "Save the passphrase").click();
  await expect(button(page, "Unlock the options of the hidden chats")).toBeVisible();
}

/** Unlocks the hidden chats from the page "Privacy and data". */
export async function openHidden(page: Page, passphrase: string) {
  await button(page, "Unlock the options of the hidden chats").click();
  await page.getByLabel("Passphrase", { exact: true }).fill(passphrase);
  await button(page, "Unlock").click();
}

export const button = (page: Page, name: string | RegExp) => page.getByRole("button", { name, exact: true });
/** The box of a row that the user can select. */
export const box = (page: Page, name: string) => page.getByRole("checkbox", { name, exact: true });
/** The open sheet. The window around it is a dialog too, but it has no name. */
export const dialog = (page: Page) => page.locator('[role="dialog"][aria-label]');
export const messages = (page: Page) => page.getByRole("log", { name: "Messages" });

/** Opens one page of the settings. */
export async function openSettings(page: Page, name: string) {
  await button(page, "Settings").click();
  // The menu comes first. A page can have a button with the same name.
  await button(page, name).first().click();
}

/** The keyboard of this computer must not change the result. */
export const plainKeyboard = async (page: Page) => {
  await page.addInitScript(() => Object.defineProperty(navigator, "keyboard", { value: undefined }));
  await page.reload();
};

/** Opens the rare options of a chat, which are in the settings. */
export async function openRareOptions(page: Page, name: string) {
  await openSettings(page, "Rules by network");
  await button(page, /^Add a person or a team: /).click();
  await page.getByRole("menu").getByRole("button", { name, exact: true }).click();
  await moreOptions(page);
}

/** Opens the rare options from the options of a chat. */
export async function moreOptions(page: Page) {
  await page
    .getByRole("dialog", { name: "Chat options" })
    .getByRole("button", { name: "More", exact: true })
    .click();
}

/** Opens a chat from a page of the settings. */
export async function openChat(page: Page, name: string) {
  await button(page, "Chats").click();
  await page
    .getByRole("list", { name: "Chats" })
    .getByRole("button", { name: new RegExp(`^${name}`) })
    .first()
    .click();
}

/** Opens what few people change, in each place of the page that has it. */
export async function unfold(page: Page) {
  const more = page.getByRole("button", { name: "More options", exact: true, expanded: false });
  await expect(more.first()).toBeVisible();
  while ((await more.count()) > 0) await more.first().click();
}

/** Opens the settings from the first screen, which has no navigation. */
export async function leaveFirstScreen(page: Page) {
  await expect(
    page.getByRole("heading", { name: /^(Connect your first network|Add another, or start)$/ }),
  ).toBeVisible();
  await page.keyboard.press("ControlOrMeta+,");
}

/** Opens the small menu of a message with the mouse. */
export async function openMore(message: Locator) {
  // The toolbar of a different message can cover this one, also when the messages move below
  // the mouse. A person then moves the mouse again.
  await expect(async () => {
    await message.page().mouse.move(0, 0);
    await message.hover({ timeout: 2000 });
    await message.getByRole("button", { name: "More actions" }).click({ timeout: 2000 });
  }).toPass();
  return message.page().getByRole("menu", { name: "More actions" });
}

/** Opens the sheet with all the actions of a message. */
export async function openActions(message: Locator) {
  await message.click({ button: "right" });
  const sheet = message.page().getByRole("dialog", { name: "Message", exact: true });
  await expect(sheet).toBeVisible();
  return sheet;
}

/** The button that tells where the next message goes, for one network or for each one. */
export const nextMessage = (page: Page, label = ".*") =>
  page.getByRole("button", {
    name: new RegExp(`^(Send (by|to) ${label}\\..*|(?=Select a )${label}\\. )Change$`),
  });

/** Expects that the next message goes to this network. */
export const expectTarget = (page: Page, label: string) => expect(nextMessage(page, label)).toBeVisible();

/** Selects the network of the next message. */
export async function sendWith(page: Page, label: string) {
  await nextMessage(page).click();
  await button(page, `Send with ${label}`).click();
  await expectTarget(page, label);
}

/** An answer on a network without threads stays in the chat, and shows its question. */
export async function quotesInChat(hub: Hub) {
  const { settings } = await hub.call("GetSettings");
  await hub.call("UpdateSettings", { settings: { ...settings, quotesInChat: true } });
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

/** Keeps the addresses that the app opens, so that no test loads a real page. */
export async function stopLinks(page: Page) {
  await page.addInitScript(() => {
    const opened: string[] = [];
    Object.assign(window, { opened, open: (url: string) => void opened.push(url) });
  });
  await page.reload();
  return () => page.evaluate(() => (window as Json).opened as string[]);
}

/** Disconnects an account on the page of its network. */
export async function disconnect(page: Page, name: string) {
  await button(page, `Options for ${name}`).click();
  await button(page, "Disconnect").click();
  await expect(button(page, `Options for ${name}`)).toHaveCount(0);
}

/** A recording of half a second. Its first sound tells the simulated program the language. */
export function recording(level: number): Buffer {
  const rate = 16000;
  const wav = Buffer.alloc(44 + rate);
  wav.write("RIFF", 0);
  wav.writeUInt32LE(36 + rate, 4);
  wav.write("WAVEfmt ", 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(rate, 24);
  wav.writeUInt32LE(2 * rate, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write("data", 36);
  wav.writeUInt32LE(rate, 40);
  for (let at = 44; at < wav.length; at += 2) wav.writeInt16LE(Math.round(level * 32767), at);
  return wav;
}

/** Selects a value of the settings: in a menu, or with presses that each take the next value. */
export async function select(page: Page, label: string, option: string) {
  const field = page.getByRole("button", { name: new RegExp(`^${label}: `) });
  const chosen = button(page, `${label}: ${option}`);
  if (!(await field.getAttribute("aria-haspopup"))) {
    for (let press = 0; press < 12 && (await chosen.count()) === 0; press++) {
      const before = (await field.getAttribute("aria-label")) ?? "";
      await field.click();
      await expect(field).not.toHaveAttribute("aria-label", before);
    }
    return expect(chosen).toBeVisible();
  }
  await field.click();
  await page.getByRole("menu", { name: label }).getByRole("button", { name: option, exact: true }).click();
  await expect(chosen).toBeVisible();
}
