import { timestampMs } from "@bufbuild/protobuf/wkt";
import * as Clipboard from "expo-clipboard";
import { useState } from "react";
import { Linking, View } from "react-native";
import { api, useAction } from "./api";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { MapPin } from "./icons";
import { Button, ErrorText, Sheet, T } from "./kit";
import { useNow } from "./live";
import { firstName } from "./names";
import { accuracyOf, directionsTo, distance, metersBetween, placeWords, timeLeft } from "./place";
import { plural } from "./Topics";
import { useTheme } from "./theme";
import { howLong, time } from "./time";
import { MapFrame, type Marker, WorldMap } from "./WorldMap";

const quiet = 5 * 60_000;

export const runs = (m: Message) => m.live !== undefined && !m.live.endedAt;

/** For example "10 seconds", "14 minutes", or "1 h 5 min". */
function ageOf(ms: number): string {
  const minutes = Math.floor(ms / 60_000);
  return minutes > 0 && minutes < 60 ? plural(minutes, "minute") : howLong(Math.floor(ms / 1000));
}

/** The words of a live location, for the map of the chat and the large one. */
function liveWords(m: Message, own: Message | undefined, now: number, network: string) {
  const live = m.live;
  const end = live?.endsAt;
  const until = end ? `Until ${time(end)}` : "";
  const by = network && `By ${network}. `;
  const age = live?.seenAt ? Math.max(0, now - timestampMs(live.seenAt)) : 0;
  const who = firstName(m.senderName);
  if (m.fromMe) {
    const left = end ? `, ${timeLeft(timestampMs(end) - now)} left` : "Until you stop";
    return live?.link
      ? { title: "Your live location, as a link", line: by + until, old: false }
      : { title: "Your live location", line: until + left, old: false };
  }
  const seen = `Seen ${ageOf(age)} ago`;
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

/** What stays of a live location. Its position is deleted. */
function EndedLive({ message: m, to = "The group" }: { message: Message; to?: string }) {
  const t = useTheme();
  const title = "Live location ended";
  return (
    <View
      role="group"
      aria-label={title}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        paddingVertical: 12,
        paddingHorizontal: 14,
        borderRadius: 16,
        backgroundColor: t.soft,
      }}
    >
      <MapPin color={t.ink} />
      <View style={{ flexShrink: 1 }}>
        <T bold>{title}</T>
        <T size={14} muted>
          {m.fromMe
            ? `${to} no longer sees where you are.`
            : `You no longer see where ${firstName(m.senderName)} is.`}
        </T>
      </View>
    </View>
  );
}

type PlaceProps = {
  message: Message;
  /** Who sees the live location of the user: the first name of the person, or "The group". */
  to?: string;
  /** The name of the network. Empty for a message with many of them. */
  network: string;
  /** Your live location in the same chat. */
  own?: Message;
  /** Opens the sheet that shares a live location. */
  onShare?: () => void;
};

/** A place, or a live location, as a map in the chat. */
export const PlaceCard = (props: PlaceProps) =>
  props.message.live && !runs(props.message) ? <EndedLive {...props} /> : <MapCard {...props} />;

function MapCard(props: PlaceProps) {
  const t = useTheme();
  const { message: m, onShare } = props;
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const { run, error, busy } = useAction();
  const live = runs(m);
  const now = useNow(10, live);
  const own = live && !m.fromMe ? props.own : undefined;
  const { place } = m;
  const words = m.live
    ? liveWords(m, own, now, props.network)
    : { title: placeWords(m) ?? "", line: detail(m), old: false };
  const markers: Marker[] = !place
    ? []
    : [
        {
          ...place,
          live,
          person: live && !m.fromMe ? { id: m.senderPersonId, name: m.senderName } : undefined,
        },
        ...(own?.place && !words.old ? [{ ...own.place, live: true }] : []),
      ];
  const stop = (id: string) => () => void run(() => api.stopLive({ messageId: id }));
  const directions = place && !m.fromMe && !own && !words.old && (
    <Button label="Directions" onPress={() => void Linking.openURL(directionsTo(place))} />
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
      <View style={{ paddingTop: 10, paddingHorizontal: 14, paddingBottom: 12, gap: 10 }}>
        <View>
          <T bold lines={2}>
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
            <Button kind={directions ? "quiet" : "soft"} label="Open the map" onPress={() => setOpen(true)} />
          )}
          {live && !m.fromMe && !own && !words.old && onShare && (
            <Button label="Share mine too" onPress={onShare} />
          )}
        </View>
        <ErrorText text={error} />
      </View>
      {open && (
        <Sheet title={words.title} width={720} footer={directions} onClose={() => setOpen(false)}>
          <MapFrame>
            <WorldMap moves buttons label="Map" height={420} markers={markers} pale={words.old} />
          </MapFrame>
          {words.line !== "" && <T muted>{words.line}</T>}
        </Sheet>
      )}
    </View>
  );
}
