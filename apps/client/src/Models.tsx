import { useContext, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Model } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Row, Section, T } from "./kit";
import { progressOf, useLocalModels } from "./LocalModel";
import { isStopped } from "./levels";
import { ModelSheet } from "./ModelSheet";
import { PrefsContext } from "./prefs";
import { aboutModel, claude, local, openAI, type Provider, providerOf, providers } from "./providers";

/** The models of the user. All the screens share this list. */
export function useModels() {
  const { data } = useLive("models", [ChangeKind.TOOLS], (hub) => hub.listModels({}));
  return { models: data?.models ?? [], known: Boolean(data), inUse: data?.models.find((m) => m.inUse) };
}

/** True when the buttons of the assistant can write a text. They work in every chat. */
export function useDrafts(): boolean {
  const stopped = isStopped(useContext(PrefsContext));
  const { inUse } = useModels();
  return !stopped && Boolean(inUse);
}

/** The saved model of each provider, with the one in use first, and the other saved ones after them. */
function rowsOf(models: Model[]): { provider: Provider; name: string; saved?: Model }[] {
  const inUseFirst = models.toSorted((a, b) => Number(b.inUse) - Number(a.inUse));
  const main = providers.map((provider) => ({
    provider,
    name: provider.name,
    saved: inUseFirst.find((m) => providerOf(m.baseUrl) === provider),
  }));
  const more = models.filter((m) => !main.some((r) => r.saved?.id === m.id));
  return [
    ...main,
    ...more.map((saved) => ({ provider: providerOf(saved.baseUrl), name: saved.name, saved })),
  ];
}

const noModel = new Map([
  [claude, { about: "No key yet", action: "Add a key" }],
  [openAI, { about: "No key yet", action: "Add a key" }],
  [local, { about: "On your own computer or server", action: "Set up" }],
]);

/** The model that the assistant uses, and the other ones that the user can select. */
export function Models(props: {
  /** The assistant writes a draft for each new message. Undefined while the user stopped it. */
  drafts?: boolean;
  onDrafts: (on: boolean) => void;
}) {
  const { models, known } = useModels();
  const [open, setOpen] = useState<{ provider: Provider; saved?: Model }>();
  const { run, error } = useAction();
  const localModels = useLocalModels();
  const downloads = localModels.data?.offered ? localModels.data : undefined;
  const progress = downloads && progressOf(downloads);
  return (
    <Section title="Model" note="The model reads the messages you allow. Nothing else leaves Tutti.">
      <ErrorText text={error} />
      {known && (localModels.data || localModels.error) && (
        <Card lineRoom>
          {rowsOf(models).map(({ provider, name, saved }) => {
            const empty = noModel.get(provider);
            const loads = provider === local && name === local.name ? progress : undefined;
            const action = loads?.runs || saved?.inUse ? "Change" : saved ? "Use" : (empty?.action ?? "");
            return (
              <ProviderRow
                key={saved?.id ?? name}
                name={name}
                about={
                  loads?.text ??
                  (saved
                    ? aboutModel(saved, downloads?.models.find((m) => m.id === saved.model)?.name)
                    : (empty?.about ?? ""))
                }
                danger={loads?.failed}
                inUse={saved?.inUse}
                action={action}
                onAction={() => setOpen({ provider, saved })}
                onStop={loads?.runs ? () => void run(() => api.stopLocalModelDownload({})) : undefined}
              />
            );
          })}
        </Card>
      )}
      {open && (
        <ModelSheet
          {...open}
          downloads={downloads}
          reload={localModels.reload}
          drafts={props.drafts}
          onDrafts={props.onDrafts}
          onClose={() => setOpen(undefined)}
        />
      )}
    </Section>
  );
}

function ProviderRow(props: {
  name: string;
  about: string;
  danger?: boolean;
  inUse?: boolean;
  action: string;
  onAction: () => void;
  /** Ends the download of its model. */
  onStop?: () => void;
}) {
  const { name } = props;
  return (
    <View
      role="group"
      aria-label={name}
      style={{
        minHeight: 60,
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        paddingHorizontal: 16,
        paddingVertical: 8,
      }}
    >
      <View style={{ flex: 1, minWidth: 0 }}>
        <View
          style={{ flexDirection: "row", alignItems: "baseline", justifyContent: "space-between", gap: 8 }}
        >
          <T weight="medium" lines={1} style={{ flexShrink: 1 }}>
            {name}
          </T>
          {props.inUse && (
            <T size={14} weight="medium">
              In use
            </T>
          )}
        </View>
        <T size={14} muted danger={props.danger}>
          {props.about}
        </T>
      </View>
      <Row gap={6} wrap={false}>
        {props.onStop && (
          <Button kind="quiet" label="Stop" hint={`${name}: Stop the download`} onPress={props.onStop} />
        )}
        <Button
          space="roomy"
          label={props.action}
          hint={`${name}: ${props.action}`}
          onPress={props.onAction}
        />
      </Row>
    </View>
  );
}
