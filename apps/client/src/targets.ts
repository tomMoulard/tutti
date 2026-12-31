import type { Target } from "./Composer";
import { type Identity, LiveWay, type Message, type Network, type Person } from "./gen/tutti/v1/tutti_pb";

/** The address when a person can read it. Many networks have only a code, which tells nothing. */
export const readable = (address: string) => (/^\+\d|^@|@.+\./.test(address) ? address : "");

/** The name of a person on a network, without the codes and numbers that replace a name. */
const nameThere = (i: Identity) =>
  i.displayName === i.address || /^\+?[\d ]+$/.test(i.displayName) ? "" : i.displayName;

/** The address as a person reads it. A code of the network has its name in place. */
export const placeName = (i: Identity | undefined) =>
  i ? readable(i.address) || nameThere(i) || i.phone : "";

/** The name of a person on a network, then the address when a person can read it. */
export const whoThere = (i: Identity | undefined) =>
  i ? [nameThere(i), readable(i.address) || i.phone].filter(Boolean).join(", ") : "";

/** For example "An SMS" or "A Slack". */
export const withArticle = (label: string) => `${/^([AEIOX]|SMS)/.test(label) ? "An" : "A"} ${label}`;

/** The name of your own account, when you have many on one network. */
export function accountName(n: Network | undefined, accountId: string): string {
  if (!n || n.accounts.length < 2) return "";
  const a = n.accounts.find((x) => x.id === accountId);
  return a?.name || a?.address || "your first account";
}

/** A target is a network, and also your account when you have many there. */
export function targetId(n: Network | undefined, accountId = ""): string {
  return n && n.accounts.length > 1 && accountId ? `${n.id}/${accountId}` : (n?.id ?? "");
}

/** The network and the account of a target, for the hub. */
export function readTarget(id: string): { network: string; accountId: string } {
  const [network = "", accountId = ""] = id.split("/");
  return { network, accountId };
}

/** The networks where this person has an address. */
export const networksOf = (networks: Network[], person?: Person) =>
  networks.filter((n) => person?.identities.some((i) => i.network === n.id));

/** The ones of these networks that can send a failed message in place of its own. */
export const othersFor = (networks: Network[], m: Message) =>
  networks.filter((n) => n.id !== m.network && (n.canSendFiles || !m.attachments.length));

/**
 * The networks that the composer shows. A hidden one stays when it is in keep,
 * or when the person has no other one.
 */
export function offered(networks: Network[], keep: string[] = []): Network[] {
  const visible = networks.filter((n) => !n.hideInComposer || keep.includes(n.id));
  return visible.length > 0 ? visible : networks;
}

/** How a clear picture, a place, and a live location go to these networks. */
export const wayOf = (networks: Network[], relay = false) => ({
  fillsClear: networks.filter((n) => n.fillsClear),
  ...wayOfPlaces(networks, relay),
});

/** A relay team gets links only. */
function wayOfPlaces(networks: Network[], relay: boolean): Pick<Target, "placeLink" | "live"> {
  const [first] = networks;
  if (!relay) return { placeLink: !first?.hasPlaces, live: first?.live };
  const reaches = networks.every((n) => n.live !== LiveWay.UNSPECIFIED);
  return { placeLink: true, live: reaches ? LiveWay.LINK : LiveWay.UNSPECIFIED };
}

/** One target for each of your accounts on these networks. */
export function targetsOf(networks: Network[], more: (n: Network) => Partial<Target>): Target[] {
  return networks.flatMap((n) => {
    const one = {
      id: n.id,
      label: n.label,
      network: n.id,
      detail: "",
      files: n.canSendFiles,
      signature: n.signature,
      ...wayOf([n]),
      ...more(n),
    };
    if (n.accounts.length < 2) return [one];
    return n.accounts.map((a) => ({ ...one, id: targetId(n, a.id), from: accountName(n, a.id) }));
  });
}

export const targetOf = (networks: Network[], m: Message) =>
  targetId(
    networks.find((n) => n.id === m.network),
    m.accountId,
  );
