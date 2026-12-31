import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { View } from "react-native";
import { atOnce, lockApp } from "./AppLock";
import { api, setUnlockToken, useAction, useLive, users } from "./api";
import { sizeText } from "./files";
import {
  ChangeKind,
  type Chat,
  type GetSettingsResponse,
  HiddenForward,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import type { ListDevicesResponse } from "./gen/tutti/v1/users_pb";
import { lockNow, minutesText, UnlockSheet } from "./Hidden";
import { Key, Lock, Plus } from "./icons";
import { exportData, KeepSelect } from "./Keep";
import { forgetKept } from "./kept";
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
  SheetButtons,
  SwitchRow,
  T,
} from "./kit";
import { languageNames } from "./languages";
import { readsByItself } from "./levels";
import { names } from "./names";
import type { Kept } from "./onDevice";
import { addPasskey, canUsePasskeys, deviceCheck, needsLocalhost, useWays } from "./passkeys";
import { Proof, withProof } from "./password";
import { forgetPictures } from "./pictures";
import { changeSettings } from "./prefs";
import type { Common } from "./Rules";
import { BlockedPeople } from "./Safety";
import type { SetOptions } from "./Settings";
import { forgetSaved, keepsData, setKeepsData } from "./saved";
import { rollNote } from "./saving";
import { shell } from "./shell";
import { removeSpeech, speechPacks } from "./speech";
import { useTheme } from "./theme";
import { onDay } from "./time";
import { removeTranslation, translationPacks } from "./translateHere";

/** The times before a lock. The two locks have their own numbers for the first and the last one. */
const timesOf = (atOnce: number, never: number) => [
  { label: "At once", value: atOnce },
  ...[1, 5, 15, 60].map((n) => ({ label: `After ${minutesText(n)}`, value: n, old: n === 15 })),
  { label: "Never", value: never },
];
const lockTimes = timesOf(atOnce, 0);
const hiddenTimes = timesOf(0, -1);
const idleText = (atOnce: boolean) => (atOnce ? "When you leave Tutti" : undefined);

/** The phone app needs no reminder that this option is for the phone. */
function screenshotNote() {
  const app = shell();
  if (!app) return "On the phone";
  return app.cover ? undefined : "Install the new phone app first";
}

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
  const ways = useWays(!s.lockPassphraseOnly);
  const all = [ways.device && deviceCheck(), ways.key && "passkey", "passphrase"].filter(Boolean).join(", ");
  // For example "Touch ID, passkey or passphrase".
  const openWith = `${all.charAt(0).toUpperCase()}${all.slice(1)}`.replace(/, (\w+)$/, " or $1");
  /** The time before the lock that waits for the passphrase. */
  const [wanted, setWanted] = useState<number>();
  return (
    <>
      <Column width={400}>
        <ErrorText text={props.error} />
        <Section title="Lock">
          <Card>
            <OptionRow
              title="Lock Tutti"
              subtitle={hasPassphrase ? idleText(s.lockMinutes === atOnce) : "Set a passphrase below first"}
            >
              {hasPassphrase ? (
                <Select
                  label="Lock Tutti"
                  value={s.lockMinutes}
                  onChange={(lockMinutes) => (locked ? setWanted(lockMinutes) : set({ lockMinutes }))}
                  options={lockTimes}
                />
              ) : (
                <T size={14} muted style={{ textAlign: "right" }}>
                  {lockTimes.find((x) => x.value === s.lockMinutes)?.label}
                </T>
              )}
            </OptionRow>
            {wanted !== undefined && (
              <UnlockSheet
                minutes={s.autoLockMinutes}
                title="Change the lock"
                note="This also shows your hidden chats."
                onDone={() => set({ lockMinutes: wanted })}
                onClose={() => setWanted(undefined)}
              />
            )}
            <LockOnLeaveRow current={current} settings={s} set={set} />
            {hasPassphrase && (
              <OptionRow title="Open with" subtitle={openWith}>
                {!locked && (
                  <Select
                    label="Open with"
                    value={s.lockPassphraseOnly}
                    onChange={(lockPassphraseOnly) => set({ lockPassphraseOnly })}
                    options={[
                      { label: "Same as device", value: false },
                      { label: "Passphrase only", value: true },
                    ]}
                  />
                )}
              </OptionRow>
            )}
            <SwitchRow
              title="Blur Tutti in the app switcher"
              on={!s.showInSwitcher}
              onChange={(on) => set({ showInSwitcher: !on })}
            />
            <SwitchRow
              title="Block screenshots"
              subtitle={screenshotNote()}
              on={s.blockScreenshots}
              onChange={(blockScreenshots) => set({ blockScreenshots })}
            />
            {hasPassphrase && (
              <OptionRow title="Lock now">
                <Button label="Lock" hint="Lock Tutti now" onPress={lockApp} />
              </OptionRow>
            )}
          </Card>
        </Section>
        <HiddenChats current={current} settings={s} set={set} chats={chats} />
        {hasPassphrase && unlocked && <Passkeys />}
        {!locked && <Passphrase has={hasPassphrase} setAt={current.passphraseSetAt} />}
      </Column>
      <Column width={400}>
        <Storage settings={s} set={set} />
        <Section
          title="What the assistant can read by itself"
          note="When you press its button in a chat, it reads that chat."
        >
          <Card>
            <OptionRow title="Chats">
              <Button label={readable(s, chats)} hint="Chats of the assistant" onPress={props.onAssistant} />
            </OptionRow>
            <OptionRow title="Files">
              <T size={14} muted>
                Never, it gets the names only
              </T>
            </OptionRow>
          </Card>
        </Section>
        <BlockedPeople />
        <Section title="In a relay team">
          <T>
            Tutti passes messages between networks. Each person sees names only, never the number or address
            of another person. This is always so.
          </T>
        </Section>
        <YourData locked={locked} />
      </Column>
    </>
  );
}

/** The lock one minute after the user leaves. Without a passphrase, it asks for one first. */
export function LockOnLeaveRow(props: Common & { current: GetSettingsResponse }) {
  const { settings: s, set } = props;
  const { hasPassphrase, unlocked } = props.current;
  const locked = hasPassphrase && !unlocked;
  const [asks, setAsks] = useState(false);
  const { device, key } = useWays(!s.lockPassphraseOnly);
  const opensWith = device ? deviceCheck() : key ? "your passkey" : "your passphrase";
  const subtitle = !hasPassphrase
    ? "It asks for a passphrase first"
    : locked
      ? "Unlock the hidden chats to change it"
      : `Opens with ${opensWith}`;
  const change = (on: boolean) =>
    set((now) => ({ lockOnLeave: on, lockMinutes: now.lockMinutes === atOnce ? 0 : now.lockMinutes }));
  return (
    <>
      <SwitchRow
        title="Lock Tutti when I leave"
        subtitle={subtitle}
        on={hasPassphrase && (s.lockOnLeave || s.lockMinutes === atOnce)}
        disabled={locked}
        onChange={(on) => (hasPassphrase ? change(on) : setAsks(true))}
      />
      {asks && (
        <Sheet title="Lock Tutti when I leave" onClose={() => setAsks(false)}>
          <Passphrase
            has={false}
            // After the passphrase, only a person who knows it can change the lock.
            before={() => changeSettings(() => ({ lockOnLeave: true }))}
            onDone={() => setAsks(false)}
          />
        </Sheet>
      )}
    </>
  );
}

/** For example "All but 3". */
function readable(s: Settings, chats: Chat[]): string {
  const reads = (c: Chat) =>
    (!c.flags?.hidden || s.assistantReadsHidden) && readsByItself(s, c.lastNetwork, c.options);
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
  const t = useTheme();
  const [unlocks, setUnlocks] = useState(false);
  const hidden = props.chats.filter((c) => c.flags?.hidden).map((c) => c.title);
  const note = !hasPassphrase
    ? "A hidden chat disappears until you enter the passphrase. If you forget the passphrase, the app cannot show the chat again."
    : unlocked && hidden.length === 0
      ? "No chat is hidden. To hide one, open its menu."
      : undefined;
  return (
    <Section title="Hidden chats" note={note}>
      {hasPassphrase && !unlocked && (
        <Card padded style={{ paddingVertical: 18 }}>
          <View style={{ flexDirection: "row", gap: 12 }}>
            <Lock color={t.ink} />
            <View style={{ flex: 1, minWidth: 0 }}>
              <T weight="medium">These options are locked</T>
              <T size={14} muted>
                They tell which chats you hide.
              </T>
            </View>
          </View>
          <Row>
            <Button
              kind="solid"
              label="Unlock"
              hint="Unlock the options of the hidden chats"
              onPress={() => setUnlocks(true)}
            />
          </Row>
          {unlocks && <UnlockSheet minutes={s.autoLockMinutes} onClose={() => setUnlocks(false)} />}
        </Card>
      )}
      {hasPassphrase && unlocked && (
        <Card>
          <OptionRow title="Hidden now" subtitle={names(hidden) || "None"}>
            <Button label="Lock again" hint="Lock the hidden chats again" onPress={lockNow} />
          </OptionRow>
          <OptionRow title="Lock again by itself" subtitle={idleText(s.autoLockMinutes === 0)}>
            <Select
              label="Lock again by itself"
              value={s.autoLockMinutes}
              onChange={(autoLockMinutes) => set({ autoLockMinutes })}
              options={hiddenTimes}
            />
          </OptionRow>
          <OptionRow title="When unlocked, show them">
            <Select
              label="When unlocked, show them"
              value={s.hiddenApart}
              onChange={(hiddenApart) => set({ hiddenApart })}
              options={[
                { label: "In the main list", value: false },
                { label: "In their own section", value: true },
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
                { label: "Allow", value: HiddenForward.ALWAYS },
                { label: "Never", value: HiddenForward.NEVER },
              ]}
            />
          </OptionRow>
          <OptionRow title="Notifications" subtitle={s.hiddenSilent ? undefined : "“New message”"}>
            <Select
              label="Notifications of hidden chats"
              value={s.hiddenSilent ? "none" : s.hiddenNameOnly ? "name" : "nothing"}
              onChange={(v) => set({ hiddenSilent: v === "none", hiddenNameOnly: v === "name" })}
              options={[
                { label: "No name and no text", value: "nothing" },
                { label: "Name only", value: "name" },
                { label: "None", value: "none" },
              ]}
            />
          </OptionRow>
          <OptionRow title="Find them in search">
            <Select
              label="Find them in search"
              value={s.hiddenNotInSearch}
              onChange={(hiddenNotInSearch) => set({ hiddenNotInSearch })}
              options={[
                { label: "Only while unlocked", value: false },
                { label: "Never", value: true },
              ]}
            />
          </OptionRow>
          <SwitchRow
            title="Their photos go to the camera roll"
            subtitle={`${rollNote()} Only while unlocked. Other apps see them there.`.trim()}
            on={s.hiddenCameraRoll}
            onChange={(hiddenCameraRoll) => set({ hiddenCameraRoll })}
          />
          <SwitchRow
            title="The assistant can read them by itself"
            subtitle="Only while unlocked. Its answers stay visible after the lock."
            on={s.assistantReadsHidden}
            onChange={(assistantReadsHidden) => set({ assistantReadsHidden })}
          />
        </Card>
      )}
    </Section>
  );
}

function Passphrase(props: {
  has: boolean;
  setAt?: Timestamp;
  /** Runs before the hub saves the passphrase. */
  before?: () => Promise<unknown>;
  onDone?: () => void;
}) {
  const { has } = props;
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [changes, setChanges] = useState(false);
  const { run, error, busy } = useAction();
  const different = again !== "" && again !== next;
  const close = () => {
    setCurrent("");
    setNext("");
    setAgain("");
    setChanges(false);
  };
  return (
    <Section
      title="Passphrase"
      note={
        has
          ? "For when no passkey is near. It is not your account password."
          : "It locks Tutti and your hidden chats. It is not your account password."
      }
    >
      <Card>
        {has && !changes ? (
          <OptionRow title="Your passphrase" subtitle={props.setAt ? `Set ${onDay(props.setAt)}` : "Set"}>
            <Button label="Change" hint="Change the passphrase" onPress={() => setChanges(true)} />
          </OptionRow>
        ) : (
          <View style={{ padding: 16, gap: 14 }}>
            {has && (
              <Field label="Passphrase now" secureTextEntry value={current} onChangeText={setCurrent} />
            )}
            <Field
              label="New passphrase"
              placeholder="Four words are easy to keep in mind"
              secureTextEntry
              value={next}
              onChangeText={setNext}
            />
            <Field label="New passphrase again" secureTextEntry value={again} onChangeText={setAgain} />
            <ErrorText marked text={different ? "The two are not the same." : error} />
            <T size={14} muted>
              6 characters or more. Tutti cannot show it to you later.
            </T>
            <Row>
              <Button
                kind="solid"
                label="Save"
                hint="Save the passphrase"
                disabled={busy || next.length < 6 || next !== again}
                onPress={() =>
                  void run(async () => {
                    await props.before?.();
                    await api.setPassphrase({ current, new: next });
                  }).then((ok) => {
                    if (!ok) return;
                    close();
                    setUnlockToken("");
                    props.onDone?.();
                  })
                }
              />
              {has && <Button kind="quiet" label="Cancel" onPress={close} />}
            </Row>
          </View>
        )}
      </Card>
    </Section>
  );
}

/** For example "3 November", or "today". */
const dayOnly = (at?: Timestamp) => onDay(at).replace(/^on /, "");

/** A face, a finger, or a PIN in place of the passphrase. */
function Passkeys() {
  const { data } = useLive("passkeys", [ChangeKind.DIRECTORY], (hub) => hub.listPasskeys({}));
  const [name, setName] = useState("");
  const [adds, setAdds] = useState(false);
  const { run, error, busy } = useAction();
  const passkeys = data?.passkeys ?? [];
  const can = canUsePasskeys() && !needsLocalhost();
  const close = () => {
    setName("");
    setAdds(false);
  };
  const add = () => void run(() => addPasskey(name.trim())).then((ok) => ok && close());
  return (
    <Section
      title="Passkeys"
      note="They open Tutti and the hidden chats. Your device keeps your face and your finger."
    >
      <Card>
        {passkeys.map((p) => (
          <ListRow
            key={p.id}
            icon={Key}
            title={p.name}
            subtitle={`Added ${dayOnly(p.createdAt)}. ${p.usedAt ? `Used ${dayOnly(p.usedAt)}` : "Not used yet"}`}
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
        {can && !adds && <ListRow icon={Plus} title="Add a passkey" onPress={() => setAdds(true)} />}
        {(!can || adds || error !== "") && (
          <View style={{ padding: 16, gap: 12 }}>
            {adds && (
              <>
                <Field
                  autoFocus
                  label="Name of this device"
                  placeholder={shell() ? "For example: my phone" : "For example: my Mac"}
                  value={name}
                  onChangeText={setName}
                />
                <Row>
                  <Button kind="solid" label="Add" disabled={busy || !name.trim()} onPress={add} />
                  <Button label="Cancel" onPress={close} />
                </Row>
              </>
            )}
            {!can && (
              <T size={14} muted>
                {needsLocalhost()
                  ? `A browser refuses a passkey at this address. Open Tutti at http://localhost:${location.port} to add one.`
                  : shell()
                    ? "This version of the Android app cannot do this. Install the new one: open this address in the browser of the phone, with /tutti.apk at the end."
                    : "This browser has no passkeys."}
              </T>
            )}
            <ErrorText text={error} />
          </View>
        )}
      </Card>
    </Section>
  );
}

/** The messages and the files on the computer of the hub. */
function Storage(props: { settings: Settings; set: SetOptions }) {
  const { keepDays } = props.settings;
  const { data } = useLive("storage", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) => hub.getStorage({}));
  const [freed, setFreed] = useState("");
  const [copies, setCopies] = useState(keepsData);
  const speech = speechPacks.useKept() ?? [];
  const translation = translationPacks.useKept() ?? [];
  const { run, error, busy } = useAction();
  const files = data ? `${data.files} ${data.files === 1n ? "file" : "files"}` : "";
  const cleanUp = async () => {
    const { bytes } = await api.cleanUpFiles({});
    setFreed(`${sizeText(bytes)} are free again.`);
  };
  return (
    <Section title="Where messages live">
      <Card>
        <OptionRow title="Stored on">
          <T size={14} muted style={{ textAlign: "right" }}>
            your Tutti server
          </T>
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
        <OptionRow below title="Keep messages" subtitle={keepDays > 0 ? "Pinned messages stay" : undefined}>
          <KeepSelect
            open
            label="Keep messages"
            value={keepDays}
            onChange={(days = 0) => props.set({ keepDays: days })}
          />
        </OptionRow>
        <SwitchRow
          title="Keep messages that delete themselves"
          subtitle="Off: Tutti deletes its copy when the time is over"
          on={props.settings.keepTimed}
          onChange={(keepTimed) => props.set({ keepTimed })}
        />
        <SwitchRow
          title="Keep messages that the author deletes"
          subtitle="Off: the message goes, and a line says who deleted it"
          on={props.settings.keepDeleted}
          onChange={(keepDeleted) => props.set({ keepDeleted })}
        />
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
        {speech.length > 0 && (
          <KeptFiles
            title="Voice messages on this device"
            files={speech}
            hint="Remove the languages for voice messages from this device"
            onRemove={() => void run(removeSpeech)}
          />
        )}
        {translation.length > 0 && (
          <KeptFiles
            title="Translation on this device"
            files={translation}
            hint="Remove the languages for translations from this device"
            onRemove={() => void run(removeTranslation)}
          />
        )}
      </Card>
      <T size={14} muted>
        {freed ||
          "A clean-up removes the files that your networks still have. Tutti gets a file again when you open it."}
      </T>
      <ErrorText text={error} />
    </Section>
  );
}

/** The space of a program and its languages on this device. */
function KeptFiles(props: { title: string; files: Kept[]; hint: string; onRemove: () => void }) {
  const { files } = props;
  const size = sizeText(files.reduce((sum, f) => sum + f.data.size, 0));
  return (
    <OptionRow title={props.title} subtitle={`${size}. ${languageNames(files.flatMap((f) => f.languages))}`}>
      <Button kind="quiet" label="Remove" hint={props.hint} onPress={props.onRemove} />
    </OptionRow>
  );
}

function YourData(props: { locked: boolean }) {
  const { run, error, busy } = useAction();
  const [deletes, setDeletes] = useState(false);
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
            onPress={() => void run(exportData)}
          />
        </OptionRow>
        <OptionRow title="Delete everything in Tutti" subtitle="The networks keep their copy">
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
  const [account, setAccount] = useState<ListDevicesResponse>();
  const { run, error, busy } = useAction();
  useEffect(() => void run(async () => setAccount(await users.listDevices({}))), [run]);
  const erase = async () => {
    await withProof(account, setPassword, () => users.deleteMyData({ password }));
    await forgetSaved();
    forgetKept();
    await forgetPictures().catch(() => undefined);
    location.reload(); // The new page has nothing of the old data.
  };
  return (
    <Sheet title="Delete everything in Tutti?" onClose={props.onClose}>
      <T>
        This deletes your messages, files, rules and settings from your Tutti server, on all your devices. It
        also disconnects your networks. Your account stays.
      </T>
      <T>The networks keep their copy. Other people on this server keep their messages.</T>
      <Proof label="Account password" account={account} value={password} onChange={setPassword} />
      <ErrorText marked text={error} />
      <T size={14} muted>
        You cannot undo this.
      </T>
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="danger"
          label="Delete everything"
          disabled={busy || !password}
          onPress={() => void run(erase)}
        />
      </SheetButtons>
    </Sheet>
  );
}
