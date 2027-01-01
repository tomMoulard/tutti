import { create, toJsonString } from "@bufbuild/protobuf";
import { type ReactNode, useContext, useState } from "react";
import { View } from "react-native";
import { AsideOrSheet, SendFooter } from "./AttachSheet";
import { upload } from "./api";
import { type Alone, sendLabel, type Target } from "./Composer";
import { cardWay, eventTime, saveEvent, startOf } from "./cards";
import {
  AttachmentSchema,
  type Card as CardMessage,
  CardSchema,
  type Gif,
  PlannedEventSchema,
  PollSchema,
} from "./gen/tutti/v1/tutti_pb";
import { GifSearch, gifFile, HasGifs } from "./gifs";
import { Close, Plus } from "./icons";
import { Button, Card, Field, IconButton, MomentField, Segments, SwitchRow, T } from "./kit";
import { fileNotesWithTime, takesFiles } from "./targets";

/** What leaves alone, without the text of the field. */
export type Extra = "gif" | "poll" | "event";

const minAnswers = 2;
const maxAnswers = 12;

type PollText = { question: string; answers: string[]; several: boolean };
type EventText = { name: string; date: string; time: string; place: string; keep: boolean };

/** What the footer shows: the message, or what it still needs. */
type Ready = { needs: string; send?: undefined } | { needs?: undefined; send: Alone; way: string };

const pollOf = (card?: CardMessage): PollText => ({
  question: card?.poll?.question ?? "",
  answers: card?.poll?.answers ?? ["", ""],
  several: card?.poll?.several ?? false,
});

function eventOf(card?: CardMessage): EventText {
  const e = card?.event;
  const two = (n: number) => `${n}`.padStart(2, "0");
  const at = e && startOf(e);
  return {
    name: e?.name ?? "",
    date: at ? `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}` : "",
    time: at && !e.allDay ? `${two(at.getHours())}:${two(at.getMinutes())}` : "",
    place: e?.place ?? "",
    keep: true,
  };
}

/** Where the message goes, and if it answers a question. */
type Destination = { target: Target; answers: boolean };

function cardReady(card: CardMessage, to: Destination, after?: (id: string) => void): Ready {
  return {
    send: {
      key: toJsonString(CardSchema, card),
      subject: card.poll?.question ?? card.event?.name ?? "",
      parts: async () => ({ card }),
      after,
    },
    way: cardWay(to.target.networks, card, { question: to.answers }),
  };
}

function readyPoll(form: PollText, to: Destination): Ready {
  const answers = form.answers.map((a) => a.trim()).filter(Boolean);
  const question = form.question.trim();
  if (!question || answers.length < minAnswers) return { needs: "Needs a question and 2 answers" };
  if (new Set(answers).size < answers.length) return { needs: "Needs different answers" };
  const poll = create(PollSchema, { question, answers, several: form.several });
  return cardReady(create(CardSchema, { poll }), to);
}

function readyEvent(form: EventText, to: Destination): Ready {
  const name = form.name.trim();
  if (!name || !form.date) return { needs: "Needs a name and a date" };
  const event = create(PlannedEventSchema, {
    name,
    place: form.place.trim(),
    ...eventTime(form.date, form.time),
  });
  return cardReady(
    create(CardSchema, { event }),
    to,
    form.keep ? (id) => void saveEvent(id, event) : undefined,
  );
}

async function gifParts(gif: Gif) {
  const file = await gifFile(gif);
  const query = new URLSearchParams({ name: file.name });
  const { id } = await upload(query, file, new AbortController().signal, () => undefined);
  const { name, type, size } = file;
  const sent = create(AttachmentSchema, { id, name, mediaType: type, size: BigInt(size), gif: true });
  return { attachmentIds: [id], files: [sent] };
}

function readyGif(gif: Gif | undefined, target: Target): Ready {
  if (!gif) return { needs: "Pick a GIF first" };
  if (!target.networks.some(takesFiles)) return { needs: `${target.label} cannot carry files` };
  const notes = fileNotesWithTime(target.networks);
  return {
    send: { key: gif.id, subject: "GIF", parts: () => gifParts(gif) },
    way: notes && `. ${notes}`,
  };
}

/** A GIF, a poll, or an event. Each one leaves alone, and the text of the field stays there. */
export function AddToChat(props: {
  start: Extra;
  /** A poll or an event that the user stopped. */
  card?: CardMessage;
  /** The name of the person, "the team", or "the group". */
  to: string;
  target: Target;
  /** True when the message answers a question. */
  answers: boolean;
  /** Set until the user selects a network. */
  needsNetwork?: string;
  /** The icon of the network. It opens the list of the networks. */
  network: ReactNode;
  onSend: (x: Alone) => void;
  onClose: () => void;
}) {
  const { target, card } = props;
  const hasGifs = useContext(HasGifs);
  const [tab, setTab] = useState(props.start);
  const [poll, setPoll] = useState(() => pollOf(card));
  const [event, setEvent] = useState(() => eventOf(card));
  const [gif, setGif] = useState<Gif>();
  const ready = {
    gif: () => readyGif(gif, target),
    poll: () => readyPoll(poll, props),
    event: () => readyEvent(event, props),
  }[tab]();
  const what = { gif: "the GIF", poll: "the poll", event: "the event" }[tab];
  return (
    <AsideOrSheet
      tight
      paneWidth={400}
      title="Add to the chat"
      onClose={props.onClose}
      footer={
        <SendFooter
          network={props.network}
          label={props.needsNetwork ?? sendLabel(target, `Send ${what}`)}
          disabled={!ready.send}
          onSend={() => ready.send && props.onSend(ready.send)}
        >
          <T size={14} muted lines={3}>
            {ready.needs ??
              `To ${target.people ? `${target.people} people` : target.name || props.to}${ready.way}`}
          </T>
        </SendFooter>
      }
    >
      <View role="group" aria-label="What to add">
        <Segments
          fill
          high
          options={[
            ...(hasGifs ? [{ label: "GIF", value: "gif" as const }] : []),
            { label: "Poll", value: "poll" as const },
            { label: "Event", value: "event" as const },
          ]}
          value={tab}
          onChange={setTab}
        />
      </View>
      {tab === "gif" && <GifSearch picked={gif} onPick={setGif} />}
      {tab === "poll" && <PollForm form={poll} onChange={setPoll} />}
      {tab === "event" && <EventForm form={event} onChange={setEvent} />}
    </AsideOrSheet>
  );
}

function PollForm(props: { form: PollText; onChange: (to: PollText) => void }) {
  const { form, onChange } = props;
  const { answers } = form;
  const change = (to: Partial<PollText>) => onChange({ ...form, ...to });
  return (
    <>
      <Field label="Question" value={form.question} onChangeText={(question) => change({ question })} />
      <View role="group" aria-label="Answers" style={{ gap: 8 }}>
        <T size={14} weight="medium">
          Answers
        </T>
        {answers.map((answer, i) => (
          <View key={i} style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
            <Field
              hideLabel
              label={`Answer ${i + 1}`}
              placeholder={`Answer ${i + 1}`}
              value={answer}
              onChangeText={(text) => change({ answers: answers.with(i, text) })}
            />
            {answers.length > minAnswers && (
              <IconButton
                label={`Remove Answer ${i + 1}`}
                icon={Close}
                onPress={() => change({ answers: answers.toSpliced(i, 1) })}
              />
            )}
          </View>
        ))}
        {answers.length < maxAnswers && (
          <View style={{ alignItems: "flex-start" }}>
            <Button label="Add an answer" icon={Plus} onPress={() => change({ answers: [...answers, ""] })} />
          </View>
        )}
      </View>
      <Card>
        <SwitchRow
          title="Several answers"
          subtitle="People can pick more than one"
          on={form.several}
          onChange={(several) => change({ several })}
        />
      </Card>
      <T size={14} muted>
        A network without polls gets a numbered list. People answer with a number.
      </T>
    </>
  );
}

function EventForm(props: { form: EventText; onChange: (to: EventText) => void }) {
  const { form, onChange } = props;
  const change = (to: Partial<EventText>) => onChange({ ...form, ...to });
  return (
    <>
      <Field label="Name" value={form.name} onChangeText={(name) => change({ name })} />
      <View style={{ flexDirection: "row", gap: 8 }}>
        <MomentField only="date" label="Date" value={form.date} onChange={(date) => change({ date })} />
        <MomentField only="time" label="Time" value={form.time} onChange={(time) => change({ time })} />
      </View>
      <Field
        label="Place"
        placeholder="Address or link"
        value={form.place}
        onChangeText={(place) => change({ place })}
      />
      <Card>
        <SwitchRow title="Add to your calendar" on={form.keep} onChange={(keep) => change({ keep })} />
      </Card>
      <T size={14} muted>
        A network without events gets a calendar invite, or a line of text.
      </T>
    </>
  );
}
