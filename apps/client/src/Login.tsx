import { create } from "@bufbuild/protobuf";
import { StatusBar } from "expo-status-bar";
import { createContext, type ReactNode, use, useEffect, useState } from "react";
import { ScrollView, useColorScheme, View } from "react-native";
import { touched } from "./AppLock";
import { leave, useAction, users } from "./api";
import { useHighContrast } from "./device";
import { loadDrafts } from "./drafts";
import { useFont } from "./fonts";
import { Font, SettingsSchema } from "./gen/tutti/v1/tutti_pb";
import type { GetSessionResponse } from "./gen/tutti/v1/users_pb";
import { keepFor, type LastUser, lastUser, setLastUser } from "./kept";
import { shell } from "./shell";
import { installWebStyles, makeTheme, ThemeContext } from "./theme";
import { Button, ErrorText, Field, Segments, T } from "./ui";
import { startUpdates } from "./update";

const UserContext = createContext<LastUser | undefined>(undefined);
/** The user of this session. */
export const useUser = () => use(UserContext);

/** Prepares what this device keeps for a user. */
function enter(user: LastUser): LastUser {
  keepFor(user);
  setLastUser(user);
  loadDrafts();
  return user;
}

/**
 * Shows its children to a user who is logged in, and the login to a visitor.
 * The last user of this device enters before the hub answers. If the session
 * ended, the data of that user leaves the device.
 */
export function Gate(props: { children: ReactNode }) {
  const [session, setSession] = useState<GetSessionResponse>();
  const [failed, setFailed] = useState(false);
  const [user, setUser] = useState(() => {
    const last = lastUser();
    return last && enter(last);
  });
  useEffect(() => {
    startUpdates();
    let timer: ReturnType<typeof setTimeout>;
    const load = () =>
      users.getSession({}).then(
        (s) => {
          const last = lastUser();
          if (last && !s.user) return leave();
          // The same user has the drafts already.
          if (s.user && last?.id !== s.user.id) setUser(enter(s.user));
          setSession(s);
        },
        () => {
          setFailed(true);
          timer = setTimeout(load, 1000);
        },
      );
    void load();
    return () => clearTimeout(timer);
  }, []);
  if (user)
    return (
      <UserContext key={user.id} value={user}>
        {props.children}
      </UserContext>
    );
  return (
    <Plain>
      {session ? (
        <LoginPage
          first={session.needsSetUp}
          onDone={(u) => {
            const next = enter(u);
            touched(); // The password also opens a locked screen.
            setUser(next);
          }}
        />
      ) : (
        failed && <Welcome title="Tutti cannot reach the hub" text="It tries again every second." />
      )}
    </Plain>
  );
}

const noSettings = create(SettingsSchema);

/** The look of the device, because a visitor has no settings. */
function Plain(props: { children: ReactNode }) {
  const dark = useColorScheme() === "dark";
  const theme = makeTheme(noSettings, { dark, high: useHighContrast() });
  const ready = useFont(Font.UNSPECIFIED);
  useEffect(() => installWebStyles(theme));
  useEffect(() => void shell()?.colors(theme.surface, theme.dark), [theme.surface, theme.dark]);
  return (
    <ThemeContext value={theme}>
      <StatusBar style={dark ? "light" : "dark"} />
      <View style={{ flex: 1, backgroundColor: theme.surface }}>{ready && props.children}</View>
    </ThemeContext>
  );
}

export function Welcome(props: { title: string; text: string }) {
  return (
    <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 6, padding: 24 }}>
      <T bold size={20}>
        {props.title}
      </T>
      <T muted style={{ textAlign: "center" }}>
        {props.text}
      </T>
    </View>
  );
}

function LoginPage(props: { first: boolean; onDone: (user: LastUser) => void }) {
  const { first } = props;
  // Without an account, nobody can log in yet.
  const [isNew, setNew] = useState(first);
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [problem, setProblem] = useState("");
  const { run, error, busy } = useAction();
  const enter = () => {
    if (busy || !name.trim() || !password) return;
    if (isNew && password !== again) return setProblem("The two passwords are different.");
    setProblem("");
    void run(async () => {
      const act = !isNew ? users.logIn : first ? users.setUp : users.signUp;
      const { user } = await act({ name, password });
      if (user) props.onDone(user);
    });
  };
  return (
    <ScrollView
      style={{ flex: 1 }}
      keyboardShouldPersistTaps="handled"
      contentContainerStyle={{ flexGrow: 1, justifyContent: "center", padding: 20 }}
    >
      <View style={{ width: "100%", maxWidth: 400, alignSelf: "center", gap: 18 }}>
        <View style={{ gap: 8 }}>
          <T bold size={30} heading>
            {isNew ? "Create your account" : "Log in to Tutti"}
          </T>
          <T muted>
            {isNew && first
              ? "This is the first account. It gets all the chats and networks that are in this Tutti now, and it can add other users."
              : isNew
                ? "Connect your own networks. Use the same account on your other devices to find the same chats there."
                : "Your chats and settings are the same on all your devices."}
          </T>
        </View>
        <Segments
          tabs
          value={isNew}
          onChange={(v) => {
            setNew(v);
            setProblem("");
            setAgain("");
          }}
          options={[
            { label: "Log in", value: false },
            { label: "Sign up", value: true },
          ]}
        />
        {first && !isNew && <T size={14}>This Tutti has no account yet. Sign up to create the first one.</T>}
        <Field
          label="Name"
          autoFocus
          autoCapitalize={isNew ? "words" : "none"}
          autoCorrect={false}
          autoComplete="username"
          value={name}
          onChangeText={setName}
          onSubmitEditing={enter}
        />
        <Field
          label="Password"
          placeholder={isNew ? "8 characters or more" : undefined}
          secureTextEntry
          autoComplete={isNew ? "new-password" : "current-password"}
          value={password}
          onChangeText={setPassword}
          onSubmitEditing={enter}
        />
        {isNew && (
          <Field
            label="Password again"
            secureTextEntry
            autoComplete="new-password"
            value={again}
            onChangeText={setAgain}
            onSubmitEditing={enter}
          />
        )}
        <ErrorText text={problem || error} />
        <Button
          wide
          kind="solid"
          label={isNew ? "Create the account" : "Log in"}
          disabled={busy || !name.trim() || !password}
          onPress={enter}
        />
      </View>
    </ScrollView>
  );
}
