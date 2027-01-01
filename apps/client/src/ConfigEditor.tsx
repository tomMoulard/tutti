import { equals } from "@bufbuild/protobuf";
import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useAction, useLive } from "./api";
import {
  type Config,
  configFile,
  configText,
  differences,
  excerpt,
  problemOf,
  read,
  startSettings,
} from "./configFile";
import { pickFiles } from "./files";
import { type Chat, ChatOptionsSchema, type Settings, type SettingsVersion } from "./gen/tutti/v1/tutti_pb";
import { Check, Clock } from "./icons";
import { deletedBy, SaveAndDelete } from "./Keep";
import {
  Button,
  Card,
  CodeField,
  CodeText,
  ErrorText,
  FullScreen,
  Header,
  ListRow,
  Section,
  Sheet,
  SheetButtons,
  T,
} from "./kit";
import { replaceChatOptions, replaceSettings } from "./prefs";
import { forgetSaved } from "./saved";
import { saveFile } from "./shell";
import { useTheme } from "./theme";
import { dayTime } from "./time";

const fileName = "tutti.toml";
const valuesDiffer = (n: number) => `${n} ${n === 1 ? "value differs" : "values differ"}`;

async function exportFile(text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "application/toml" }));
  await saveFile(url, fileName);
  URL.revokeObjectURL(url);
}

/** Saves the options, then the values of the chats that changed. */
async function save({ settings, chats }: Config) {
  await replaceSettings(() => settings);
  for (const [chat, options] of chats)
    if (!chat.options || !equals(ChatOptionsSchema, options, chat.options))
      await replaceChatOptions(chat, options);
}

function parsed(text: string, now: Settings, chats: Chat[]): { config: Config } | { problem: string } {
  try {
    return { config: read(text, now, chats) };
  } catch (e) {
    return { problem: problemOf(e) };
  }
}

/** All the options as a file. The user can change it, and gives the new one to the hub. */
export function ConfigEditor(props: { settings: Settings; chats: Chat[] }) {
  const { settings } = props;
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  // The file can leave the device, so it never has the name of a hidden chat.
  const chats = props.chats.filter((c) => !c.flags?.hidden);
  const [text, setText] = useState<string>();
  /** The text that the hub refused. Its error goes away with the next change. */
  const [refused, setRefused] = useState<string>();
  const [sheet, setSheet] = useState<"compare" | "history">();
  const [full, setFull] = useState(false);
  const [loss, setLoss] = useState<{ messages: number; config: Config }>();
  const { run, error, busy } = useAction();
  const leaving = useAction();

  const saved = configText(settings, chats);
  const shown = text ?? saved;
  const changed = shown !== saved;
  const result = parsed(shown, settings, chats);
  const isWrong = "problem" in result;
  const problem = isWrong ? result.problem : shown === refused ? error : "";
  const start = configFile(startSettings);
  const different =
    "config" in result
      ? differences(configFile(result.config.settings, chats, result.config.chats), start)
      : [];

  const apply = (config: Config) =>
    run(() => save(config)).then((ok) => (ok ? setText(undefined) : setRefused(shown)));
  const check = ({ config }: { config: Config }) =>
    run(async () => {
      const messages = await deletedBy(settings, config);
      if (messages === undefined) await apply(config);
      else setLoss({ messages, config });
    });
  const show = (next: string) => {
    setText(next);
    setSheet(undefined);
    if (phone) setFull(true);
  };

  const editor = (
    <CodeField
      label="Config file"
      title={fileName}
      value={shown}
      onChangeText={setText}
      lines={full ? undefined : 22}
      buttons={
        <>
          {changed && <Button kind="quiet" small label="Cancel" onPress={() => setText(undefined)} />}
          {!full && (
            <Button kind="quiet" small space="roomy" label="Open in editor" onPress={() => setFull(true)} />
          )}
          <Button
            strong
            space="roomy"
            kind="solid"
            small
            label="Save"
            disabled={busy || !changed || isWrong}
            onPress={() => "config" in result && void check(result)}
          />
        </>
      }
      foot={
        problem ? (
          <View style={{ flex: 1, minWidth: 0 }}>
            <ErrorText text={problem} />
          </View>
        ) : (
          <>
            <Check size={16} color={t.muted} />
            <T size={13} muted style={{ flex: 1 }}>
              {`No errors. ${valuesDiffer(different.length)} from the default.`}
            </T>
          </>
        )
      }
    />
  );
  const importButton = (
    <Button
      space="roomy"
      label="Import"
      onPress={() =>
        pickFiles((files) => files?.[0] && void files[0].text().then(show), { only: ".toml,text/plain" })
      }
    />
  );
  const exportButton = (
    <Button space="roomy" label="Export" onPress={() => void leaving.run(() => exportFile(saved))} />
  );
  return (
    <Section title="Config file" note={phone ? undefined : "Every setting is also a line in this file."}>
      {phone ? <CodeText label="Part of the config file" text={excerpt(settings)} /> : !full && editor}
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, marginTop: phone ? 0 : 16 }}>
        {phone && <Button space="roomy" label="Edit" onPress={() => setFull(true)} />}
        {importButton}
        {exportButton}
        {!phone && (
          <Button
            space="roomy"
            label="Compare with default"
            disabled={isWrong}
            onPress={() => setSheet("compare")}
          />
        )}
        {!phone && <Button space="roomy" label="History" icon={Clock} onPress={() => setSheet("history")} />}
      </View>
      <ErrorText text={leaving.error} />
      {full && (
        <FullScreen title="Config file" onClose={() => setFull(false)}>
          <Header title="Config file" onBack={() => setFull(false)}>
            {phone && (
              <Button
                kind="quiet"
                small
                label="Compare"
                disabled={isWrong}
                onPress={() => setSheet("compare")}
              />
            )}
            {phone && <Button kind="quiet" small label="History" onPress={() => setSheet("history")} />}
          </Header>
          <View style={{ flex: 1, padding: phone ? 16 : 24 }}>{editor}</View>
        </FullScreen>
      )}
      {sheet === "compare" && <Compare different={different} onClose={() => setSheet(undefined)} />}
      {sheet === "history" && (
        <History
          count={(old) => differences(configFile(old, chats), configFile(settings, chats)).length}
          onPick={(old) => show(configText(old, chats))}
          onClose={() => setSheet(undefined)}
        />
      )}
      {loss && (
        <SaveAndDelete
          messages={loss.messages}
          onClose={() => setLoss(undefined)}
          onAgree={() => void apply(loss.config).then(forgetSaved)}
        />
      )}
    </Section>
  );
}

function Compare(props: { different: ReturnType<typeof differences>; onClose: () => void }) {
  return (
    <Sheet title="Compare with default" onClose={props.onClose} width={640}>
      {props.different.length === 0 ? (
        <T muted>No value differs from the default.</T>
      ) : (
        <Card>
          {props.different.map((d) => (
            <ListRow
              key={d.path}
              title={d.path}
              subtitle={
                d.other === undefined
                  ? `${d.now}. Without this line, a wider value applies.`
                  : `${d.now ?? "No value"}. The default is ${d.other}.`
              }
              whole
            />
          ))}
        </Card>
      )}
    </Sheet>
  );
}

/** The options from before each change. */
function History(props: {
  /** The number of the values that are different now. */
  count: (old: Settings) => number;
  onPick: (old: Settings) => void;
  onClose: () => void;
}) {
  const { data, error } = useLive("settings-versions", [], (hub) => hub.listSettingsVersions({}));
  const title = (v: SettingsVersion) => `Until ${dayTime(v.until)}`;
  return (
    <Sheet title="History" onClose={props.onClose} width={560}>
      <T size={14} muted>
        Select an older file to see it in the editor. Nothing changes before you save it. The values of a
        person stay as they are now.
      </T>
      <ErrorText text={error} />
      {data?.versions.length === 0 && <T muted>You did not change a setting yet.</T>}
      {data && data.versions.length > 0 && (
        <Card>
          {data.versions.map(
            (v) =>
              v.settings && (
                <ListRow
                  key={v.id}
                  title={title(v)}
                  subtitle={`${valuesDiffer(props.count(v.settings))} from now`}
                  opens
                  onPress={() => v.settings && props.onPick(v.settings)}
                />
              ),
          )}
        </Card>
      )}
    </Sheet>
  );
}

/** Sets each option to its default, after a question. */
export function ResetAll(props: { onClose: () => void }) {
  const { run, error, busy } = useAction();
  const reset = () =>
    run(() =>
      // The file does not have the time zone.
      replaceSettings((now) => ({ ...read("", now, []).settings, ownTimeZone: false })),
    ).then((ok) => ok && props.onClose());
  return (
    <Sheet title="Reset all settings?" onClose={props.onClose}>
      <T>
        Each setting gets its default, on all your devices. This also removes the values of each network, your
        shortcuts, your filters, and your own CSS. The values of a person stay.
      </T>
      <T size={14} muted>
        You can go back to older settings with the history of the config file.
      </T>
      <ErrorText text={error} />
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button kind="danger" label="Reset all settings" disabled={busy} onPress={() => void reset()} />
      </SheetButtons>
    </Sheet>
  );
}

/** True when an option differs from its default. */
export const isAnyChanged = (s: Settings) =>
  s.ownTimeZone || differences(configFile(s), configFile(startSettings)).length > 0;
