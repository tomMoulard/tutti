import { Linking } from "react-native";
import { CopyBox } from "./CopyBox";
import type { AutomaticUpdates as Updates } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ListRow, Section, T } from "./kit";
import { onDay, time } from "./time";

/** The part of deploy/README.md with the line that starts the script every 5 minutes. */
const setUp = "https://github.com/tomMoulard/tutti/blob/main/deploy/README.md#a-new-version";

/** The script of the server that looks for a new version, and its last update. */
export function AutomaticUpdates(props: { updates: Updates; canSetUp: boolean }) {
  const { running, updatedAt, version } = props.updates;
  const updated = onDay(updatedAt).replace(/^on /, "");
  return (
    <Section
      title="Automatic updates"
      note="A script on the server gets the new version, makes a backup, and starts Tutti again."
    >
      <Card>
        <ListRow
          title="Update script"
          subtitle={running ? "Running. Looks for a new version every 5 minutes" : "Not running"}
          danger={!running}
          right={
            !running &&
            props.canSetUp && <Button label="Set it up" onPress={() => void Linking.openURL(setUp)} />
          }
        />
        {updatedAt && (
          <ListRow
            title="Last update"
            subtitle={`${updated.charAt(0).toUpperCase()}${updated.slice(1)} at ${time(updatedAt)}, version ${version}`}
          />
        )}
      </Card>
    </Section>
  );
}

/** The commands that get a new version. Tutti never starts them. */
export function ByHand(props: { commands: string }) {
  return (
    <>
      <T size={14} muted>
        The update script is not running, so get a new version by hand on the server:
      </T>
      <CopyBox name="Commands for a new version" text={props.commands} />
      <T size={14} muted>
        Tutti stops for about 1 minute. Messages wait on the networks, and nothing is lost. On the free
        hosting, we load new versions for you.
      </T>
    </>
  );
}
