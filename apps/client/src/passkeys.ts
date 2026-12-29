import { api } from "./api";
import type { Passkey } from "./gen/tutti/v1/tutti_pb";
import { shell, signOnPhone } from "./shell";

/** The Android app has no passkeys, and it signs with a key of the phone. */
const phone = () => {
  const app = shell();
  return app?.sign ? app : undefined;
};

/** True when this device can use a face, a finger, or a PIN. */
export const canUsePasskeys = () =>
  shell() ? phone() !== undefined : typeof PublicKeyCredential !== "undefined";

/** True when one of the keys can be on this device. */
export const hasKeyHere = (keys: Passkey[] = []) =>
  canUsePasskeys() && !needsLocalhost() && keys.some((k) => k.phone === Boolean(shell()));

/** A passkey belongs to a name. A browser refuses an address such as 127.0.0.1. */
export const needsLocalhost = () =>
  !shell() && typeof location !== "undefined" && location.hostname === "127.0.0.1";

function answer(c: Credential | null): string {
  if (!(c instanceof PublicKeyCredential)) throw new Error("The device gave no passkey.");
  return JSON.stringify(c.toJSON());
}

/** The device tells only that something went wrong, for example "canceled". */
async function ask(question: () => Promise<Credential | null>): Promise<string> {
  try {
    return answer(await question());
  } catch (e) {
    if (e instanceof DOMException && e.name === "NotAllowedError")
      throw new Error("You canceled the passkey.");
    if (e instanceof DOMException && e.name === "InvalidStateError") {
      throw new Error("This device already has a passkey for Tutti.");
    }
    throw e;
  }
}

export async function addPasskey(name: string) {
  const app = phone();
  if (app) {
    const q = await api.startPasskey({ phone: true });
    const answerJson = await signOnPhone(app, q.optionsJson, true);
    await api.finishPasskey({ sessionId: q.sessionId, name, answerJson });
    return;
  }
  const { sessionId, optionsJson } = await api.startPasskey({});
  const publicKey = PublicKeyCredential.parseCreationOptionsFromJSON(JSON.parse(optionsJson).publicKey);
  const answerJson = await ask(() => navigator.credentials.create({ publicKey }));
  await api.finishPasskey({ sessionId, name, answerJson });
}

/** Returns the token of the unlock. */
export async function unlockWithPasskey(): Promise<string> {
  const app = phone();
  if (app) {
    const q = await api.startPasskeyUnlock({ phone: true });
    const answerJson = await signOnPhone(app, q.optionsJson, false);
    return (await api.finishPasskeyUnlock({ sessionId: q.sessionId, answerJson })).token;
  }
  const { sessionId, optionsJson } = await api.startPasskeyUnlock({});
  const publicKey = PublicKeyCredential.parseRequestOptionsFromJSON(JSON.parse(optionsJson).publicKey);
  const answerJson = await ask(() => navigator.credentials.get({ publicKey }));
  return (await api.finishPasskeyUnlock({ sessionId, answerJson })).token;
}
