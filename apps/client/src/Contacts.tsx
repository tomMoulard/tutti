import { timestampDate } from "@bufbuild/protobuf/wkt";
import { api, useAction, useLive } from "./api";
import { region } from "./device";
import { pickFiles } from "./files";
import { ChangeKind, ContactSource } from "./gen/tutti/v1/tutti_pb";
import { shrink } from "./pictures";
import { type DeviceBook, deviceBook, isOldApp, shell } from "./shell";
import { Button, Card, ErrorText, Row, Section, T } from "./ui";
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

/** Makes the photo small, so that a large address book stays a small message. */
async function smallPhoto(base64?: string): Promise<Uint8Array | undefined> {
  if (!base64) return undefined;
  try {
    const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
    return new Uint8Array(await (await shrink(new Blob([bytes]), maxSide)).arrayBuffer());
  } catch {
    return undefined; // The browser cannot read it. The contact stays.
  }
}

async function send(source: ContactSource, book: DeviceBook) {
  const contacts = [];
  for (const c of book.contacts) contacts.push({ ...c, photo: await smallPhoto(c.photo) });
  return api.importContacts({ source, region: book.region, contacts });
}

async function readFiles(files: File[]) {
  const all = await Promise.all(files.map(async (f) => readCards(await f.arrayBuffer())));
  const contacts = all.flat();
  const answer = await send(ContactSource.ADDED, { region: region(), contacts });
  if (answer.count === 0) throw new Error("Tutti found no phone number and no email address in this file.");
}

async function selectSome(from: Picker) {
  const some = await from.select(["name", "tel", "email"], { multiple: true });
  const contacts = some.map((c) => ({ name: c.name?.[0] ?? "", phones: c.tel ?? [], emails: c.email ?? [] }));
  if (contacts.length > 0) await send(ContactSource.ADDED, { region: region(), contacts });
}

/**
 * Asks for the contacts of this device or of the computer of the hub. With
 * onlyQuestion, it disappears after the user gave them.
 */
export function Contacts(props: { onlyQuestion?: boolean }) {
  const { data } = useLive("contacts", [ChangeKind.DIRECTORY], (hub) => hub.getContacts({}));
  const { run, error, busy } = useAction();
  const device = deviceBook();
  const some = picker();
  const direct = device !== undefined || data?.available;
  if (!data || (props.onlyQuestion && (data.count > 0 || !direct))) return null;
  const use = () =>
    void run(async () => {
      if (!device) return api.importContacts({});
      return send(device.on === "phone" ? ContactSource.PHONE : ContactSource.MAC, await device.read());
    });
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
            ? `Tutti uses ${data.count === 1 ? "1 contact" : `${data.count} contacts`} to name your chats, to start new ones, and to make one chat of each person.`
            : "With your contacts, Tutti shows a name in place of a number, starts a chat by name, and makes one chat of each person."}
        </T>
        {data.importedAt && (
          <T size={13} muted>
            Copied on {timestampDate(data.importedAt).toLocaleDateString()}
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
              label={busy ? "Waiting for your answer" : has ? "Update contacts" : "Use my contacts"}
              disabled={busy}
              onPress={use}
            />
          )}
          {some && !direct && (
            <Button
              label="Select contacts"
              disabled={busy}
              onPress={() => void run(() => selectSome(some))}
            />
          )}
          {!props.onlyQuestion && (
            <Button
              label="Import a file"
              hint="Import a contacts file"
              disabled={busy}
              onPress={() =>
                pickFiles((list) => list && void run(() => readFiles([...list])), { only: types })
              }
            />
          )}
          {has && (
            <Button
              kind="quiet"
              label="Remove contacts"
              disabled={busy}
              onPress={() => void run(() => api.deleteContacts({}))}
            />
          )}
        </Row>
        {!props.onlyQuestion && (
          <T size={14} muted>
            The file has the type .vcf. The contacts app of each phone and computer can export it. On an
            iPhone, open Contacts, then Lists, hold a list, and select Export.
          </T>
        )}
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}
