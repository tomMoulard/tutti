import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Model, ModelSchema } from "./gen/tutti/v1/tutti_pb";
import { Check } from "./icons";
import { useTheme } from "./theme";
import { Button, Card, ErrorText, Field, ListRow, Row, Section, Sheet, T } from "./ui";

/** The models of the user. All the screens share this list. */
export function useModels() {
  const { data } = useLive("models", [ChangeKind.TOOLS], () => api.listModels({}));
  return { models: data?.models ?? [], known: Boolean(data), inUse: data?.models.find((m) => m.inUse) };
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
    baseUrl: "http://localhost:11434/v1",
    model: "",
    subtitle: "Runs on your computer, for example with Ollama",
    action: "Set up",
  },
];

const isLocal = (m: Model) => /^https?:\/\/(localhost|127\.|\[::1\])/.test(m.baseUrl);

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

export function Models() {
  const t = useTheme();
  const { models, known } = useModels();
  const [edit, setEdit] = useState<Model>();
  const { run, error } = useAction();
  const rest = presets.filter((p) => !models.some((m) => m.baseUrl === p.baseUrl));
  return (
    <Section
      title="Model"
      note="The model reads the messages that you allow. Tutti sends messages to it only when you ask for it, when you turn on a workflow, or when you permit the assistant."
    >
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
        <ListRow
          title="A different model"
          subtitle="Each address with the OpenAI chat format"
          right={
            <Button label="Add" hint="Add a different model" onPress={() => setEdit(create(ModelSchema))} />
          }
        />
      </Card>
      {edit && <ModelSheet start={edit} onClose={() => setEdit(undefined)} />}
    </Section>
  );
}

function ModelSheet(props: { start: Model; onClose: () => void }) {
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
    return model?.id ?? "";
  };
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
      />
      <Field
        label="Model"
        placeholder="The name of the model at this endpoint"
        autoCapitalize="none"
        value={m.model}
        onChangeText={(model) => set({ model })}
      />
      <Field
        label="API key"
        placeholder={
          m.hasApiKey && !moved ? "Saved. Enter a new key to change it." : "Optional for a local model"
        }
        secureTextEntry
        value={key}
        onChangeText={setKey}
      />
      {moved && !key && (
        <T size={14} muted>
          The address is new, so Tutti forgets the old key. Enter the key again.
        </T>
      )}
      <ErrorText text={error} />
      {answer !== "" && <T size={14}>Saved. The model answers: {answer}</T>}
      <Row>
        <Button
          kind="solid"
          label="Save the model"
          disabled={busy || !m.baseUrl.trim() || !m.model.trim()}
          onPress={() => void run(save).then((ok) => ok && props.onClose())}
        />
        <Button
          label={busy ? "Please wait" : "Save and test"}
          disabled={busy || !m.baseUrl.trim() || !m.model.trim()}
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
