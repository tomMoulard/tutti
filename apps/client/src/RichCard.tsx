import { type ReactNode, useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { startOf } from "./cards";
import type { Card, CardChoice, Message, SharedContact } from "./gen/tutti/v1/tutti_pb";
import { ErrorText, Segments, T, VoteRow } from "./kit";
import { firstName } from "./names";
import { plural } from "./Topics";
import { useTheme } from "./theme";
import { time } from "./time";

/** The names of an answer, for example "Inès, Noor, you". */
function whoOf(choice: CardChoice | undefined): string {
  if (!choice) return "";
  const known = choice.people.map((p) => firstName(p.name));
  if (choice.mine) known.push(known.length > 0 ? "you" : "You");
  if (choice.unnamed > 0) known.push(known.length > 0 ? `+${choice.unnamed}` : `${choice.unnamed}`);
  return known.join(", ");
}

const choiceAt = (card: Card, index: number) => card.choices.find((c) => c.index === index);
const countOf = (c: CardChoice | undefined) => (c ? c.people.length + c.unnamed + (c.mine ? 1 : 0) : 0);
const mineOf = (card: Card) => card.choices.filter((c) => c.mine).map((c) => c.index);

function Frame(props: { label: string; mine: boolean; children: ReactNode }) {
  const t = useTheme();
  return (
    <View
      role="group"
      aria-label={props.label}
      style={{
        // Both are 340 wide together with what is beside them: the photo of a person, or the sign of a network.
        width: props.mine ? 311 : 296,
        maxWidth: "100%",
        paddingVertical: 12,
        paddingHorizontal: 14,
        borderRadius: 16,
        borderWidth: 1,
        borderColor: t.edge,
        backgroundColor: t.surface,
      }}
    >
      {props.children}
    </View>
  );
}

/** A poll, an event, or the contacts of a message. */
export function RichCard({ message: m }: { message: Message }) {
  const { run, error, busy } = useAction();
  const { card } = m;
  // The hub has the answer before the list of the messages has it.
  const [said, setSaid] = useState<number[]>();
  useEffect(() => setSaid(undefined), [card]);
  if (!card) return null;
  const answer = (choices: number[]) =>
    void run(async () => {
      await api.answerCard({ messageId: m.id, choices });
      setSaid(choices);
    });
  const answers = {
    card,
    fromMe: m.fromMe,
    mine: said ?? mineOf(card),
    disabled: busy || m.held || m.authorDeleted,
    onAnswer: answer,
  };
  return (
    <>
      {card.poll && <PollCard {...answers} />}
      {card.event && <EventCard {...answers} />}
      {card.contacts.length > 0 && <Contacts mine={m.fromMe} list={card.contacts} />}
      <ErrorText text={error} />
    </>
  );
}

type Answers = {
  card: Card;
  fromMe: boolean;
  mine: number[];
  disabled: boolean;
  onAnswer: (choices: number[]) => void;
};

function votes(people: number): string {
  if (people === 0) return "No votes yet";
  return people === 1 ? "1 person voted" : `${people} people voted`;
}

function PollCard({ card, fromMe, mine, disabled, onAnswer }: Answers) {
  const { question = "", answers = [], several = false } = card.poll ?? {};
  const toggle = (i: number) => {
    if (mine.includes(i)) return onAnswer(mine.filter((x) => x !== i));
    onAnswer(several ? [...mine, i] : [i]);
  };
  return (
    <Frame label={`Poll: ${question}`} mine={fromMe}>
      <T bold>{question}</T>
      <T size={13} muted>
        {several ? "Pick one or more" : "Pick one"}
      </T>
      {answers.map((text, i) => {
        const choice = choiceAt(card, i);
        return (
          <VoteRow
            key={text}
            label={text}
            who={whoOf(choice)}
            part={countOf(choice) / Math.max(1, card.people)}
            on={mine.includes(i)}
            several={several}
            disabled={disabled}
            onPress={() => toggle(i)}
          />
        );
      })}
      <T size={13} muted style={{ paddingTop: 4 }}>
        {votes(card.people)}
      </T>
    </Frame>
  );
}

const eventAnswers = [
  { label: "Going", said: "going" },
  { label: "Maybe", said: "maybe" },
  { label: "No", said: "not going" },
];

/** For example "Inès, Noor going. You maybe". */
function guests(card: Card): string {
  const said = eventAnswers.flatMap(({ said }, i) => {
    const who = whoOf(choiceAt(card, i));
    return who ? [`${who} ${said}`] : [];
  });
  return said.join(". ") || "No answers yet";
}

function EventCard({ card, fromMe, mine, disabled, onAnswer }: Answers) {
  const t = useTheme();
  if (!card.event) return null;
  const { name, place, allDay, start } = card.event;
  const at = startOf(card.event);
  const [answer] = mine;
  const day = at.toLocaleDateString([], { weekday: "long" });
  return (
    <Frame label={`Event: ${name}`} mine={fromMe}>
      <View style={{ flexDirection: "row", gap: 12 }}>
        <View
          style={{
            width: 46,
            height: 50,
            borderRadius: 12,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: t.soft,
          }}
        >
          <T size={12} muted>
            {at.toLocaleDateString([], { month: "short" })}
          </T>
          <T size={19} weight="semibold">
            {at.getDate()}
          </T>
        </View>
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold>{name}</T>
          <T size={14} muted>
            {allDay ? day : `${day}, ${time(start)}`}
          </T>
          <T size={14} muted>
            {place || "No place yet"}
          </T>
        </View>
      </View>
      <View role="group" aria-label="Your answer" style={{ marginTop: 12, marginHorizontal: -4 }}>
        <Segments
          fill
          high
          disabled={disabled}
          options={eventAnswers.map(({ label }, value) => ({ label, value }))}
          value={answer}
          onChange={(value) => onAnswer(value === answer ? [] : [value])}
        />
      </View>
      <T size={13} muted style={{ paddingTop: 8 }}>
        {guests(card)}
      </T>
    </Frame>
  );
}

function Contacts(props: { mine: boolean; list: SharedContact[] }) {
  const [first] = props.list;
  return (
    <Frame
      label={props.list.length > 1 ? plural(props.list.length, "contact") : `Contact: ${first?.name}`}
      mine={props.mine}
    >
      {props.list.map((c) => (
        <View key={[c.name, ...c.phones, ...c.emails].join()} style={{ paddingVertical: 2 }}>
          <T bold>{c.name}</T>
          {[...c.phones, ...c.emails].map((x) => (
            <T key={x} size={14} muted style={{ userSelect: "text" }}>
              {x}
            </T>
          ))}
        </View>
      ))}
    </Frame>
  );
}
