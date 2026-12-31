import { useCallback, useEffect, useState } from "react";
import { View } from "react-native";
import { leave, useAction, users } from "./api";
import type { ListDevicesResponse, ListUsersResponse, User } from "./gen/tutti/v1/users_pb";
import { ContinueWithGoogle } from "./google";
import * as I from "./icons";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  IconButton,
  ListRow,
  OptionRow,
  Row,
  Section,
  Sheet,
  SwitchRow,
  T,
} from "./kit";
import { useUser } from "./Login";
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
              right={<Button label="Edit" hint="Change your name" onPress={() => setRenames(true)} />}
            />
            <ListRow title="Server" subtitle={location.host} />
            <OptionRow title="Log out" subtitle="Your messages stay on the server">
              <Button label="Log out" disabled={busy} onPress={() => void logOut()} />
            </OptionRow>
          </Card>
          <ErrorText text={error} />
          {renames && <NameSheet name={user.name} onClose={() => setRenames(false)} />}
        </Section>
        {data && <Devices data={data} onChange={load} />}
        {(data?.google || data?.googleAddress) && <LogInWith data={data} onChange={load} />}
        <Password data={data} onChange={load} />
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
      <Row end>
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label="Save"
          disabled={busy || !name.trim() || name.trim() === props.name}
          onPress={save}
        />
      </Row>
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

function Password(props: { data?: ListDevicesResponse; onChange: () => Promise<unknown> }) {
  const [open, setOpen] = useState(false);
  const changed = props.data?.passwordChangedAt;
  const none = props.data?.noPassword;
  return (
    <Section title="Password">
      {open ? (
        <PasswordForm
          noPassword={none}
          googleAddress={props.data?.googleAddress}
          onClose={(saved) => {
            setOpen(false);
            if (saved) void props.onChange(); // The other devices are logged out.
          }}
        />
      ) : (
        <Card>
          <OptionRow
            title="Account password"
            subtitle={none ? "You log in with Google only" : changed && `Changed ${onDay(changed)}`}
          >
            <Button
              label={none ? "Set" : "Change"}
              hint={none ? "Set a password" : "Change the password"}
              onPress={() => setOpen(true)}
            />
          </OptionRow>
        </Card>
      )}
    </Section>
  );
}

/** The accounts of other services that log in this user. */
function LogInWith(props: { data: ListDevicesResponse; onChange: () => Promise<unknown> }) {
  const { google, googleAddress: address, noPassword } = props.data;
  const [open, setOpen] = useState(false);
  const connected = address !== "";
  const close = () => {
    setOpen(false);
    void props.onChange();
  };
  return (
    <Section title="Log in with" note="Google learns that you log in to Tutti. It does not see your chats.">
      <Card>
        <OptionRow
          title="Google"
          subtitle={
            !connected
              ? "Not connected"
              : noPassword
                ? `${address}. Set a password before you disconnect it.`
                : address
          }
        >
          <Button
            label={connected ? "Disconnect" : "Connect"}
            hint={connected ? "Disconnect Google" : "Connect Google"}
            disabled={connected ? noPassword : !google}
            onPress={() => setOpen(true)}
          />
        </OptionRow>
      </Card>
      {open && <GoogleSheet connected={connected} onClose={close} />}
    </Section>
  );
}

function GoogleSheet(props: { connected: boolean; onClose: () => void }) {
  const { connected, onClose } = props;
  const [password, setPassword] = useState("");
  const [atGoogle, setAtGoogle] = useState(false);
  const { run, error, busy } = useAction();
  return (
    <Sheet title={connected ? "Disconnect Google?" : "Connect Google"} onClose={onClose}>
      {!atGoogle && (
        <>
          <T muted>
            {connected
              ? "After this, you log in with your name and your password only. Your other devices must log in again."
              : "After this, a person with your Google account can log in as you. Tutti gets your name and your address from Google, and no mail."}
          </T>
          <Proof label="Password now" value={password} onChange={setPassword} />
        </>
      )}
      {connected ? (
        <>
          <ErrorText text={error} />
          <Button
            wide
            kind="solid"
            label="Disconnect"
            disabled={busy || !password}
            onPress={() => void run(() => users.disconnectGoogle({ password })).then((ok) => ok && onClose())}
          />
        </>
      ) : (
        <ContinueWithGoogle
          password={password}
          disabled={!password}
          onProgress={setAtGoogle}
          onDone={onClose}
        />
      )}
    </Sheet>
  );
}

function PasswordForm(props: {
  noPassword?: boolean;
  googleAddress?: string;
  onClose: (saved: boolean) => void;
}) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [disconnectGoogle, setDisconnectGoogle] = useState(false);
  const { run, error, busy } = useAction();
  const different = again !== "" && next !== again;
  return (
    <Card padded>
      <Proof label="Password now" noPassword={props.noPassword} value={current} onChange={setCurrent} />
      <Field
        label="New password"
        secureTextEntry
        autoComplete="new-password"
        value={next}
        onChangeText={setNext}
      />
      <Field
        label="New password again"
        secureTextEntry
        autoComplete="new-password"
        value={again}
        onChangeText={setAgain}
      />
      {props.googleAddress && (
        <View style={{ marginHorizontal: -16 }}>
          <SwitchRow
            title="Also disconnect Google"
            subtitle={`${props.googleAddress} can log in as you`}
            on={disconnectGoogle}
            onChange={setDisconnectGoogle}
          />
        </View>
      )}
      <ErrorText text={different ? "The two are not the same." : error} />
      <PasswordRule password={next} then="Your other devices must log in again." />
      <Row>
        <Button
          kind="solid"
          label="Save"
          disabled={busy || !current || !isStrong(next) || next !== again}
          onPress={() =>
            void run(() =>
              withProof(props.noPassword, setCurrent, () =>
                users.changePassword({ current, new: next, disconnectGoogle }),
              ),
            ).then((ok) => ok && props.onClose(true))
          }
        />
        <Button kind="quiet" label="Cancel" onPress={() => props.onClose(false)} />
      </Row>
    </Card>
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
                <Row gap={0} wrap={false}>
                  <IconButton
                    icon={I.Lock}
                    label={`New password for ${u.name}`}
                    onPress={() => setSheet({ kind: "password", user: u })}
                  />
                  <Button
                    kind="quiet"
                    danger
                    label="Remove"
                    hint={`Remove ${u.name}`}
                    onPress={() => setSheet({ kind: "remove", user: u })}
                  />
                </Row>
              )
            }
          />
        ))}
        <ListRow icon={I.Plus} title="Add a person" onPress={() => setSheet({ kind: "add" })} />
      </Card>
      {data && (
        <Card>
          <SwitchRow
            title="New people can join"
            subtitle="Each person who opens the address of this server can create an account"
            on={!data.signUpClosed}
            onChange={(on) => void run(() => users.setSignUp({ closed: !on })).then((ok) => ok && load())}
          />
        </Card>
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
      <View style={{ gap: 8 }}>
        <T>This deletes their messages and settings from this server. The networks keep their copy.</T>
        <T>You cannot undo this.</T>
      </View>
      <ErrorText text={error} />
      <Row end>
        <Button kind="quiet" label="Cancel" onPress={onClose} />
        <Button
          kind="danger"
          label="Remove"
          disabled={busy}
          onPress={() => void run(() => users.removeUser({ userId: user.id })).then((ok) => ok && onClose())}
        />
      </Row>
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
          ? "This logs out all the devices of this person, and disconnects Google. You know the password, so tell this person to change it."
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
