import { useState } from "react";
import { api, setUnlockToken, useAction, useLive } from "./api";
import { ChangeKind, type GetSettingsResponse, TextSize, Theme } from "./gen/tutti/v1/tutti_pb";
import { Button, ErrorText, Field, Row, Section, Sheet, T } from "./ui";

export function SettingsSheet(props: { current: GetSettingsResponse; onClose: () => void }) {
  const { run, error } = useAction();
  const s = props.current.settings;
  if (!s) return null;
  const set = (change: {
    theme?: Theme;
    textSize?: TextSize;
    enterIsSend?: boolean;
    autoLockMinutes?: number;
  }) => void run(() => api.updateSettings({ settings: { ...s, ...change } }));
  const choice = <V extends number>(value: V, current: V, label: string, save: (v: V) => void) => (
    <Button key={label} label={label} selected={value === current} onPress={() => save(value)} />
  );
  return (
    <Sheet title="Settings" onClose={props.onClose}>
      <Section title="Appearance">
        <Row>
          {choice(Theme.UNSPECIFIED, s.theme, "Same as device", (theme) => set({ theme }))}
          {choice(Theme.LIGHT, s.theme, "Light", (theme) => set({ theme }))}
          {choice(Theme.DARK, s.theme, "Dark", (theme) => set({ theme }))}
        </Row>
        <Row>
          {choice(TextSize.SMALL, s.textSize, "Small text", (textSize) => set({ textSize }))}
          {choice(TextSize.UNSPECIFIED, s.textSize, "Medium text", (textSize) => set({ textSize }))}
          {choice(TextSize.LARGE, s.textSize, "Large text", (textSize) => set({ textSize }))}
        </Row>
      </Section>
      <Section title="Chats">
        <Button
          label={s.enterIsSend ? "The Enter key sends: on" : "The Enter key sends: off"}
          selected={s.enterIsSend}
          onPress={() => set({ enterIsSend: !s.enterIsSend })}
        />
      </Section>
      <HiddenChats current={props.current} onAutoLock={(autoLockMinutes) => set({ autoLockMinutes })} />
      <Llm />
      <ErrorText text={error} />
    </Sheet>
  );
}

function HiddenChats(props: { current: GetSettingsResponse; onAutoLock: (minutes: number) => void }) {
  const { hasPassphrase, unlocked, settings } = props.current;
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [passphrase, setPassphrase] = useState("");
  const { run, error, busy } = useAction();
  return (
    <Section title="Hidden chats">
      <T size={14} muted>
        A hidden chat disappears until you enter the passphrase. If you forget the passphrase, the app cannot
        show the chat again.
      </T>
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
        <Row>
          <T size={14}>Lock after</T>
          {[1, 5, 15, 60].map((m) => (
            <Button
              key={m}
              label={`${m} min`}
              selected={settings?.autoLockMinutes === m}
              onPress={() => props.onAutoLock(m)}
            />
          ))}
        </Row>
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
    <Section title="AI (LLM)">
      <T size={14} muted>
        Use an endpoint with the OpenAI chat format. Tutti sends messages to it only when you analyze a chat
        or turn on a workflow.
      </T>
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
        placeholder={data?.hasApiKey ? "Saved. Enter a new key to change it." : "Optional for a local model"}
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
    </Section>
  );
}
