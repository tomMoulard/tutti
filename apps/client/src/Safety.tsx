import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { Preview } from "./ContactPhoto";
import { pickFiles } from "./files";
import { ChangeKind, type Chat, type Identity, type Network, type Presence } from "./gen/tutti/v1/tutti_pb";
import { Picture, Plus } from "./icons";
import {
  Button,
  Card,
  ErrorText,
  Field,
  ListRow,
  Net,
  PickList,
  Row,
  Section,
  Sheet,
  SheetButtons,
  T,
} from "./kit";
import { shrink } from "./pictures";
import { readable } from "./targets";
import { dayAt } from "./time";

// What the networks know about people: who is blocked, who is online, and your
// own name, text, and photo.

/** The best news of all the networks: online now, or the last time. */
function newest(all: Presence[]): Presence | undefined {
  const at = (p: Presence) => p.lastSeen?.seconds ?? 0n;
  return all.find((p) => p.online) ?? all.toSorted((a, b) => (at(b) > at(a) ? 1 : -1)).at(0);
}

const refresh = 60_000;

/** "Online on Telegram", or the time of the last visit. */
export function PresenceLine(props: { personId: string; networks: Network[] }) {
  const { personId } = props;
  const { data, reload } = useLive(
    `presence/${personId}`,
    [ChangeKind.PRESENCE],
    (hub) => hub.getPresence({ personId }),
    (c) => c.personId === personId,
  );
  useEffect(() => {
    // A network without news of its own gets the question again.
    const timer = setInterval(() => {
      if (!document.hidden) void reload();
    }, refresh);
    return () => clearInterval(timer);
  }, [reload]);
  const now = newest(data?.presences ?? []);
  if (!now) return null;
  const label = props.networks.find((n) => n.id === now.network)?.label ?? now.network;
  return (
    <T size={13} muted lines={1} style={{ flexShrink: 1, paddingLeft: 4 }}>
      {now.online ? `Online on ${label}` : `Last seen ${dayAt(now.lastSeen)}`}
    </T>
  );
}

type Block = { name: string; identity: Identity; network: Network };

/** Asks before the block of a person on one network. */
function BlockSheet(props: Block & { onClose: () => void }) {
  const { identity: i, network: n, name, onClose } = props;
  const { run, error, busy } = useAction();
  const block = () =>
    void run(() => api.setBlocked({ network: n.id, address: i.address, blocked: true })).then(
      (ok) => ok && onClose(),
    );
  return (
    <Sheet title={`Block ${name} on ${n.label}?`} onClose={onClose}>
      <T>
        {n.label} stops the messages and calls of {name}. The chat stays in Tutti, and the other networks of
        this person stay open.
      </T>
      {!n.canUnblock && <T>Tutti cannot end this block. Only the app of {n.label} can.</T>}
      <ErrorText text={error} />
      <SheetButtons>
        <Button label="Cancel" onPress={onClose} />
        <Button kind="danger" label="Block" disabled={busy} onPress={block} />
      </SheetButtons>
    </Sheet>
  );
}

/** Many networks have only a code for an address, and a code tells nothing. */
const blockedName = (p: { name: string; address: string }) =>
  p.name || readable(p.address) || "A person without a name";

/** The persons of these chats that Tutti can block, each one on each network. */
const blockable = (chats: Chat[], networks: Network[]): Block[] =>
  chats.flatMap((c) =>
    c.target.case === "personId"
      ? c.identities.flatMap((identity) => {
          const network = networks.find((n) => n.id === identity.network);
          return network?.canBlock && !identity.blocked ? [{ name: c.title, identity, network }] : [];
        })
      : [],
  );

/** Selects who to block, and on which network. */
function BlockList(props: { people: Block[]; onPick: (b?: Block) => void; onClose: () => void }) {
  const { people } = props;
  return (
    <Sheet title="Block a person" onClose={props.onClose}>
      <PickList
        alone
        label="People"
        search="Find a person"
        none="No person matches this search."
        selected={[]}
        rows={people.map(({ name, identity, network }) => ({
          id: identity.id,
          label: name,
          detail: network.label,
          hint: `Block ${name} on ${network.label}`,
          also: `${network.label} ${identity.address}`,
        }))}
        onPick={(id) => props.onPick(people.find((x) => x.identity.id === id))}
      />
    </Sheet>
  );
}

/** All the people that you blocked, on each network, and a button to block one more. */
export function BlockedPeople(props: { chats: Chat[] }) {
  const { data: nets } = useLive("networks", [ChangeKind.ACCOUNT], (hub) => hub.listNetworks({}));
  const { data, error: missing } = useLive("blocked", [ChangeKind.DIRECTORY, ChangeKind.ACCOUNT], (hub) =>
    hub.listBlocked({}),
  );
  const { run, error, busy } = useAction();
  const [selects, setSelects] = useState(false);
  const [asks, setAsks] = useState<Block>();
  const network = (id: string) => nets?.networks.find((n) => n.id === id);
  const label = (id: string) => network(id)?.label ?? id;
  if (nets && !nets.networks.some((n) => n.canBlock)) return null;
  const failed = data?.failedNetworks ?? [];
  return (
    <Section
      title="Blocked people"
      note="The messages and calls of a person stop on one network. The chat stays in Tutti."
    >
      {data && (
        <Card>
          {data.people.map((p) => (
            <ListRow
              key={`${p.network}/${p.address}`}
              left={<Net network={p.network} />}
              title={blockedName(p)}
              subtitle={network(p.network)?.canUnblock ? label(p.network) : `Unblock in ${label(p.network)}`}
              right={
                network(p.network)?.canUnblock && (
                  <Button
                    label="Unblock"
                    hint={`Unblock ${blockedName(p)} on ${label(p.network)}`}
                    disabled={busy}
                    onPress={() =>
                      void run(() =>
                        api.setBlocked({ network: p.network, address: p.address, blocked: false }),
                      )
                    }
                  />
                )
              }
            />
          ))}
          {data.people.length === 0 && <ListRow title="Nobody" />}
        </Card>
      )}
      <Row>
        <Button icon={Plus} label="Block a person" onPress={() => setSelects(true)} />
      </Row>
      {selects && (
        <BlockList
          people={blockable(props.chats, nets?.networks ?? [])}
          onPick={(person) => {
            setSelects(false);
            setAsks(person);
          }}
          onClose={() => setSelects(false)}
        />
      )}
      {asks && <BlockSheet {...asks} onClose={() => setAsks(undefined)} />}
      {failed.length > 0 && (
        <T size={14} muted>
          No answer from {failed.map(label).join(", ")}. The list can be incomplete.
        </T>
      )}
      <ErrorText text={error || missing} />
    </Section>
  );
}

const largest = 640;

/** Your own name, text, and photo on one network. */
export function ProfileSheet(props: { accountId: string; label: string; onClose: () => void }) {
  const { accountId, label } = props;
  const { data, error: missing } = useLive(`profile/${accountId}`, [], (hub) =>
    hub.getProfile({ accountId }),
  );
  const [name, setName] = useState<string>();
  const [status, setStatus] = useState<string>();
  // An empty photo removes the one of the network.
  const [photo, setPhoto] = useState<Uint8Array<ArrayBuffer>>();
  const { run, error, busy } = useAction();
  const old = data?.profile;
  const face = photo ?? old?.photo;
  const url = useUrl(face);
  const changed =
    (name !== undefined && name.trim() !== old?.name) ||
    (status !== undefined && status.trim() !== old?.status) ||
    photo !== undefined;
  const save = () =>
    void run(() =>
      api.setProfile({
        accountId,
        name: name !== undefined && name.trim() !== old?.name ? name.trim() : undefined,
        status: status !== undefined && status.trim() !== old?.status ? status.trim() : undefined,
        photo,
      }),
    ).then((ok) => ok && props.onClose());
  return (
    <Sheet title={`Your profile on ${label}`} onClose={props.onClose}>
      <T muted>The people on {label} see this.</T>
      {old && data && (
        <>
          <View style={{ alignItems: "center", gap: 12 }}>
            <View role="img" aria-label={url ? "Your photo" : "No photo"}>
              <Preview name={(name ?? old.name) || label} size={96} url={url} />
            </View>
          </View>
          {data.canSetPhoto && (
            <Card>
              <ListRow
                icon={Picture}
                title="Choose from your photos"
                opens
                onPress={() =>
                  pickFiles(
                    (files) =>
                      void run(async () => {
                        const file = files?.[0];
                        if (!file) return;
                        // The networks show a square, as this page does.
                        const square = await shrink(file, largest, { square: true });
                        setPhoto(new Uint8Array(await square.arrayBuffer()));
                      }),
                    { only: "image/*" },
                  )
                }
              />
              {url && <ListRow title="Remove the photo" onPress={() => setPhoto(new Uint8Array())} />}
            </Card>
          )}
          {data.canSetName && (
            <Field label="Name" maxLength={60} value={name ?? old.name} onChangeText={setName} />
          )}
          {data.canSetStatus && (
            <Field
              label="About you"
              maxLength={data.maxStatus || undefined}
              value={status ?? old.status}
              onChangeText={setStatus}
            />
          )}
        </>
      )}
      <ErrorText text={error || missing} />
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label="Save"
          disabled={busy || !changed || (data?.canSetName && !(name ?? old?.name ?? "").trim())}
          onPress={save}
        />
      </SheetButtons>
    </Sheet>
  );
}

/** An address for the bytes of a picture, while the screen shows it. */
function useUrl(data?: Uint8Array): string | undefined {
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    if (!data?.length) return setUrl(undefined);
    const now = URL.createObjectURL(new Blob([data.slice()]));
    setUrl(now);
    return () => URL.revokeObjectURL(now);
  }, [data]);
  return url;
}
