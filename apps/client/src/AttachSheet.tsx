import { type ComponentProps, type ReactNode, useContext, useEffect, useSyncExternalStore } from "react";
import { useWindowDimensions, View } from "react-native";
import type { Extra } from "./AddToChat";
import { onlyTouch } from "./device";
import { canShrink, PendingFiles, pickFiles, type useUploads } from "./files";
import { HasGifs } from "./gifs";
import { Calendar, File as FileIcon, Gif, type Icon, MapPin, Picture, Poll, Send, Video } from "./icons";
import { Button, Card, Field, IconButton, Sheet, SidePane, SwitchRow } from "./kit";
import { usePrefs } from "./prefs";

/** What leaves alone. The hub finds a GIF only with a key of its operator. */
export function useExtras(): { id: Extra; label: string; icon: Icon }[] {
  const hasGifs = useContext(HasGifs);
  return [
    ...(hasGifs ? [{ id: "gif" as const, label: "GIF", icon: Gif }] : []),
    { id: "poll", label: "Poll", icon: Poll },
    { id: "event", label: "Event", icon: Calendar },
  ];
}

/** On a wide screen, the files are beside the chat, as a thread is. */
const usePane = () => useWindowDimensions().width >= 1180;

let openWidth = 0;
const listeners = new Set<() => void>();
function setPane(width: number) {
  openWidth = width;
  for (const tell of listeners) tell();
}
/** The width that the chat leaves to the panel. It is 0 while no panel is open. */
export const usePaneWidth = () =>
  useSyncExternalStore(
    (tell) => {
      listeners.add(tell);
      return () => listeners.delete(tell);
    },
    () => openWidth,
  );

/** Tells the chat to leave its place, while it is on the screen. */
function Pane(props: ComponentProps<typeof SidePane>) {
  const { width } = props;
  useEffect(() => {
    setPane(width);
    return () => setPane(0);
  }, [width]);
  return <SidePane {...props} />;
}

/** A dialog beside the chat on a wide screen, and above it on a small one. */
export function AsideOrSheet({
  paneWidth,
  openFooter,
  tight,
  gap,
  ...rest
}: Omit<ComponentProps<typeof Sheet>, "width"> &
  Pick<ComponentProps<typeof SidePane>, "footer" | "tight"> & { paneWidth: number }) {
  const phone = useWindowDimensions().width < 600;
  return usePane() ? (
    <Pane width={paneWidth} tight={tight} {...rest} />
  ) : (
    <Sheet openFooter={openFooter && phone} tight={tight} gap={gap} {...rest} />
  );
}

/** The icon of a network keeps the space of its picture, not of its larger touch area. */
const iconSize = 21;
const touchSize = 44;

/** The place where a message goes, some words about it, and the button that sends it. */
export function SendFooter(props: {
  network: ReactNode;
  children: ReactNode;
  /** The icon and the words are in line with the icons and the names of a list above them. */
  underList?: boolean;
  label: string;
  disabled: boolean;
  onSend: () => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const place = props.underList
    ? { marginLeft: phone ? -8 : -10 }
    : { marginHorizontal: (iconSize - touchSize) / 2 };
  return (
    <View
      style={[
        { flexDirection: "row", alignItems: "center", gap: 10 },
        !props.underList && { minHeight: 48, marginBottom: phone ? 0 : 4 },
      ]}
    >
      <View style={place}>{props.network}</View>
      <View style={{ flex: 1, minWidth: 0 }}>{props.children}</View>
      <IconButton
        solid
        waits
        round
        icon={Send}
        label={props.label}
        disabled={props.disabled}
        onPress={props.onSend}
      />
    </View>
  );
}

/** Selects the files of a message, before they leave. */
export function AttachSheet(props: {
  to: string;
  uploads: ReturnType<typeof useUploads>;
  text: string;
  onText: (text: string) => void;
  /** Sends a place alone. The files wait in the message field. */
  onLocation: () => void;
  /** Sends a GIF, a poll, or an event alone. The files wait too. */
  onExtra: (x: Extra) => void;
  onClose: () => void;
  /** The place where the message goes, and the button that sends it. */
  footer: ReactNode;
}) {
  const { uploads } = props;
  const { list, addFiles } = uploads;
  const { spelling } = usePrefs();
  const extras = useExtras();
  const files = list.length === 0 ? "files" : list.length === 1 ? "1 file" : `${list.length} files`;
  const title = `Send ${files} to ${props.to}`;
  return (
    <AsideOrSheet page paneWidth={440} openFooter title={title} onClose={props.onClose} footer={props.footer}>
      <PendingFiles large list={list} onRemove={uploads.remove} onRetry={uploads.retry} />
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        <Button
          space="roomy"
          label="Photo"
          icon={Picture}
          onPress={() => pickFiles(addFiles, { only: "image/*", many: true })}
        />
        <Button
          space="roomy"
          label="File"
          icon={FileIcon}
          onPress={() => pickFiles(addFiles, { many: true })}
        />
        {onlyTouch() && (
          <Button
            space="roomy"
            label="Camera"
            icon={Video}
            onPress={() => pickFiles(addFiles, { only: "image/*", camera: true })}
          />
        )}
        {extras.map((x) => (
          <Button
            key={x.id}
            space="roomy"
            label={x.label}
            icon={x.icon}
            onPress={() => props.onExtra(x.id)}
          />
        ))}
        <Button space="roomy" label="Location" icon={MapPin} onPress={props.onLocation} />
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
    </AsideOrSheet>
  );
}
