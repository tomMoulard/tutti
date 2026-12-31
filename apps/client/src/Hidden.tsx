import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { api, setUnlockToken, useAction } from "./api";
import { Fingerprint } from "./icons";
import { Button, ErrorText, Field, Row, Sheet, T } from "./kit";
import { deviceCheck, unlockWithPasskey, useWays } from "./passkeys";
import { confirmOnPhone, shell } from "./shell";

/** Hides the chats again. The token must go even if the hub does not answer. */
export function lockNow() {
  const forget = () => setUnlockToken("");
  void api.lock({}).then(forget, forget);
}

/**
 * Shows the ways to open a lock. The passphrase shows its field at once when
 * there is no other way.
 */
export function UnlockForm(props: {
  onDone?: () => void;
  focus?: boolean;
  /** Opens the locked screen only. The hidden chats stay hidden. */
  screen?: boolean;
  passphraseOnly?: boolean;
  /** Shown below the other ways. */
  note?: string;
  /** The buttons have the width of their text, and stand on one line. */
  narrow?: boolean;
}) {
  const [passphrase, setPassphrase] = useState("");
  const [types, setTypes] = useState(false);
  const { run, error, busy } = useAction();
  const app = shell();
  const phone = props.screen && !props.passphraseOnly && app?.confirm ? app : undefined;
  const ways = useWays(!props.passphraseOnly && !phone);
  const more = phone || ways.device || ways.key;
  const use = (token: string) => {
    if (!props.screen) setUnlockToken(token);
  };
  const open = (act: () => Promise<unknown>) => void run(act).then((ok) => ok && props.onDone?.());
  const unlock = () =>
    void run(async () => use((await api.unlock({ passphrase })).token)).then((ok) => {
      setPassphrase("");
      if (ok) props.onDone?.();
    });
  const wide = !props.narrow;
  if (more && !types)
    return (
      <>
        <Buttons narrow={props.narrow}>
          {(phone || ways.device) && (
            <Button
              wide={wide}
              kind="solid"
              icon={Fingerprint}
              label={`Use ${deviceCheck()}`}
              disabled={busy}
              onPress={() =>
                open(async () => (phone ? confirmOnPhone(phone) : use(await unlockWithPasskey("device"))))
              }
            />
          )}
          {ways.key && (
            <Button
              wide={wide}
              kind={ways.device ? "light" : "solid"}
              label="Use a passkey"
              disabled={busy}
              onPress={() => open(async () => use(await unlockWithPasskey("key")))}
            />
          )}
          <Button wide={wide} kind="quiet" label="Use your passphrase" onPress={() => setTypes(true)} />
        </Buttons>
        <ErrorText marked text={error} />
        {props.note && (
          <T size={13} muted>
            {props.note}
          </T>
        )}
      </>
    );
  return (
    <>
      <Field
        label="Passphrase"
        secureTextEntry
        autoFocus={props.focus}
        value={passphrase}
        onChangeText={(text) => {
          setTypes(true);
          setPassphrase(text);
        }}
        onSubmitEditing={() => passphrase && unlock()}
      />
      <ErrorText marked text={error} />
      <Buttons narrow={props.narrow}>
        <Button wide={wide} kind="solid" label="Unlock" disabled={busy || !passphrase} onPress={unlock} />
        {more && (
          <Button
            wide={wide}
            kind="quiet"
            label="Back"
            hint="Back to the other ways"
            onPress={() => setTypes(false)}
          />
        )}
      </Buttons>
    </>
  );
}

const Buttons = (props: { narrow?: boolean; children: ReactNode }) =>
  props.narrow ? <Row>{props.children}</Row> : props.children;

/** A number of minutes in words. */
export const minutesText = (n: number) => (n === 60 ? "1 hour" : n === 1 ? "1 minute" : `${n} minutes`);

/** How long the hidden chats stay open: "for 5 minutes", or until something happens. */
export const openTime = (minutes: number) =>
  minutes > 0
    ? `for ${minutesText(minutes)}`
    : minutes === 0
      ? "until you leave Tutti"
      : "until you lock them";

export function UnlockSheet(props: {
  minutes: number;
  title?: string;
  /** Tells what the unlock shows. */
  note?: string;
  onDone?: () => void;
  onClose: () => void;
}) {
  const { title = "Show hidden chats", note = "They appear in your chat list, with the other chats." } =
    props;
  return (
    <Sheet title={title} width={420} onClose={props.onClose}>
      <View style={{ gap: 6 }}>
        <T>{note}</T>
        <T size={14} muted>
          {props.minutes > 0
            ? `They lock again after ${minutesText(props.minutes)}, or when you close Tutti.`
            : `They stay visible ${openTime(props.minutes)}.`}
        </T>
      </View>
      <UnlockForm
        focus
        note="Works with Touch ID, Face ID, Windows Hello and Android. Tutti never sees your face or your fingerprint."
        onDone={() => {
          props.onClose();
          props.onDone?.();
        }}
      />
    </Sheet>
  );
}
