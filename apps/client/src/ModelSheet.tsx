import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useState } from "react";
import { Linking, View } from "react-native";
import { api, useAction } from "./api";
import type { ListLocalModelsResponse, Model } from "./gen/tutti/v1/tutti_pb";
import { Button, ErrorText, Field, PickList, Sheet, SheetButtons, SwitchRow } from "./kit";
import { canUse, LocalModels } from "./LocalModel";
import { choices, local, modelName, type Provider, usualModel } from "./providers";

/** What the endpoint said: its models, or why it gives none. */
type Answer = { models?: string[]; refused?: boolean; silent?: boolean };

async function ask(baseUrl: string, apiKey: string, modelId: string): Promise<Answer> {
  try {
    return { models: (await api.listEndpointModels({ baseUrl, apiKey, modelId })).models };
  } catch (e) {
    const { code } = ConnectError.from(e);
    if (code === Code.Unimplemented) return { models: [] }; // The user writes the name of the model.
    return code === Code.FailedPrecondition ? { refused: true } : { silent: true };
  }
}

function problemOf(a: Answer | undefined, provider: Provider, hasKey: boolean): string {
  const isLocal = provider === local;
  if (a?.refused && !hasKey) return "This server needs a key.";
  if (a?.refused)
    return `${isLocal ? "This server" : provider.name} does not accept this key. Copy the whole key and paste it again.`;
  if (!a?.silent) return "";
  return isLocal
    ? "This address does not answer. Check it, and that the model server is on."
    : `${provider.name} does not answer your Tutti server. Try again later.`;
}

/** The two steps to a model: where it is, and which one. The hub asks the address only after the first one. */
export function ModelSheet(props: {
  provider: Provider;
  saved?: Model;
  /** The models that the computer of the hub can download. */
  downloads?: ListLocalModelsResponse;
  reload: () => Promise<void>;
  drafts?: boolean;
  onDrafts: (on: boolean) => void;
  onClose: () => void;
}) {
  const { provider, saved, downloads, onClose } = props;
  const isLocal = provider === local;
  const [step, setStep] = useState(saved ? 2 : 1);
  const [url, setUrl] = useState(saved?.baseUrl || (isLocal && downloads?.baseUrl) || provider.baseUrl);
  const [key, setKey] = useState("");
  const [answer, setAnswer] = useState<Answer>();
  const [checking, setChecking] = useState(false);
  const [picked, setPicked] = useState(saved?.model ?? "");
  const [drafts, setDrafts] = useState(Boolean(props.drafts));
  const { run, error, busy } = useAction();

  // Tutti downloads the models of this program, so they come with their size.
  const own = isLocal && url.trim() === downloads?.baseUrl ? downloads : undefined;
  const ownModel = own?.models.find((m) => m.id === picked);

  const hasKey = key.trim() !== "" || Boolean(saved?.hasApiKey);

  const look = async () => {
    setChecking(true);
    setAnswer(undefined);
    if (own) await props.reload();
    const next = await ask(url.trim(), key.trim(), saved?.id ?? "");
    setChecking(false);
    setAnswer(next);
    return next;
  };
  // The list of a saved model comes when the sheet opens.
  useEffect(() => {
    if (saved) void look();
  }, []);

  const goNext = async () => {
    const next = await look();
    if (!next.models) return;
    if (!picked)
      setPicked(own ? (own.download?.localModelId ?? own.models[0]?.id ?? "") : usualModel(next.models));
    setStep(2);
  };
  const use = async () => {
    const id = ownModel ? await addOwn(ownModel.id) : await save();
    if (id) await api.useModel({ modelId: id });
    if (drafts !== Boolean(props.drafts)) props.onDrafts(drafts);
  };
  const save = async () => {
    const model = {
      id: saved?.id,
      name: saved?.name ?? provider.name,
      baseUrl: url.trim(),
      model: picked.trim(),
    };
    return (await api.saveModel({ model, apiKey: key })).model?.id;
  };
  /** A model that still downloads has no ID. It is the one in use after the download when there is no other one. */
  const addOwn = async (localModelId: string) => {
    await api.downloadLocalModel({ localModelId });
    const { models } = await api.listModels({});
    return models.find((m) => m.model === localModelId)?.id;
  };

  const cancel = <Button label="Cancel" onPress={onClose} />;
  if (step === 1) {
    const problem = problemOf(answer, provider, hasKey);
    const empty = isLocal ? !url.trim() : !hasKey;
    return (
      <Sheet title={`Connect ${isLocal ? "a local model" : provider.name}`} step="1 of 2" onClose={onClose}>
        <View style={{ gap: 16, paddingTop: 2 }}>
          {isLocal && (
            <Field
              label="API address"
              placeholder={local.baseUrl}
              autoCapitalize="none"
              value={url}
              onChangeText={(value) => {
                setUrl(value);
                setAnswer(undefined);
              }}
              note="Any server that speaks the OpenAI format: Ollama, LM Studio, vLLM."
            />
          )}
          <Field
            label="API key"
            placeholder={keyHint(isLocal, saved)}
            secureTextEntry
            value={key}
            onChangeText={(value) => {
              setKey(value);
              setAnswer(undefined);
            }}
            onSubmitEditing={() => !empty && !checking && void goNext()}
            note={
              isLocal
                ? "Stays on your Tutti server."
                : `Create it in your ${provider.name} account. It stays on your Tutti server.`
            }
          />
          <ErrorText text={problem} />
          <ErrorText text={error} />
        </View>
        <SheetButtons apart>
          {saved && (
            <Button
              kind="quiet"
              danger
              label="Remove"
              hint={`Remove ${saved.name}`}
              disabled={busy}
              onPress={() =>
                void run(() => api.deleteModel({ modelId: saved.id })).then((ok) => ok && onClose())
              }
            />
          )}
          {own && answer?.silent && (
            <Button
              label="Get Ollama"
              onPress={() => void Linking.openURL("https://ollama.com/download").catch(() => undefined)}
            />
          )}
          {cancel}
          <Button
            kind="solid"
            waits
            label={checking ? "Checking" : "Next"}
            disabled={empty || checking}
            onPress={() => void goNext()}
          />
        </SheetButtons>
      </Sheet>
    );
  }
  const names = answer?.models ?? (saved ? [saved.model] : []);
  const canStart = ownModel ? canUse(ownModel) : picked.trim() !== "";
  const verb = ownModel && !ownModel.installed ? "Download" : "Use";
  return (
    <Sheet title="Choose the model" step="2 of 2" onBack={() => setStep(1)} onClose={onClose}>
      {own ? (
        <LocalModels
          list={own}
          others={names.filter((id) => !own.models.some((m) => m.id === id))}
          selected={picked}
          onSelect={setPicked}
        />
      ) : answer?.models?.length === 0 ? (
        <Field
          label="Model"
          placeholder="The name of the model at this address"
          autoCapitalize="none"
          value={picked}
          onChangeText={setPicked}
        />
      ) : (
        <PickList
          label="Models"
          search="Search models"
          none={(q) => `No model looks like “${q}”.`}
          rows={choices(names, url)}
          selected={[picked]}
          onPick={setPicked}
        />
      )}
      <ErrorText text={problemOf(answer, provider, hasKey)} />
      {props.drafts !== undefined && (
        <SwitchRow
          bare
          title="Write a draft when a message arrives"
          subtitle={`${
            isLocal
              ? "The model then reads each new message."
              : `Each new message then goes to ${provider.name}, and you pay for it.`
          } If this is off, it writes only when you press its button.`}
          on={drafts}
          onChange={setDrafts}
        />
      )}
      <ErrorText text={error} />
      <SheetButtons>
        {cancel}
        <Button
          kind="solid"
          waits
          label={`${verb} ${ownModel?.name ?? modelName(picked)}`}
          disabled={busy || !canStart}
          onPress={() => void run(use).then((ok) => ok && onClose())}
        />
      </SheetButtons>
    </Sheet>
  );
}

function keyHint(isLocal: boolean, saved?: Model): string {
  if (saved?.keyEnd) return `Keep the key that ends in ${saved.keyEnd}`;
  if (saved?.hasApiKey) return "Keep the saved key";
  return isLocal ? "Empty if your server needs none" : "Paste your key";
}
