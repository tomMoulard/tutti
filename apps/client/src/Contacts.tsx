import { type ReactNode, useContext, useState } from "react";
import { View } from "react-native";
import {
  importContacts,
  needsFirstImport,
  needsUpdate,
  removeContacts,
  sendBook,
  type Tell,
  useUpdateFailure,
  waiting,
} from "./addressBook";
import { useAction, useLive } from "./api";
import { region } from "./device";
import { pickFiles } from "./files";
import { ChangeKind, ContactSource, type ImportContactsResponse } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Row, Section, T } from "./kit";
import { numberText } from "./numbers";
import { PrefsContext } from "./prefs";
import { deviceBook, isOldApp, shell } from "./shell";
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

async function readFiles(files: File[], tell: Tell) {
  tell("Reading the file");
  const all = await Promise.all(files.map(async (f) => readCards(await f.arrayBuffer())));
  return sendBook(ContactSource.ADDED, { region: region(), contacts: all.flat() }, tell);
}

async function selectSome(from: Picker, tell: Tell) {
  tell(waiting);
  const some = await from.select(["name", "tel", "email"], { multiple: true });
  if (some.length === 0) return undefined;
  const contacts = some.map((c) => ({ name: c.name?.[0] ?? "", phones: c.tel ?? [], emails: c.email ?? [] }));
  return sendBook(ContactSource.ADDED, { region: region(), contacts }, tell);
}

const howMany = (n: number) => (n === 1 ? "1 contact" : `${numberText(n)} contacts`);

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
export function Contacts(props: { onlyQuestion?: boolean; children?: ReactNode }) {
  const { data } = useLive("contacts", [ChangeKind.DIRECTORY], (hub) => hub.getContacts({}));
  const { run, error, busy } = useAction();
  // The step of the import, and then its result.
  const [news, setNews] = useState("");
  const failure = useUpdateFailure();
  const { noContactUpdates } = useContext(PrefsContext);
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
  const use = () => {
    setNews(waiting);
    return importContacts(setNews);
  };
  const remove = () => {
    setNews("");
    void run(removeContacts);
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
        {failure !== "" && needsUpdate(data) && (
          <ErrorText text={`Tutti could not update your contacts by itself: ${failure}`} />
        )}
        {isOldApp() && (
          <T size={14} muted>
            This version of the app cannot read the contacts. Install the new one, or import a file.
          </T>
        )}
        {device && !device.mayRead && (
          <T size={14} muted>
            This version of the app cannot update the contacts by itself. Install the new one.
          </T>
        )}
        {has && !noContactUpdates && needsFirstImport(data) && (
          <T size={14} muted>
            Press Update contacts one time to start the automatic update on this device.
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
      {props.children}
    </Section>
  );
}
