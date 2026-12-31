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
import { useTheme } from "./theme";
import { time } from "./time";
import { MapFrame, WorldMap } from "./WorldMap";

/** A place that the user sends. With minutes, it moves for that time. */
export type Spot = { place: Place; minutes: number };

const times = [
  { label: "15 min", value: 15 },
  { label: "1 hour", value: 60 },
  { label: "8 hours", value: 8 * 60 },
];
const timeName = (minutes: number) => times.find((x) => x.value === minutes)?.label ?? "";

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
      center.current = at;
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
  /** The icon of the network. It opens the list of the networks. */
  network: ReactNode;
  onSend: (spot: Spot) => void;
  onClose: () => void;
}) {
  const { to, target } = props;
  const phone = useWindowDimensions().width < 600;
  const [live, setLive] = useState(props.live ?? false);
  const [minutes, setMinutes] = useState(60);
  const places = usePlaces();
  const { me, chosen, lost } = places;
  const place = live ? me : chosen;
  const by = target.label;
  const cannot = live && target.live === LiveWay.UNSPECIFIED;
  return (
    <AsideOrSheet
      paneWidth={440}
      title={`Send a location to ${to}`}
      onClose={props.onClose}
      footer={
        <SendFooter
          network={props.network}
          label={live ? `Share your live location by ${by}` : `Send the place by ${by}`}
          disabled={!place || cannot}
          onSend={() => place && props.onSend({ place, minutes: live ? minutes : 0 })}
        >
          <T bold lines={1}>
            {live ? `Live for ${timeName(minutes)}` : place ? titleOf(place, me) : "No place yet"}
          </T>
          <T size={13} muted lines={1}>
            To {target.people ? `${target.people} people` : to} by {by}
            {live ? target.live === LiveWay.LINK && ", as a link" : target.placeLink && ", as a map link"}
          </T>
        </SendFooter>
      }
    >
      <Segments
        tabs
        fill
        low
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
          height={phone ? 220 : 250}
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

const titleOf = (p: Place, me?: Place) =>
  p === me ? "Where I am now" : p.name || p.address || "Point on the map";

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
  return (
    <>
      <Field
        hideLabel
        adds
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
        {found ? (
          found.map(known)
        ) : (
          <>
            {me &&
              row(
                me,
                "Where I am now",
                [me.address, `within ${accuracyOf(me)}`].filter(Boolean).join(", "),
                Locate,
              )}
            {point && row(point, "Point on the map", point.address && `Near ${point.address}`)}
            {props.near.map(known)}
          </>
        )}
        {found?.length === 0 && (
          <T size={14} muted>
            No place has this name. Select a point on the map.
          </T>
        )}
      </View>
    </>
  );
}

function LiveChoice(props: { who: string; target: Target; minutes: number; onMinutes: (m: number) => void }) {
  const { who, target } = props;
  const end = time(timestampFromMs(useNow(20) + props.minutes * 60_000));
  const text = {
    [LiveWay.NETWORK]: `${who} sees you move on a map in ${target.label}, until ${end}. You can stop before.`,
    [LiveWay.LINK]: `${target.people ? "" : `${target.label} has no live location. `}${who} gets a link to a map on your Tutti server. It stops working at ${end}.`,
    [LiveWay.UNSPECIFIED]: `${target.label} has no live location, and your Tutti server has no public address for a link.`,
  }[target.live ?? LiveWay.UNSPECIFIED];
  return (
    <>
      <View role="group" aria-label="For how long" style={{ gap: 10 }}>
        <T bold>For how long</T>
        <Segments fill low options={times} value={props.minutes} onChange={props.onMinutes} />
      </View>
      <T size={14} muted>
        {text}
      </T>
      {target.live !== LiveWay.UNSPECIFIED && (
        <T size={14} muted>
          This device sends the position. It stops when you close Tutti, so keep it open.
        </T>
      )}
    </>
  );
}
