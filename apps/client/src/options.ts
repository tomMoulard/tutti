/** The pages of the settings. */
export type Tab =
  | "everyday"
  | "account"
  | "networks"
  | "spaces"
  | "look"
  | "fonts"
  | "chats"
  | "notifications"
  | "rules"
  | "gestures"
  | "keys"
  | "people"
  | "assistant"
  | "privacy"
  | "advanced"
  | "version";

/** The row that holds what few people change. */
export const foldedTitle = "More options";

/** The options of each page, with more words for the search after a colon. */
const byPage: Partial<Record<Tab, string[]>> = {
  everyday: ["Notify me: notifications everything people nothing"],
  account: [
    "Account password: change login",
    "Google: connect remove log in account",
    "Apple: connect remove log in account",
    "New people can join: sign up register",
    "Log out: session end",
  ],
  networks: [
    "Show in the composer: hide",
    "Import older messages: history",
    "Tell people you read their message: receipts",
    "Save files by itself: download photos",
    "Save photos to the camera roll: phone gallery",
    "Send photos in full quality: small",
    "Signature",
  ],
  spaces: [
    "Switch by itself: hours days weekdays of work open close",
    "Outside its hours: closed dot number nothing",
    "Show “Everything” in the menu: both all",
  ],
  look: [
    "Follow this device: system automatic",
    "Language: english of tutti",
    "Theme: dark light black",
    "Destination colour: color highlight yellow",
    "High contrast",
    "Colours: colors set palette theme own sepia ocean forest rose midnight plum monokai",
    "Density: compact comfortable space",
    "Text: size letters",
    "Text size: letters",
    "Corners: round square",
    "Fonts: letters serif google typeface file",
    "Background picture: wallpaper photo",
    "Chat list width",
    "When the chat list is folded",
    "Fold it by itself: chat list narrow window",
    "Longest line of a message: width",
    "Message style: bubbles lines compact",
    "Photos in chats: avatar sender teams",
    "Name of the sender: full short first",
    "Names in a mention: full short first @",
    "Contact photo: picture initials",
    "Network icons: color",
    "Network icon: never point",
    "Network names",
    "Clock: hours 12 24 time",
    "Dates: day month year",
    "First day of the week: monday sunday saturday",
    "Time zone: clock travel city",
    "Translate messages: language",
    "Languages you read: translate",
    "Group messages sent within: minutes",
    "Movement and animation: motion",
  ],
  chats: [
    "Order: sort chats",
    "New messages from VIPs at the top: important first",
    "Keep the order while you look",
    "Sections: groups pinned",
    "Show threads: replies",
    "Build threads from quotes: whatsapp sms telegram",
    "Follow a thread",
    "Open a thread: beside full",
    "The line “New” goes away: unread",
    "Lines of text for each chat: preview",
    "Show drafts that are ready",
    "Archive quiet chats: old days",
    "Archive a quiet chat after: days old",
    "Open Tutti on: start last chat activity",
    "Send with: enter key",
    "Return key sends: enter",
    "Undo send: cancel seconds",
    "If sending fails: error retry, try again by itself",
    "Reply by: network ask",
    "Email from the main chat",
    "Reply to an email with several people: all",
    "Warn before a reply to many people",
    "Ask before a first message: new person",
    "Correct spelling",
    "Turn :) into an emoji: smiley",
    "Use Markdown: bold format",
    "Quick reactions: emoji",
    "When you forward, say who wrote it",
    "Tell people that you read their message: receipts",
    "Show when you are typing: signal",
    "Show link previews: page",
    "Play videos and GIFs: autoplay",
    "Save files by itself: download photos",
    "Save photos to the camera roll: phone gallery",
    "Save files in: place folder downloads ask",
    "Voice messages as text: transcribe",
    "Voice messages become text: server device tinyasr",
    "Voice speed: listen fast",
    "Remove the place from photos: location gps",
    "Translate messages: language",
    "Where Tutti translates: server model device offline",
    "Into: translate language",
    "Languages you read: translate",
  ],
  notifications: [
    "Devices that get notifications: push closed test remove phone",
    "Also in quiet hours: VIP important star person",
    "Follow Do Not Disturb and Focus: quiet silent",
    "Follow Do Not Disturb: focus quiet silent",
    "Also every night: quiet hours",
    "Weekend, work networks: saturday sunday quiet",
    "While your calendar says busy: quiet meeting",
    "Who can still reach you: exceptions quiet",
    "Put quiet chats in one summary: time",
    "Written by: summary assistant",
    "What it shows: activity dot",
    "Clear the dot: activity",
    "Add a word: keyword alert",
    "Sound: ring",
    "Different sound for each network",
    "Show the text: hide preview locked phone",
    "Buttons on the banner: reply archive",
    "Badge counts: number icon",
  ],
  gestures: [
    "Swipe right on a page: back",
    "Tap once: picture video file viewer",
    "Double tap a picture: zoom viewer",
    "Double tap a video: seconds viewer",
    "Swipe left or right: next picture viewer",
    "Swipe down: close picture viewer",
    "Two fingers: zoom picture viewer",
    "Press and hold a file: picture video viewer",
    "Swipe distance",
    "Long swipe starts at",
    "Vibrate",
    "Double tap and hold speed",
    "Undo after a gesture: seconds",
    "Swap left and right: hand",
    "Two-finger swipe on a chat: trackpad",
    "Middle click: mouse",
    "Drag a chat onto another: merge team",
    "Drop a file on a chat",
    "Point at a chat: hover buttons",
    "Hold the send button: later",
    "Swipe the network icon: composer",
    "Pull down on the list: refresh search",
  ],
  rules: [
    "Read receipts: network",
    "Typing signal: network",
    "Undo send: network seconds",
    "Quiet hours: network night",
    "Keep messages: network delete old days",
    "Save files: network download photos",
    "Camera roll: network photos phone",
    "On a new message: assistant network level",
    "Reply language: network",
  ],
  people: [
    "Update contacts by itself: address book phone import",
    "Suggest chats of the same person: merge duplicate",
  ],
  assistant: [
    "Assistant everywhere: when a message arrives level draft reply nothing",
    "Writes to someone new: person",
    "Sends more than 20 messages a day: limit",
  ],
  privacy: [
    "Lock Tutti: time minutes",
    "Lock now",
    "Open with: touch id face fingerprint passkey",
    "Blur Tutti in the app switcher",
    "Block screenshots",
    "Hidden now: chats",
    "Lock again by itself: hidden chats minutes",
    "When unlocked, show them: hidden chats group",
    "Forward from hidden chats",
    "Notifications: hidden chats",
    "Find them in search: hidden chats",
    "Their photos go to the camera roll: hidden chats phone",
    "The assistant can read them by itself: hidden chats",
    "Passphrase: change password lock",
    "Stored on: server computer",
    "Keep messages: delete old days",
    "Keep messages that the author deletes: deleted for everyone unsend",
    "Space used: clean up files disk",
    "Chats: assistant read",
    "Files: assistant read",
    "Export everything: backup zip",
    "Delete everything in Tutti: erase",
  ],
  advanced: [
    "API: script program rest server",
    "Command line: terminal script send search",
    "MCP server: agent token claude",
    "Your own CSS: style look",
    "Logs: errors problem",
    "Sort messages by topic: assistant",
    "Messages in a day: assistant limit",
    "Clear the conversation: assistant delete questions answers",
    "The assistant can use my free and busy times: calendar",
    "Keep a copy on this device: offline",
    "Open Tutti with the passphrase only: lock fingerprint face",
  ],
  version: ["Version of this device: number docker image server", "Checked for a new version: update"],
};

/** The pages of a phone have these names, and not the ones of a computer. */
const onlyPhone = ["Text size", "Follow Do Not Disturb"];
/** A phone has no mouse, no second column, and shorter pages for the notifications and for experts. */
const onlyComputer = [
  "Text",
  "Chat list width",
  "When the chat list is folded",
  "Fold it by itself",
  "Longest line of a message",
  "Open a thread",
  "Follow Do Not Disturb and Focus",
  "Weekend, work networks",
  "Put quiet chats in one summary",
  "Written by",
  "What it shows",
  "Clear the dot",
  "Add a word",
  "Sound",
  "Different sound for each network",
  "Show the text",
  "Buttons on the banner",
  "Badge counts",
  "Two-finger swipe on a chat",
  "Middle click",
  "Drag a chat onto another",
  "Drop a file on a chat",
  "Point at a chat",
  "API",
  "Command line",
  "MCP server",
  "Your own CSS",
  "Logs",
];

export type OptionInfo = { tab: Tab; title: string; words: string };

const allOptions: OptionInfo[] = Object.entries(byPage).flatMap(([tab, lines]) =>
  (lines ?? []).map((line) => {
    // A title can have a colon too, for example "Turn :) into an emoji".
    const at = line.lastIndexOf(": ");
    const title = at < 0 ? line : line.slice(0, at);
    return { tab: tab as Tab, title, words: line.toLowerCase() };
  }),
);

const optionsWithout = (titles: string[]) => allOptions.filter((o) => !titles.includes(o.title));
const phoneOptions = optionsWithout(onlyComputer);
const computerOptions = optionsWithout(onlyPhone);
/** The options that the pages of this screen show. A device without a keyboard has its own option for the Enter key. */
export const optionsOn = (phone: boolean, touch: boolean) =>
  (phone ? phoneOptions : computerOptions).filter(
    (o) => o.title !== (touch ? "Send with" : "Return key sends"),
  );

/** Goes to an option on the page that opens now, and marks it for a moment. */
export function showOption(title: string, color: string) {
  let tries = 0;
  const named = (roles: string) =>
    [...document.querySelectorAll<HTMLElement>(roles)].find((x) => x.getAttribute("aria-label") === title);
  const find = () => {
    const row = named('[role="group"], [role="row"]') ?? named('[role="button"]');
    if (!row) {
      for (const folded of document.querySelectorAll<HTMLElement>(
        `[aria-label="${foldedTitle}"][aria-expanded="false"]`,
      ))
        folded.click();
      // Some options need another one, or a value of the hub such as its
      // registration at Google. Then only the page opens.
      if (tries++ < 40) setTimeout(find, 50);
      return;
    }
    row.scrollIntoView({ block: "center" });
    row.style.outline = `2px solid ${color}`;
    row.style.outlineOffset = "-2px";
    row.style.borderRadius = "12px";
    setTimeout(() => {
      row.style.outline = "";
      row.style.borderRadius = "";
    }, 3000);
  };
  setTimeout(find, 50);
}
