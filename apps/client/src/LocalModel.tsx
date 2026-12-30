import { useState } from "react";
import { Linking, ScrollView, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { sizeText } from "./files";
import { ChangeKind, type ListLocalModelsResponse } from "./gen/tutti/v1/tutti_pb";
import { Search } from "./icons";
import { useTheme } from "./theme";
import { Button, ErrorText, Field, ListRow, MenuRow, Row, Sheet, T } from "./ui";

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
  const t = useTheme();
  const { models, ready, freeBytes, download } = props.list;
  const [search, setSearch] = useState("");
  const [picked, setPicked] = useState(download?.localModelId ?? models[0]?.id);
  const { run, error, busy } = useAction();
  const text = search.trim().toLowerCase();
  const found = models.filter((m) => `${m.name} ${m.maker}`.toLowerCase().includes(text));
  const model = models.find((m) => m.id === picked);
  const possible = ready && (model?.installed || model?.fits);
  const start = () => api.downloadLocalModel({ localModelId: model?.id });
  return (
    <Sheet title="Choose a local model" onClose={props.onClose}>
      <Field
        label="Search models"
        hideLabel
        icon={Search}
        placeholder="Search models"
        value={search}
        onChangeText={setSearch}
      />
      <ScrollView
        role="group"
        aria-label="Models"
        style={{
          maxHeight: 312,
          marginHorizontal: -12,
          borderTopWidth: 1,
          borderBottomWidth: 1,
          borderColor: t.line,
        }}
      >
        {found.map((m) => (
          <View key={m.id} style={{ marginVertical: 2 }}>
            <MenuRow
              tall
              label={m.name}
              detail={`${m.maker}, ${sizeText(m.bytes)}${m.installed ? ", on your computer" : ""}`}
              selected={m.id === picked}
              onPress={() => setPicked(m.id)}
            />
          </View>
        ))}
        {found.length === 0 && (
          <View role="status" style={{ paddingVertical: 24, alignItems: "center" }}>
            <T muted>No model has this name.</T>
          </View>
        )}
      </ScrollView>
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
      <Row end>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label={`${model?.installed ? "Add" : "Download"} ${model?.name}`}
          disabled={busy || !possible}
          onPress={() => void run(start).then((ok) => ok && props.onClose())}
        />
      </Row>
    </Sheet>
  );
}
