import { useState } from "react";
import { View } from "react-native";
import { CopyBox } from "./CopyBox";
import type { AutomaticUpdates as Updates } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, OptionRow, Row, Section, T } from "./kit";
import { day, time } from "./time";

/** The same line as in deploy/README.md. */
const setUp =
  '(crontab -l 2> /dev/null; echo "*/5 * * * * cd $PWD && ./update.sh >> update.log 2>&1") | crontab -';

/** The script of the server that looks for a new version, and its last update. */
export function AutomaticUpdates(props: { updates: Updates; canSetUp: boolean }) {
  const { running, updatedAt, version } = props.updates;
  const [asks, setAsks] = useState(false);
  return (
    <Section
      title="Automatic updates"
      note="A script on the server gets the new version, makes a backup, and starts Tutti again."
    >
      <Card>
        <View
          role="group"
          aria-label="Update script"
          style={{
            minHeight: 60,
            paddingHorizontal: 16,
            paddingVertical: 8,
            gap: 12,
            justifyContent: "center",
          }}
        >
          <Row wrap={false} gap={12}>
            <View style={{ flex: 1 }}>
              <T weight="medium">Update script</T>
              <T size={14} muted={running} danger={!running}>
                {running ? "Running. Looks for a new version every 5 minutes" : "Not running"}
              </T>
            </View>
            {!running && props.canSetUp && (
              <Button label="Set it up" open={asks} onPress={() => setAsks(!asks)} />
            )}
          </Row>
          {!running && asks && (
            <>
              <T size={14} muted>
                Run this one time in the folder of Tutti on the server:
              </T>
              <CopyBox name="Commands to set up the updates" text={setUp} />
            </>
          )}
        </View>
        {updatedAt && (
          <OptionRow
            title="Last update"
            subtitle={`${day(updatedAt)} at ${time(updatedAt)}, version ${version}`}
          >
            {null}
          </OptionRow>
        )}
      </Card>
    </Section>
  );
}

/** The commands that get a new version. Tutti never starts them. */
export function Commands(props: { text: string }) {
  return (
    <>
      <CopyBox name="Commands for a new version" text={props.text} />
      <StopNote />
    </>
  );
}

export const StopNote = () => (
  <T size={14} muted>
    Tutti stops for about 1 minute. Messages wait on the networks, and nothing is lost.
  </T>
);

/** The commands while no new version is ready. */
export function ByHand(props: { commands: string }) {
  return (
    <Section title="Load a new version by hand" note="Run this in the folder of Tutti on the server:">
      <Card padded>
        <Commands text={props.commands} />
      </Card>
    </Section>
  );
}
