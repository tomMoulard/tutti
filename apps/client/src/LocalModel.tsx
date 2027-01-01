import { useLive } from "./api";
import { sizeText } from "./files";
import { ChangeKind, type ListLocalModelsResponse, type LocalModel } from "./gen/tutti/v1/tutti_pb";
import { ErrorText, PickList, T } from "./kit";

/** The models that the computer of the hub can download, and the download that runs. */
export const useLocalModels = () =>
  useLive("local models", [ChangeKind.LOCAL_MODEL], (hub) => hub.listLocalModels({}));

/** What the download does now, for the row of the local model. */
export function progressOf(list: ListLocalModelsResponse) {
  const { download } = list;
  const model = list.models.find((m) => m.id === download?.localModelId);
  if (!model || !download) return undefined;
  if (download.error) return { runs: false, failed: true, text: `${model.name}: ${download.error}` };
  // The size in the list is a round number, so the last part can be more than it.
  const part = Math.min(99, Math.floor((100 * Number(download.doneBytes)) / Number(model.bytes)));
  return { runs: true, failed: false, text: `${model.name}, downloading, ${part}%` };
}

/** True when the computer of the hub has the model, or can download it. */
export const canUse = (m: LocalModel) => m.installed || m.fits;

/** The local models with their sizes, the other ones of the same program, and what the disk says about the selected one. */
export function LocalModels(props: {
  list: ListLocalModelsResponse;
  others: string[];
  selected: string;
  onSelect: (id: string) => void;
}) {
  const { models, freeBytes, download } = props.list;
  const model = models.find((m) => m.id === props.selected);
  return (
    <>
      <PickList
        label="Models"
        search="Search models"
        none={(q) => `No model looks like “${q}”.`}
        rows={[
          ...models.map((m) => ({
            id: m.id,
            label: m.name,
            also: m.maker,
            detail: `${m.maker}, ${sizeText(m.bytes)}${m.installed ? ", on your computer" : ""}`,
          })),
          ...props.others.map((id) => ({ id, label: id, detail: "On your computer" })),
        ]}
        selected={[props.selected]}
        onPick={props.onSelect}
      />
      {!model || canUse(model) ? (
        <T size={14} muted>
          The disk has {sizeText(freeBytes)} free.
        </T>
      ) : (
        <ErrorText
          text={`The disk has ${sizeText(freeBytes)} free. ${model.name} needs ${sizeText(model.missingBytes)}, and 2.0 GB must stay free.`}
        />
      )}
      <ErrorText text={download?.error} />
    </>
  );
}
