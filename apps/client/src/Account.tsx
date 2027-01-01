import { useCallback, useEffect, useState } from "react";
import { View } from "react-native";
import { leave, useAction, users } from "./api";
import {
  type ListDevicesResponse,
  type ListUsersResponse,
  LoginWith,
  type User,
} from "./gen/tutti/v1/users_pb";
import * as I from "./icons";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Folded,
  ListRow,
  OptionRow,
  Row,
  Section,
  Sheet,
  SheetButtons,
  SwitchRow,
  T,
} from "./kit";
import { useUser } from "./Login";
import { addressAt, allServices, ContinueWith, connectedTo, serviceName, servicesOf } from "./LoginWith";
import { isStrong, PasswordRule, Proof, withProof } from "./password";
import { onDay } from "./time";

/** The account of the user. The first user also manages the other accounts. */
export function Account() {
  const user = useUser();
  const [data, setData] = useState<ListDevicesResponse>();
  const [renames, setRenames] = useState(false);
  const { run, error, busy } = useAction();
  const load = useCallback(() => run(async () => setData(await users.listDevices({}))), [run]);
  useEffect(() => void load(), [load]);
  if (!user) return null;
  const logOut = () => run(() => users.logOut({})).then((ok) => (ok ? leave() : undefined));
  const count = data?.devices.length;
  return (
    <>
      <Column width={400}>
        <Section title="You">
          <Card>
            <ListRow
              left={<Avatar name={user.name} size={40} />}
              title={user.name}
              subtitle={count ? `Logged in on ${count} ${count === 1 ? "device" : "devices"}` : undefined}
            />
            <ListRow title="Server" subtitle={location.host} />
            <OptionRow title="Log out" subtitle="Your messages stay on the server">
              <Button label="Log out" disabled={busy} onPress={() => void logOut()} />
            </OptionRow>
          </Card>
          <ErrorText text={error} />
        </Section>
        {data && <LogInWith data={data} onChange={load} />}
        <Password account={data} onChange={load} />
        <Folded>
          <Card>
            <ListRow opens title="Change your name" subtitle={user.name} onPress={() => setRenames(true)} />
          </Card>
          {data && <Devices data={data} onChange={load} />}
        </Folded>
        {renames && <NameSheet name={user.name} onClose={() => setRenames(false)} />}
      </Column>
      {user.admin && (
        <Column width={400}>
          <People me={user.id} />
        </Column>
      )}
    </>
  );
}

function NameSheet(props: { name: string; onClose: () => void }) {
  const [name, setName] = useState(props.name);
  const { run, error, busy } = useAction();
  const save = () =>
    // Many screens have the name, so the page starts again with the new one.
    void run(() => users.changeName({ name: name.trim() })).then((ok) => ok && location.reload());
  return (
    <Sheet title="Your name in Tutti" onClose={props.onClose}>
      <Field
        label="Name"
        autoFocus
        autoComplete="username"
        maxLength={60}
        value={name}
        onChangeText={setName}
        onSubmitEditing={save}
      />
      <T size={14} muted>
        You log in with this name. The people on your networks do not see it.
      </T>
      <ErrorText text={error} />
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label="Save"
          disabled={busy || !name.trim() || name.trim() === props.name}
          onPress={save}
        />
      </SheetButtons>
    </Sheet>
  );
}

function Devices(props: { data: ListDevicesResponse; onChange: () => Promise<unknown> }) {
  const { run, error, busy } = useAction();
  return (
    <Section title="Devices" note="Log out a device that you lost, or that you do not know.">
      <Card>
        {props.data.devices.map((d) => {
          const name = d.name || "Unknown device";
          return (
            <ListRow
              key={d.id}
              title={name}
              subtitle={`Logged in ${onDay(d.loggedInAt)}, last seen ${onDay(d.lastSeen)}`}
              right={
                d.current ? (
                  <T size={14} muted>
                    This device
                  </T>
                ) : (
                  <Button
                    kind="quiet"
                    label="Log out"
                    hint={`Log out ${name}`}
                    disabled={busy}
                    onPress={() =>
                      void run(() => users.logOutDevice({ deviceId: d.id })).then(
                        (ok) => ok && props.onChange(),
                      )
                    }
                  />
                )
              }
            />
          );
        })}
      </Card>
      <ErrorText text={error} />
    </Section>
  );
}

/** The accounts of other services that log in this user. */
function LogInWith(props: { data: ListDevicesResponse; onChange: () => Promise<unknown> }) {
  const { data } = props;
  const [open, setOpen] = useState<LoginWith>();
  const here = servicesOf(data);
  const connected = connectedTo(data);
  const shown = allServices.filter((x) => here.includes(x) || connected.includes(x));
  if (shown.length === 0) return null;
  const names = shown.map(serviceName).join(" and ");
  const many = shown.length > 1;
  return (
    <Section
      title="Log in with"
      note={
        many
          ? `${names} learn that you log in to Tutti. They do not see your chats.`
          : `${names} learns that you log in to Tutti. It does not see your chats.`
      }
    >
      <Card>
        {shown.map((service) => {
          const address = addressAt(data, service);
          const name = serviceName(service);
          return (
            <OptionRow
              key={service}
              title={name}
              subtitle={
                !address
                  ? "Not connected"
                  : data.noPassword
                    ? `${address}. Set a password before you remove it.`
                    : address
              }
            >
              <Button
                space="roomy"
                label={address ? "Remove" : "Connect"}
                hint={address ? `Remove ${name}` : `Connect ${name}`}
                disabled={address ? data.noPassword : !here.includes(service)}
                onPress={() => setOpen(service)}
              />
            </OptionRow>
          );
        })}
      </Card>
      {open !== undefined && (
        <ServiceSheet
          account={data}
          service={open}
          onClose={() => {
            setOpen(undefined);
            void props.onChange();
          }}
        />
      )}
    </Section>
  );
}

function ServiceSheet(props: { account: ListDevicesResponse; service: LoginWith; onClose: () => void }) {
  const { account, service, onClose } = props;
  const connected = connectedTo(account).includes(service);
  const name = serviceName(service);
  const [password, setPassword] = useState("");
  const [away, setAway] = useState(false);
  const { run, error, busy } = useAction();
  return (
    <Sheet title={connected ? `Remove ${name}?` : `Connect ${name}`} onClose={onClose}>
      {!away && (
        <>
          <T muted>
            {connected
              ? `After this, ${name} does not log you in to Tutti. Your other devices must log in again.`
              : `After this, a person with your ${name} account can log in as you. Tutti gets your name and your address from ${name}, and no mail.`}
          </T>
          <Proof label="Password now" account={account} value={password} onChange={setPassword} />
        </>
      )}
      {connected ? (
        <>
          <ErrorText text={error} />
          <Button
            wide
            kind="solid"
            label="Remove"
            disabled={busy || !password}
            onPress={() =>
              void run(() => users.disconnectLogin({ with: service, password })).then((ok) => ok && onClose())
            }
          />
        </>
      ) : (
        <ContinueWith
          services={[service]}
          password={password}
          disabled={!password}
          onProgress={setAway}
          onDone={onClose}
        />
      )}
    </Sheet>
  );
}

function Password(props: { account?: ListDevicesResponse; onChange: () => Promise<unknown> }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [removed, setRemoved] = useState<LoginWith[]>([]);
  const [saved, setSaved] = useState(false);
  const { run, error, busy } = useAction();
  const { account } = props;
  const connected = account ? connectedTo(account) : [];
  const different = again !== "" && next !== again;
  const empty = () => {
    setCurrent("");
    setNext("");
    setAgain("");
    setRemoved([]);
  };
  const save = async () => {
    const ok = await run(() =>
      withProof(account, setCurrent, () =>
        users.changePassword({
          current,
          new: next,
          disconnectGoogle: removed.includes(LoginWith.GOOGLE),
          disconnectApple: removed.includes(LoginWith.APPLE),
        }),
      ),
    );
    if (!ok) return;
    empty();
    setSaved(true);
    void props.onChange(); // The other devices are logged out.
  };
  return (
    <Section
      title="Password"
      note={
        account?.noPassword ? `You log in with ${connected.map(serviceName).join(" and ")} only` : undefined
      }
    >
      <View role="group" aria-label="Account password">
        <Card padded>
          <Proof onPage label="Password now" account={account} value={current} onChange={setCurrent} />
          <Field
            label="New password"
            secureTextEntry
            autoComplete="new-password"
            value={next}
            onChangeText={(x) => {
              setNext(x);
              setSaved(false);
            }}
          />
          <Field
            label="New password again"
            secureTextEntry
            autoComplete="new-password"
            value={again}
            onChangeText={setAgain}
          />
          {account && connected.length > 0 && next !== "" && (
            <View style={{ marginHorizontal: -16 }}>
              {connected.map((service) => (
                <SwitchRow
                  key={service}
                  title={`Also remove ${serviceName(service)}`}
                  subtitle={`${addressAt(account, service)} can log in as you`}
                  on={removed.includes(service)}
                  onChange={(on) =>
                    setRemoved(on ? [...removed, service] : removed.filter((x) => x !== service))
                  }
                />
              ))}
            </View>
          )}
          <ErrorText text={different ? "The two are not the same." : error} />
          {saved ? (
            <View role="status">
              <T size={14} muted>
                Your password is new. Your other devices must log in again.
              </T>
            </View>
          ) : (
            <PasswordRule password={next} then="Your other devices must log in again." />
          )}
          <Row>
            <Button
              strong
              kind="solid"
              label="Save"
              hint="Save the password"
              disabled={busy || !current || !isStrong(next) || next !== again}
              onPress={() => void save()}
            />
            <Button kind="quiet" label="Cancel" hint="Empty the fields of the password" onPress={empty} />
          </Row>
        </Card>
      </View>
    </Section>
  );
}

function People(props: { me: string }) {
  const [data, setData] = useState<ListUsersResponse>();
  const [sheet, setSheet] = useState<{ kind: "add" } | { kind: "password" | "remove"; user: User }>();
  const { run, error } = useAction();
  const load = useCallback(() => void run(async () => setData(await users.listUsers({}))), [run]);
  useEffect(load, [load]);
  const close = () => {
    setSheet(undefined);
    load();
  };
  return (
    <Section
      title="People on this server"
      note="Each person has their own chats and networks. Nobody sees yours."
    >
      <Card>
        {data?.users.map((u) => (
          <ListRow
            key={u.id}
            left={<Avatar name={u.name} size={40} />}
            title={u.name}
            subtitle={
              u.admin
                ? "Can add and remove people"
                : u.lastSeen
                  ? `Last seen ${onDay(u.lastSeen)}`
                  : "Never logged in"
            }
            right={
              u.id === props.me ? (
                <T size={14} muted>
                  You
                </T>
              ) : (
                <Button
                  kind="quiet"
                  danger
                  space="near"
                  label="Remove"
                  hint={`Remove ${u.name}`}
                  onPress={() => setSheet({ kind: "remove", user: u })}
                />
              )
            }
          />
        ))}
        <ListRow icon={I.Plus} title="Add a person" onPress={() => setSheet({ kind: "add" })} />
      </Card>
      {data && (
        <Folded>
          <Card>
            <SwitchRow
              title="New people can join"
              subtitle="Each person who opens the address of this server can create an account"
              on={!data.signUpClosed}
              onChange={(on) => void run(() => users.setSignUp({ closed: !on })).then((ok) => ok && load())}
            />
            {data.users
              .filter((u) => u.id !== props.me)
              .map((u) => (
                <ListRow
                  key={u.id}
                  opens
                  title={`New password for ${u.name}`}
                  onPress={() => setSheet({ kind: "password", user: u })}
                />
              ))}
          </Card>
        </Folded>
      )}
      <ErrorText text={error} />
      {sheet?.kind === "remove" ? (
        <RemoveSheet user={sheet.user} onClose={close} />
      ) : (
        sheet && <UserSheet user={sheet.kind === "password" ? sheet.user : undefined} onClose={close} />
      )}
    </Section>
  );
}

function RemoveSheet(props: { user: User; onClose: () => void }) {
  const { run, error, busy } = useAction();
  const { user, onClose } = props;
  return (
    <Sheet title={`Remove ${user.name}?`} onClose={onClose}>
      <View style={{ gap: 16 }}>
        <T>This deletes their messages and settings from this server. The networks keep their copy.</T>
        <T size={14} muted>
          You cannot undo this.
        </T>
      </View>
      <ErrorText text={error} />
      <SheetButtons>
        <Button label="Cancel" onPress={onClose} />
        <Button
          kind="danger"
          label="Remove"
          disabled={busy}
          onPress={() => void run(() => users.removeUser({ userId: user.id })).then((ok) => ok && onClose())}
        />
      </SheetButtons>
    </Sheet>
  );
}

function UserSheet(props: { user?: User; onClose: () => void }) {
  const { user } = props;
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const { run, error, busy } = useAction();
  const save = () =>
    void run(() =>
      user ? users.resetPassword({ userId: user.id, password }) : users.addUser({ name, password }),
    ).then((ok) => ok && props.onClose());
  return (
    <Sheet title={user ? `New password for ${user.name}` : "Add a person"} onClose={props.onClose}>
      <T muted>
        {user
          ? "This logs out all the devices of this person, and disconnects Google and Apple. You know the password, so tell this person to change it."
          : "Give the name and the password to this person. You know the password, so tell this person to change it."}
      </T>
      {!user && <Field label="Name" autoFocus autoComplete="off" value={name} onChangeText={setName} />}
      <Field
        label="Password"
        autoFocus={Boolean(user)}
        autoCapitalize="none"
        autoCorrect={false}
        autoComplete="off"
        value={password}
        onChangeText={setPassword}
      />
      <PasswordRule password={password} />
      <ErrorText text={error} />
      <Button
        wide
        kind="solid"
        label={user ? "Save" : "Add"}
        disabled={busy || !isStrong(password) || (!user && !name.trim())}
        onPress={save}
      />
    </Sheet>
  );
}
