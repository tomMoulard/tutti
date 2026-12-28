import { useEffect, useState } from "react";
import { useAction, users } from "./api";
import type { User } from "./gen/tutti/v1/users_pb";
import { useUser } from "./Login";
import { Button, Card, ErrorText, Field, ListRow, Section, Sheet, T } from "./ui";

/** The account of the user. The first user also manages the other accounts. */
export function Account() {
  const user = useUser();
  const { run, error, busy } = useAction();
  if (!user) return null;
  // The new page forgets all the data of the user.
  const logOut = () => run(() => users.logOut({})).then((ok) => ok && location.reload());
  return (
    <>
      <Section title={user.name}>
        <Card padded>
          <T size={14} muted>
            Your networks, chats, and settings are separate from the other users. Your messages continue to
            arrive when you are logged out.
          </T>
          <Button label="Log out" disabled={busy} onPress={() => void logOut()} />
          <ErrorText text={error} />
        </Card>
      </Section>
      <NewPassword />
      {user.admin && <Users />}
    </>
  );
}

function NewPassword() {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [done, setDone] = useState(false);
  const { run, error, busy } = useAction();
  return (
    <Section title="Password" note="A new password logs out your other devices.">
      <Card padded>
        <Field
          label="Current password"
          secureTextEntry
          autoComplete="current-password"
          value={current}
          onChangeText={setCurrent}
        />
        <Field
          label="New password"
          placeholder="8 characters or more"
          secureTextEntry
          autoComplete="new-password"
          value={next}
          onChangeText={setNext}
        />
        <Button
          label="Change password"
          disabled={busy || !current || next.length < 8}
          onPress={() => {
            setDone(false);
            void run(() => users.changePassword({ current, new: next })).then((ok) => {
              if (!ok) return;
              setCurrent("");
              setNext("");
              setDone(true);
            });
          }}
        />
        {done && <T size={14}>Your password is new.</T>}
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}

function Users() {
  const [list, setList] = useState<User[]>([]);
  // "new", or the user who gets a new password.
  const [sheet, setSheet] = useState<User | "new">();
  const { run, error } = useAction();
  const load = () => void run(async () => setList((await users.listUsers({})).users));
  useEffect(load, []);
  return (
    <Section
      title="Users"
      note="Each user has separate chats. You cannot see them here, but the person who gives a password can also use it."
    >
      <Card>
        {list.map((u) => (
          <ListRow
            key={u.id}
            title={u.name}
            subtitle={u.admin ? "Manages the accounts" : undefined}
            right={
              !u.admin && (
                <Button
                  kind="quiet"
                  label="New password"
                  hint={`New password for ${u.name}`}
                  onPress={() => setSheet(u)}
                />
              )
            }
          />
        ))}
      </Card>
      <Button label="Add a user" onPress={() => setSheet("new")} />
      <ErrorText text={error} />
      {sheet && (
        <UserSheet
          user={sheet === "new" ? undefined : sheet}
          onClose={() => {
            setSheet(undefined);
            load();
          }}
        />
      )}
    </Section>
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
    <Sheet title={user ? `New password for ${user.name}` : "Add a user"} onClose={props.onClose}>
      <T muted>
        {user
          ? "This logs out all the devices of this user."
          : "Give the name and the password to this person, who can then change the password."}
      </T>
      {!user && <Field label="Name" autoFocus autoComplete="off" value={name} onChangeText={setName} />}
      <Field
        label="Password"
        placeholder="8 characters or more"
        autoFocus={Boolean(user)}
        autoCapitalize="none"
        autoCorrect={false}
        autoComplete="off"
        value={password}
        onChangeText={setPassword}
      />
      <ErrorText text={error} />
      <Button
        wide
        kind="solid"
        label={user ? "Save" : "Add"}
        disabled={busy || password.length < 8 || (!user && !name.trim())}
        onPress={save}
      />
    </Sheet>
  );
}
