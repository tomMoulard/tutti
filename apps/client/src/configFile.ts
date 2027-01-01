import {
  create,
  type DescEnum,
  type DescField,
  type DescMessage,
  isFieldSet,
  type Message,
  type MessageInitShape,
  ScalarType,
} from "@bufbuild/protobuf";
import { type Timestamp, TimestampSchema, timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { parse, TomlError } from "smol-toml";
import {
  type Chat,
  type ChatOptions,
  ChatOptionsSchema,
  NotificationSettingsSchema,
  type QuietHours,
  QuietHoursSchema,
  type Settings,
  SettingsSchema,
} from "./gen/tutti/v1/tutti_pb";
import { gesturesOf } from "./prefs";
import { clock, minutesOfDay } from "./time";

/** A value of the file. A table is a section of the file, or a value in braces. */
type Value = string | number | boolean | Value[] | Table;
type Table = { [key: string]: Value };

/** A hub gives these options to a new user, see the column "options" of the table "settings". */
export const startValues = {
  enterIsSend: true,
  autoLockMinutes: 5,
  autoFold: true,
  noMotion: true,
  openLastChat: true,
  keepOrder: true,
  archiveAfterDays: 30,
  askFirst: true,
  undoSendSeconds: 5,
  composerSwipe: true,
};
export const startSettings = create(SettingsSchema, startValues);

/** The places of the options in the file. A place that ends with a point also gets the name of the option. */
const places: Record<string, string> = {
  enter_is_send: "composer.send_with",
  phone_enter_sends: "composer.",
  undo_send_seconds: "composer.",
  reply_by: "composer.",
  reply_by_last_used: "composer.",
  no_spelling: "composer.",
  always_spelling: "composer.",
  text_emoji: "composer.",
  plain_text: "composer.",
  ask_first: "composer.",
  mail_reply: "composer.",
  warn_people: "composer.",
  new_email: "composer.",
  forward_silent: "composer.",
  ask_forward: "composer.",
  keep_photo_place: "composer.",
  quick_reactions: "composer.",
  theme: "look.",
  color_set: "look.",
  clock: "look.",
  dates: "look.",
  week_start: "look.",
  density: "look.",
  text_size: "look.",
  text_px: "look.",
  corners: "look.",
  font: "look.",
  message_font: "look.",
  email_font: "look.",
  code_font: "look.",
  contrast: "look.",
  high_contrast: "look.",
  no_motion: "look.",
  message_lines: "look.",
  compact_messages: "look.",
  photos_in_chats: "look.",
  full_sender_names: "look.",
  short_mentions: "look.",
  line_width: "look.",
  group_minutes: "look.",
  list_width: "look.",
  hide_folded_chats: "look.",
  folded_names: "look.",
  auto_fold: "look.",
  network_icons: "look.",
  network_icons_one_color: "look.",
  network_on_change: "look.",
  network_names: "look.",
  initials_only: "look.",
  css: "look.",
  colors: "look.colors",
  background: "look.background",
  chat_order: "chats.",
  keep_order: "chats.",
  no_vip_first: "chats.",
  replies_in_chat: "chats.",
  follow_threads: "chats.",
  threads_full: "chats.",
  new_line_stays: "chats.",
  no_merge_suggestions: "chats.",
  empty_sections: "chats.",
  hide_previews: "chats.",
  long_previews: "chats.",
  hide_drafts: "chats.",
  archive_after_days: "chats.",
  open_last_chat: "chats.",
  open_activity: "chats.",
  read_receipts: "chats.",
  typing_signal: "chats.",
  hide_link_previews: "chats.",
  autoplay: "chats.",
  autoplay_on_wifi: "chats.",
  no_voice_text: "chats.",
  voice_text_on_device: "chats.",
  save_files: "chats.",
  camera_roll: "chats.",
  camera_roll_after_days: "chats.",
  ask_save_place: "chats.",
  network_order: "chats.",
  pause_import: "chats.",
  import_days: "chats.",
  views: "chats.",
  section_orders: "chats.section_orders",
  language: "languages.",
  languages: "languages.known",
  auto_translate: "languages.",
  translate_into: "languages.",
  translate_on_device: "languages.",
  reply_language: "languages.",
  network_rules: "network",
  chat_swipe_right: "gesture.chat.swipe_right",
  chat_long_right: "gesture.chat.long_swipe_right",
  chat_swipe_left: "gesture.chat.swipe_left",
  chat_long_left: "gesture.chat.long_swipe_left",
  chat_double_tap: "gesture.chat.double_tap",
  chat_hold: "gesture.chat.hold",
  two_fingers_up: "gesture.chat.",
  middle_click: "gesture.chat.",
  message_swipe: "gesture.message.swipe_right",
  message_long_right: "gesture.message.long_swipe_right",
  message_swipe_left: "gesture.message.swipe_left",
  message_long_left: "gesture.message.long_swipe_left",
  message_double_tap: "gesture.message.double_tap",
  message_hold: "gesture.message.hold",
  message_two_fingers: "gesture.message.two_fingers_up",
  viewer_tap: "gesture.file.tap",
  viewer_double_tap: "gesture.file.double_tap",
  viewer_double_tap_video: "gesture.file.double_tap_video",
  no_viewer_swipe: "gesture.file.no_swipe",
  viewer_swipe_down: "gesture.file.swipe_down",
  no_viewer_zoom: "gesture.file.no_zoom",
  viewer_hold: "gesture.file.hold",
  composer_swipe: "gesture.",
  swipe_distance: "gesture.",
  long_swipe: "gesture.",
  tap_speed: "gesture.",
  gesture_undo_seconds: "gesture.",
  no_vibration: "gesture.",
  swap_sides: "gesture.",
  no_trackpad_swipe: "gesture.",
  no_page_swipe: "gesture.",
  pull_down: "gesture.",
  no_drag_merge: "gesture.",
  drag_makes_team: "gesture.",
  no_drop_files: "gesture.",
  ask_on_drop: "gesture.",
  no_hover_actions: "gesture.",
  no_hold_send: "gesture.",
  notifications: "notifications",
  quiet_pinned: "notifications.quiet_pinned",
  activity_hidden: "activity.hidden",
  activity_dot_by_line: "activity.dot_by_line",
  activity_dot_by_answer: "activity.dot_by_answer",
  activity_tabs: "activity.tabs",
  assistant: "assistant",
  closed_space: "spaces.",
  hide_everything: "spaces.",
  auto_lock_minutes: "privacy.",
  lock_minutes: "privacy.",
  lock_on_leave: "privacy.",
  lock_passphrase_only: "privacy.",
  show_in_switcher: "privacy.",
  block_screenshots: "privacy.",
  hidden_apart: "privacy.",
  hidden_forward: "privacy.",
  hidden_silent: "privacy.",
  hidden_name_only: "privacy.",
  hidden_not_in_search: "privacy.",
  assistant_reads_hidden: "privacy.",
  hidden_camera_roll: "privacy.",
  keep_days: "privacy.",
  keep_timed: "privacy.",
  keep_deleted: "privacy.",
  no_api: "scripts.",
  no_command_line: "scripts.",
  mcp: "scripts.",
  shortcuts: "shortcuts",
};

/** These values are of one moment or of one device, or an older version wrote them. */
const outside = new Set([
  "Settings.time_zone",
  "Settings.own_time_zone",
  "NotificationSettings.paused_until",
  "NotificationSettings.words",
]);
/** The values of a network and of a chat win over the options, so only the ones that are set are in the file. */
const sparse = new Set(["NetworkRules", "ChatOptions"]);

/** The names of a field where the one of the API says less. */
const names: Record<string, string> = {
  "NetworkRules.quiet": "quiet_hours",
  "NotificationSettings.quiet": "quiet_hours",
  "NotificationSettings.summary_minutes": "summary_times",
  "NetworkRules.assistant": "on_message",
  "ChatOptions.assistant": "on_message",
  "ChatOptions.always_notify": "notify",
  "AssistantSettings.level": "on_message",
};

const { chat, message } = gesturesOf(startSettings);
/** What the start value of an option means. A field inside an option has its full name here. */
const starts: Record<string, string | number> = {
  theme: "device",
  clock: "device",
  dates: "device",
  week_start: "device",
  contrast: "device",
  color_set: "tutti",
  key_set: "tutti",
  density: "standard",
  font: "Geist",
  message_font: "Geist",
  email_font: "Geist",
  code_font: "JetBrains Mono",
  reply_by: "last_network",
  mail_reply: "everyone",
  tap_speed: "device",
  pull_down: "search",
  text_size: "standard",
  network_icons: "always",
  "NotificationSettings.sound": "device",
  hidden_forward: "ask",
  closed_space: "nothing",
  save_files: "never",
  chat_order: "newest",
  follow_threads: "mine",
  keep_days: "forever",
  archive_after_days: "never",
  corners: 16,
  list_width: 344,
  line_width: 560,
  group_minutes: "5m",
  gesture_undo_seconds: "5s",
  swipe_distance: 30,
  long_swipe: 60,
  chat_swipe_right: chat.right,
  chat_long_right: chat.longRight,
  chat_swipe_left: chat.left,
  chat_long_left: chat.longLeft,
  chat_double_tap: chat.double,
  chat_hold: chat.hold,
  two_fingers_up: chat.twoFingers,
  middle_click: chat.middle,
  message_swipe: message.right,
  message_long_right: message.longRight,
  message_swipe_left: message.left,
  message_long_left: message.longLeft,
  message_double_tap: message.double,
  message_hold: message.hold,
  message_two_fingers: message.twoFingers,
};

const enumWords: Record<string, string> = {
  CHAT_ACTION_DRAFT: "draft_reply",
  ASSISTANT_LEVEL_ALONE: "reply",
  CLOCK_24: "24",
  CLOCK_12: "12",
};
/** The words for "on" and "off". */
const switchWords: Record<string, [on: string, off: string]> = {
  enter_is_send: ["enter", "mod_enter"],
  always_notify: ["always", "normal"],
};
const units = { _seconds: "s", _minutes: "m", _days: "d" };

const fullName = (f: DescField) => `${f.parent.name}.${f.name}`;
const isInFile = (f: DescField) => !outside.has(fullName(f));
const isTime = (f: DescField) => names[fullName(f)] === "summary_times";
const isMoment = (m?: DescMessage) => m?.typeName === TimestampSchema.typeName;
const isTable = (v: Value | undefined): v is Table => typeof v === "object" && !Array.isArray(v);
/** The file has no line for an empty section. */
const isEmpty = (v: Value) => isTable(v) && Object.keys(v).length === 0;

const unitOf = (f: DescField) =>
  isTime(f) ? undefined : Object.entries(units).find(([end]) => f.name.endsWith(end));
/** "no_spelling" is "spelling" in the file, with the opposite value. */
const isOpposite = (f: DescField) => f.scalar === ScalarType.BOOL && f.name.startsWith("no_");

function keyOf(f: DescField): string {
  if (isOpposite(f)) return f.name.slice("no_".length);
  return names[fullName(f)] ?? f.name.slice(0, f.name.length - (unitOf(f)?.[0].length ?? 0));
}

/** The path of an option in the file. An option without a place is in "general". */
function pathOf(f: DescField): string[] {
  const place = places[f.name] ?? "general.";
  return (place.endsWith(".") ? place + keyOf(f) : place).split(".");
}

const wordOf = (e: DescEnum, n: number) => {
  const name = e.value[n]?.name ?? "";
  return enumWords[name] ?? name.toLowerCase().slice(e.sharedPrefix?.length ?? 0);
};

type Fields = Record<string, unknown>;
const fieldOf = (m: Message, f: DescField) => (m as unknown as Fields)[f.localName];
/** The value of an option that nobody set. */
const unset = (f: DescField) => fieldOf(create(f.parent), f);

/** One value as the file shows it. */
function toValue(f: DescField, value: unknown): Value {
  if (f.enum) return wordOf(f.enum, value as number);
  if (f.message) return messageValue(f.message, value as Message);
  if (isTime(f)) return clock(value as number);
  const unit = unitOf(f);
  return unit ? `${value}${unit[1]}` : (value as Value);
}

function messageValue(desc: DescMessage, m: Message): Value {
  if (isMoment(desc)) return timestampDate(m as Timestamp).toISOString();
  if (desc.typeName !== QuietHoursSchema.typeName) return toTable(desc, m);
  const { startMinute, endMinute } = m as QuietHours;
  return startMinute === endMinute ? "never" : `${clock(startMinute)}-${clock(endMinute)}`;
}

/** What the file shows for an option that nobody set, or nothing when a different option decides. */
function startOf(f: DescField): Value | undefined {
  if (sparse.has(f.parent.name)) return undefined;
  const start = starts[f.parent.name === "Settings" ? f.name : fullName(f)];
  if (f.enum && f.fieldKind === "enum")
    return typeof start === "number" ? wordOf(f.enum, start) : (start ?? "default");
  if (start !== undefined) return start;
  if (isMoment(f.message)) return undefined;
  if (f.fieldKind === "message") return toValue(f, create(f.message));
  const value = unset(f);
  return value === undefined ? undefined : fieldValue(f, value);
}

function fieldValue(f: DescField, value: unknown): Value {
  const words = switchWords[f.name];
  if (words) return value ? words[0] : words[1];
  if (isOpposite(f)) return !value;
  if (f.fieldKind === "list") return (value as unknown[]).map((v) => toValue(f, v));
  if (f.fieldKind === "map")
    return Object.fromEntries(Object.entries(value as Fields).map(([k, v]) => [k, toValue(f, v)]));
  return toValue(f, value);
}

const inFile = (f: DescField, m: Message) => (isFieldSet(m, f) ? fieldValue(f, fieldOf(m, f)) : startOf(f));

function toTable(desc: DescMessage, m: Message): Table {
  const out: Table = {};
  for (const f of desc.fields.filter(isInFile)) {
    const value = inFile(f, m);
    if (value !== undefined && !isEmpty(value)) out[keyOf(f)] = value;
  }
  return out;
}

/** The section of a path. It makes the ones that are missing. */
function sectionAt(file: Table, path: string[]): Table {
  const [key, ...rest] = path;
  if (key === undefined) return file;
  file[key] ??= {};
  return sectionAt(file[key] as Table, rest);
}

const placed = Object.keys(places);
/** The options in the order of the file. */
const options = SettingsSchema.fields
  .filter(isInFile)
  .map((field) => ({ field, path: pathOf(field), at: placed.indexOf(field.name) }))
  .toSorted((a, b) => (a.at < 0 ? placed.length : a.at) - (b.at < 0 ? placed.length : b.at));

/** The sections of the chats. Two chats with one name also have a part of their ID there. */
function chatSections(chats: Chat[]) {
  const isTwice = (c: Chat) => chats.some((x) => x !== c && x.title === c.title);
  return chats.map((c) => ({
    chat: c,
    kind: c.target.case === "teamId" ? "team" : "person",
    name: isTwice(c) ? `${c.title} (${c.target.value?.slice(-6)})` : c.title,
  }));
}

/** All that the file has: the options, and the values of each chat. */
export function configFile(s: Settings, chats: Chat[] = [], own?: Map<Chat, ChatOptions>): Table {
  const file: Table = {};
  for (const { field, path } of options) {
    const value = inFile(field, s);
    if (isTable(value)) Object.assign(sectionAt(file, path), value);
    else if (value !== undefined) sectionAt(file, path.slice(0, -1))[path.at(-1) ?? ""] = value;
  }
  for (const { chat, kind, name } of chatSections(chats)) {
    const values = toTable(ChatOptionsSchema, own?.get(chat) ?? chat.options ?? create(ChatOptionsSchema));
    if (Object.keys(values).length > 0) sectionAt(file, [kind])[name] = values;
  }
  return file;
}

export const configText = (s: Settings, chats: Chat[]) =>
  `# Tutti reads this file when you save it.\n${write(configFile(s, chats))}\n`;

/** The first lines of two sections, for a small screen. */
export function excerpt(s: Settings): string {
  const { composer, look } = configFile(s) as Record<string, Table>;
  const some = (from: Table | undefined, ...keys: string[]) =>
    Object.fromEntries(Object.entries(from ?? {}).filter(([key]) => keys.includes(key)));
  return write({
    composer: some(composer, "send_with", "undo_send", "reply_by"),
    look: some(look, "theme", "clock"),
  });
}

const keyText = (key: string) => (/^[\w-]+$/.test(key) ? key : JSON.stringify(key));
function valueText(v: Value): string {
  if (Array.isArray(v)) return `[${v.map(valueText).join(", ")}]`;
  if (!isTable(v)) return JSON.stringify(v);
  const lines = Object.entries(v).map(([key, x]) => `${keyText(key)} = ${valueText(x)}`);
  return `{ ${lines.join(", ")} }`;
}

/** The text of a file. */
function write(file: Table, path = ""): string {
  const values = Object.entries(file).filter(([, v]) => !isTable(v));
  const width = Math.max(12, ...values.map(([key]) => keyText(key).length));
  const lines = values.map(([key, v]) => `${keyText(key).padEnd(width)} = ${valueText(v)}`);
  const isName = path === "person" || path === "team";
  const sections = Object.entries(file).flatMap(([key, v]) =>
    isTable(v) ? write(v, `${path && `${path}.`}${isName ? JSON.stringify(key) : keyText(key)}`) : [],
  );
  if (lines.length > 0) sections.unshift([...(path ? [`[${path}]`] : []), ...lines].join("\n"));
  return sections.filter(Boolean).join("\n\n");
}

/** A mistake of the user in the file. */
class Mistake extends Error {}

const refuse = (path: string, value: Value, right: string): never => {
  throw new Mistake(`${path} cannot be ${valueText(value)}. ${right}`);
};

function quietHours(value: Value, path: string): QuietHours {
  if (value === "never") return create(QuietHoursSchema);
  const [startMinute, endMinute] = String(value).split("-").map(minutesOfDay);
  if (startMinute === undefined || endMinute === undefined)
    return refuse(path, value, 'Write two times such as "18:00-09:00", or "never".');
  return create(QuietHoursSchema, { startMinute, endMinute });
}

function moment(value: Value, path: string): Timestamp {
  const at = new Date(String(value));
  return Number.isNaN(at.getTime())
    ? refuse(path, value, 'Write a moment such as "2027-01-05T08:00:00Z".')
    : timestampFromDate(at);
}

const scalars: Partial<Record<ScalarType, { type: string; text: string }>> = {
  [ScalarType.BOOL]: { type: "boolean", text: "Write true or false." },
  [ScalarType.INT32]: { type: "number", text: "Write a number." },
  [ScalarType.STRING]: { type: "string", text: "Write a text in quotes." },
};

/** Reads one value. It is the opposite of toValue. */
function fromValue(f: DescField, value: Value, path: string): unknown {
  if (f.enum) {
    const e = f.enum;
    const words = new Map(e.values.filter((v) => v.number !== 0).map((v) => [wordOf(e, v.number), v.number]));
    const start = startOf(f);
    const all = new Set([...(typeof start === "string" ? [start] : []), ...words.keys()]);
    return words.get(String(value)) ?? refuse(path, value, `Use ${[...all].join(", ")}.`);
  }
  if (f.message?.typeName === QuietHoursSchema.typeName) return quietHours(value, path);
  if (isMoment(f.message)) return moment(value, path);
  if (f.message) return fromTable(f.message, tableOf(value, path), path);
  if (isTime(f)) return minutesOfDay(String(value)) ?? refuse(path, value, 'Write a time such as "08:00".');
  const unit = unitOf(f)?.[1];
  if (unit) {
    const [, count] = new RegExp(`^(-?\\d+)${unit}$`).exec(String(value)) ?? [];
    return count ? Number(count) : refuse(path, value, `Write a number and its unit, such as "5${unit}".`);
  }
  const { type, text } = scalars[f.scalar as ScalarType] ?? { type: "", text: "" };
  return typeof value === type ? value : refuse(path, value, text);
}

const tableOf = (value: Value, path: string): Table =>
  isTable(value) ? value : refuse(path, value, "It is a section with its own lines.");

function fromField(f: DescField, value: Value, path: string): unknown {
  const words = switchWords[f.name];
  if (words)
    return words.includes(String(value))
      ? value === words[0]
      : refuse(path, value, `Use ${words.join(", ")}.`);
  // The start value stays unset, so that a new version of Tutti can give a better one.
  if (valueText(value) === valueText(startOf(f) ?? {})) return unset(f);
  if (isOpposite(f)) return !fromValue(f, value, path);
  if (f.fieldKind === "list")
    return Array.isArray(value)
      ? value.map((v) => fromValue(f, v, path))
      : refuse(path, value, "Write a list in square brackets.");
  if (f.fieldKind !== "map") return fromValue(f, value, path);
  const lines = Object.entries(tableOf(value, path));
  return Object.fromEntries(lines.map(([key, v]) => [key, fromValue(f, v, `${path}.${keyText(key)}`)]));
}

function fromTable(desc: DescMessage, table: Table, path: string): Message {
  const known = new Map(desc.fields.filter(isInFile).map((f) => [keyOf(f), f]));
  const init: Fields = {};
  for (const [key, value] of Object.entries(table)) {
    const f = known.get(key);
    if (!f) throw new Mistake(`Tutti does not know ${path}.${keyText(key)}.`);
    init[f.localName] = fromField(f, value, `${path}.${key}`);
  }
  return create(desc, init as MessageInitShape<DescMessage>);
}

/** Takes a value out of the file. The rest is what Tutti does not know. */
function take(file: Table, path: string[]): Value | undefined {
  const [key = "", ...rest] = path;
  const value = file[key];
  if (rest.length > 0) return isTable(value) ? take(value, rest) : undefined;
  delete file[key];
  return value;
}

/** The path of the first line that is still in the file. */
function firstLeft(file: Table): string | undefined {
  for (const [key, value] of Object.entries(file)) {
    const inside = isTable(value) ? firstLeft(value) : "";
    if (inside !== undefined) return inside ? `${keyText(key)}.${inside}` : keyText(key);
  }
}

export type Config = { settings: Settings; chats: Map<Chat, ChatOptions> };

/**
 * Reads the text of a file. An option without a line gets its start value. A
 * value that the file never has stays as it is now.
 */
export function read(text: string, now: Settings, chats: Chat[]): Config {
  const file = parse(text) as Table;
  const init: Fields = { ...startValues };
  // The ones inside a different section come first.
  for (const { field, path } of options.toSorted((a, b) => b.path.length - a.path.length)) {
    const value = take(file, path);
    if (value !== undefined) init[field.localName] = fromField(field, value, path.join("."));
  }
  const settings = create(SettingsSchema, init as MessageInitShape<typeof SettingsSchema>);
  settings.timeZone = now.timeZone;
  settings.ownTimeZone = now.ownTimeZone;
  const { pausedUntil, words = [] } = now.notifications ?? {};
  if (pausedUntil || words.length > 0) {
    settings.notifications ??= create(NotificationSettingsSchema);
    Object.assign(settings.notifications, { pausedUntil, words });
  }
  const own = new Map<Chat, ChatOptions>();
  for (const { chat, kind, name } of chatSections(chats)) {
    const value = take(file, [kind, name]);
    const path = `${kind}.${JSON.stringify(name)}`;
    const values = value === undefined ? {} : tableOf(value, path);
    own.set(chat, fromTable(ChatOptionsSchema, values, path) as ChatOptions);
  }
  for (const kind of ["person", "team"]) {
    const [name] = Object.keys(isTable(file[kind]) ? file[kind] : {});
    if (name) throw new Mistake(`You have no chat with the name “${name}”, or it is hidden.`);
  }
  const left = firstLeft(file);
  if (left) throw new Mistake(`Tutti does not know ${left}.`);
  return { settings, chats: own };
}

/** Tells the user what is wrong in the file. */
export function problemOf(e: unknown): string {
  if (e instanceof TomlError)
    return `Line ${e.line}: ${e.message.replace(/^Invalid TOML document: |\n.*$/gs, "")}.`;
  if (e instanceof Mistake) return e.message;
  throw e;
}

export type Difference = { path: string; now?: string; other?: string };

const linesOf = (file: Table, path = ""): [string, string][] =>
  Object.entries(file).flatMap(([key, v]) => {
    const at = path + keyText(key);
    return isTable(v) ? linesOf(v, `${at}.`) : [[at, valueText(v)] as [string, string]];
  });

/** The lines that are not the same in two files. */
export function differences(a: Table, b: Table): Difference[] {
  const now = new Map(linesOf(a));
  const other = new Map(linesOf(b));
  return [...new Set([...now.keys(), ...other.keys()])]
    .map((path) => ({ path, now: now.get(path), other: other.get(path) }))
    .filter((d) => d.now !== d.other);
}
