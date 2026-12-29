import { useState } from "react";
import { api, setUnlockToken, useAction, useLive } from "./api";
import { ChangeKind } from "./gen/tutti/v1/tutti_pb";
import { canUsePasskeys, needsLocalhost, unlockWithPasskey } from "./passkeys";
import { confirmOnPhone, shell } from "./shell";
import { Button, ErrorText, Field, Sheet, T } from "./ui";

/** Hides the chats again. The token must go even if the hub does not answer. */
export function lockNow() {
  const forget = () => setUnlockToken("");
  void api.lock({}).then(forget, forget);
}

/** Asks for the passphrase, or for a passkey. */
export function UnlockForm(props: {
  onDone?: () => void;
  focus?: boolean;
  /** Opens the locked screen only. The hidden chats stay hidden. */
  screen?: boolean;
  passphraseOnly?: boolean;
}) {
  const [passphrase, setPassphrase] = useState("");
  const { run, error, busy } = useAction();
  const { data } = useLive("passkeys", [ChangeKind.DIRECTORY], () => api.listPasskeys({}));
  const app = shell();
  const phone = props.screen && !props.passphraseOnly && app?.confirm ? app : undefined;
  const use = (token: string) => {
    if (!props.screen) setUnlockToken(token);
  };
  const passkey =
    !phone &&
    !props.passphraseOnly &&
    canUsePasskeys() &&
    !needsLocalhost() &&
    (data?.passkeys.length ?? 0) > 0;
  const unlock = () =>
    void run(async () => use((await api.unlock({ passphrase })).token)).then((ok) => {
      setPassphrase("");
      if (ok) props.onDone?.();
    });
  return (
    <>
      <Field
        label="Passphrase"
        secureTextEntry
        autoFocus={props.focus}
        value={passphrase}
        onChangeText={setPassphrase}
        onSubmitEditing={() => passphrase && unlock()}
      />
      <ErrorText text={error} />
      <Button wide kind="solid" label="Unlock" disabled={busy || !passphrase} onPress={unlock} />
      {phone && (
        <Button
          wide
          label="Use your face, finger, or PIN"
          disabled={busy}
          onPress={() => void run(() => confirmOnPhone(phone)).then((ok) => ok && props.onDone?.())}
        />
      )}
      {passkey && (
        <Button
          wide
          label="Use your face, finger, or PIN"
          disabled={busy}
          onPress={() =>
            void run(async () => use(await unlockWithPasskey())).then((ok) => ok && props.onDone?.())
          }
        />
      )}
    </>
  );
}

export function UnlockSheet(props: { minutes: number; onClose: () => void }) {
  return (
    <Sheet title="Show hidden chats" onClose={props.onClose}>
      <T>
        They appear in your chat list, with the other chats. They lock again after {props.minutes} min without
        activity, or when you close Tutti.
      </T>
      <UnlockForm focus onDone={props.onClose} />
    </Sheet>
  );
}
