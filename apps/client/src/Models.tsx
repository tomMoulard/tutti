import { create } from "@bufbuild/protobuf";
import { useContext, useEffect, useState } from "react";
import { api, errorText, useAction, useLive } from "./api";
import { ChangeKind, type Model, ModelSchema } from "./gen/tutti/v1/tutti_pb";
import { Check } from "./icons";
import {
  Button,
  Card,
  ErrorText,
  Field,
  ListRow,
  OptionRow,
  Row,
  Section,
  Select,
  Sheet,
  SwitchRow,
  T,
} from "./kit";
import { LocalModelRow, useLocalModels } from "./LocalModel";
import { isStopped } from "./levels";
import { PrefsContext } from "./prefs";
import { useTheme } from "./theme";

/** The models of the user. All the screens share this list. */
export function useModels() {
  const { data } = useLive("models", [ChangeKind.TOOLS], (hub) => hub.listModels({}));
  return { models: data?.models ?? [], known: Boolean(data), inUse: data?.models.find((m) => m.inUse) };
}

/** Where Ollama answers, on the computer of the hub. */
const ollamaUrl = "http://localhost:11434/v1";

/** True when the buttons of the assistant can write a text. They work in every chat. */
export function useDrafts(): boolean {
  const stopped = isStopped(useContext(PrefsContext));
  const { inUse } = useModels();
  return !stopped && Boolean(inUse);
}

/** The usual choices. A model with the same address takes the place of one. */
const presets = [
  {
    name: "Claude",
    baseUrl: "https://api.anthropic.com/v1",
    model: "claude-opus-5-6",
    subtitle: "No key yet",
    action: "Add a key",
  },
  {
    name: "OpenAI",
    baseUrl: "https://api.openai.com/v1",
    model: "",
    subtitle: "No key yet",
    action: "Add a key",
  },
  {
    name: "Local model",
    baseUrl: ollamaUrl,
    model: "",
    subtitle: "Runs on your computer, for example with Ollama",
    action: "Set up",
  },
];

const isLocal = (m: Pick<Model, "baseUrl">) => /^https?:\/\/(localhost|127\.|\[::1\])/.test(m.baseUrl);

function about(m: Model): string {
  const key = m.keyEnd
    ? `Your key ends in ${m.keyEnd}`
    : m.hasApiKey
      ? "It has a key"
      : isLocal(m)
        ? "Runs on your computer"
        : "No key";
  return `${m.model}. ${key}.`;
}

/** onDrafts gets the choice of the user about the drafts, together with the first model. */
export function Models(props: { onDrafts?: (on: boolean) => void }) {
  const t = useTheme();
  const { models, known } = useModels();
  const [edit, setEdit] = useState<Model>();
  const { run, error } = useAction();
  const local = useLocalModels();
  // Without a download, the user enters the address of a program that has models.
  const downloads = local.data?.offered ? local.data : undefined;
  const rest = presets.filter(
    (p) => !models.some((m) => m.baseUrl === p.baseUrl) && !(downloads && p.baseUrl === ollamaUrl),
  );
  return (
    <Section title="Model" note="The model reads the messages you allow. Nothing else leaves Tutti.">
      <ErrorText text={error} />
      <Card>
        {models.map((m) => (
          <ListRow
            key={m.id}
            title={m.name}
            subtitle={about(m)}
            right={
              <Row gap={6} wrap={false}>
                {m.inUse ? (
                  <Row gap={6} wrap={false}>
                    <Check color={t.ink} />
                    <T size={14}>In use</T>
                  </Row>
                ) : (
                  <Button
                    label="Use"
                    hint={`Use ${m.name}`}
                    onPress={() => void run(() => api.useModel({ modelId: m.id }))}
                  />
                )}
                <Button kind="quiet" label="Change" hint={`Change ${m.name}`} onPress={() => setEdit(m)} />
              </Row>
            }
          />
        ))}
        {known &&
          (local.data || local.error) &&
          rest.map((p) => (
            <ListRow
              key={p.name}
              title={p.name}
              subtitle={p.subtitle}
              right={
                <Button
                  label={p.action}
                  hint={`${p.action} for ${p.name}`}
                  onPress={() =>
                    setEdit(create(ModelSchema, { name: p.name, baseUrl: p.baseUrl, model: p.model }))
                  }
                />
              }
            />
          ))}
        {downloads && (
          <LocalModelRow
            list={downloads}
            used={models.some((m) => downloads.models.some((x) => x.id === m.model) && isLocal(m))}
            reload={local.reload}
          />
        )}
        <ListRow
          title="A different model"
          subtitle="Each address with the OpenAI chat format"
          right={
            <Button label="Add" hint="Add a different model" onPress={() => setEdit(create(ModelSchema))} />
          }
        />
      </Card>
      {edit && (
        <ModelSheet
          start={edit}
          onDrafts={models.length === 0 ? props.onDrafts : undefined}
          onClose={() => setEdit(undefined)}
        />
      )}
    </Section>
  );
}

/** The models of an endpoint. The hub asks for them each time "ask" changes. */
function useEndpoint(modelId: string, ask: { baseUrl: string; apiKey: string } | undefined) {
  const [answer, setAnswer] = useState<{ ask: typeof ask; models: string[]; error: string }>();
  useEffect(() => {
    if (!ask) return;
    let old = false;
    const done = (models: string[], error: string) => !old && setAnswer({ ask, models, error });
    api.listEndpointModels({ ...ask, modelId }).then(
      (r) => done(r.models, ""),
      (e) => done([], errorText(e)),
    );
    return () => {
      old = true;
    };
  }, [ask, modelId]);
  const known = answer?.ask === ask ? answer : undefined;
  return { models: known?.models ?? [], error: known?.error ?? "", loading: Boolean(ask) && !known };
}

function ModelSheet(props: { start: Model; onDrafts?: (on: boolean) => void; onClose: () => void }) {
  // The question stays after "Save and test", when the model is not the first one now.
  const [onDrafts] = useState(() => props.onDrafts);
  const [drafts, setDrafts] = useState(false);
  const [m, setM] = useState(props.start);
  const [key, setKey] = useState("");
  const [answer, setAnswer] = useState("");
  const { run, error, busy } = useAction();
  const set = (change: Partial<Pick<Model, "name" | "baseUrl" | "model">>) => {
    setM({ ...m, ...change });
    setAnswer("");
  };
  const save = async () => {
    const { model } = await api.saveModel({ model: m, apiKey: key });
    if (model) setM(model); // A second "Save" must not add a second model.
    setKey("");
    onDrafts?.(drafts);
    return model?.id ?? "";
  };
  // The hub gets an address and a key only after the user leaves the field.
  // Without this, a part of an address can receive the key.
  const [ask, setAsk] = useState(() =>
    props.start.id || isLocal(props.start) ? { baseUrl: props.start.baseUrl, apiKey: "" } : undefined,
  );
  const endpoint = useEndpoint(props.start.id, ask);
  const look = () => {
    const baseUrl = m.baseUrl.trim();
    const complete = baseUrl && (key.trim() || m.hasApiKey || isLocal(m));
    if (complete && (ask?.baseUrl !== baseUrl || ask.apiKey !== key.trim())) {
      setAsk({ baseUrl, apiKey: key.trim() });
    }
  };
  const listed = endpoint.models.includes(m.model);
  const ready = m.baseUrl.trim() && m.model.trim() && (listed || m.id || endpoint.models.length === 0);
  const moved = m.hasApiKey && m.baseUrl !== props.start.baseUrl;
  return (
    <Sheet title={props.start.id ? `Change ${props.start.name}` : "Add a model"} onClose={props.onClose}>
      <Field label="Name" value={m.name} onChangeText={(name) => set({ name })} />
      <Field
        label="Endpoint"
        placeholder="https://api.example.com/v1"
        autoCapitalize="none"
        value={m.baseUrl}
        onChangeText={(baseUrl) => set({ baseUrl })}
        onBlur={look}
      />
      <Field
        label="API key"
        placeholder={
          m.hasApiKey && !moved ? "Saved. Enter a new key to change it." : "Optional for a local model"
        }
        secureTextEntry
        value={key}
        onChangeText={setKey}
        onBlur={look}
        onSubmitEditing={look}
      />
      {moved && !key && (
        <T size={14} muted>
          The address is new, so Tutti forgets the old key. Enter the key again.
        </T>
      )}
      {endpoint.models.length > 0 ? (
        <Card>
          <OptionRow title="Model" subtitle={`${endpoint.models.length} at this endpoint`}>
            <Select
              label="Model"
              value={m.model}
              onChange={(model) => set({ model })}
              options={[
                ...(listed ? [] : [{ label: m.id ? m.model : "Select a model", value: m.model }]),
                ...endpoint.models.map((x) => ({ label: x, value: x })),
              ]}
            />
          </OptionRow>
        </Card>
      ) : endpoint.error ? (
        <>
          <ErrorText text={`Tutti cannot get the list of models: ${endpoint.error}`} />
          <Field
            label="Model"
            placeholder="The name of the model at this endpoint"
            autoCapitalize="none"
            value={m.model}
            onChangeText={(model) => set({ model })}
          />
        </>
      ) : (
        <T size={14} muted>
          {endpoint.loading
            ? "Tutti gets the list of models."
            : "Enter the API key. Then Tutti gets the list of models."}
        </T>
      )}
      {onDrafts && (
        <Card>
          <SwitchRow
            title="Write a draft when a message arrives"
            subtitle={`${
              isLocal(m)
                ? "The model then reads each new message."
                : `Each new message then goes to ${m.name || "this model"}, and you pay for it.`
            } If this is off, it writes only when you press its button.`}
            on={drafts}
            onChange={setDrafts}
          />
        </Card>
      )}
      <ErrorText text={error} />
      {answer !== "" && <T size={14}>Saved. The model answers: {answer}</T>}
      <Row>
        <Button
          kind="solid"
          label="Save the model"
          disabled={busy || !ready}
          onPress={() => void run(save).then((ok) => ok && props.onClose())}
        />
        <Button
          label={busy ? "Please wait" : "Save and test"}
          disabled={busy || !ready}
          onPress={() =>
            void run(async () => setAnswer((await api.testModel({ modelId: await save() })).answer))
          }
        />
        {m.id !== "" && (
          <Button
            kind="danger"
            label="Delete"
            hint="Delete the model"
            disabled={busy}
            onPress={() =>
              void run(() => api.deleteModel({ modelId: m.id })).then((ok) => ok && props.onClose())
            }
          />
        )}
      </Row>
    </Sheet>
  );
}
