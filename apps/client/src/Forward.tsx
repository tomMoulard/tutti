import { useState } from "react";
import { Pressable, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { aboutMessage, FileLine } from "./files";
import { ChangeKind, type Chat, type Message, type Network } from "./gen/tutti/v1/tutti_pb";
import { Search, Send } from "./icons";
import { placeWords } from "./place";
import { chatKey, usePrefs } from "./prefs";
import { useTheme } from "./theme";
import {
  Avatar,
  Button,
  Card,
  CheckBox,
  ErrorText,
  Field,
  IconButton,
  Net,
  OptionRow,
  Segments,
  Select,
  Sheet,
  SwitchRow,
  T,
} from "./ui";

/** The networks of a chat that can carry what the user sends. */
export const carriers = (c: Chat, networks: Network[], files: boolean) =>
  c.networks.filter((id) => networks.some((n) => n.id === id && (!files || n.canSendFiles)));

/** The search of a sheet that asks for a chat. Without a search, it offers the last chats. */
export function useChatSearch(chats: Chat[]) {
  const [search, setSearch] = useState("");
  const words = search.trim().toLowerCase();
  const shown = chats
    .filter((c) => (words ? c.title.toLowerCase().includes(words) : c.lastAt))
    .slice(0, words ? 20 : 8);
  const field = (
    <Field
      label="Find a person or a team"
      hideLabel
      icon={Search}
      placeholder="Search people and teams"
      value={search}
      onChangeText={setSearch}
    />
  );
  return { shown, field };
}

/** Sends a copy of one message or more to other chats. */
export function ForwardSheet(props: {
  messages: Message[];
  networks: Network[];
  onClose: () => void;
  onSent?: () => void;
}) {
  const t = useTheme();
  const { messages, networks } = props;
  // The messages of the start. The chat can change below the sheet.
  const [all] = useState(messages);
  const others = [...new Set(all.filter((m) => !m.fromMe).map((m) => m.senderName))];
  const { data } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
  // The network of each selected chat. A team has an empty text.
  const [to, setTo] = useState<Record<string, string>>({});
  const { forwardSilent, askForward } = usePrefs();
  // Undefined until the user answers.
  const [sayAuthor, setSayAuthor] = useState(
    others.length > 0 && askForward ? undefined : others.length > 0 && !forwardSilent,
  );
  const [comment, setComment] = useState("");
  const [clientId] = useState(() => `forward-${all[0]?.id}-${Date.now().toString(36)}`);
  // The row below the mouse. The gray covers its network button too.
  const [over, setOver] = useState("");
  const { run, error, busy } = useAction();
  const files = all.some((m) => m.attachments.length > 0);
  const label = (id: string) => networks.find((n) => n.id === id)?.label ?? id;
  const usable = (c: Chat) => carriers(c, networks, files);
  const chats = data?.chats ?? [];
  const { shown, field } = useChatSearch(chats);
  const chosen = chats.filter((c) => to[chatKey(c)] !== undefined);
  // A chat that the user selected stays visible during a search.
  const rows = [...chosen, ...shown.filter((c) => to[chatKey(c)] === undefined)];
  const place = (c: Chat) => {
    const network = to[chatKey(c)];
    return network ? `${c.title} by ${label(network)}` : c.title;
  };
  const toggle = (c: Chat) => {
    const next = { ...to };
    if (next[chatKey(c)] !== undefined) delete next[chatKey(c)];
    else if (c.target.case === "teamId") next[chatKey(c)] = "";
    else {
      const can = usable(c);
      next[chatKey(c)] = can.includes(c.lastNetwork) ? c.lastNetwork : (can[0] ?? "");
    }
    setTo(next);
  };
  const secret = /hidden chat: confirm/.test(error);
  const send = (fromHidden = false) =>
    void run(() =>
      api.forwardMessage({
        messageId: all[0]?.id,
        moreMessageIds: all.slice(1).map((m) => m.id),
        sayAuthor,
        fromHidden,
        comment: comment.trim(),
        clientId,
        targets: chosen.map((c) =>
          c.target.case === "teamId"
            ? { teamId: c.target.value }
            : { personId: c.target.value, network: to[chatKey(c)] },
        ),
      }),
    ).then((ok) => {
      if (!ok) return;
      props.onSent?.();
      props.onClose();
    });
  const count = chosen.length === 1 ? "1 chat" : `${chosen.length} chats`;
  return (
    <Sheet
      title="Forward"
      width={500}
      onClose={props.onClose}
      footer={
        <View style={{ gap: 8 }}>
          {secret ? (
            <View role="alert" style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
              <T size={14} style={{ flex: 1 }}>
                This comes from a hidden chat. The copy is not hidden.
              </T>
              <Button label="Forward anyway" disabled={busy} onPress={() => send(true)} />
            </View>
          ) : (
            <ErrorText text={error} />
          )}
          <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
            <View style={{ flex: 1, minWidth: 0 }}>
              <T size={14} weight="medium">
                {chosen.length === 0
                  ? "Select one chat or more"
                  : sayAuthor === undefined
                    ? "Answer the question about the author"
                    : `Forward to ${count}`}
              </T>
              <T size={13} muted lines={2}>
                {chosen.map(place).join(", ")}
              </T>
            </View>
            <IconButton
              solid
              round
              label={all.length > 1 ? "Forward the messages" : "Forward the message"}
              icon={Send}
              disabled={busy || chosen.length === 0 || sayAuthor === undefined}
              onPress={() => send()}
            />
          </View>
        </View>
      }
    >
      {all.slice(0, 3).map((m) => (
        <View key={m.id} style={{ backgroundColor: t.panel, borderRadius: t.radius, padding: 12, gap: 8 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
            {m.network !== "" && <Net network={m.network} />}
            <T size={13} muted>
              {aboutMessage(m).from}
            </T>
          </View>
          {m.attachments.slice(0, 3).map((a) => (
            <View
              key={a.id}
              style={{
                padding: 8,
                borderRadius: t.radius,
                borderWidth: 1,
                borderColor: t.line,
                backgroundColor: t.surface,
              }}
            >
              <FileLine file={a} />
            </View>
          ))}
          {m.attachments.length > 3 && (
            <T size={14} muted>
              And {m.attachments.length - 3} more files
            </T>
          )}
          {placeWords(m) && <T>{placeWords(m)}</T>}
          {m.body !== "" && <T lines={all.length > 1 ? 2 : 4}>{m.body}</T>}
        </View>
      ))}
      {all.length > 3 && (
        <T size={14} muted>
          And {all.length - 3} more
        </T>
      )}
      {field}
      <Card>
        {rows.map((c) => {
          const key = chatKey(c);
          const on = to[key] !== undefined;
          const person = c.target.case === "personId";
          const can = usable(c);
          const off = person && can.length === 0;
          return (
            <View
              key={key}
              onPointerEnter={(e) => e.nativeEvent.pointerType === "mouse" && setOver(key)}
              onPointerLeave={() => setOver("")}
              style={{
                flexDirection: "row",
                alignItems: "center",
                backgroundColor: off || !(on || over === key) ? "transparent" : t.soft,
              }}
            >
              <Pressable
                role="checkbox"
                aria-label={`${c.title}, ${c.networks.map(label).join(" and ")}`}
                aria-checked={on}
                disabled={off}
                onPress={() => toggle(c)}
                style={{
                  flex: 1,
                  minWidth: 0,
                  minHeight: 60,
                  flexDirection: "row",
                  alignItems: "center",
                  gap: 12,
                  paddingLeft: 14,
                  paddingRight: 8,
                  paddingVertical: 4,
                  opacity: off ? 0.6 : 1,
                }}
              >
                <CheckBox on={on} />
                <Avatar name={c.title} of={c.target} group={!person} size={40} />
                <View style={{ flex: 1, minWidth: 0 }}>
                  <T weight="medium" lines={1}>
                    {c.title}
                  </T>
                  <T size={13} muted lines={1}>
                    {off
                      ? `${c.networks.map(label).join(" and ")} cannot carry files`
                      : c.networks.map(label).join(", ")}
                  </T>
                </View>
              </Pressable>
              {on && person && (
                <View style={{ marginRight: 12 }}>
                  <Select
                    place
                    label={`Network for ${c.title}`}
                    value={to[key]}
                    onChange={(network) => setTo({ ...to, [key]: network ?? "" })}
                    options={can.map((n) => ({
                      label: label(n),
                      value: n as string | undefined,
                      network: n,
                    }))}
                  />
                </View>
              )}
            </View>
          );
        })}
      </Card>
      {others.length > 0 && (
        <Card>
          {askForward ? (
            <OptionRow title={`Say that ${others.join(" and ")} wrote it?`}>
              <Segments
                value={sayAuthor}
                onChange={setSayAuthor}
                options={[
                  { label: "Yes", value: true },
                  { label: "No", value: false },
                ]}
              />
            </OptionRow>
          ) : (
            <SwitchRow
              title={`Say that ${others.join(" and ")} wrote it`}
              subtitle="Off: it looks like your own message"
              on={sayAuthor === true}
              onChange={setSayAuthor}
            />
          )}
        </Card>
      )}
      <Field
        label="Add a message"
        hideLabel
        placeholder="Add a message"
        value={comment}
        onChangeText={setComment}
      />
    </Sheet>
  );
}
