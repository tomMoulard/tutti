import { create } from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { onNotification } from "./api";
import { onlyTouch } from "./device";
import {
  type Activity,
  ActivityKind,
  BannerButton,
  type Chat,
  type NotificationSettings,
  NotificationSettingsSchema,
  NotifySound,
  NotifyWaySchema,
  type SubscribeResponse,
} from "./gen/tutti/v1/tutti_pb";
import { chatKey, isMuted } from "./prefs";
import { hasPush, startPush } from "./push";
import { askShellToNotify, shell } from "./shell";

/** What this browser permits. "none" means that it has no notifications. */
export const notifyState = (): NotificationPermission | "none" => {
  const app = shell();
  if (app) return app.notifyState() as NotificationPermission;
  return typeof Notification === "undefined" ? "none" : Notification.permission;
};

/** The browser shows its question only after a click. */
export const askToNotify = async () => {
  const app = shell();
  await (app ? askShellToNotify(app) : Notification.requestPermission());
  return notifyState();
};

/** The events in the order of the page. The hub has the same defaults. */
export const events = [
  { id: "vip", title: "A VIP writes", start: "banner sound badge phone watch" },
  { id: "person", title: "A person writes", start: "banner sound badge phone watch" },
  { id: "team", title: "A team writes", start: "badge" },
  { id: "mention", title: "Someone mentions you", start: "banner sound badge phone watch" },
  { id: "reaction", title: "Someone reacts", start: "" },
  { id: "failed", title: "A message was not sent", start: "banner sound badge phone" },
  { id: "assistant", title: "The assistant needs you", start: "banner badge phone" },
  { id: "workflow", title: "A workflow failed", start: "banner badge" },
  { id: "call", title: "A call you missed", start: "banner sound badge phone watch" },
];
/** The user asks for a reminder, so the table does not have it. */
const reminder = { id: "reminder", start: "banner sound badge phone watch" };
const everyEvent = [...events, reminder];
export const parts = ["banner", "sound", "badge", "phone", "watch"] as const;
export type Part = (typeof parts)[number];

/** Tells if an event uses a part, such as the badge. */
export function uses(n: NotificationSettings | undefined, event: string, part: Part): boolean {
  const start =
    everyEvent
      .find((e) => e.id === event)
      ?.start.split(" ")
      .includes(part) ?? false;
  return n?.ways[event]?.[part] ?? start;
}

/** How much tells the user. */
export type Amount = "everything" | "people" | "nothing";

/** The complete table for one amount. A message that did not leave always tells the user. */
export function waysOf(amount: Amount): NotificationSettings["ways"] {
  if (amount === "people") return {};
  const on = amount === "everything";
  return Object.fromEntries(
    everyEvent
      .filter((e) => on || e.id !== "failed")
      .map((e) => [e.id, create(NotifyWaySchema, Object.fromEntries(parts.map((p) => [p, on])))]),
  );
}

/** The amount of the present table. Undefined when the user made a different one. */
export function amountOf(n?: NotificationSettings): Amount | undefined {
  const same = (amount: Amount) => {
    const ways = create(NotificationSettingsSchema, { ways: waysOf(amount) });
    return everyEvent.every((e) => parts.every((p) => uses(n, e.id, p) === uses(ways, e.id, p)));
  };
  return (["people", "everything", "nothing"] as const).find(same);
}

let audio: AudioContext | undefined;

/** The pitch of each tone, and the time of one tone in seconds. */
const tones: Record<NotifySound, { pitches: number[]; time: number; type?: OscillatorType }> = {
  [NotifySound.UNSPECIFIED]: { pitches: [660, 880], time: 0.12 },
  [NotifySound.TONES]: { pitches: [660, 880], time: 0.12 },
  [NotifySound.SOFT]: { pitches: [440], time: 0.35 },
  [NotifySound.BELL]: { pitches: [1320, 1056], time: 0.45 },
  [NotifySound.NONE]: { pitches: [], time: 0 },
  [NotifySound.KNOCK]: { pitches: [180, 180], time: 0.07, type: "triangle" },
};

/** Plays a sound. A browser permits it only after the first click. */
export function play(sound: NotifySound, network = "") {
  if (typeof AudioContext === "undefined") return;
  audio ??= new AudioContext();
  if (audio.state === "suspended") return void audio.resume();
  const { pitches, time, type = "sine" } = tones[sound];
  // The same network always has the same pitch, up to half an octave away.
  const step = network ? ([...network].reduce((sum, c) => sum + c.charCodeAt(0), 0) % 13) - 6 : 0;
  for (const [i, pitch] of pitches.entries()) {
    const at = audio.currentTime + i * (time * 0.9);
    const tone = audio.createOscillator();
    const volume = audio.createGain();
    tone.type = type;
    tone.frequency.value = pitch * 2 ** (step / 12);
    volume.gain.setValueAtTime(0.08, at);
    volume.gain.exponentialRampToValueAtTime(0.001, at + time);
    tone.connect(volume).connect(audio.destination);
    tone.start(at);
    tone.stop(at + time);
  }
}

export const buttons = [
  { value: BannerButton.DRAFT, id: "draft", label: "Draft a reply", opens: true },
  { value: BannerButton.REPLY, id: "reply", label: "Reply", opens: true },
  { value: BannerButton.ARCHIVE, id: "archive", label: "Archive", opens: false },
  { value: BannerButton.READ, id: "read", label: "Mark as read", opens: false },
  { value: BannerButton.MUTE_HOUR, id: "mutehour", label: "Mute 1 hour", opens: false },
  { value: BannerButton.ONLY_NAMED, id: "onlynamed", label: "Only when named", opens: false },
];

/** The buttons that a notification has. The hub has the same start. */
export function buttonsOf(n: NotificationSettings | undefined): BannerButton[] {
  if (n?.noButtons) return [];
  return n?.buttons.length ? n.buttons : [BannerButton.DRAFT, BannerButton.ARCHIVE];
}

/** The times of the summary, in minutes after midnight. The hub has the same start. */
export function summaryTimes(n: NotificationSettings): number[] {
  if (n.noSummary) return [];
  return n.summaryMinutes.length > 0 ? n.summaryMinutes : [8 * 60, 18 * 60];
}

/**
 * What a click on a notification wants: "personId/1", or "personId/1#archive".
 * A press can wait on the phone, so the phone also gives the time of the
 * notification: "personId/1#read@1767225600000". The time of the press is after
 * it: "personId/1#mutehour@1767225600000@1767229200000". A chat that the open space
 * does not show has its space: "personId/1/2", or "personId/1/" for "Everything".
 */
export function readTarget(text: string) {
  const [target = "", press = ""] = text.split("#");
  const [kind = "", value = "", space] = target.split("/");
  const [button, at, pressedAt] = press.split("@");
  return {
    kind,
    value,
    space,
    button: buttons.find((b) => b.id === button)?.value,
    at: at ? Number(at) : undefined,
    pressedAt: pressedAt ? Number(pressedAt) : undefined,
  };
}

function targetOf(e: SubscribeResponse): string {
  if (e.notification?.summary) return "activity";
  const chat = e.personId ? `personId/${e.personId}` : e.teamId ? `teamId/${e.teamId}` : "";
  const space = e.notification?.spaceId;
  return space === undefined ? chat : `${chat}/${space}`;
}

/**
 * In a different space only "Reply" works, because it opens the chat. Nobody is
 * named in the chat of one person. The hub has the same rules.
 */
const canPress = (button: BannerButton, target: string, spaceId?: string) =>
  spaceId === undefined
    ? button !== BannerButton.ONLY_NAMED || target.startsWith("teamId/")
    : button === BannerButton.REPLY;

/** Shows a notification that can have buttons. It returns false when the browser cannot. */
async function showWithWorker(title: string, options: NotificationOptions, shown: typeof buttons) {
  try {
    await navigator.serviceWorker.register("/notify.js");
    const worker = await navigator.serviceWorker.ready;
    // The push service was faster than this page.
    const [old] = await worker.getNotifications({ tag: options.tag });
    if (old?.data?.id === options.data.id) return true;
    const actions = shown.map((b) => ({ action: b.id, title: b.label }));
    await worker.showNotification(title, { ...options, actions, renotify: true } as NotificationOptions);
    return true;
  } catch {
    return false;
  }
}

/**
 * Shows the notifications of the hub. While the user looks at Tutti, the
 * numbers in the list are sufficient, so there is a sound only.
 */
export function startNotifications(
  settings: () => NotificationSettings | undefined,
  open: (target: string) => void,
): () => void {
  const worker = typeof navigator === "undefined" ? undefined : navigator.serviceWorker;
  const onMessage = (e: MessageEvent) => {
    const { target, button } = e.data as { target?: string; button?: string };
    if (target) open(button ? `${target}#${button}` : target);
  };
  worker?.addEventListener("message", onMessage);
  void startPush();
  onNotification((e) => {
    const n = e.notification;
    if (!n || typeof document === "undefined") return;
    const s = settings();
    const app = shell();
    const looks = app ? app.looks() : document.hasFocus();
    const wanted = app || onlyTouch() ? n.phone : n.banner;
    const banner = wanted && !looks && notifyState() === "granted";
    // The device plays its sound with the banner, and it follows its own quiet
    // time. Tutti plays a sound that the device does not have.
    const sound = s?.sound ?? NotifySound.UNSPECIFIED;
    const own =
      !banner || sound !== NotifySound.UNSPECIFIED || s?.soundByNetwork || s?.ignoreDeviceQuiet || false;
    const quiet = !s?.ignoreDeviceQuiet && (app?.isQuiet?.() ?? false);
    if (n.sound && own && !quiet) play(sound, s?.soundByNetwork ? n.network : "");
    if (!banner) return;
    const target = targetOf(e);
    const silent = own || !n.sound;
    const has = buttonsOf(s);
    // A hidden chat has no target, and so it has no buttons.
    const shown = buttons.filter(
      (b) => target.includes("/") && has.includes(b.value) && canPress(b.value, target, n.spaceId),
    );
    if (app?.notifyWith) {
      const at = n.at ? `@${timestampMs(n.at)}` : "";
      const options = {
        id: n.id, // Firebase can bring the same notification.
        silent,
        local: !n.watch,
        public: s?.showWhenLocked ?? false,
        buttons: shown.map(({ id, label, opens }) => ({ id: opens ? id : id + at, label, opens })),
      };
      return app.notifyWith(n.title, n.body, target, JSON.stringify(options));
    }
    if (app) return app.notify(n.title, n.body, target);
    const options = { body: n.body, tag: target || "tutti", silent, data: { target, id: n.id } };
    // A browser of a phone lets only the service worker show a notification.
    const plain = () => {
      try {
        const banner = new Notification(n.title, options);
        banner.onclick = () => {
          window.focus();
          if (target) open(target);
          banner.close();
        };
        return true;
      } catch {
        return false;
      }
    };
    if (shown.length === 0 && !hasPush() && plain()) return;
    void showWithWorker(n.title, options, shown).then((ok) => ok || plain());
  });
  // The next screen has its own listener. Two of them act two times.
  return () => worker?.removeEventListener("message", onMessage);
}

const kindEvents: Partial<Record<ActivityKind, string>> = {
  [ActivityKind.MENTION]: "mention",
  [ActivityKind.THREAD]: "mention",
  [ActivityKind.REACTION]: "reaction",
  [ActivityKind.FAILED]: "failed",
  [ActivityKind.CALL]: "call",
  [ActivityKind.REMINDER]: "reminder",
};

/** The number of the badge: the chats with something new, or each new thing. */
export function countBadge(
  n: NotificationSettings | undefined,
  chats: Chat[],
  lines: Activity[],
  /** The number of messages that wait for an answer to the assistant. */
  waiting: number,
  /** The number of runs that failed since the user looked at the workflows. */
  failedRuns: number,
): number {
  const counts = new Map<string, number>();
  const add = (key: string, by = 1) => counts.set(key, (counts.get(key) ?? 0) + by);
  const quiet = new Set(chats.filter((c) => isMuted(c) || c.flags?.archived).map(chatKey));
  const full = new Set<string>(); // The number of a chat already has its mentions.
  for (const c of chats) {
    const key = chatKey(c);
    if (c.unread === 0 || (quiet.has(key) && !c.vipUnread)) continue;
    const event = c.vipUnread ? "vip" : c.target.case === "teamId" ? "team" : "person";
    if (!uses(n, event, "badge")) continue;
    full.add(key);
    add(key, c.unread);
  }
  for (const a of lines) {
    const event = kindEvents[a.kind];
    const key = `${a.chat.case}/${a.chat.value}`;
    if (!a.unread || !event || !uses(n, event, "badge")) continue;
    if (event === "mention" && full.has(key)) continue;
    const always = event === "failed" || event === "reminder" || a.kind === ActivityKind.MENTION;
    if (quiet.has(key) && !always) continue;
    add(key);
  }
  if (waiting > 0 && uses(n, "assistant", "badge")) add("assistant", waiting);
  if (failedRuns > 0 && uses(n, "workflow", "badge")) add("workflow", failedRuns);
  if (n?.noBadge) return 0;
  return n?.badgeCountsMessages ? [...counts.values()].reduce((a, b) => a + b, 0) : counts.size;
}

/** Writes the number of new messages in the title of the page. */
export function showCount(unread: number) {
  if (typeof document === "undefined") return;
  document.title = unread > 0 ? `(${unread}) Tutti` : "Tutti";
  const app = navigator as Navigator & { setAppBadge?: (n: number) => Promise<void> };
  void app.setAppBadge?.(unread).catch(() => undefined);
}
