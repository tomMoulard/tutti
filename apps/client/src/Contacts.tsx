import { useState } from "react";
import { View } from "react-native";
import { api, errorText, useAction, useLive } from "./api";
import { region } from "./device";
import { pickFiles } from "./files";
import { ChangeKind, ContactSource, type ImportContactsResponse } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Row, Section, T } from "./kit";
import { shrink } from "./pictures";
import { type DeviceBook, deviceBook, isOldApp, shell } from "./shell";
import { dayAt } from "./time";
import { readCards } from "./vcard";

/** The contacts that Chrome on Android lets the user select. */
type Picker = {
  select: (
    fields: string[],
    options: { multiple: boolean },
  ) => Promise<{ name?: string[]; tel?: string[]; email?: string[] }[]>;
};
const picker = () => (navigator as Navigator & { contacts?: Picker }).contacts;

const maxSide = 256;
/** The photos of one request. A proxy ends a request that takes too long on a slow connection. */
const photosTogether = 40;

/** Makes the photo small. A photo that the browser cannot read is empty, and the hub ignores it. */
async function smallPhoto(base64: string): Promise<Uint8Array<ArrayBuffer>> {
  try {
    const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
    return new Uint8Array(await (await shrink(new Blob([bytes]), maxSide)).arrayBuffer());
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

type Tell = (step: string) => void;
const waiting = "Waiting for your answer";

/** Sends the contacts, and then only the photos that the hub does not have. */
async function send(source: ContactSource, book: DeviceBook, tell: Tell) {
  tell("Sending the contacts");
  const photos = new Map<string, string>();
  const contacts = book.contacts.map(({ photo, name, ...addresses }) => {
    const photoVersion = photo && versionOf(photo);
    if (photoVersion) photos.set(photoVersion, photo);
    // A phone can cut a name in the middle of an emoji, and then the hub cannot read the request.
    return { ...addresses, name: name.toWellFormed(), photoVersion };
  });
  const answer = await api.importContacts({ source, region: book.region, contacts });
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

async function readFiles(files: File[], tell: Tell) {
  tell("Reading the file");
  const all = await Promise.all(files.map(async (f) => readCards(await f.arrayBuffer())));
  return send(ContactSource.ADDED, { region: region(), contacts: all.flat() }, tell);
}

async function selectSome(from: Picker, tell: Tell) {
  tell(waiting);
  const some = await from.select(["name", "tel", "email"], { multiple: true });
  if (some.length === 0) return undefined;
  const contacts = some.map((c) => ({ name: c.name?.[0] ?? "", phones: c.tel ?? [], emails: c.email ?? [] }));
  return send(ContactSource.ADDED, { region: region(), contacts }, tell);
}

const howMany = (n: number) => (n === 1 ? "1 contact" : `${n.toLocaleString("en-US")} contacts`);

/** What the user must know after an import. */
function report({ count, leftOut }: ImportContactsResponse): string {
  const came = `${howMany(count)} came.`;
  if (leftOut === 0) return came;
  return `${came} Tutti left out ${howMany(leftOut)} without an email address and without a complete phone number.`;
}

/**
 * Asks for the contacts of this device or of the computer of the hub. With
 * onlyQuestion, it disappears after the user gave them, but not before it told
 * the result.
 */
export function Contacts(props: { onlyQuestion?: boolean }) {
  const { data } = useLive("contacts", [ChangeKind.DIRECTORY], (hub) => hub.getContacts({}));
  const { run, error, busy } = useAction();
  // The step of the import, and then its result.
  const [news, setNews] = useState("");
  const device = deviceBook();
  const some = picker();
  const direct = device !== undefined || data?.available;
  if (!data) return null;
  const answered = data.count > 0 && news === "" && error === "";
  if (props.onlyQuestion && (answered || !direct)) return null;
  const get = async (from: () => Promise<ImportContactsResponse | undefined>) => {
    let answer: ImportContactsResponse | undefined;
    await run(async () => {
      answer = await from();
    });
    setNews(answer ? report(answer) : "");
  };
  const use = async () => {
    setNews(waiting);
    if (!device) return api.importContacts({});
    const book = await device.read();
    return send(device.on === "phone" ? ContactSource.PHONE : ContactSource.MAC, book, setNews);
  };
  const remove = () => {
    setNews("");
    void run(() => api.deleteContacts({}));
  };
  // A phone cannot select a file by its name.
  const types = shell() ? "" : ".vcf,text/vcard,text/x-vcard";
  const has = data.count > 0;
  return (
    <Section
      title="Your contacts"
      note="Only your Tutti server keeps them. Tutti never sends this list to a network or to the AI."
    >
      <Card padded>
        <T>
          {has
            ? `Tutti uses ${howMany(data.count)} to name your chats, to start new ones, and to make one chat of each person.`
            : "With your contacts, Tutti shows a name in place of a number, starts a chat by name, and makes one chat of each person."}
        </T>
        {data.importedAt && (
          <T size={13} muted>
            Last update {dayAt(data.importedAt)}. A contact that changed comes with the next update.
          </T>
        )}
        {isOldApp() && (
          <T size={14} muted>
            This version of the app cannot read the contacts. Install the new one, or import a file.
          </T>
        )}
        <Row>
          {direct && (
            <Button
              kind={has ? "soft" : "solid"}
              label={has ? "Update contacts" : "Use my contacts"}
              disabled={busy}
              onPress={() => void get(use)}
            />
          )}
          {some && !direct && (
            <Button
              label="Select contacts"
              disabled={busy}
              onPress={() => void get(() => selectSome(some, setNews))}
            />
          )}
          {!props.onlyQuestion && (
            <Button
              label="Import a file"
              hint="Import a contacts file"
              disabled={busy}
              onPress={() =>
                pickFiles((list) => list && void get(() => readFiles([...list], setNews)), { only: types })
              }
            />
          )}
          {has && <Button kind="quiet" label="Remove contacts" disabled={busy} onPress={remove} />}
        </Row>
        {news !== "" && (
          <View role="status">
            <T size={14}>{news}</T>
          </View>
        )}
        <ErrorText text={error} />
        {error !== "" && (
          <T size={14} muted>
            No contact is lost. Try again. If the problem comes back, send the text above to the person who
            operates your Tutti server.
          </T>
        )}
        {!props.onlyQuestion && (
          <T size={14} muted>
            The file has the type .vcf. The contacts app of each phone and computer can export it. On an
            iPhone, open Contacts, then Lists, hold a list, and select Export.
          </T>
        )}
      </Card>
    </Section>
  );
}
