import { type ComponentRef, type ReactNode, useEffect, useState } from "react";
import { useWindowDimensions, View, type ViewStyle } from "react-native";
import { AddAccount, type SmsSource, SmsSourceChoice } from "./Accounts";
import { api, useAction, useLive } from "./api";
import { Contacts } from "./Contacts";
import { idBelow, useGrab } from "./drag";
import {
  type Account,
  AccountState,
  ChangeKind,
  type Network,
  type NetworkRules,
  SaveFiles,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { ImportPage, periodOf, periods, useImports } from "./Import";
import { Down, More, Next, Plus, Up } from "./icons";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Folded,
  Header,
  IconButton,
  ListRow,
  Net,
  Notice,
  OptionRow,
  Page,
  Picker,
  Row,
  Section,
  Select,
  Sheet,
  SheetButtons,
  Spinner,
  SwitchRow,
  T,
} from "./kit";
import { spaced } from "./phone";
import { type Common, clearNetworkPage, failNote, failOptions, hasNetworkPage, withRule } from "./Rules";
import { ProfileSheet } from "./Safety";
import { SpaceChoice, SpaceQuestion, useSpaces } from "./Spaces";
import { canRoll, fileChoices } from "./saving";
import { sizes, useTheme } from "./theme";
import { day, dayTime, time } from "./time";

/** What an account of a network is called. */
const words: Record<string, [string, string]> = {
  whatsapp: ["number", "numbers"],
  sms: ["number", "numbers"],
  signal: ["number", "numbers"],
  email: ["address", "addresses"],
  slack: ["workspace", "workspaces"],
  zulip: ["organization", "organizations"],
  irc: ["server", "servers"],
};
const wordOf = (network: string) => words[network] ?? (["account", "accounts"] as const);

export type OneNetwork = { id: string; label: string; accounts: Account[] };

/** The networks that this hub can connect, in the order of the user. */
export function useAccounts() {
  const { data, error, reload } = useLive("accounts", [ChangeKind.ACCOUNT, ChangeKind.CHAT], (hub) =>
    hub.listAccounts({}),
  );
  const all = (data?.accounts ?? []).filter((a) => a.state !== AccountState.UNAVAILABLE);
  const networks = [...new Set(all.map((a) => a.network))].map((id): OneNetwork => {
    const list = all.filter((a) => a.network === id);
    return { id, label: list[0]?.label ?? id, accounts: list.filter((a) => a.id !== "") };
  });
  return {
    all,
    networks,
    google: data?.google ?? false,
    telegramApp: data?.telegramApp ?? false,
    error,
    reload,
  };
}

export const isBroken = (a: Account) => a.state === AccountState.FAILED;
export const needsYou = (n: OneNetwork) => n.accounts.some(isBroken);
/** The Messages app is on a Mac, and the user knows this one by its name. */
const placeOf = (n: { network?: string; id?: string; label: string }) =>
  (n.network ?? n.id) === "imessage" ? "your Mac" : n.label;

type State = { text: string; danger?: boolean; busy?: boolean };

export function stateOf(n: OneNetwork): State {
  const { accounts } = n;
  if (accounts.length === 0) return { text: "Not connected" };
  if (accounts.some((a) => a.signedOut)) return { text: "Signed out", danger: true };
  if (accounts.some(isBroken)) return { text: `No answer from ${placeOf(n)}`, danger: true };
  if (accounts.some((a) => a.state === AccountState.CONNECTING)) return { text: "Connecting", busy: true };
  const last = accounts
    .flatMap((a) => a.lastSync ?? [])
    .toSorted((a, b) => Number(b.seconds - a.seconds))
    .at(0);
  const start = accounts.length > 1 ? `${accounts.length} ${wordOf(n.id)[1]}` : "Connected";
  return { text: last ? `${start}. Last sync ${dayTime(last)}` : start };
}

/** The name of an account for the user. A simulated one has no address. */
export const nameOf = (a: Account) => spaced(a.name || a.address) || "First account";

export function NetworksPage(
  props: Common & {
    known: Network[];
    title: string;
    text: string;
    error?: string;
    /** The network that is open. */
    open?: string;
    onOpen: (id?: string) => void;
    onBack?: () => void;
  },
) {
  const { settings: s, set } = props;
  const { width } = useWindowDimensions();
  const phone = width < 600;
  const both = width >= 1100;
  const accounts = useAccounts();
  const { all, networks, error } = accounts;
  const [add, setAdd] = useState<{ network?: string; account?: Account; source?: SmsSource }>();
  const { imports, bytes } = useImports();
  const [oldMessages, setOldMessages] = useState(false);
  const now = networks.find((n) => n.id === props.open) ?? (both ? networks[0] : undefined);
  const simulated = all.some((a) => a.simulated);
  const { error: spaceError } = useSpaces();
  const problem = (
    <>
      <ErrorText text={error || props.error || spaceError} />
      <SpaceQuestion />
    </>
  );
  const detail = now && (
    <OnePage
      key={now.id}
      network={now}
      known={props.known.find((n) => n.id === now.id)}
      settings={s}
      set={set}
      order={networks.map((n) => n.id)}
      onAdd={(login) => setAdd({ network: now.id, ...login })}
      onOldMessages={() => setOldMessages(true)}
    />
  );
  const sheet = add && <AddAccount accounts={accounts} {...add} onClose={() => setAdd(undefined)} />;
  if (oldMessages)
    return <ImportPage imports={imports} bytes={bytes} settings={s} onBack={() => setOldMessages(false)} />;
  if (now && !both) {
    return (
      <View style={{ flex: 1 }}>
        <Header title={now.label} subtitle={stateOf(now).text} onBack={() => props.onOpen(undefined)} />
        <Page key={now.id} max={720}>
          <Column>
            {problem}
            {detail}
          </Column>
        </Page>
        {sheet}
      </View>
    );
  }
  return (
    <View style={{ flex: 1 }}>
      <Header
        title={props.title}
        subtitle={props.text}
        onBack={props.onBack}
        reset={
          !phone &&
          (s.networkOrder.length > 0 || hasNetworkPage(s)) && (
            <Button
              space="roomy"
              kind="quiet"
              label="Reset this page"
              onPress={() => set(clearNetworkPage)}
            />
          )
        }
      />
      <Page max={both ? 960 : 720} gap={28}>
        <Column>
          <Section
            title="Your networks"
            note="Each can have more than one account. Drag to change the order in the composer."
          >
            {problem}
            <NetworkList
              networks={networks}
              settings={s}
              selected={both ? now?.id : undefined}
              onOpen={props.onOpen}
              onOrder={(networkOrder) => set({ networkOrder })}
            />
            {simulated ? (
              <T size={14} muted>
                These networks are simulated, so you cannot connect a real account here. Start Tutti with
                "make run" to use your real accounts.
              </T>
            ) : (
              <Row>
                <Button label="Add an account" icon={Plus} onPress={() => setAdd({})} />
              </Row>
            )}
          </Section>
          {!simulated && all.some((a) => a.state === AccountState.CONNECTED) && <Contacts onlyQuestion />}
        </Column>
        {both && detail && (
          <Column>
            <T bold size={20} heading>
              {now?.label}
            </T>
            {detail}
          </Column>
        )}
      </Page>
      {sheet}
    </View>
  );
}

function NetworkList(props: {
  networks: OneNetwork[];
  settings: Settings;
  selected?: string;
  onOpen: (network: string) => void;
  onOrder: (ids: string[]) => void;
}) {
  // The order during a move, and until the hub has it.
  const [moved, setMoved] = useState<{ id: string; order: string[] }>();
  const [lifted, setLifted] = useState(false);
  const saved = props.networks.map((n) => n.id);
  const key = saved.join();
  useEffect(() => setMoved(undefined), [key]);
  const order = moved?.order ?? saved;
  const networks = order.flatMap((id) => props.networks.find((n) => n.id === id) ?? []);
  return (
    <Card>
      {networks.map((n) => (
        <NetworkRow
          key={n.id}
          network={n}
          selected={props.selected === n.id}
          lifted={lifted && moved?.id === n.id}
          onOpen={() => props.onOpen(n.id)}
          onStart={() => {
            setLifted(true);
            setMoved({ id: n.id, order });
          }}
          onOver={(other) => {
            const next = order.filter((id) => id !== n.id);
            next.splice(order.indexOf(other), 0, n.id);
            setMoved({ id: n.id, order: next });
          }}
          onEnd={(done) => {
            setLifted(false);
            if (done && order.join() !== key) props.onOrder(order);
            else setMoved(undefined);
          }}
        />
      ))}
    </Card>
  );
}

const rowId = "network-";
// Without this, a finger on the icon scrolls the page.
const grip = { touchAction: "none" } as unknown as ViewStyle;

function NetworkRow(props: {
  network: OneNetwork;
  selected: boolean;
  lifted: boolean;
  onOpen: () => void;
  onStart: () => void;
  onOver: (network: string) => void;
  onEnd: (done: boolean) => void;
}) {
  const t = useTheme();
  const { id, label } = props.network;
  const state = stateOf(props.network);
  const grab = {
    onStart: props.onStart,
    onMove: (at: { x: number; y: number }) => {
      const over = idBelow(at, rowId);
      if (over && over !== id) props.onOver(over);
    },
    onEnd: (at?: { x: number; y: number }) => props.onEnd(at !== undefined),
  };
  // The mouse takes the complete row. A finger takes the icon.
  const row = useGrab<ComponentRef<typeof View>>({ ...grab, row: true });
  const icon = useGrab<ComponentRef<typeof View>>(grab);
  return (
    <View id={`${rowId}${id}`} ref={row} style={{ backgroundColor: props.lifted ? t.selected : undefined }}>
      <StateRow
        left={
          <View ref={icon} style={grip}>
            <Net network={id} />
          </View>
        }
        title={label}
        state={state}
        selected={props.selected}
        onPress={props.onOpen}
      />
    </View>
  );
}

function StateRow(props: {
  left: ReactNode;
  title: string;
  state: State;
  selected: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const { state } = props;
  return (
    <ListRow
      left={props.left}
      title={props.title}
      hint={`${props.title}. ${state.text}`}
      subtitle={state.text}
      danger={state.danger}
      selected={props.selected}
      right={state.busy ? <Spinner /> : <Next color={t.ink} />}
      onPress={props.onPress}
    />
  );
}

/** One network: its problems, its accounts, and its options. */
function OnePage(
  props: Common & {
    network: OneNetwork;
    known?: Network;
    /** The IDs of all the networks. */
    order: string[];
    onAdd: (login?: { account?: Account; source?: SmsSource }) => void;
    onOldMessages: () => void;
  },
) {
  const { settings: s, network: n, known } = props;
  const { accounts, id } = n;
  const [one, more] = wordOf(id);
  const many = accounts.length > 1;
  const rule = s.networkRules[id];
  const change = (c: Partial<NetworkRules>) => props.set((now) => withRule(now, id, c));
  const [signs, setSigns] = useState(false);
  const place = props.order.indexOf(id);
  const move = (by: number) => {
    const networkOrder = props.order.filter((x) => x !== id);
    networkOrder.splice(place + by, 0, id);
    props.set({ networkOrder });
  };
  const tries = rule?.sendTries ?? s.sendTries;
  const signature = rule?.signature.trim() ?? "";
  const simulated = accounts.some((a) => a.simulated);
  return (
    <View role="region" aria-label={n.label} style={{ gap: 28 }}>
      {accounts.filter(isBroken).map((a) => (
        <Broken key={a.id} account={a} many={many} onLogin={() => props.onAdd({ account: a })} />
      ))}
      <Section
        title={`Your ${more}`}
        note={many ? "A reply goes from the one that got the message." : undefined}
      >
        {/* A card needs a child for the line between its rows. */}
        {(accounts.length > 0 || !simulated) && (
          <Card>
            {accounts.map((a) => (
              <OneAccount key={a.id} account={a} many={many} />
            ))}
            {!simulated && !(accounts.length > 0 && accounts[0]?.single) && (
              <PlusRow
                label={
                  accounts.length > 0
                    ? `Add another ${one}`
                    : `Add ${one === "account" || one === "address" ? "an" : "a"} ${one}`
                }
                onPress={() => props.onAdd()}
              />
            )}
          </Card>
        )}
      </Section>
      {id === "sms" && !simulated && (
        <SmsSourceChoice accounts={accounts} onPick={(source) => props.onAdd({ source })} />
      )}
      {accounts.length > 0 && (
        <Section
          title="Settings"
          note={many ? `The same for all your ${more}` : "What Tutti does with this network"}
        >
          <Card>
            <SwitchRow
              title="Show in the composer"
              on={!rule?.hideInComposer}
              onChange={(on) => change({ hideInComposer: !on })}
            />
            {accounts.some((a) => a.canImport) && (
              <OptionRow title="Import older messages">
                <Select
                  label="Import older messages"
                  value={periodOf(s, n.id)}
                  options={periods}
                  onChange={(importDays) => change({ importDays })}
                />
              </OptionRow>
            )}
            {known?.hasReceipts && (
              <SwitchRow
                title={
                  known.ownReceipts
                    ? `Mark messages as read in ${n.label} too`
                    : "Tell people you read their message"
                }
                subtitle={known.ownReceipts ? "Other people do not see it." : undefined}
                on={rule?.readReceipts ?? s.readReceipts}
                onChange={(readReceipts) => change({ readReceipts })}
              />
            )}
            {known?.hasTyping && (
              <SwitchRow
                title="Show when you are typing"
                on={rule?.typingSignal ?? s.typingSignal}
                onChange={(typingSignal) => change({ typingSignal })}
              />
            )}
            {known?.canSendFiles && (
              <OptionRow title="Save files by itself" subtitle="Up to 10 MB, on your server">
                <Select
                  label="Save files by itself"
                  value={rule?.saveFiles || s.saveFiles || SaveFiles.NEVER}
                  options={fileChoices}
                  onChange={(saveFiles) => change({ saveFiles })}
                />
              </OptionRow>
            )}
            {known && canRoll(known) && (
              <SwitchRow
                title="Save photos to the camera roll"
                on={rule?.cameraRoll ?? s.cameraRoll}
                onChange={(cameraRoll) => change({ cameraRoll })}
              />
            )}
            {known?.canSendFiles && (
              <SwitchRow
                title="Send photos in full quality"
                on={!rule?.smallPhotos}
                onChange={(on) => change({ smallPhotos: !on })}
              />
            )}
            <OptionRow title="If sending fails" subtitle={tries ? failNote : ""}>
              <Select
                label="If sending fails"
                value={tries}
                onChange={(sendTries) => change({ sendTries })}
                options={failOptions(tries)}
              />
            </OptionRow>
            <OptionRow title="Signature">
              <Picker
                opens="dialog"
                width={169}
                text={signature.split("\n")[0]?.slice(0, 24) || "None"}
                label={`Signature: ${signature || "None"}`}
                onPress={() => setSigns(true)}
              />
            </OptionRow>
          </Card>
        </Section>
      )}
      {accounts.length > 0 && (
        <Folded>
          <Card>
            {accounts.map((a) => (
              <OwnNames key={a.id} account={a} hasProfile={known?.hasProfile ?? false} />
            ))}
            {/* The same as a drag in the list, for the keyboard. */}
            <OptionRow title="Place in the list">
              <IconButton
                label={`Move ${n.label} up`}
                icon={Up}
                disabled={place === 0}
                onPress={() => move(-1)}
              />
              <IconButton
                label={`Move ${n.label} down`}
                icon={Down}
                disabled={place === props.order.length - 1}
                onPress={() => move(1)}
              />
            </OptionRow>
            {accounts.some((a) => a.canImport) && (
              <View role="group" aria-label="Old messages">
                <ListRow
                  title="Old messages"
                  subtitle="How far back Tutti reads, for all your networks"
                  opens
                  onPress={props.onOldMessages}
                />
              </View>
            )}
          </Card>
        </Folded>
      )}
      {signs && (
        <Signature
          label={n.label}
          value={signature}
          onSave={(text) => {
            change({ signature: text });
            setSigns(false);
          }}
          onClose={() => setSigns(false)}
        />
      )}
    </View>
  );
}

function PlusRow(props: { label: string; onPress: () => void }) {
  return <ListRow icon={Plus} title={props.label} onPress={props.onPress} />;
}

function OneAccount(props: { account: Account; many: boolean }) {
  const { account: a, many } = props;
  const { spaces } = useSpaces();
  const [open, setOpen] = useState(false);
  const { run, error, busy } = useAction();
  const name = nameOf(a);
  return (
    <View role="group" aria-label={name}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          minHeight: sizes.row,
          paddingLeft: 16,
          paddingRight: 8,
          paddingVertical: 8,
        }}
      >
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="medium" lines={1}>
            {name}
          </T>
          {a.name !== "" && a.address !== "" && (
            <T size={14} muted>
              {spaced(a.address)}
            </T>
          )}
        </View>
        {many && a.newChats && (
          <T size={14} muted>
            New chats
          </T>
        )}
        <IconButton
          label={`Options for ${name}`}
          icon={More}
          active={open}
          expanded={open}
          onPress={() => setOpen(!open)}
        />
      </View>
      {spaces.length > 0 && (
        <View
          role="group"
          aria-label={`Space of ${name}`}
          style={{
            flexDirection: "row",
            flexWrap: "wrap",
            alignItems: "center",
            gap: 12,
            paddingHorizontal: 16,
            paddingBottom: 12,
          }}
        >
          <T size={14} muted style={{ flexGrow: 1 }}>
            Space
          </T>
          <SpaceChoice account={a} />
        </View>
      )}
      {open && (
        <View
          style={{
            flexDirection: "row",
            flexWrap: "wrap",
            columnGap: 8,
            rowGap: 4,
            paddingHorizontal: 16,
            paddingBottom: 12,
          }}
        >
          {many && !a.newChats && (
            <Button
              label="Start new chats here"
              disabled={busy}
              onPress={() =>
                void run(() => api.updateAccount({ accountId: a.id, newChats: true })).then(() =>
                  setOpen(false),
                )
              }
            />
          )}
          <Button
            danger
            kind="quiet"
            space="near"
            label="Disconnect"
            disabled={busy || a.simulated}
            onPress={() => void run(() => api.disconnectAccount({ network: a.network, accountId: a.id }))}
          />
        </View>
      )}
      {error && (
        <View style={{ paddingHorizontal: 16, paddingBottom: 12 }}>
          <ErrorText text={error} />
        </View>
      )}
    </View>
  );
}

/** The name of an account in Tutti, and what the people on its network see. */
function OwnNames(props: { account: Account; hasProfile: boolean }) {
  const { account: a } = props;
  const [open, setOpen] = useState<"name" | "profile">();
  const close = () => setOpen(undefined);
  const name = nameOf(a);
  return (
    <>
      <ListRow
        opens
        title="Name in Tutti"
        hint={`Name of ${name} in Tutti`}
        subtitle={name}
        onPress={() => setOpen("name")}
      />
      {props.hasProfile && (
        <ListRow
          opens
          title={`Your profile on ${a.label}`}
          hint={`Your profile on ${a.label}, ${name}`}
          subtitle={name}
          onPress={() => setOpen("profile")}
        />
      )}
      {open === "profile" && <ProfileSheet accountId={a.id} label={a.label} onClose={close} />}
      {open === "name" && <Rename account={a} onClose={close} />}
    </>
  );
}

function Rename(props: { account: Account; onClose: () => void }) {
  const { account: a, onClose } = props;
  const [name, setName] = useState(a.name);
  const { run, error, busy } = useAction();
  const save = () =>
    void run(() => api.updateAccount({ accountId: a.id, name })).then((ok) => ok && onClose());
  return (
    <Sheet title={nameOf(a)} onClose={onClose}>
      <NameField network={a.network} value={name} onChange={setName} onSubmit={save} />
      <ErrorText text={error} />
      <SheetButtons>
        <Button kind="solid" label="Save" disabled={busy} onPress={save} />
      </SheetButtons>
    </Sheet>
  );
}

const examples: Record<string, string> = {
  slack: "Side project",
  zulip: "Side project",
  irc: "Free software",
  teams: "Client",
  imessage: "Personal",
};

export function NameField(props: {
  network: string;
  value: string;
  onChange: (name: string) => void;
  onSubmit?: () => void;
}) {
  return (
    <View style={{ gap: 16 }}>
      <Field
        label="Name in Tutti"
        placeholder={examples[props.network] ?? "Work"}
        maxLength={60}
        value={props.value}
        onChangeText={props.onChange}
        onSubmitEditing={props.onSubmit}
      />
      <T size={14} muted>
        The composer shows this name when a network has more than one account.
      </T>
    </View>
  );
}

function Signature(props: {
  label: string;
  value: string;
  onSave: (text: string) => void;
  onClose: () => void;
}) {
  const [text, setText] = useState(props.value);
  return (
    <Sheet title="Signature" onClose={props.onClose}>
      <Field
        label={`Signature for ${props.label}`}
        hideLabel
        multiline
        maxLength={250}
        autoFocus
        value={text}
        onChangeText={setText}
        style={{ minHeight: 96, textAlignVertical: "top" }}
      />
      <T size={14} muted>
        Tutti adds this text below each message that you write on {props.label}.
      </T>
      <SheetButtons>
        {props.value !== "" && <Button kind="quiet" label="Remove" onPress={() => props.onSave("")} />}
        <Button kind="solid" label="Save" onPress={() => props.onSave(text.trim())} />
      </SheetButtons>
    </Sheet>
  );
}

/** "today at 08:10", or "12 Dec, 08:10". */
const lastAnswer = (a: Account) =>
  day(a.lastSync) === "Today" ? `today at ${time(a.lastSync)}` : dayTime(a.lastSync);

/** An account that does not work now, and what the user can do. */
function Broken(props: { account: Account; many: boolean; onLogin: () => void }) {
  const { account: a, many } = props;
  const mac = a.network === "imessage";
  const title = a.signedOut ? `${a.label} signed you out` : `Tutti cannot reach ${placeOf(a)}`;
  const text = a.signedOut
    ? `New messages wait on ${a.label} until you sign in.`
    : `${a.lastSync ? `Last answer ${lastAnswer(a)}. ` : ""}Your messages wait on ${mac ? "the Mac" : a.label}.`;
  return (
    <View role="region" aria-label={title} style={{ gap: 26 }}>
      <Notice state="danger" title={title} text={many ? `${nameOf(a)}. ${text}` : text} />
      <Row>
        <Repair account={a} onLogin={props.onLogin} />
      </Row>
    </View>
  );
}

/** What the user does for a broken account: a new login, or one more try. */
export function Repair(props: { account: Account; onLogin: () => void }) {
  const { account: a } = props;
  const { run, error, busy } = useAction();
  if (a.signedOut && !a.simulated)
    return <Button kind="solid" label="Sign in again" onPress={props.onLogin} />;
  return (
    <>
      <Button
        kind="solid"
        label="Try again"
        disabled={busy}
        onPress={() => void run(() => api.retryAccount({ accountId: a.id }))}
      />
      <ErrorText text={error} />
    </>
  );
}
