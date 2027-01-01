import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { useCallback, useEffect, useState } from "react";
import { View } from "react-native";
import { useLive } from "./api";
import { hasUnkept } from "./drafts";
import { Check, Refresh } from "./icons";
import { Button, Card, ErrorText, ListRow, OptionRow, Row, Section, Spinner, T } from "./kit";
import { hasUnkeptMessage } from "./outbox";
import { useTheme } from "./theme";
import { day, onDay, time } from "./time";
import { AutomaticUpdates, ByHand } from "./Updates";
import { loadedAt, look, thisVersion, useLastLook } from "./update";

const titleOf = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** The version of the app on this device, and the way to the newest one. */
export function VersionPage() {
  const t = useTheme();
  const { found, at } = useLastLook();
  const [state, setState] = useState<"looks" | "done" | "failed" | "loads">("looks");
  const check = useCallback(async () => {
    setState("looks");
    setState((await look()) ? "done" : "failed");
  }, []);
  useEffect(() => void check(), [check]);
  const { data: server } = useLive("server", [], (hub) => hub.getServer({}));
  const mine = thisVersion();
  const next = found?.isNew ? found.version : undefined;
  // A new version of the hub can have the same app.
  const now = found && !next ? found.version : mine;
  const known = new Set(mine.changes.map((c) => c.code));
  const news = next?.changes.filter((c) => !known.has(c.code)) ?? [];
  const checked = at === undefined ? undefined : timestampFromMs(at);
  // A server with a running script gets each new version by itself.
  const commands = server?.updates?.running ? "" : (server?.commands ?? "");
  const isNewest = state === "done" && !next;
  const byHand = commands && <ByHand commands={commands} />;
  const load = () => {
    setState("loads");
    location.reload();
  };
  return (
    <>
      <Section title="This server">
        <Card>
          <OptionRow
            title={`Tutti ${now.name}`}
            name="Version of this device"
            subtitle={`Loaded ${onDay(timestampFromMs(loadedAt()))}`}
          >
            {isNewest ? <Check color={t.ink} /> : <Refresh color={t.ink} />}
          </OptionRow>
          {!!server?.image && <ListRow title="Docker image" subtitle={server.image} />}
          <OptionRow
            title="Checked for a new version"
            subtitle={
              state === "looks"
                ? "Looks for a new version…"
                : checked
                  ? `${day(checked)} at ${time(checked)}`
                  : "Not yet"
            }
          >
            <Button label="Check now" disabled={state === "looks"} onPress={() => void check()} />
          </OptionRow>
        </Card>
        {state === "failed" && <ErrorText text="Tutti does not answer. Try again later." />}
      </Section>
      {next ? (
        <Section title={`Tutti ${next.name}`} note="Ready to load">
          <Card padded>
            {news.length > 0 && (
              <View role="list" aria-label={`New in ${next.name}`} style={{ gap: 4 }}>
                {news.map((c) => (
                  <View
                    key={c.code}
                    role="listitem"
                    style={{ flexDirection: "row", alignItems: "center", gap: 12 }}
                  >
                    <Dot />
                    <T style={{ flex: 1, lineHeight: 21.5 * t.scale }}>{titleOf(c.text)}</T>
                  </View>
                ))}
              </View>
            )}
            {(hasUnkept() || hasUnkeptMessage()) && (
              <T size={14}>
                You have a message in a hidden chat, or a file that is not ready. The new version removes it.
              </T>
            )}
            {state === "loads" ? (
              <View
                role="status"
                style={{ minHeight: 44, flexDirection: "row", alignItems: "center", gap: 10 }}
              >
                <Spinner />
                <T>Tutti loads version {next.name}</T>
              </View>
            ) : (
              <Row>
                <Button kind="solid" label={`Load version ${next.name}`} onPress={load} />
              </Row>
            )}
            {byHand || (
              <T size={14} muted>
                The page starts again in some seconds. Messages wait on the server, and nothing is lost. On
                the free hosting, we load new versions for you.
              </T>
            )}
          </Card>
        </Section>
      ) : (
        <>
          {isNewest && (
            <View
              role="status"
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: 12,
                paddingVertical: 14,
                paddingHorizontal: 16,
                borderRadius: t.radius,
                backgroundColor: t.panel,
              }}
            >
              <Check color={t.ink} />
              <View style={{ flex: 1 }}>
                <T weight="medium">This is the newest version</T>
                <T size={14} muted>
                  All your devices use it from now on
                </T>
              </View>
            </View>
          )}
          {byHand && <Card padded>{byHand}</Card>}
        </>
      )}
      {server?.updates && <AutomaticUpdates updates={server.updates} canSetUp={!!server.commands} />}
    </>
  );
}

function Dot() {
  const t = useTheme();
  return <View style={{ width: 6, height: 6, borderRadius: 3, backgroundColor: t.ink }} />;
}
