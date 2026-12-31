import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useSyncExternalStore } from "react";
import { api, errorText, makeQueue } from "./api";
import {
  type Contact,
  ContactSource,
  type GetContactsResponse,
  type ImportContactsResponse,
} from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { shrink } from "./pictures";
import { type AddressBook, type DeviceBook, deviceBook, fromBase64, toBase64 } from "./shell";

// The way of the contacts between the address book of a device and Tutti.

const maxSide = 256;
/** The photos of one request. A proxy ends a request that takes too long on a slow connection. */
const photosTogether = 40;

/** Makes the photo small. A photo that the browser cannot read is empty, and the hub ignores it. */
async function smallPhoto(base64: string): Promise<Uint8Array<ArrayBuffer>> {
  try {
    return new Uint8Array(await (await shrink(new Blob([fromBase64(base64)]), maxSide)).arrayBuffer());
  } catch {
    return new Uint8Array();
  }
}

/** Names a photo by its content. crypto.subtle does not exist on a page without HTTPS. */
function versionOf(photo: string): string {
  let a = 1;
  let b = 2;
  for (let i = 0; i < photo.length; i++) {
    a = Math.imul(a ^ photo.charCodeAt(i), 2_654_435_761);
    b = Math.imul(b ^ photo.charCodeAt(i), 1_597_334_677) ^ (b >>> 15);
  }
  return [photo.length, a >>> 0, b >>> 0].join("-");
}

export type Tell = (step: string) => void;
export const waiting = "Waiting for your answer";

/** Sends the contacts, and then only the photos that the hub does not have. */
export async function sendBook(source: ContactSource, book: DeviceBook, tell: Tell, device = "") {
  tell("Sending the contacts");
  const photos = new Map<string, string>();
  const contacts = book.contacts.map(({ photo, name, ...addresses }) => {
    const photoVersion = photo && versionOf(photo);
    if (photoVersion) photos.set(photoVersion, photo);
    // A phone can cut a name in the middle of an emoji, and then the hub cannot read the request.
    return { ...addresses, name: name.toWellFormed(), photoVersion };
  });
  const answer = await api.importContacts({ source, device, region: book.region, contacts });
  const missing = answer.missingPhotos.map((version) => ({ version, photo: photos.get(version) ?? "" }));
  try {
    await sendPhotos(missing, tell);
  } catch (e) {
    throw new Error(`Your contacts are in Tutti, but some photos are missing: ${errorText(e)}`);
  }
  return answer;
}

async function sendPhotos(all: { version: string; photo: string }[], tell: Tell) {
  for (let at = 0; at < all.length; at += photosTogether) {
    tell(`Sending photos, ${at} of ${all.length}`);
    const some = all.slice(at, at + photosTogether);
    const photos = some.map(async ({ version, photo }) => ({ version, data: await smallPhoto(photo) }));
    await api.importContactPhotos({ photos: await Promise.all(photos) });
  }
}

const sourceOf = (device?: AddressBook) =>
  !device ? ContactSource.UNSPECIFIED : device.on === "phone" ? ContactSource.PHONE : ContactSource.MAC;

const deviceKey = () => keptName("contacts-device");
/** The name of this device for the hub. The first import makes it. */
function nameDevice(): string {
  const name = localStorage.getItem(deviceKey()) ?? toBase64(crypto.getRandomValues(new Uint8Array(16)));
  localStorage.setItem(deviceKey(), name);
  return name;
}

/** The device has this value while an import did not end. */
const unfinished = () => keptName("contacts-unfinished");

/** An app gives one answer at a time, so each import waits for the one before. */
const inTurn = makeQueue();

async function importDevice(device: AddressBook, tell: Tell) {
  const book = await device.read();
  localStorage.setItem(unfinished(), "yes");
  const answer = await sendBook(sourceOf(device), book, tell, nameDevice());
  localStorage.removeItem(unfinished());
  return answer;
}

/** Imports the contacts of this device, or of the computer of the hub. It can ask for the permission. */
export const importContacts = (tell: Tell): Promise<ImportContactsResponse> =>
  inTurn(() => {
    const device = deviceBook();
    return device ? importDevice(device, tell) : api.importContacts({});
  });

/** Removes the contacts after an update that runs now, so they do not come back. */
export const removeContacts = () => inTurn(() => api.deleteContacts({}));

const updateAge = 24 * 3600_000;

/**
 * The import that this device gave. Of two phones, only the one that the user
 * selected last has it.
 */
function ownImport({ imports }: GetContactsResponse) {
  const device = deviceBook();
  const name = device ? localStorage.getItem(deviceKey()) : "";
  return imports.find((i) => i.source === sourceOf(device) && i.device === name);
}

/** True when Tutti reads the address book again by itself. */
export function needsUpdate(answer: GetContactsResponse): boolean {
  const last = ownImport(answer)?.at;
  if (!last) return false;
  const isOld = Date.now() - timestampMs(last) > updateAge;
  const device = deviceBook();
  if (!device) return answer.available && isOld;
  return device.mayRead !== undefined && (isOld || localStorage.getItem(unfinished()) !== null);
}

/** True when this device can update the contacts by itself, but only after an import. */
export const needsFirstImport = (answer: GetContactsResponse) =>
  deviceBook()?.mayRead !== undefined && !ownImport(answer);

let failure = "";
const listeners = new Set<() => void>();
function setFailure(text: string) {
  failure = text;
  for (const l of listeners) l();
}
/** Why the last automatic update failed, or an empty text. */
export const useUpdateFailure = () =>
  useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => failure,
  );

async function updateByItself() {
  const [answer, { settings }] = await Promise.all([api.getContacts({}), api.getSettings({})]);
  // The page can still have the options from before.
  if (settings?.noContactUpdates || !needsUpdate(answer)) return;
  try {
    const device = deviceBook();
    if (!device) await api.importContacts({ automatic: true });
    else if (await device.mayRead?.()) await importDevice(device, () => undefined);
    else throw new Error(`Your ${device.on} does not permit Tutti to read your contacts now.`);
    setFailure("");
  } catch (e) {
    setFailure(errorText(e));
  }
}

let isUpdating = false;
/** The page can be visible and get the focus at the same time, and this is one opening. */
async function look() {
  if (document.hidden || isUpdating) return;
  isUpdating = true;
  // Without the hub, the next opening tries again.
  await inTurn(updateByItself).catch(() => undefined);
  isUpdating = false;
}

/** Updates the contacts once a day, when the user opens Tutti or comes back to it. */
export function useContactUpdates(isOn: boolean) {
  useEffect(() => {
    if (!isOn) return;
    void look();
    document.addEventListener("visibilitychange", look);
    window.addEventListener("focus", look);
    return () => {
      document.removeEventListener("visibilitychange", look);
      window.removeEventListener("focus", look);
    };
  }, [isOn]);
}

/** What the hub tells after it saved a contact. */
export type SavedContact = { contact: Contact; hidden: boolean };

/** Adds a new contact to the address book of this device. The note stays in Tutti. */
export async function addToDevice({ contact, hidden }: SavedContact, photoId?: string) {
  const { firstName, lastName, phones, emails, personIds } = contact;
  if (hidden) throw new Error("The chat with this person is hidden.");
  const photo = photoId ? (await api.getPhotos({ photoIds: [photoId] })).photos[0]?.data : undefined;
  const isNew = await deviceBook()?.add?.({
    firstName,
    lastName,
    phones,
    emails,
    photo: photo && toBase64(photo),
  });
  if (isNew && photo && personIds[0]) await followPhoto(personIds[0]).catch(() => undefined);
}

/**
 * The next update brings the photo back from the device, and a photo of an
 * address book comes first. Tutti then shows a copy that never changes, so the
 * person keeps the photo of now.
 */
async function followPhoto(personId: string) {
  const { selected, keepUpToDate } = await api.listPhotoChoices({ personId });
  await api.setPhoto({ personId, photo: { case: "choiceId", value: selected }, keepUpToDate });
}
