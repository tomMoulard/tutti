import type { ReactNode } from "react";
import { View } from "react-native";
import { onlyTouch } from "./device";
import { canShrink, PendingFiles, pickFiles, type useUploads } from "./files";
import { Camera, File as FileIcon, Picture } from "./icons";
import { usePrefs } from "./prefs";
import { Button, Card, Field, Sheet, SwitchRow } from "./ui";

/** Selects the files of a message, before they leave. */
export function AttachSheet(props: {
  to: string;
  uploads: ReturnType<typeof useUploads>;
  text: string;
  onText: (text: string) => void;
  onClose: () => void;
  /** The place where the message goes, and the button that sends it. */
  footer: ReactNode;
}) {
  const { uploads } = props;
  const { list, addFiles } = uploads;
  const { spelling } = usePrefs();
  const files = list.length === 0 ? "files" : list.length === 1 ? "1 file" : `${list.length} files`;
  return (
    <Sheet title={`Send ${files} to ${props.to}`} onClose={props.onClose} footer={props.footer}>
      <PendingFiles large list={list} onRemove={uploads.remove} onRetry={uploads.retry} />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        <Button
          label="Photo"
          icon={Picture}
          onPress={() => pickFiles(addFiles, { only: "image/*", many: true })}
        />
        <Button label="File" icon={FileIcon} onPress={() => pickFiles(addFiles, { many: true })} />
        {onlyTouch() && (
          <Button
            label="Camera"
            icon={Camera}
            onPress={() => pickFiles(addFiles, { only: "image/*", camera: true })}
          />
        )}
      </View>
      <Field
        multiline
        rows={1}
        label="Message"
        spellCheck={spelling}
        value={props.text}
        onChangeText={props.onText}
      />
      {canShrink(list) && (
        <Card>
          <SwitchRow
            title="Full quality"
            subtitle="Off makes photos smaller"
            on={uploads.full}
            onChange={uploads.setQuality}
          />
        </Card>
      )}
    </Sheet>
  );
}
