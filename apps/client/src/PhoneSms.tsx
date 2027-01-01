import { useEffect, useRef, useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { type Account, AccountState } from "./gen/tutti/v1/tutti_pb";
import { Check, Letter, Send, Server } from "./icons";
import { Button, Card, Column, ErrorText, FullScreen, Header, ListRow, Notice, Page, T } from "./kit";
import type { PhoneSms } from "./shell";
import { useTheme } from "./theme";

const title = "SMS on this phone";

/** 32 random bytes in hex letters. The hub knows this phone by them. */
const newSecret = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) => b.toString(16).padStart(2, "0")).join("");

/** Connects the SMS of the phone that shows this page. The app asks Android for the permission. */
export function PhoneSmsPage(props: {
  phone: PhoneSms;
  /** The name of the new account in Tutti. */
  accountName: string;
  /** The accounts of SMS. */
  accounts: Account[];
  onGoogle: () => void;
  onClose: () => void;
}) {
  const { phone, onClose } = props;
  const t = useTheme();
  const [step, setStep] = useState<"ask" | "denied" | "connect">("ask");
  const { run, error, busy } = useAction();
  const connect = () =>
    run(async () => {
      if (!(await phone.allow())) return setStep("denied");
      const secret = newSecret();
      await api.connectAccount({
        accountName: props.accountName,
        login: { case: "phoneSms", value: { secret, phone: phone.name } },
      });
      phone.start(secret);
      setStep("connect");
    });
  useReturn(() => {
    if (step === "denied" && phone.may()) void connect();
  });
  const google = (kind: "quiet" | "soft") => (
    <Button wide kind={kind} label="Use Google Messages instead" onPress={props.onGoogle} />
  );
  return (
    <FullScreen title={title} onClose={onClose}>
      <View style={{ flex: 1, backgroundColor: t.surface }}>
        <Header title={title} onBack={onClose} />
        <Page max={620}>
          <Column gap={24}>
            {step === "ask" && (
              <>
                <T>Tutti needs two permissions of this phone to carry SMS.</T>
                <Card>
                  <ListRow
                    whole
                    icon={Letter}
                    title="Read SMS"
                    subtitle="To show them in the chat with each person"
                  />
                  <ListRow
                    whole
                    icon={Send}
                    title="Send SMS"
                    subtitle="Only when you press send, with your phone plan"
                  />
                  <ListRow
                    whole
                    icon={Server}
                    title="Keep them on your Tutti server"
                    subtitle="So your other devices show them too"
                  />
                </Card>
                <Button wide kind="solid" label="Continue" disabled={busy} onPress={() => void connect()} />
                {google("quiet")}
              </>
            )}
            {step === "denied" && (
              <>
                <Notice
                  state="danger"
                  title="Tutti cannot read or send SMS"
                  text="Allow it in the Android settings, under Tutti, Permissions, SMS."
                />
                <Button wide kind="solid" label="Open the Android settings" onPress={phone.openSettings} />
                {google("soft")}
              </>
            )}
            {step === "connect" && (
              <>
                <Progress account={props.accounts.find((a) => a.address === phone.name)} />
                <Button wide kind="solid" label="Done" onPress={onClose} />
              </>
            )}
            <ErrorText text={error} />
          </Column>
        </Page>
      </View>
    </FullScreen>
  );
}

/** Tells if the first connection of the phone works. */
function Progress({ account }: { account?: Account }) {
  switch (account?.state) {
    case AccountState.CONNECTED:
      return <Notice icon={Check} title="SMS works on this phone" text="Old messages come next" />;
    case AccountState.FAILED:
      return <Notice state="danger" title="The server does not hear this phone" text={account.error} />;
    default:
      return <Notice state="busy" title="Connecting this phone" />;
  }
}

/** Calls back when the user returns from a different app, such as the settings of Android. */
function useReturn(callback: () => void) {
  const now = useRef(callback);
  now.current = callback;
  useEffect(() => {
    const look = () => document.visibilityState === "visible" && now.current();
    document.addEventListener("visibilitychange", look);
    return () => document.removeEventListener("visibilitychange", look);
  }, []);
}
