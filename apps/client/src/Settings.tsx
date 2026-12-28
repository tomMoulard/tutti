import { fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { useEffect, useState } from "react";
import { Pressable, View } from "react-native";
import { Accounts } from "./Accounts";
import { type ActionInfo, keysOf, keysOfEvent } from "./actions";
import { api, setUnlockToken, useAction, useLive } from "./api";
import {
  ChangeKind,
  ChatAction,
  Density,
  type GetSettingsResponse,
  MessageAction,
  type Settings,
  SettingsSchema,
  TextSize,
  Theme,
} from "./gen/tutti/v1/tutti_pb";
import { Keys } from "./Palette";
import { People } from "./People";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";
import { Button, Card, ErrorText, Field, Glyph, Row, Section, Segments, Sheet, SwitchRow, T } from "./ui";

export type Tab = "accounts" | "look" | "gestures" | "keys" | "people" | "privacy" | "expert";
type Set = (change: Partial<Omit<Settings, "$typeName" | "$unknown">>) => void;

export function SettingsSheet(props: {
  current: GetSettingsResponse;
  actions: ActionInfo[];
  tab?: Tab;
  onClose: () => void;
}) {
  const [tab, setTab] = useState<Tab>(props.tab ?? "look");
  const { run, error } = useAction();
  const s = props.current.settings;
  if (!s) return null;
  const set: Set = (change) => void run(() => api.updateSettings({ settings: { ...s, ...change } }));
  return (
    <Sheet title="Settings" onClose={props.onClose}>
      <Segments
        wrap
        value={tab}
        onChange={setTab}
        options={[
          { label: "Accounts", value: "accounts" },
          { label: "Look", value: "look" },
          { label: "Touch", value: "gestures" },
          { label: "Keys", value: "keys" },
          { label: "People", value: "people" },
          { label: "Privacy", value: "privacy" },
          { label: "Expert", value: "expert" },
        ]}
      />
      <ErrorText text={error} />
      {tab === "accounts" && <Accounts />}
      {tab === "look" && <Look settings={s} set={set} />}
      {tab === "gestures" && <Gestures settings={s} set={set} />}
      {tab === "keys" && <Shortcuts settings={s} actions={props.actions} set={set} />}
      {tab === "people" && <People />}
      {tab === "privacy" && (
        <>
          <Section title="Chat list">
            <Card>
              <SwitchRow
                title="Hide message previews"
                subtitle="The list shows the networks in place of the last message"
                on={s.hidePreviews}
                onChange={(hidePreviews) => set({ hidePreviews })}
              />
            </Card>
          </Section>
          <HiddenChats current={props.current} onAutoLock={(autoLockMinutes) => set({ autoLockMinutes })} />
        </>
      )}
      {tab === "expert" && (
        <>
          <Llm />
          <AsText settings={s} />
        </>
      )}
    </Sheet>
  );
}

function Look(props: { settings: Settings; set: Set }) {
  const { settings: s, set } = props;
  return (
    <>
      <Section title="Appearance">
        <Card padded>
          <Segments
            value={s.theme}
            onChange={(theme) => set({ theme })}
            options={[
              { label: "Same as device", value: Theme.UNSPECIFIED },
              { label: "Light", value: Theme.LIGHT },
              { label: "Dark", value: Theme.DARK },
            ]}
          />
          <Segments
            value={s.textSize}
            onChange={(textSize) => set({ textSize })}
            options={[
              { label: "Small text", value: TextSize.SMALL },
              { label: "Medium text", value: TextSize.UNSPECIFIED },
              { label: "Large text", value: TextSize.LARGE },
            ]}
          />
          <Segments
            value={s.density}
            onChange={(density) => set({ density })}
            options={[
              { label: "Comfortable", value: Density.UNSPECIFIED },
              { label: "Compact", value: Density.COMPACT },
            ]}
          />
        </Card>
      </Section>
      <Section title="Writing">
        <Card>
          <SwitchRow
            title="Enter key sends"
            subtitle="Press Shift and Enter for a new line"
            on={s.enterIsSend}
            onChange={(enterIsSend) => set({ enterIsSend })}
          />
        </Card>
      </Section>
    </>
  );
}

const chatActions = [
  { label: "Nothing", value: ChatAction.NONE },
  { label: "Pin", value: ChatAction.PIN },
  { label: "Archive", value: ChatAction.ARCHIVE },
  { label: "Hide", value: ChatAction.HIDE },
];
const messageActions = [
  { label: "Nothing", value: MessageAction.NONE },
  { label: "Quote", value: MessageAction.QUOTE },
  { label: "Copy", value: MessageAction.COPY },
  { label: "Topic", value: MessageAction.TOPIC },
];

function Gestures(props: { settings: Settings; set: Set }) {
  const { settings: s, set } = props;
  const now = usePrefs();
  return (
    <>
      <Section title="On a chat in the list" note="With a mouse, hold the button and move to the side.">
        <Card padded>
          <Choice
            title="Swipe right"
            options={chatActions}
            value={now.swipeRight}
            onChange={(v) => set({ chatSwipeRight: v })}
          />
          <Choice
            title="Swipe left"
            options={chatActions}
            value={now.swipeLeft}
            onChange={(v) => set({ chatSwipeLeft: v })}
          />
        </Card>
      </Section>
      <Section title="On a message" note="A swipe on a message needs a touch screen.">
        <Card padded>
          <Choice
            title="Swipe right"
            name="Message swipe right"
            options={messageActions}
            value={now.messageSwipe}
            onChange={(v) => set({ messageSwipe: v })}
          />
          <Choice
            title="Double tap"
            options={messageActions}
            value={now.doubleTap}
            onChange={(v) => set({ messageDoubleTap: v })}
          />
        </Card>
      </Section>
      <Section title="On the message field">
        <Card>
          <SwitchRow
            title="Swipe to change the network"
            subtitle="Look at the color before you send"
            on={s.composerSwipe}
            onChange={(composerSwipe) => set({ composerSwipe })}
          />
        </Card>
      </Section>
    </>
  );
}

function Choice<V>(props: {
  title: string;
  /** Read by a screen reader when the title alone is not clear. */
  name?: string;
  options: { label: string; value: V }[];
  value: V;
  onChange: (v: V) => void;
}) {
  return (
    <View role="group" aria-label={props.name ?? props.title} style={{ gap: 6 }}>
      <T size={13} weight="medium" muted>
        {props.title}
      </T>
      <Segments options={props.options} value={props.value} onChange={props.onChange} />
    </View>
  );
}

function Shortcuts(props: { settings: Settings; actions: ActionInfo[]; set: Set }) {
  const t = useTheme();
  const { settings: s, actions, set } = props;
  const [recording, setRecording] = useState<string>();
  const [problem, setProblem] = useState("");
  const { shortcuts } = s;
  // The effect reads the latest values without a new listener for each render.
  const save = (id: string, keys: string) => {
    const other = actions.find((a) => a.id !== id && keys && keysOf(a, shortcuts) === keys);
    setRecording(undefined);
    if (other) return setProblem(`"${other.label}" uses these keys. Change or remove them first.`);
    setProblem("");
    const next = { ...shortcuts, [id]: keys };
    if (actions.find((a) => a.id === id)?.keys === keys) delete next[id];
    set({ shortcuts: next });
  };
  useEffect(() => {
    if (!recording) return;
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      const keys = keysOfEvent(e);
      if (keys === "escape") setRecording(undefined);
      else if (keys) save(recording, keys === "backspace" || keys === "delete" ? "" : keys);
    };
    document.addEventListener("keydown", onKey, true);
    return () => document.removeEventListener("keydown", onKey, true);
  });
  return (
    <Section
      title="Keyboard shortcuts"
      note="Select an action, then press the new keys. Press Backspace to remove the shortcut, or Escape to keep it."
    >
      <ErrorText text={problem} />
      <Card>
        {actions.map((a) => {
          const keys = keysOf(a, shortcuts);
          return (
            <Pressable
              key={a.id}
              role="button"
              aria-label={`Change the keys of ${a.label}`}
              aria-pressed={recording === a.id}
              onPress={() => setRecording(a.id)}
              style={({ hovered }: { pressed: boolean; hovered?: boolean }) => ({
                flexDirection: "row",
                alignItems: "center",
                gap: 10,
                minHeight: 44,
                paddingHorizontal: 14,
                backgroundColor: recording === a.id ? t.raised : hovered ? t.hover : "transparent",
              })}
            >
              {a.network && <Glyph network={a.network} size={15} />}
              <View style={{ flex: 1, minWidth: 0 }}>
                <T size={14} lines={1}>
                  {a.label}
                </T>
              </View>
              {recording === a.id ? (
                <T size={13} weight="semibold">
                  Press the keys
                </T>
              ) : keys ? (
                <Keys keys={keys} />
              ) : (
                <T size={13} muted>
                  None
                </T>
              )}
            </Pressable>
          );
        })}
      </Card>
      {Object.keys(shortcuts).length > 0 && (
        <Button label="Use the default keys" onPress={() => set({ shortcuts: {} })} />
      )}
    </Section>
  );
}

/** All the options as text, to copy to another computer or to keep in a file. */
function AsText(props: { settings: Settings }) {
  const saved = toJsonString(SettingsSchema, props.settings, { prettySpaces: 2, alwaysEmitImplicit: true });
  const [text, setText] = useState<string>();
  const { run, error, busy } = useAction();
  const changed = text !== undefined && text !== saved;
  return (
    <Section
      title="Configuration as text"
      note="These are all the options, without the passphrase and the API key."
    >
      <Card padded>
        <Field
          label="Configuration"
          hideLabel
          multiline
          spellCheck={false}
          autoCapitalize="none"
          value={text ?? saved}
          onChangeText={setText}
          style={{ fontFamily: "monospace", fontSize: 12, maxHeight: 260 }}
        />
        <Row>
          <Button
            kind="solid"
            label="Apply"
            disabled={busy || !changed}
            onPress={() =>
              void run(async () => {
                const settings = fromJsonString(SettingsSchema, text ?? saved);
                await api.updateSettings({ settings: settings });
              }).then((ok) => ok && setText(undefined))
            }
          />
          {changed && <Button kind="quiet" label="Cancel" onPress={() => setText(undefined)} />}
        </Row>
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}

function HiddenChats(props: { current: GetSettingsResponse; onAutoLock: (minutes: number) => void }) {
  const { hasPassphrase, unlocked, settings } = props.current;
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const { run, error, busy } = useAction();
  return (
    <Section
      title="Hidden chats"
      note="A hidden chat disappears until you enter the passphrase. If you forget the passphrase, the app cannot show the chat again."
    >
      <Card padded>
        {hasPassphrase && !unlocked && (
          <Row>
            <Field
              label="Passphrase"
              hideLabel
              placeholder="Passphrase"
              secureTextEntry
              value={passphrase}
              onChangeText={setPassphrase}
            />
            <Button
              label="Unlock"
              disabled={busy || !passphrase}
              onPress={() =>
                void run(async () => setUnlockToken((await api.unlock({ passphrase })).token)).then(() =>
                  setPassphrase(""),
                )
              }
            />
          </Row>
        )}
        {unlocked && (
          <Button
            label="Lock now"
            onPress={() => void run(() => api.lock({})).then(() => setUnlockToken(""))}
          />
        )}
        {hasPassphrase && (
          <View style={{ gap: 6 }}>
            <T size={13} weight="medium" muted>
              Lock after
            </T>
            <Segments
              value={settings?.autoLockMinutes ?? 0}
              onChange={props.onAutoLock}
              options={[1, 5, 15, 60].map((m) => ({ label: `${m} min`, value: m }))}
            />
          </View>
        )}
        <Row>
          {hasPassphrase && (
            <Field
              label="Current passphrase"
              hideLabel
              placeholder="Current passphrase"
              secureTextEntry
              value={current}
              onChangeText={setCurrent}
            />
          )}
          <Field
            label="New passphrase"
            hideLabel
            placeholder="New passphrase"
            secureTextEntry
            value={next}
            onChangeText={setNext}
          />
          <Button
            label={hasPassphrase ? "Change passphrase" : "Set passphrase"}
            disabled={busy || next.length < 6}
            onPress={() =>
              void run(() => api.setPassphrase({ current, new: next })).then((ok) => {
                if (!ok) return;
                setCurrent("");
                setNext("");
                setUnlockToken("");
              })
            }
          />
        </Row>
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}

function Llm() {
  const { data, reload } = useLive("llm", [ChangeKind.READY], () => api.getLlmSettings({}));
  const [url, setUrl] = useState<string>();
  const [model, setModel] = useState<string>();
  const [key, setKey] = useState("");
  const [saved, setSaved] = useState(false);
  const { run, error, busy } = useAction();
  const baseUrl = url ?? data?.baseUrl ?? "";
  const modelName = model ?? data?.model ?? "";
  return (
    <Section
      title="AI (LLM)"
      note="Use an endpoint with the OpenAI chat format. Tutti sends messages to it only when you analyze a chat or turn on a workflow."
    >
      <Card padded>
        <Field
          label="Endpoint"
          placeholder="https://api.example.com/v1"
          autoCapitalize="none"
          value={baseUrl}
          onChangeText={setUrl}
        />
        <Field label="Model" autoCapitalize="none" value={modelName} onChangeText={setModel} />
        <Field
          label="API key"
          placeholder={
            data?.hasApiKey ? "Saved. Enter a new key to change it." : "Optional for a local model"
          }
          secureTextEntry
          value={key}
          onChangeText={setKey}
        />
        <Button
          label="Save AI settings"
          disabled={busy || !baseUrl.trim() || !modelName.trim()}
          onPress={() =>
            void run(() => api.setLlmSettings({ baseUrl, model: modelName, apiKey: key })).then((ok) => {
              setSaved(ok);
              if (ok) setKey("");
              void reload();
            })
          }
        />
        {saved && !error && <T size={14}>Saved.</T>}
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}
