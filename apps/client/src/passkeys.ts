import { useEffect, useState } from "react";
import { api, useLive } from "./api";
import { ChangeKind, type Passkey } from "./gen/tutti/v1/tutti_pb";
import { shell, signOnPhone } from "./shell";

/** The Android app has no passkeys, and it signs with a key of the phone. */
const phone = () => {
  const app = shell();
  return app?.sign ? app : undefined;
};

/** True when this device can use a face, a finger, or a PIN. */
export const canUsePasskeys = () =>
  shell() ? phone() !== undefined : typeof PublicKeyCredential !== "undefined";

/** What this device asks for, in the words of its maker. */
export function deviceCheck(): string {
  const { userAgent } = navigator;
  if (shell() || /Android/.test(userAgent)) return "your fingerprint";
  if (/iPhone|iPad/.test(userAgent)) return "Face ID";
  if (/Mac/.test(userAgent)) return "Touch ID";
  return /Windows/.test(userAgent) ? "Windows Hello" : "your face, finger, or PIN";
}

/**
 * The ways to open a lock on this device, without the passphrase. "device" is
 * the check of the device itself, and "key" is a passkey of a phone or a USB key.
 */
export function useWays(on: boolean) {
  const { data } = useLive("passkeys", [ChangeKind.DIRECTORY], (hub) => hub.listPasskeys({}));
  const [checks, setChecks] = useState(false);
  useEffect(() => {
    if (!shell() && canUsePasskeys())
      void PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable().then(
        setChecks,
        () => undefined,
      );
  }, []);
  const has = on && hasKeyHere(data?.passkeys);
  return { device: has && (checks || Boolean(shell())), key: has && !shell() };
}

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
export async function unlockWithPasskey(way: "device" | "key"): Promise<string> {
  const app = phone();
  if (app) {
    const q = await api.startPasskeyUnlock({ phone: true });
    const answerJson = await signOnPhone(app, q.optionsJson, false);
    return (await api.finishPasskeyUnlock({ sessionId: q.sessionId, answerJson })).token;
  }
  const { sessionId, optionsJson } = await api.startPasskeyUnlock({});
  // The browser then shows the wanted place first. An old one ignores it.
  const hints = way === "device" ? ["client-device"] : ["hybrid", "security-key"];
  const publicKey = PublicKeyCredential.parseRequestOptionsFromJSON({
    ...JSON.parse(optionsJson).publicKey,
    hints,
  });
  const answerJson = await ask(() => navigator.credentials.get({ publicKey }));
  return (await api.finishPasskeyUnlock({ sessionId, answerJson })).token;
}
