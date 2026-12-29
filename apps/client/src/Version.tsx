import { useCallback, useEffect, useState } from "react";
import { View } from "react-native";
import { hasUnkept } from "./drafts";
import { Button, Card, ErrorText, ListRow, Section, T } from "./ui";
import { look, thisVersion, type Version } from "./update";

const date = (v: Version) =>
  v.date
    ? new Date(v.date).toLocaleString([], { dateStyle: "long", timeStyle: "short" })
    : "No date in this build";

/** The version of the app on this device, and the way to the newest one. */
export function VersionPage() {
  const [found, setFound] = useState<Awaited<ReturnType<typeof look>>>();
  const [state, setState] = useState<"looks" | "done" | "failed">("looks");
  const check = useCallback(async () => {
    setState("looks");
    const next = await look();
    setFound(next);
    setState(next ? "done" : "failed");
  }, []);
  useEffect(() => void check(), [check]);
  const next = found?.isNew ? found.version : undefined;
  // A new version of the hub can have the same app.
  const now = found && !next ? found.version : thisVersion();
  return (
    <Section
      title="Version"
      note="Tutti loads a new version when you come back to the app and do not write. The phone app shows the same version."
    >
      <Card>
        <ListRow title={`Tutti ${now.name}`} subtitle={`${date(now)}, code ${now.code}`} />
      </Card>
      <Card padded>
        <View role="status">
          <T size={14} muted>
            {state === "looks"
              ? "Looks for a new version…"
              : next
                ? `Tutti ${next.name} is ready. ${date(next)}, code ${next.code}.`
                : state === "done"
                  ? "You have the latest version."
                  : ""}
          </T>
        </View>
        {state === "failed" && <ErrorText text="Tutti does not answer. Try again later." />}
        {next && hasUnkept() && (
          <T size={14}>
            You have a message in a hidden chat, or a file that is not ready. The new version removes it.
          </T>
        )}
        {next ? (
          <Button kind="solid" label="Load the latest version" onPress={() => location.reload()} />
        ) : (
          <Button label="Look for a new version" disabled={state === "looks"} onPress={() => void check()} />
        )}
      </Card>
    </Section>
  );
}
