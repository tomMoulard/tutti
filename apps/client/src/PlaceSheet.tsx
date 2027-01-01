import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { type Dispatch, type ReactNode, type SetStateAction, useEffect, useRef, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { AsideOrSheet, SendFooter } from "./AttachSheet";
import { api, useAction } from "./api";
import type { Target } from "./Composer";
import { LiveWay, type Place, PlaceSchema } from "./gen/tutti/v1/tutti_pb";
import { type Icon, Locate, MapPin, Search } from "./icons";
import { Button, Card, ErrorText, Field, ListRow, MenuRow, Segments, T } from "./kit";
import { useNow } from "./live";
import { accuracyOf, distance, metersBetween, type Point, whereAmI } from "./place";
import { shell } from "./shell";
import { sizes, useTheme } from "./theme";
import { time } from "./time";
import { MapFrame, WorldMap } from "./WorldMap";

/** A place that the user sends. With minutes, it moves for that time. */
export type Spot = { place: Place; minutes: number };

const times = [
  { label: "15 min", value: 15 },
  { label: "1 hour", value: 60 },
  { label: "8 hours", value: 8 * 60 },
];
/** In place of the minutes. Only a network that moves the live location itself has it. */
const untilStop = -1;
const timesOn = (target: Target) =>
  target.live === LiveWay.NETWORK ? [...times, { label: "Until I stop", value: untilStop }] : times;
const howLong = (minutes: number) =>
  minutes === untilStop ? "Live until you stop" : `Live for ${times.find((x) => x.value === minutes)?.label}`;

const placeAt = ({ latitude, longitude }: Point, more: { address?: string; accuracy?: number } = {}) =>
  create(PlaceSchema, { latitude, longitude, ...more });

/** The position of the user, the point that the user selected, and the places near the last of them. */
function usePlaces() {
  const [me, setMe] = useState<Place>();
  const [point, setPoint] = useState<Place>();
  const [chosen, setChosen] = useState<Place>();
  const [near, setNear] = useState<Place[]>([]);
  const [lost, setLost] = useState(false);
  const { run, error } = useAction();
  // The point of the list of the places near.
  const center = useRef<Place>(undefined);
  /** Gets the address of a place, and the places near it. A place without them is good too. */
  const look = (at: Place, show: Dispatch<SetStateAction<Place | undefined>>) =>
    void run(async () => {
      const around = await api.lookAround({ latitude: at.latitude, longitude: at.longitude });
      const known = placeAt(at, { address: around.here?.address, accuracy: at.accuracy });
      const complete = (now?: Place) => (now === at ? known : now);
      show(complete);
      setChosen(complete);
      if (center.current === at) setNear(around.near);
    });
  const locate = () =>
    whereAmI().then(
      (fix) => {
        const here = placeAt(fix, fix);
        setLost(false);
        setMe(here);
        // The position can come late. It never takes the place of what the user selected.
        setChosen((now) => now ?? here);
        center.current ??= here;
        look(here, setMe);
      },
      () => setLost(true),
    );
  useEffect(() => void locate(), []);
  return {
    me,
    point,
    near,
    lost,
    error,
    chosen,
    choose: setChosen,
    pick: (p: Point) => {
      const at = placeAt(p);
      setPoint(at);
      setChosen(at);
      // The list stays near the user. Without a position, it is near the point.
      if (!me) center.current = at;
      look(at, setPoint);
    },
  };
}

export function PlaceSheet(props: {
  /** The first name of the person, the name of the group, "the team", or "the group". */
  to: string;
  target: Target;
  /** Starts with the live location. */
  live?: boolean;
  /** The icon of the network, which changes the target. */
  network: ReactNode;
  onSend: (spot: Spot) => void;
  onClose: () => void;
}) {
  const { to, target } = props;
  const phone = useWindowDimensions().width < 600;
  const [live, setLive] = useState(props.live ?? false);
  const [wanted, setMinutes] = useState(60);
  const places = usePlaces();
  const { me, point, chosen, lost } = places;
  const place = live ? me : chosen;
  const minutes = timesOn(target).some((x) => x.value === wanted) ? wanted : 60;
  const by = target.label;
  const cannot = live && target.live === LiveWay.UNSPECIFIED;
  return (
    <AsideOrSheet
      tight
      gap={phone ? 14 : undefined}
      paneWidth={440}
      title={`Send a location to ${to}`}
      onClose={props.onClose}
      footer={
        <SendFooter
          underList
          network={props.network}
          label={live ? `Share your live location by ${by}` : `Send the place by ${by}`}
          disabled={!place || cannot}
          onSend={() => place && props.onSend({ place, minutes: live ? minutes : 0 })}
        >
          <T bold lines={1}>
            {live ? howLong(minutes) : place ? titleOf(place, me, point) : "No place yet"}
          </T>
          <T size={13} muted lines={2}>
            To {target.people ? `${target.people} people` : target.name || to} by {networkOf(target)}
            {exactPlace(target)}
            {live ? target.live === LiveWay.LINK && ", as a link" : target.placeLink && ", as a map link"}
          </T>
        </SendFooter>
      }
    >
      <Segments
        tabs
        fill
        options={[
          { label: "A place", value: false },
          { label: "Live", value: true },
        ]}
        value={live}
        onChange={setLive}
      />
      <MapFrame>
        <WorldMap
          moves
          label={live ? "Map. It shows where you are" : "Map. Select a point to move the pin"}
          height={phone ? 218 : 248}
          markers={place ? [{ ...place, live }] : []}
          onPick={live ? undefined : places.pick}
        />
      </MapFrame>
      {lost && <NoPosition live={live} />}
      <ErrorText text={places.error} />
      {live ? (
        <LiveChoice
          who={target.name ? "Everyone in it" : to}
          target={target}
          minutes={minutes}
          onMinutes={setMinutes}
        />
      ) : (
        <PlaceChoice {...places} />
      )}
    </AsideOrSheet>
  );
}

/** The name of the network alone. The label of a group also has the name of the group. */
const networkOf = ({ networks, label }: Target) => (networks.length === 1 && networks[0]?.label) || label;

/** Your account and the discussion, when the network alone does not tell them. */
const exactPlace = ({ from, discussion }: Target) =>
  [from && `, from ${from}`, discussion && `, in ${discussion}`, discussion === "" && ", as a new email"]
    .filter(Boolean)
    .join("");

const titleOf = (p: Place, me?: Place, point?: Place) => {
  if (p === me) return "Where I am now";
  return (p !== point && (p.name || p.address)) || "Point on the map";
};

function NoPosition(props: { live: boolean }) {
  const app = shell();
  const place = app ? "phone" : "browser";
  return (
    <View role="status">
      <Card>
        <ListRow
          whole
          icon={MapPin}
          title="Tutti cannot see where you are"
          subtitle={`Allow it in the ${place} settings${props.live ? "." : ", or choose a place on the map."}`}
          right={app?.openSettings && <Button label="Open settings" onPress={() => app.openSettings?.()} />}
        />
      </Card>
    </View>
  );
}

function PlaceChoice(props: ReturnType<typeof usePlaces>) {
  const t = useTheme();
  const { me, point, chosen, choose } = props;
  const [text, setText] = useState("");
  const [found, setFound] = useState<Place[]>();
  const { run, error, busy } = useAction();
  // The rules of the map service permit a search after an order, and not after each letter.
  const search = () =>
    void run(async () => setFound((await api.findPlaces({ query: text, near: chosen ?? me })).places));
  const from = me ?? point;
  const row = (p: Place, label: string, detail: string, Mark: Icon = MapPin) => (
    <MenuRow
      key={`${label} ${p.latitude} ${p.longitude}`}
      onPage
      height={56}
      size={sizes.text.small}
      detailSize={sizes.text.second}
      left={<Mark color={t.ink} />}
      label={label}
      detail={detail}
      selected={p === chosen}
      onPress={() => choose(p)}
    />
  );
  const known = (p: Place) =>
    row(
      p,
      p.name || p.address,
      [p.name && p.address, from && distance(metersBetween(from, p))].filter(Boolean).join(", "),
    );
  // The places that the user sees already answer each letter.
  const words = text.trim().toLowerCase();
  const has = (...texts: string[]) => texts.join(" ").toLowerCase().includes(words);
  const near = props.near.filter((p) => has(p.name, p.address));
  const shown = found ?? near;
  const showsMe = me && !found && has("Where I am now", me.address);
  return (
    <>
      <Field
        hideLabel
        icon={Search}
        label="Search a place or an address"
        placeholder="Search a place or an address"
        returnKeyType="search"
        value={text}
        onChangeText={(v) => {
          setText(v);
          setFound(undefined);
        }}
        onSubmitEditing={() => text.trim() && !busy && search()}
      />
      <ErrorText text={error} />
      <View role="group" aria-label="Places" style={{ gap: 2 }}>
        {showsMe &&
          row(
            me,
            "Where I am now",
            [me.address, `within ${accuracyOf(me)}`].filter(Boolean).join(", "),
            Locate,
          )}
        {shown.map(known)}
        {words !== "" && !showsMe && shown.length === 0 && (
          <T size={14} muted>
            {found
              ? "No place has this name. Select a point on the map."
              : "No place near you has this name. Press Enter to search everywhere."}
          </T>
        )}
      </View>
    </>
  );
}

/** What the other person gets, and when it ends. */
function liveText(who: string, target: Target, minutes: number, now: number): string {
  const { live, people } = target;
  const label = networkOf(target);
  const end = time(timestampFromMs(now + minutes * 60_000));
  const moves = `${who} sees you move on a map`;
  // WhatsApp has a live location, but it gives the key of its positions to no linked device.
  const isWhatsApp = target.network === "whatsapp";
  const none = isWhatsApp ? "WhatsApp does not let Tutti move you on a map" : `${label} has no live location`;
  switch (live) {
    case LiveWay.NETWORK:
      return minutes === untilStop
        ? `${moves} in ${label}, until you stop.`
        : `${moves} in ${label}, until ${end}. You can stop before.`;
    case LiveWay.LINK:
      if (isWhatsApp) return `${moves} on your Tutti server, until ${end}. You can stop before.`;
      return `${people ? "" : `${none}. `}${who} gets a link to a map on your Tutti server. It stops working at ${end}.`;
    default:
      return `${none}, and your Tutti server has no public address for a link.`;
  }
}

function LiveChoice(props: { who: string; target: Target; minutes: number; onMinutes: (m: number) => void }) {
  const { who, target, minutes } = props;
  const phone = useWindowDimensions().width < 600;
  const now = useNow(20);
  return (
    <>
      <View role="group" aria-label="For how long" style={{ gap: 10 }}>
        <T bold>For how long</T>
        <Segments fill options={timesOn(target)} value={minutes} onChange={props.onMinutes} />
      </View>
      <T size={14} muted>
        {liveText(who, target, minutes, now)}
      </T>
      {!phone && target.live !== LiveWay.UNSPECIFIED && (
        <T size={14} muted>
          This device sends the position, so keep Tutti open.
        </T>
      )}
    </>
  );
}
