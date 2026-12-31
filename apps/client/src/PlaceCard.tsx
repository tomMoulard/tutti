import { timestampMs } from "@bufbuild/protobuf/wkt";
import * as Clipboard from "expo-clipboard";
import { useState } from "react";
import { Linking, View } from "react-native";
import { api, useAction } from "./api";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { Button, ErrorText, Sheet, T } from "./kit";
import { useNow } from "./live";
import { accuracyOf, directionsTo, distance, metersBetween, placeWords, timeLeft } from "./place";
import { useTheme } from "./theme";
import { howLong, time } from "./time";
import { type Marker, WorldMap } from "./WorldMap";

const quiet = 5 * 60_000;
const firstName = (name: string) => name.split(" ")[0] ?? "";

export const runs = (m: Message) => m.live !== undefined && !m.live.endedAt;

/** The words of a live location, for the map of the chat and the large one. */
function liveWords(m: Message, own: Message | undefined, now: number) {
  const live = m.live;
  const end = live?.endsAt;
  const until = end ? `Until ${time(end)}` : "";
  const age = live?.seenAt ? Math.max(0, now - timestampMs(live.seenAt)) : 0;
  const who = firstName(m.senderName);
  if (!runs(m)) {
    return { title: "Live location ended", line: time(live?.endedAt), old: false };
  }
  if (m.fromMe) {
    const left = end ? `, ${timeLeft(timestampMs(end) - now)} left` : "";
    return live?.link
      ? { title: "Your live location, as a link", line: until, old: false }
      : { title: "Your live location", line: until + left, old: false };
  }
  const seen = `Seen ${howLong(Math.floor(age / 1000))} ago`;
  if (age > quiet) return { title: `${who}, live`, line: seen, old: true };
  if (own?.place && m.place) {
    return {
      title: `You and ${who}, live`,
      line: `${distance(metersBetween(own.place, m.place))} apart`,
      old: false,
    };
  }
  return { title: `${who}, live`, line: until ? `${until}. ${seen}` : seen, old: false };
}

/** What a place tells below its name. */
function detail({ place, sentAt }: Message): string {
  if (place?.name) return place.address;
  return place?.accuracy ? `Within ${accuracyOf(place)}, at ${time(sentAt)}` : "";
}

/** A place, or a live location, as a map in the chat. */
export function PlaceCard(props: {
  message: Message;
  /** Your live location in the same chat. */
  own?: Message;
  /** Opens the sheet that shares a live location. */
  onShare?: () => void;
}) {
  const t = useTheme();
  const { message: m, onShare } = props;
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const { run, error, busy } = useAction();
  const live = runs(m);
  const now = useNow(10, live);
  const own = live && !m.fromMe ? props.own : undefined;
  const { place } = m;
  const words = m.live ? liveWords(m, own, now) : { title: placeWords(m) ?? "", line: detail(m), old: false };
  const markers: Marker[] = !place
    ? []
    : [
        { ...place, live, name: live && !m.fromMe ? m.senderName : undefined },
        ...(own?.place && !words.old ? [{ ...own.place, live: true, name: undefined }] : []),
      ];
  const stop = (id: string) => () => void run(() => api.stopLive({ messageId: id }));
  const directions = place && !m.fromMe && !words.old && (
    <Button kind="light" label="Directions" onPress={() => void Linking.openURL(directionsTo(place))} />
  );
  const link = live && m.live?.link;
  return (
    <View
      role="group"
      aria-label={words.title}
      style={{
        width: 300,
        maxWidth: "100%",
        overflow: "hidden",
        borderRadius: 16,
        borderWidth: 1,
        borderColor: t.edge,
        backgroundColor: t.surface,
      }}
    >
      {place && <WorldMap label="Map" height={130} markers={markers} pale={words.old} />}
      <View style={{ padding: 14, gap: 10 }}>
        <View>
          <T weight="medium" lines={2}>
            {words.title}
          </T>
          {words.line !== "" && (
            <T size={14} muted lines={2}>
              {words.line}
            </T>
          )}
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
          {link && (
            <Button
              kind="light"
              label={copied ? "Copied" : "Copy the link"}
              onPress={() => void run(() => Clipboard.setStringAsync(link)).then(setCopied)}
            />
          )}
          {live && m.fromMe && (
            <Button kind="light" danger label="Stop sharing" disabled={busy} onPress={stop(m.id)} />
          )}
          {directions}
          {own && <Button kind="light" danger label="Stop mine" disabled={busy} onPress={stop(own.id)} />}
          {place && (!live || words.old) && (
            <Button kind="light" label="Open the map" onPress={() => setOpen(true)} />
          )}
          {live && !m.fromMe && !own && !words.old && onShare && (
            <Button kind="light" label="Share mine too" onPress={onShare} />
          )}
          {m.live && !live && m.fromMe && onShare && (
            <Button kind="light" label="Share again" onPress={onShare} />
          )}
        </View>
        <ErrorText text={error} />
      </View>
      {open && (
        <Sheet title={words.title} width={720} footer={directions} onClose={() => setOpen(false)}>
          <View style={{ borderRadius: 16, overflow: "hidden" }}>
            <WorldMap moves label="Map" height={420} markers={markers} pale={words.old} />
          </View>
          {words.line !== "" && <T muted>{words.line}</T>}
        </Sheet>
      )}
    </View>
  );
}
