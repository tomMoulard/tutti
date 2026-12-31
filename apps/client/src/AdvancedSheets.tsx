import { useState } from "react";
import { ScrollView, View } from "react-native";
import { api, baseUrl, useAction, useLive } from "./api";
import { CopyBox } from "./CopyBox";
import { mono } from "./fonts";
import type { Agent, Webhook } from "./gen/tutti/v1/tutti_pb";
import { Trash } from "./icons";
import {
  Button,
  Card,
  CodeField,
  ErrorText,
  Field,
  IconButton,
  ListRow,
  OptionRow,
  Row,
  Sheet,
  Switch,
  T,
} from "./kit";
import { changeSettings } from "./prefs";
import { dayTime } from "./time";

export function webhooksText(webhooks: Webhook[]): string {
  const active = webhooks.filter((w) => !w.off).length;
  return webhooks.length === 0 ? "None" : `${active} active`;
}

const lastTry = (w: Webhook) =>
  !w.lastAt ? "Tutti did not use it yet" : `${w.lastError || "The last call worked"}, ${dayTime(w.lastAt)}`;

/** A field and its button, which make one more line of a list. */
function AddLine(props: {
  label: string;
  placeholder: string;
  button: string;
  busy: boolean;
  onAdd: (text: string) => Promise<boolean>;
}) {
  const [text, setText] = useState("");
  const add = () => void props.onAdd(text.trim()).then((ok) => ok && setText(""));
  const ready = text.trim() !== "" && !props.busy;
  return (
    <View style={{ flexDirection: "row", alignItems: "flex-end", gap: 8 }}>
      <Field
        label={props.label}
        placeholder={props.placeholder}
        autoCapitalize="none"
        value={text}
        onChangeText={setText}
        onSubmitEditing={() => ready && add()}
      />
      <Button label={props.button} height={46} disabled={!ready} onPress={add} />
    </View>
  );
}

/** A secret that the hub shows one time. */
const OneTime = (props: { name: string; note: string; text: string }) => (
  <View style={{ gap: 8 }}>
    <CopyBox name={props.name} text={props.text} />
    <T size={14}>{props.note}</T>
  </View>
);

/** What the sheets of the webhooks and of the agents share. */
type ListProps = { error?: string; onChange: () => Promise<void>; onClose: () => void };

/** Changes a line of a list, and loads the list again. */
function useChange(reload: () => Promise<void>) {
  const { run, error, busy } = useAction();
  const change = (act: () => Promise<unknown>) =>
    run(async () => {
      await act();
      await reload();
    });
  return { change, error, busy };
}

/** The addresses that Tutti calls. */
export function Webhooks(props: ListProps & { webhooks: Webhook[] }) {
  const { change, error, busy } = useChange(props.onChange);
  const [secret, setSecret] = useState("");
  return (
    <Sheet title="Webhooks" onClose={props.onClose} width={560}>
      <T size={14} muted>
        Tutti calls each address when a message arrives, and when a message was not sent. The call has the
        IDs, but no text and no name. A hidden chat makes no call.
      </T>
      {props.webhooks.length > 0 && (
        <Card>
          {props.webhooks.map((w) => (
            <OptionRow key={w.id} title={w.url} subtitle={lastTry(w)}>
              <Row wrap={false}>
                <Switch
                  label={w.url}
                  on={!w.off}
                  onChange={(on) => void change(() => api.saveWebhook({ webhook: { ...w, off: !on } }))}
                />
                <IconButton
                  label={`Delete ${w.url}`}
                  icon={Trash}
                  onPress={() => void change(() => api.deleteWebhook({ webhookId: w.id }))}
                />
              </Row>
            </OptionRow>
          ))}
        </Card>
      )}
      {secret !== "" && (
        <OneTime
          name="Secret of the webhook"
          text={secret}
          note="Copy this secret now, because Tutti shows it one time. Your program checks the signature of each call with it."
        />
      )}
      <AddLine
        label="Address"
        placeholder="https://example.com/tutti"
        button="Add"
        busy={busy}
        onAdd={(url) =>
          change(async () => {
            const res = await api.saveWebhook({ webhook: { url } });
            setSecret(res.secret);
          })
        }
      />
      <ErrorText text={error || props.error} />
    </Sheet>
  );
}

/** The agents that can ask the MCP server, each with its own token. */
export function Agents(props: ListProps & { agents: Agent[] }) {
  const { change, error, busy } = useChange(props.onChange);
  const [token, setToken] = useState("");
  return (
    <Sheet title="Agents" onClose={props.onClose} width={560}>
      <T size={14} muted>
        An agent reads only the chats that your assistant can read, and never a hidden chat. It sends nothing:
        each message that it writes waits for you in Workflows.
      </T>
      <CopyBox name="Address of the MCP server" text={`${baseUrl}/mcp`} />
      {props.agents.length > 0 && (
        <Card>
          {props.agents.map((a) => (
            <ListRow
              key={a.id}
              title={a.name}
              subtitle={a.seenAt ? `Last question ${dayTime(a.seenAt)}` : "It did not ask yet"}
              right={
                <Button
                  kind="quiet"
                  danger
                  small
                  label="Remove"
                  hint={`Remove ${a.name}`}
                  onPress={() => void change(() => api.removeAgent({ agentId: a.id }))}
                />
              }
            />
          ))}
        </Card>
      )}
      {token !== "" && (
        <OneTime
          name="Token of the agent"
          text={token}
          note="Copy this token now, because Tutti shows it one time. The agent sends it as a bearer token."
        />
      )}
      <AddLine
        label="Name"
        placeholder="Claude"
        button="Add"
        busy={busy}
        onAdd={(name) =>
          change(async () => {
            const res = await api.addAgent({ name });
            setToken(res.token);
          })
        }
      />
      <ErrorText text={error || props.error} />
    </Sheet>
  );
}

/** The CSS of the user, for the page of Tutti on each device. */
export function OwnCSS(props: { css: string; onClose: () => void }) {
  const [css, setCss] = useState(props.css);
  const { run, error, busy } = useAction();
  const save = () => run(() => changeSettings(() => ({ css }))).then((ok) => ok && props.onClose());
  return (
    <Sheet title="Your own CSS" onClose={props.onClose} width={720}>
      <CodeField
        label="CSS"
        title="tutti.css"
        lines={14}
        value={css}
        onChangeText={setCss}
        buttons={
          <Button
            kind="solid"
            small
            label="Save"
            disabled={busy || css === props.css}
            onPress={() => void save()}
          />
        }
      />
      <ErrorText text={error} />
      <T size={14} muted>
        It changes the look on all your devices, and cannot load a file. If you cannot use Tutti with it, open
        the address with ?plain at its end.
      </T>
    </Sheet>
  );
}

/** The last lines of the log of the hub. */
export function Logs(props: { onClose: () => void }) {
  const { data, error } = useLive("logs", [], (hub) => hub.listLogs({}));
  return (
    <Sheet title="Logs" onClose={props.onClose} width={820}>
      <T size={14} muted>
        The newest lines since Tutti started. Tutti removes quoted text, email addresses, and phone numbers.
      </T>
      <ErrorText text={error} />
      <ScrollView role="log" aria-label="Lines of the log" style={{ maxHeight: 480 }}>
        {data?.lines.map((l, i) => (
          <T
            key={i}
            size={13}
            danger={l.level === "ERROR"}
            muted={l.level === "INFO"}
            style={{ fontFamily: mono, paddingVertical: 4 }}
          >
            {`${dayTime(l.at)}  ${l.level}  ${l.text}`}
          </T>
        ))}
      </ScrollView>
    </Sheet>
  );
}
