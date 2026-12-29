import { useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import type { Network } from "./gen/tutti/v1/tutti_pb";
import { accountName, targetId } from "./targets";
import { Card, Column, ErrorText, Field, Header, ListRow, Net, Page, Section, T } from "./ui";

/** The text can be a phone number, with or without its country code. */
export const isNumber = (text: string) => /^[+(\d][\d\s().-]{5,}$/.test(text.trim());

/** The country of this device, for a number without its country code. */
const region = () => new Intl.Locale(navigator.language).maximize().region ?? "";

/** Starts a chat with a phone number. Nothing leaves before the first message. */
export function NewChatPage(props: {
  networks: Network[];
  number: string;
  onBack: () => void;
  onOpen: (personId: string, target: string) => void;
}) {
  const [phone, setPhone] = useState(props.number);
  const { run, error, busy } = useAction();
  const rows = props.networks
    .filter((n) => n.canFindNumbers)
    .flatMap((n) => n.accounts.map((a) => ({ network: n, accountId: a.id, from: accountName(n, a.id) })));
  const start = (network: Network, accountId: string) =>
    void run(async () => {
      const r = await api.startChat({ phone, network: network.id, accountId, region: region() });
      props.onOpen(r.personId, targetId(network, r.accountId));
    });
  return (
    <View style={{ flex: 1 }}>
      <Header title="New chat" onBack={props.onBack} />
      <Page>
        <Column>
          <Field
            label="Phone number"
            placeholder="+33 6 12 34 56 78"
            keyboardType="phone-pad"
            autoComplete="off"
            autoFocus
            value={phone}
            onChangeText={setPhone}
          />
          {rows.length === 0 ? (
            <T muted>
              No connected network finds a person by the phone number. Connect WhatsApp, Signal, SMS, or
              Telegram in the settings.
            </T>
          ) : (
            <Section
              title="Write with"
              note={busy ? "Tutti looks for this number." : "This opens the chat. It sends nothing."}
            >
              <Card>
                {rows.map(({ network: n, accountId, from }) => (
                  <ListRow
                    key={accountId}
                    left={<Net network={n.id} />}
                    title={n.label}
                    subtitle={from && `From ${from}`}
                    hint={`Write with ${n.label}${from && `, from ${from}`}`}
                    opens
                    onPress={() => !busy && start(n, accountId)}
                  />
                ))}
              </Card>
            </Section>
          )}
          <ErrorText text={error} />
        </Column>
      </Page>
    </View>
  );
}
