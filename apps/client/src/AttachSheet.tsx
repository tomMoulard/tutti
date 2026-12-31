import { type ComponentProps, type ReactNode, useEffect, useSyncExternalStore } from "react";
import { useWindowDimensions, View } from "react-native";
import { onlyTouch } from "./device";
import { canShrink, PendingFiles, pickFiles, type useUploads } from "./files";
import { Camera, File as FileIcon, MapPin, Picture } from "./icons";
import { Button, Card, Field, Sheet, SidePane, SwitchRow } from "./kit";
import { usePrefs } from "./prefs";

export const paneWidth = 440;
/** On a wide screen, the files are beside the chat, as a thread is. */
const usePane = () => useWindowDimensions().width >= 1180;

let paneOpen = false;
const listeners = new Set<() => void>();
function setPane(open: boolean) {
  paneOpen = open;
  for (const tell of listeners) tell();
}
/** True while the panel is open. The chat leaves its place to it. */
export const usePaneOpen = () =>
  useSyncExternalStore(
    (tell) => {
      listeners.add(tell);
      return () => listeners.delete(tell);
    },
    () => paneOpen,
  );

/** Tells the chat to leave its place, while it is on the screen. */
function Pane(props: Omit<ComponentProps<typeof SidePane>, "width">) {
  useEffect(() => {
    setPane(true);
    return () => setPane(false);
  }, []);
  return <SidePane width={paneWidth} {...props} />;
}

/** Selects the files of a message, before they leave. */
export function AttachSheet(props: {
  to: string;
  uploads: ReturnType<typeof useUploads>;
  text: string;
  onText: (text: string) => void;
  /** Sends a place in place of files. */
  onLocation: () => void;
  onClose: () => void;
  /** The place where the message goes, and the button that sends it. */
  footer: ReactNode;
}) {
  const { uploads } = props;
  const { list, addFiles } = uploads;
  const { spelling } = usePrefs();
  const pane = usePane();
  const phone = useWindowDimensions().width < 600;
  const files = list.length === 0 ? "files" : list.length === 1 ? "1 file" : `${list.length} files`;
  const title = `Send ${files} to ${props.to}`;
  const content = (
    <>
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
        {list.length === 0 && <Button label="Location" icon={MapPin} onPress={props.onLocation} />}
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
    </>
  );
  if (pane) {
    return (
      <Pane title={title} onClose={props.onClose} footer={props.footer}>
        {content}
      </Pane>
    );
  }
  return (
    <Sheet title={title} onClose={props.onClose} footer={props.footer} openFooter={phone}>
      {content}
    </Sheet>
  );
}
