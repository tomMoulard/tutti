import { useState } from "react";
import { View } from "react-native";
import { api, download, setUnlockToken, useAction, useLive, users } from "./api";
import { sizeText } from "./files";
import {
  AssistantLevel,
  ChangeKind,
  type Chat,
  type GetSettingsResponse,
  HiddenForward,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { lockNow, UnlockForm } from "./Hidden";
import { forgetKept } from "./kept";
import { addPasskey, canUsePasskeys, needsLocalhost } from "./passkeys";
import { forgetPictures } from "./pictures";
import type { SetOptions } from "./Settings";
import { forgetSaved, keepsData, setKeepsData } from "./saved";
import { saveFile, shell } from "./shell";
import { when } from "./time";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  ListRow,
  OptionRow,
  Row,
  Section,
  Select,
  Sheet,
  SwitchRow,
  T,
} from "./ui";

const times = [1, 5, 15, 60];
const afterMinutes = (n: number) =>
  n === 60 ? "After 1 hour" : n === 1 ? "After 1 minute" : `After ${n} minutes`;
const minuteOptions = times.map((value) => ({ label: afterMinutes(value), value }));
const keepOptions = [
  { label: "Always", value: 0 },
  { label: "1 month", value: 30 },
  { label: "6 months", value: 180 },
  { label: "1 year", value: 365 },
  { label: "3 years", value: 1095 },
];

const names = (all: string[]) =>
  all.length < 2 ? all.join("") : `${all.slice(0, -1).join(", ")} and ${all.at(-1)}`;

/** The page "Privacy and data". */
export function PrivacyPage(props: {
  current: GetSettingsResponse;
  settings: Settings;
  set: SetOptions;
  chats: Chat[];
  error: string;
  onAssistant: () => void;
}) {
  const { current, settings: s, set, chats } = props;
  const { hasPassphrase, unlocked } = current;
  // The person at the screen must know the passphrase to change the lock.
  const locked = hasPassphrase && !unlocked;
  return (
    <>
      <Column width={400}>
        <ErrorText text={props.error} />
        <Section title="Lock">
          <Card>
            <OptionRow
              title="Lock Tutti"
              subtitle={
                !hasPassphrase
                  ? "Set a passphrase below first"
                  : locked
                    ? "Unlock the hidden chats to change it"
                    : "Without a touch or a key"
              }
            >
              {!hasPassphrase || locked ? (
                <T muted>{s.lockMinutes ? afterMinutes(s.lockMinutes) : "Never"}</T>
              ) : (
                <Select
                  label="Lock Tutti"
                  value={s.lockMinutes}
                  onChange={(lockMinutes) => set({ lockMinutes })}
                  options={[{ label: "Never", value: 0 }, ...minuteOptions]}
                />
              )}
            </OptionRow>
            {s.lockMinutes > 0 && !locked && (
              <OptionRow title="Open with" subtitle="Face, fingerprint or PIN">
                <Select
                  label="Open with"
                  value={s.lockPassphraseOnly}
                  onChange={(lockPassphraseOnly) => set({ lockPassphraseOnly })}
                  options={[
                    { label: "Same as device", value: false },
                    { label: "Passphrase only", value: true },
                  ]}
                />
              </OptionRow>
            )}
            <SwitchRow
              title="Blur Tutti in the app switcher"
              on={!s.showInSwitcher}
              onChange={(on) => set({ showInSwitcher: !on })}
            />
            <SwitchRow
              title="Block screenshots"
              subtitle={shell() && !shell()?.cover ? "Install the new phone app first" : "In the Android app"}
              on={s.blockScreenshots}
              onChange={(blockScreenshots) => set({ blockScreenshots })}
            />
          </Card>
        </Section>
        <HiddenChats current={current} settings={s} set={set} chats={chats} />
        {hasPassphrase && <Passkeys unlocked={unlocked} />}
      </Column>
      <Column width={400}>
        <Storage settings={s} set={set} />
        <Section title="What the assistant can read">
          <Card>
            <OptionRow title="Chats" subtitle="Each network and each person can differ">
              <Button label={readable(s, chats)} hint="Chats of the assistant" onPress={props.onAssistant} />
            </OptionRow>
            <OptionRow title="Files" subtitle="It gets the names only">
              <T muted>Never</T>
            </OptionRow>
          </Card>
        </Section>
        <YourData locked={locked} />
      </Column>
    </>
  );
}

/** For example "All but 3". */
function readable(s: Settings, chats: Chat[]): string {
  const off = (level?: AssistantLevel) => !level || level === AssistantLevel.OFF;
  const reads = (c: Chat) => {
    if (c.flags?.hidden && !s.assistantReadsHidden) return false;
    if (c.options?.assistant) return !off(c.options.assistant);
    const level = s.networkRules[c.lastNetwork]?.assistant;
    return !off(level || s.assistant?.level);
  };
  const known = chats.filter((c) => c.lastAt);
  const no = known.filter((c) => !reads(c)).length;
  return no === known.length ? "None" : no === 0 ? "All" : `All but ${no}`;
}

function HiddenChats(props: {
  current: GetSettingsResponse;
  settings: Settings;
  set: SetOptions;
  chats: Chat[];
}) {
  const { settings: s, set } = props;
  const { hasPassphrase, unlocked } = props.current;
  const hidden = props.chats.filter((c) => c.flags?.hidden).map((c) => c.title);
  const note = !hasPassphrase
    ? "A hidden chat disappears until you enter the passphrase. If you forget the passphrase, the app cannot show the chat again."
    : !unlocked
      ? "These options are locked too."
      : hidden.length > 0
        ? `${names(hidden)} ${hidden.length === 1 ? "is" : "are"} hidden. This page is locked too.`
        : "No chat is hidden. To hide one, open its menu.";
  return (
    <Section title="Hidden chats" note={note}>
      {hasPassphrase && !unlocked && (
        <Card padded>
          <UnlockForm />
        </Card>
      )}
      {hasPassphrase && unlocked && (
        <Card>
          <OptionRow title="Lock again" subtitle="Without a touch or a key">
            <Button kind="quiet" label="Lock now" onPress={lockNow} />
            <Select
              label="Lock again"
              value={s.autoLockMinutes}
              onChange={(autoLockMinutes) => set({ autoLockMinutes })}
              options={minuteOptions}
            />
          </OptionRow>
          <OptionRow title="When unlocked, show them">
            <Select
              label="When unlocked, show them"
              value={s.hiddenApart}
              onChange={(hiddenApart) => set({ hiddenApart })}
              options={[
                { label: "In the main list", value: false },
                { label: "In their own group", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="Forward from hidden chats">
            <Select
              label="Forward from hidden chats"
              value={s.hiddenForward}
              onChange={(hiddenForward) => set({ hiddenForward })}
              options={[
                { label: "Ask first", value: HiddenForward.UNSPECIFIED },
                { label: "Always", value: HiddenForward.ALWAYS },
                { label: "Never", value: HiddenForward.NEVER },
              ]}
            />
          </OptionRow>
          <OptionRow title="Notifications" subtitle="No name and no text">
            <Select
              label="Notifications of hidden chats"
              value={s.hiddenSilent}
              onChange={(hiddenSilent) => set({ hiddenSilent })}
              options={[
                { label: "“New message”", value: false },
                { label: "None", value: true },
              ]}
            />
          </OptionRow>
          <SwitchRow
            title="Find them in search"
            subtitle="Only while unlocked"
            on={!s.hiddenNotInSearch}
            onChange={(on) => set({ hiddenNotInSearch: !on })}
          />
          <SwitchRow
            title="The assistant can read them"
            subtitle="Only while unlocked. Its answers stay visible after the lock."
            on={s.assistantReadsHidden}
            onChange={(assistantReadsHidden) => set({ assistantReadsHidden })}
          />
        </Card>
      )}
      <Passphrase has={hasPassphrase} />
    </Section>
  );
}

function Passphrase(props: { has: boolean }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const { run, error, busy } = useAction();
  return (
    <Card padded>
      {props.has && (
        <Field label="Current passphrase" secureTextEntry value={current} onChangeText={setCurrent} />
      )}
      <Field
        label="New passphrase"
        placeholder="6 characters or more"
        secureTextEntry
        value={next}
        onChangeText={setNext}
      />
      <Button
        label={props.has ? "Change passphrase" : "Set passphrase"}
        disabled={busy || next.length < 6}
        onPress={() =>
          void run(() => api.setPassphrase({ current, new: next })).then((ok) => {
            if (!ok) return;
            setCurrent("");
            setNext("");
            setUnlockToken("");
          })
        }
      />
      <ErrorText text={error} />
    </Card>
  );
}

/** A face, a finger, or a PIN in place of the passphrase. */
function Passkeys(props: { unlocked: boolean }) {
  const { data } = useLive("passkeys", [ChangeKind.DIRECTORY], (hub) => hub.listPasskeys({}));
  const [name, setName] = useState("");
  const { run, error, busy } = useAction();
  const passkeys = data?.passkeys ?? [];
  const can = canUsePasskeys() && !needsLocalhost();
  return (
    <Section
      title="Face, fingerprint, or PIN"
      note="This replaces the passphrase. Your device keeps your face and your finger."
    >
      <Card>
        {passkeys.map((p) => (
          <ListRow
            key={p.id}
            title={p.name}
            subtitle={`Added ${when(p.createdAt)}`}
            right={
              <Button
                kind="quiet"
                danger
                label="Remove"
                hint={`Remove ${p.name}`}
                disabled={busy}
                onPress={() => void run(() => api.deletePasskey({ passkeyId: p.id }))}
              />
            }
          />
        ))}
        <View style={{ padding: 16, gap: 12 }}>
          {can && props.unlocked ? (
            <>
              <Field
                label="Name of this device"
                placeholder={shell() ? "For example: my phone" : "For example: my Mac"}
                value={name}
                onChangeText={setName}
              />
              <Button
                label={shell() ? "Add this phone" : "Add a passkey"}
                disabled={busy || !name.trim()}
                onPress={() => void run(() => addPasskey(name.trim())).then((ok) => ok && setName(""))}
              />
            </>
          ) : (
            <T size={14} muted>
              {can
                ? "Unlock the hidden chats first. Then you can add a passkey."
                : needsLocalhost()
                  ? `A browser refuses a passkey at this address. Open Tutti at http://localhost:${location.port} to add one.`
                  : shell()
                    ? "This version of the Android app cannot do this. Install the new one: open this address in the browser of the phone, with /tutti.apk at the end."
                    : "This browser has no passkeys."}
            </T>
          )}
          <ErrorText text={error} />
        </View>
      </Card>
    </Section>
  );
}

/** A person can read more than one language. One of them stays selected. */

/** The messages and the files on the computer of the hub. */
function Storage(props: { settings: Settings; set: SetOptions }) {
  const { keepDays } = props.settings;
  const { data } = useLive("storage", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) => hub.getStorage({}));
  const [wanted, setWanted] = useState<number>();
  const [freed, setFreed] = useState("");
  const [copies, setCopies] = useState(keepsData);
  const { run, error, busy } = useAction();
  const files = data ? `${data.files} ${data.files === 1n ? "file" : "files"}` : "";
  const cleanUp = async () => {
    const { bytes } = await api.cleanUpFiles({});
    setFreed(`${sizeText(bytes)} are free again.`);
  };
  return (
    <Section title="Where messages live">
      <Card>
        <OptionRow title="Stored on" subtitle="Your devices read them from there">
          <T muted>The computer of Tutti</T>
        </OptionRow>
        <SwitchRow
          title="Keep a copy on this device"
          subtitle="Chats open faster, and you can read and write without a connection"
          on={copies}
          onChange={(on) => {
            setCopies(on);
            void setKeepsData(on);
          }}
        />
        <OptionRow title="Keep messages" subtitle={keepDays > 0 ? "Pinned messages stay" : undefined}>
          <Select
            label="Keep messages"
            value={keepDays}
            onChange={(days) => (days === 0 ? props.set({ keepDays: 0 }) : setWanted(days))}
            options={
              keepOptions.some((o) => o.value === keepDays)
                ? keepOptions
                : [...keepOptions, { label: `${keepDays} days`, value: keepDays }]
            }
          />
        </OptionRow>
        <OptionRow
          title="Space used"
          subtitle={data && `${sizeText(data.fileBytes)} in ${files}, ${data.messages} messages`}
        >
          <Button
            label="Clean up"
            disabled={busy || !data || data.freeBytes === 0n}
            onPress={() => void run(cleanUp)}
          />
        </OptionRow>
      </Card>
      <T size={14} muted>
        {freed ||
          "A clean-up removes the files that your networks still have. Tutti gets a file again when you open it."}
      </T>
      <ErrorText text={error} />
      {wanted !== undefined && (
        <Sheet title="Delete the old messages?" onClose={() => setWanted(undefined)}>
          <T>
            Tutti deletes each message that is older than {keepOptions.find((o) => o.value === wanted)?.label}
            , now and later. Pinned messages stay. Your networks keep their copy, but Tutti does not get it
            again.
          </T>
          <Row end>
            <Button kind="quiet" label="Cancel" onPress={() => setWanted(undefined)} />
            <Button
              kind="danger"
              label="Delete the old messages"
              onPress={() => {
                props.set({ keepDays: wanted });
                void forgetSaved(); // The copy has the old messages too.
                setWanted(undefined);
              }}
            />
          </Row>
        </Sheet>
      )}
    </Section>
  );
}

function YourData(props: { locked: boolean }) {
  const { run, error, busy } = useAction();
  const [deletes, setDeletes] = useState(false);
  const save = async () => {
    const url = URL.createObjectURL(await (await download("/export")).blob());
    await saveFile(url, `tutti-${new Date().toISOString().slice(0, 10)}.zip`);
    setTimeout(() => URL.revokeObjectURL(url), 60_000);
  };
  return (
    <Section title="Your data">
      <Card>
        <OptionRow
          title="Export everything"
          subtitle={
            props.locked
              ? "JSON and files, without the hidden chats. Unlock them first to include them."
              : "JSON and files, without protection"
          }
        >
          <Button
            label={busy ? "Please wait" : "Export"}
            hint="Export everything"
            disabled={busy}
            onPress={() => void run(save)}
          />
        </OptionRow>
        <OptionRow title="Delete everything in Tutti" subtitle="Your networks keep their copy">
          <Button
            kind="quiet"
            danger
            label="Delete"
            hint="Delete everything in Tutti"
            onPress={() => setDeletes(true)}
          />
        </OptionRow>
      </Card>
      <ErrorText text={error} />
      {deletes && <DeleteSheet onClose={() => setDeletes(false)} />}
    </Section>
  );
}

function DeleteSheet(props: { onClose: () => void }) {
  const [password, setPassword] = useState("");
  const { run, error, busy } = useAction();
  const erase = async () => {
    await users.deleteMyData({ password });
    await forgetSaved();
    forgetKept();
    await forgetPictures().catch(() => undefined);
    location.reload(); // The new page has nothing of the old data.
  };
  return (
    <Sheet title="Delete everything in Tutti?" onClose={props.onClose}>
      <T>
        This deletes your messages, files, workflows, and options, and it disconnects your networks. It also
        logs out your other devices. Your account stays. You cannot undo this.
      </T>
      <Field
        label="Password of your account"
        secureTextEntry
        autoFocus
        autoComplete="current-password"
        value={password}
        onChangeText={setPassword}
      />
      <ErrorText text={error} />
      <Row end>
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
        <Button
          kind="danger"
          label="Delete everything"
          disabled={busy || !password}
          onPress={() => void run(erase)}
        />
      </Row>
    </Sheet>
  );
}
