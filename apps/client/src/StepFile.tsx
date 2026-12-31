import { create } from "@bufbuild/protobuf";
import { useEffect, useRef, useState } from "react";
import { canRecord, FileLine, PendingFiles, pickFiles, Recorder, useUploads } from "./files";
import { AttachmentSchema, StepKind } from "./gen/tutti/v1/tutti_pb";
import { Mic } from "./icons";
import { Button, MediaCard, Row } from "./kit";
import type { Step } from "./steps";

/** The files that each step can send. */
const types: Partial<Record<StepKind, { what: string; only: string }>> = {
  [StepKind.PICTURE]: { what: "picture", only: "image/png,image/jpeg,image/gif,image/webp" },
  [StepKind.VIDEO]: { what: "video", only: "video/mp4,video/webm" },
  [StepKind.VOICE]: { what: "recording", only: "audio/*" },
};

/** The file that a step sends each time. */
export function StepFile(props: { step: Step; onChange: (s: Partial<Step>) => void }) {
  const { step: s, onChange } = props;
  const { what = "", only = "" } = types[s.kind] ?? {};
  const [records, setRecords] = useState(false);
  const uploads = useUploads([], undefined, false);
  const chosen = uploads.list.at(-1);
  const { id = "", name = "" } = chosen?.file ?? {};
  const change = useRef(onChange);
  change.current = onChange;
  useEffect(() => {
    if (id) change.current({ fileId: id, fileName: name });
  }, [id, name]);
  if (records) {
    return (
      <MediaCard size="wide">
        <Recorder
          onDone={(data, ms) => {
            setRecords(false);
            if (!data || !ms) return;
            uploads.clear();
            uploads.addVoice(data, ms);
          }}
        />
      </MediaCard>
    );
  }
  return (
    <>
      {chosen && (
        <PendingFiles
          large
          list={[chosen]}
          onRetry={uploads.retry}
          onRemove={() => {
            uploads.clear();
            onChange({ fileId: "", fileName: "" });
          }}
        />
      )}
      {!chosen && s.fileId !== "" && (
        <MediaCard size="wide">
          <FileLine file={create(AttachmentSchema, { id: s.fileId, name: s.fileName, mediaType: only })} />
        </MediaCard>
      )}
      <Row>
        {s.kind === StepKind.VOICE && canRecord() && (
          <Button icon={Mic} label={s.fileId ? "Record again" : "Record"} onPress={() => setRecords(true)} />
        )}
        <Button
          label={s.fileId ? `Select a different ${what}` : `Select a ${what}`}
          onPress={() =>
            pickFiles(
              (files) => {
                uploads.clear();
                uploads.addFiles(files);
              },
              { only },
            )
          }
        />
      </Row>
    </>
  );
}
