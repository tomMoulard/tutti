import { useState } from "react";
import { api, setUnlockToken, useAction } from "./api";
import { deviceCheck, unlockWithPasskey, useWays } from "./passkeys";
import { confirmOnPhone, shell } from "./shell";
import { Button, ErrorText, Field, Sheet, T } from "./ui";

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
  if (more && !types)
    return (
      <>
        {(phone || ways.device) && (
          <Button
            wide
            kind="solid"
            label={`Use ${deviceCheck()}`}
            disabled={busy}
            onPress={() =>
              open(async () => (phone ? confirmOnPhone(phone) : use(await unlockWithPasskey("device"))))
            }
          />
        )}
        {ways.key && (
          <Button
            wide
            kind={ways.device ? "light" : "solid"}
            label="Use a passkey"
            disabled={busy}
            onPress={() => open(async () => use(await unlockWithPasskey("key")))}
          />
        )}
        <Button wide kind="quiet" label="Use your passphrase" onPress={() => setTypes(true)} />
        <ErrorText text={error} />
        {props.note && (
          <T size={14} muted>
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
      <ErrorText text={error} />
      <Button wide kind="solid" label="Unlock" disabled={busy || !passphrase} onPress={unlock} />
      {more && (
        <Button
          wide
          kind="quiet"
          label="Back"
          hint="Back to the other ways"
          onPress={() => setTypes(false)}
        />
      )}
    </>
  );
}

export function UnlockSheet(props: {
  minutes: number;
  /** The title when a space asks for the unlock. */
  space?: string;
  onDone?: () => void;
  onClose: () => void;
}) {
  return (
    <Sheet title={props.space ?? "Show hidden chats"} onClose={props.onClose}>
      <T>
        {props.space
          ? "This also shows your hidden chats."
          : "They appear in your chat list, with the other chats."}
      </T>
      <T>
        They lock again after {props.minutes} {props.minutes === 1 ? "minute" : "minutes"}, or when you close
        Tutti.
      </T>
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
