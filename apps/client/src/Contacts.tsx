import { timestampDate } from "@bufbuild/protobuf/wkt";
import { api, useAction, useLive } from "./api";
import { ChangeKind } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Row, Section, T } from "./ui";

/**
 * Asks for the contacts of this computer. With onlyQuestion, it disappears
 * after the user gave them.
 */
export function Contacts(props: { onlyQuestion?: boolean }) {
  const { data } = useLive("contacts", [ChangeKind.DIRECTORY], () => api.getContacts({}));
  const { run, error, busy } = useAction();
  if (!data?.available || (props.onlyQuestion && data.count > 0)) return null;
  const use = () => void run(() => api.importContacts({}));
  return (
    <Section
      title="Your contacts"
      note="The contacts stay on this computer. Tutti never sends them to a network or to the AI."
    >
      <Card padded>
        <T>
          {data.count > 0
            ? `Tutti uses ${data.count} contacts to find the chats of one person.`
            : "Your contacts know which phone number and which email address belong to one person. With them, Tutti finds more chats to merge."}
        </T>
        {data.importedAt && (
          <T size={13} muted>
            Copied on {timestampDate(data.importedAt).toLocaleDateString()}
          </T>
        )}
        <Row>
          <Button
            small
            kind={data.count > 0 ? "soft" : "solid"}
            label={busy ? "Waiting for your answer" : data.count > 0 ? "Update contacts" : "Use my contacts"}
            disabled={busy}
            onPress={use}
          />
          {data.count > 0 && (
            <Button
              small
              kind="quiet"
              label="Remove contacts"
              disabled={busy}
              onPress={() => void run(() => api.deleteContacts({}))}
            />
          )}
        </Row>
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}
