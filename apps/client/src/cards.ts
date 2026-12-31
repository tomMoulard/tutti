import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type Card, EventWay, type Message, type Network, type PlannedEvent } from "./gen/tutti/v1/tutti_pb";
import { placeWords } from "./place";
import { saveFile } from "./shell";
import { calendarFile } from "./suggest";
import { plural } from "./Topics";

/** A card in one line, for example "Poll: Which train on Saturday?". */
export function cardWords(card: Card | undefined): string | undefined {
  if (card?.poll) return `Poll: ${card.poll.question}`;
  if (card?.event) return `Event: ${card.event.name}`;
  const [first, ...rest] = card?.contacts ?? [];
  return first && (rest.length > 0 ? plural(rest.length + 1, "contact") : `Contact: ${first.name}`);
}

/** The words of a message that has no text: a place, or a card. */
export const wordsWithoutText = (m: Message) => placeWords(m) ?? cardWords(m.card);

/** The start of an event on this device. An event for a complete day is on the same date everywhere. */
export function startOf(e: PlannedEvent): Date {
  const at = e.start ? timestampDate(e.start) : new Date(0);
  return e.allDay ? new Date(at.getUTCFullYear(), at.getUTCMonth(), at.getUTCDate()) : at;
}

/** Reads "2027-01-09" and "20:00". Without a time, the event is for the complete day. */
export const eventTime = (date: string, clock: string) => ({
  start: timestampFromDate(new Date(clock ? `${date}T${clock}` : `${date}T00:00Z`)),
  allDay: clock === "",
});

/** What leaves together with a card. A network can then show the card only as text. */
type With = { question?: boolean; author?: boolean };

/** What a network shows in place of a card. Empty when it shows the card. */
function formOn(n: Network, card: Card, { question, author }: With): string {
  const alone = !author && (!question || n.cardReplies);
  if (card.poll) return alone && n.pollAnswers >= card.poll.answers.length ? "" : "a numbered list";
  if (!card.event) return "the contacts as text";
  if (alone && n.eventWay === EventWay.NETWORK && !card.event.allDay) return "";
  return n.eventWay === EventWay.UNSPECIFIED ? "a line of text" : "a calendar invite";
}

/** How a card leaves, for example ", as a numbered list". It continues the line with the receiver. */
export function cardWay(networks: Network[], card: Card, more: With): string {
  const [first, second] = networks;
  if (first && !second) {
    const form = formOn(first, card, more);
    return form && `, as ${form}`;
  }
  const notes = cardNotes(networks, [card], more);
  return notes && `. ${notes}`;
}

/** What each network gets in place of these cards, for example "SMS gets a numbered list." */
export function cardNotes(networks: Network[], cards: Card[], more: With): string {
  const notes = networks.flatMap((n) =>
    cards
      .map((c) => formOn(n, c, more))
      .filter(Boolean)
      .map((form) => `${n.label} gets ${form}.`),
  );
  return [...new Set(notes)].join(" ");
}

/** Gives an event to the calendar of the device, as a file. */
export async function saveEvent(id: string, e: PlannedEvent) {
  const text = [e.name, e.place].filter(Boolean).join("\n");
  await saveCalendar(calendarFile(id, text, startOf(e), e.allDay, e.place));
}

export async function saveCalendar(content: string) {
  const url = URL.createObjectURL(new Blob([content], { type: "text/calendar" }));
  await saveFile(url, "event.ics");
  URL.revokeObjectURL(url);
}
