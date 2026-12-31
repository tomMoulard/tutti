import { useState } from "react";
import { Linking } from "react-native";
import { api, useAction, useLive } from "./api";
import { sizeText } from "./files";
import { ChangeKind, type ListLocalModelsResponse } from "./gen/tutti/v1/tutti_pb";
import { Button, ErrorText, ListRow, PickList, Row, Sheet, SheetButtons, T } from "./kit";

/** The models that the computer of the hub can download, and the download that runs. */
export const useLocalModels = () =>
  useLive("local models", [ChangeKind.LOCAL_MODEL], (hub) => hub.listLocalModels({}));

/** The download of a model to the computer of the hub. */
export function LocalModelRow(props: {
  list: ListLocalModelsResponse;
  /** The user has a model of this computer already. */
  used: boolean;
  reload: () => Promise<void>;
}) {
  const { list, used, reload } = props;
  const [open, setOpen] = useState(false);
  const { run, error } = useAction();
  const { download } = list;
  const model = list.models.find((m) => m.id === download?.localModelId);
  const problem = error || (model && download?.error && `${model.name}: ${download.error}`);
  const runs = Boolean(model && !download?.error);
  // The size in the list is a round number, so the last part can be more than it.
  const part = Math.min(99, Math.floor((100 * Number(download?.doneBytes)) / Number(model?.bytes)));
  const action = used || download ? "Change" : "Set up";
  return (
    <>
      <ListRow
        title="Local model"
        subtitle={problem || (runs ? `${model?.name}, downloading, ${part}%` : "Runs on your computer")}
        danger={Boolean(problem)}
        right={
          <Row gap={6} wrap={false}>
            {runs && (
              <Button
                kind="quiet"
                label="Stop"
                hint={`Stop the download of ${model?.name}`}
                onPress={() => void run(() => api.stopLocalModelDownload({}))}
              />
            )}
            <Button label={action} hint={`${action} for Local model`} onPress={() => setOpen(true)} />
          </Row>
        }
      />
      {open && <LocalModelSheet list={list} reload={reload} onClose={() => setOpen(false)} />}
    </>
  );
}

function LocalModelSheet(props: {
  list: ListLocalModelsResponse;
  reload: () => Promise<void>;
  onClose: () => void;
}) {
  const { models, ready, freeBytes, download } = props.list;
  const [picked, setPicked] = useState(download?.localModelId ?? models[0]?.id);
  const { run, error, busy } = useAction();
  const model = models.find((m) => m.id === picked);
  const possible = ready && (model?.installed || model?.fits);
  const start = () => api.downloadLocalModel({ localModelId: model?.id });
  return (
    <Sheet title="Choose a local model" onClose={props.onClose}>
      <PickList
        label="Models"
        search="Search models"
        none="No model has this name."
        rows={models.map((m) => ({
          id: m.id,
          label: m.name,
          also: m.maker,
          detail: `${m.maker}, ${sizeText(m.bytes)}${m.installed ? ", on your computer" : ""}`,
        }))}
        selected={picked ? [picked] : []}
        onPick={setPicked}
      />
      {!ready ? (
        <>
          <T size={14}>
            The program Ollama runs the models, and Tutti does not find it. Install it on the computer of
            Tutti, open it, then try again.
          </T>
          <Row>
            <Button
              label="Get Ollama"
              onPress={() => void Linking.openURL("https://ollama.com/download").catch(() => undefined)}
            />
            <Button label="Try again" onPress={() => void props.reload()} />
          </Row>
        </>
      ) : possible ? (
        <T size={14} muted>
          The disk has {sizeText(freeBytes)} free.
        </T>
      ) : (
        <ErrorText
          text={`The disk has ${sizeText(freeBytes)} free. ${model?.name} needs ${sizeText(model?.missingBytes ?? 0)}, and 2.0 GB must stay free.`}
        />
      )}
      <ErrorText text={error || download?.error} />
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label={`${model?.installed ? "Add" : "Download"} ${model?.name}`}
          disabled={busy || !possible}
          onPress={() => void run(start).then((ok) => ok && props.onClose())}
        />
      </SheetButtons>
    </Sheet>
  );
}
