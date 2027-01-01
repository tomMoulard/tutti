import type { Target } from "./Composer";
import {
  type Identity,
  LiveWay,
  type MailThread,
  type Message,
  type Network,
  type Person,
} from "./gen/tutti/v1/tutti_pb";
import { spaced } from "./phone";

/** The address as a person reads it. Many networks have only a code, which tells nothing. */
export const readable = (address: string) => (/^\+\d|^@|@.+\./.test(address) ? spaced(address) : "");

/** The name of a person on a network, without the codes and numbers that replace a name. */
const nameThere = (i: Identity) =>
  i.displayName === i.address || /^\+?[\d ]+$/.test(i.displayName) ? "" : i.displayName;

/** Where a person is on a network: the address, or the name there when the address is a code. */
export const placeName = (i: Identity | undefined) =>
  i ? readable(i.address) || nameThere(i) || spaced(i.phone) : "";

/** Where a person is at work, for example "@noor in Northlight". Empty outside a workspace, and with many of them. */
export function placeAtWork(i: Identity | undefined, n: Network | undefined): string {
  const [workspace = "", ...others] = new Set(n?.accounts.map((a) => a.workspace));
  if (!i || !workspace || others.length > 0) return "";
  const name = nameThere(i);
  if (i.network === "slack") {
    // The address of Slack is often only a code. People then know each other by the name.
    const handle = i.address.startsWith("@") ? i.address : name && `@${name}`;
    return handle && `${handle} in ${workspace}`;
  }
  const short = i.email.split("@")[0] || name;
  return short && `${short}, ${workspace}`;
}

/** The label of a network in a sentence. "Email" and "Phone" are words, and not names. */
export const inWords = (label: string) => (["Email", "Phone"].includes(label) ? label.toLowerCase() : label);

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

const newEmail = "new";

/** The discussion of a target, for the hub. Only an email to one person has it. */
export function readMail(id: string): { threadId?: string; newEmail?: boolean } {
  const thread = id.split("/")[2];
  return thread === newEmail ? { newEmail: true } : { threadId: thread };
}

/**
 * One target for each discussion that an email to this person can continue, and one that starts a
 * discussion. The first one is the usual one. Without a discussion, the target stays as it is.
 */
export function mailTargets(x: Target, threads: MailThread[], startsNew: boolean): Target[] {
  const { accountId } = readTarget(x.id);
  const mine = threads.filter((m) => !accountId || m.accountId === accountId);
  if (x.network !== "email" || mine.length === 0) return [x];
  const place = (id: string, discussion: string) => ({
    ...x,
    id: `email/${accountId}/${id || newEmail}`,
    discussion,
  });
  const old = mine.map((m) => place(m.id, m.subject));
  return startsNew ? [place("", ""), ...old] : [...old, place("", "")];
}

/** True for a target with a discussion that is not in the list any more. */
export const lostDiscussion = (targets: Target[], id = "") =>
  readMail(id).threadId !== undefined && !targets.some((x) => x.id === id);

/** The target with this ID, or the first one of the same network and account. */
export function findTarget(targets: Target[], id = ""): Target | undefined {
  const { network, accountId } = readTarget(id);
  const same = (x: Target) => {
    const other = readTarget(x.id);
    return other.network === network && (!accountId || other.accountId === accountId);
  };
  return targets.find((x) => x.id === id) ?? targets.find(same);
}

/** The networks where this person has an address. */
export const networksOf = (networks: Network[], person?: Person) =>
  networks.filter((n) => person?.identities.some((i) => i.network === n.id));

/** True when a file leaves as a link, because the network cannot carry it. */
export const sendsLink = (n: Network) => !n.canSendFiles && n.fileLinkDays > 0;
export const takesFiles = (n: Network) => n.canSendFiles || sendsLink(n);
/** What these networks get in place of a file. */
export const fileNotes = (networks: Network[], linkTime = (_: Network) => "") =>
  networks
    .filter((n) => !n.canSendFiles)
    .map((n) =>
      sendsLink(n)
        ? `${n.label} cannot carry files. It sends a link${linkTime(n)}.`
        : `${n.label} gets only the name of a file.`,
    )
    .join(" ");
/** The same, with the time that a link works. */
export const fileNotesWithTime = (networks: Network[]) =>
  fileNotes(networks, (n) => ` for ${n.fileLinkDays} days`);

/** The network where the other person wrote last. */
export const lastNetworkOf = (messages: Message[]) => messages.findLast((m) => !m.fromMe)?.network;

/** A link to a live location always ends, so only a network that moves the location takes one without an end. */
const takesLive = (n: Network, { live }: Message) =>
  !live || live.endsAt !== undefined || n.live === LiveWay.NETWORK;

/** The ones of these networks that can send a failed message in place of its own. The usual one is the first. */
export const othersFor = (networks: Network[], m: Message, usual = "") =>
  networks
    .filter((n) => n.id !== m.network && (takesFiles(n) || !m.attachments.length) && takesLive(n, m))
    .sort((a, b) => Number(b.id === usual) - Number(a.id === usual));

/**
 * The networks that the composer shows. A hidden one stays when it is in keep,
 * or when the person has no other one.
 */
export function offered(networks: Network[], keep: string[] = []): Network[] {
  const visible = networks.filter((n) => !n.hideInComposer || keep.includes(n.id));
  return visible.length > 0 ? visible : networks;
}

/** What a message becomes on these networks. */
export const wayOf = (networks: Network[], relay = false) => ({
  networks,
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

/** Where an undone message goes back to: an email also has its discussion. */
export function undoneTarget(networks: Network[], m: Message): string {
  const id = targetOf(networks, m);
  return m.network === "email" && !m.replyTo
    ? `email/${readTarget(id).accountId}/${m.threadId || newEmail}`
    : id;
}
