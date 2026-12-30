import { createDecipheriv, createECDH, createVerify, generateKeyPairSync, hkdfSync } from "node:crypto";
import { once } from "node:events";
import { createServer, type IncomingMessage } from "node:http";
import type { AddressInfo } from "node:net";

export async function readBody(req: IncomingMessage) {
  const parts: Buffer[] = [];
  for await (const part of req) parts.push(part);
  return Buffer.concat(parts);
}

/** The keys of a browser or of a phone, which reads the notifications of the hub (RFC 8291). */
export function pushKeys() {
  const own = createECDH("prime256v1");
  own.generateKeys();
  const auth = Buffer.alloc(16, 7);
  const read = (body: Buffer) => {
    const sender = body.subarray(21, 86);
    const derive = (key: Buffer, salt: Buffer, use: string | Buffer, length: number) =>
      Buffer.from(hkdfSync("sha256", key, salt, use, length));
    const info = Buffer.concat([Buffer.from("WebPush: info\0"), own.getPublicKey(), sender]);
    const secret = derive(own.computeSecret(sender), auth, info, 32);
    const salt = body.subarray(0, 16);
    const nonce = derive(secret, salt, "Content-Encoding: nonce\0", 12);
    const open = createDecipheriv(
      "aes-128-gcm",
      derive(secret, salt, "Content-Encoding: aes128gcm\0", 16),
      nonce,
    );
    open.setAuthTag(body.subarray(-16));
    return Buffer.concat([open.update(body.subarray(86, -16)), open.final()])
      .subarray(0, -1)
      .toString();
  };
  return { key: own.getPublicKey(), auth, read };
}

/** Firebase with one project. It keeps each message that the hub sends. */
export async function startFirebase() {
  const keys = generateKeyPairSync("rsa", { modulusLength: 2048 });
  const messages: { fid: string; data: { text: string } }[] = [];
  const server = createServer(async (req, res) => {
    const body = (await readBody(req)).toString();
    if (req.url === "/token") {
      const [head, claims, signature = ""] = (new URLSearchParams(body).get("assertion") ?? "").split(".");
      const good = createVerify("RSA-SHA256")
        .update(`${head}.${claims}`)
        .verify(keys.publicKey, signature, "base64url");
      return res.end(JSON.stringify(good ? { access_token: "ticket", expires_in: 3600 } : {}));
    }
    const known = req.url === "/v1/projects/tutti-test/messages:send";
    if (!known || req.headers.authorization !== "Bearer ticket") return res.writeHead(403).end("{}");
    messages.push(JSON.parse(body).message);
    res.end("{}");
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  const url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  const account = JSON.stringify({
    project_id: "tutti-test",
    client_email: "tutti@tutti-test.example",
    private_key: keys.privateKey.export({ type: "pkcs8", format: "pem" }),
    token_uri: `${url}/token`,
  });
  return {
    messages,
    // The server of the user has the account as base64.
    env: {
      TUTTI_FIREBASE_ACCOUNT: Buffer.from(account).toString("base64"),
      TUTTI_FIREBASE_SIMULATED: url,
    },
    stop: () => server.close(),
  };
}

/** The push service of Apple with one key. It keeps each message that the hub sends. */
export async function startApple() {
  const keys = generateKeyPairSync("ec", { namedCurve: "P-256" });
  const messages: { device: string; text: string }[] = [];
  const server = createServer(async (req, res) => {
    const { text } = JSON.parse((await readBody(req)).toString());
    const [head, claims, signature = ""] = (req.headers.authorization ?? "")
      .replace("bearer ", "")
      .split(".");
    const good = createVerify("SHA256")
      .update(`${head}.${claims}`)
      .verify({ key: keys.publicKey, dsaEncoding: "ieee-p1363" }, signature, "base64url");
    if (!good) return res.writeHead(403).end("{}");
    messages.push({ device: (req.url ?? "").replace("/3/device/", ""), text });
    res.end();
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  const key = keys.privateKey.export({ type: "pkcs8", format: "pem" });
  return {
    messages,
    // The server of the user has the key as base64.
    env: {
      TUTTI_APPLE_TEAM: "TEAM",
      TUTTI_APPLE_KEY_ID: "KEY",
      TUTTI_APPLE_KEY: Buffer.from(key).toString("base64"),
      TUTTI_APPLE_SIMULATED: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
    },
    stop: () => server.close(),
  };
}
