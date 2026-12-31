import { generateKeyPairSync } from "node:crypto";
import { once } from "node:events";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";

/** The sign-in page of Apple. It sends a form to the hub, and gives the name of the person. */
export async function startAppleLogin() {
  const keys = generateKeyPairSync("ec", { namedCurve: "P-256" });
  let nonce = "";
  const server = createServer((req, res) => {
    const { pathname, searchParams: asked } = new URL(req.url ?? "", "http://apple");
    if (pathname === "/auth") {
      nonce = asked.get("nonce") ?? "";
      const form = (label: string, values: Record<string, string>) =>
        `<form method="post" action="${asked.get("redirect_uri")}">${Object.entries({
          state: asked.get("state") ?? "",
          ...values,
        })
          .map(([name, value]) => `<input type="hidden" name="${name}" value='${value}'>`)
          .join("")}<button>${label}</button></form>`;
      const user = JSON.stringify({ name: { firstName: "Maya", lastName: "Apple" } });
      res.setHeader("Content-Type", "text/html");
      return res.end(
        `<title>Simulated Apple</title>${form("Allow", { code: "right", user })}${form("Refuse", { error: "user_cancelled_authorize" })}`,
      );
    }
    const claims = {
      iss: "https://appleid.apple.com",
      aud: "app.example.login",
      sub: "001234.abc",
      exp: Math.round(Date.now() / 1000) + 3600,
      nonce,
      email: "maya@privaterelay.example",
    };
    const text = JSON.stringify(claims);
    res.end(JSON.stringify({ id_token: `e30.${Buffer.from(text).toString("base64url")}.sig` }));
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  const key = keys.privateKey.export({ type: "pkcs8", format: "pem" });
  return {
    env: {
      TUTTI_APPLE_TEAM: "TEAM",
      TUTTI_APPLE_LOGIN_ID: "app.example.login",
      TUTTI_APPLE_LOGIN_KEY_ID: "KEY",
      TUTTI_APPLE_LOGIN_KEY: Buffer.from(key).toString("base64"),
      TUTTI_APPLE_LOGIN_SIMULATED: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
    },
    stop: () => server.close(),
  };
}
