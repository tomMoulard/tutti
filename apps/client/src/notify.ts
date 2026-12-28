import { onNotification } from "./api";
import type { SubscribeResponse } from "./gen/tutti/v1/tutti_pb";

/** What this browser permits. "none" means that it has no notifications. */
export const notifyState = () =>
  typeof Notification === "undefined" ? ("none" as const) : Notification.permission;

/** The browser shows its question only after a click. */
export const askToNotify = () => Notification.requestPermission();

let audio: AudioContext | undefined;

/** Two short tones. A browser permits a sound only after the first click. */
function beep() {
  if (typeof AudioContext === "undefined") return;
  audio ??= new AudioContext();
  if (audio.state === "suspended") return void audio.resume();
  for (const [i, pitch] of [660, 880].entries()) {
    const at = audio.currentTime + i * 0.11;
    const tone = audio.createOscillator();
    const volume = audio.createGain();
    tone.frequency.value = pitch;
    volume.gain.setValueAtTime(0.08, at);
    volume.gain.exponentialRampToValueAtTime(0.001, at + 0.12);
    tone.connect(volume).connect(audio.destination);
    tone.start(at);
    tone.stop(at + 0.12);
  }
}

/**
 * Shows the notifications of the hub. While the user looks at Tutti, the
 * numbers in the list are sufficient, so there is a sound only.
 */
export function startNotifications(open: (e: SubscribeResponse) => void) {
  onNotification((e) => {
    const n = e.notification;
    if (!n || typeof document === "undefined") return;
    const looks = document.hasFocus();
    if (n.sound) beep();
    if (looks || !n.banner || notifyState() !== "granted") return;
    const shown = new Notification(n.title, { body: n.body, tag: e.personId || e.teamId, silent: true });
    shown.onclick = () => {
      window.focus();
      open(e);
      shown.close();
    };
  });
}

/** Writes the number of new messages in the title of the page. */
export function showCount(unread: number) {
  if (typeof document === "undefined") return;
  document.title = unread > 0 ? `(${unread}) Tutti` : "Tutti";
  const app = navigator as Navigator & { setAppBadge?: (n: number) => Promise<void> };
  void app.setAppBadge?.(unread).catch(() => undefined);
}
