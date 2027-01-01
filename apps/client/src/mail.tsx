import { type ComponentRef, type ReactNode, type Ref, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useLive } from "./api";
import {
  ChangeKind,
  type Chat,
  MailReply,
  type MailTeam,
  type Message,
  type Receiver,
  type Team,
} from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  type Anchor,
  Avatar,
  Button,
  Destination,
  Field,
  Net,
  Popover,
  Row,
  Segments,
  Sheet,
  T,
  Tap,
} from "./kit";
import { firstName, names } from "./names";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";

const firsts = (list: { name: string }[]) => list.map((x) => firstName(x.name));

/** The names at the top of an email. */
export const peopleTitle = (all: string[]) =>
  all.length > 3 ? `${all[0]}, ${all[1]} and ${all.length - 2} more` : all.join(", ");

/** The text without the subject above it. A message with only a subject keeps it. */
export const belowSubject = ({ body, subject }: { body: string; subject: string }) =>
  subject && body.startsWith(`${subject}\n\n`) ? body.slice(subject.length).trim() : body;

/** For example "Priya, Theo and 2 more": the people who got an email that others did not get. */
export function whoGot(m: Message): string {
  const got = firsts(m.receivers);
  return got.length > 3 ? `${got.slice(0, 2).join(", ")} and ${got.length - 2} more` : names(got);
}

/** For example "From Inès. To you and Theo. Copy Camille." */
export function mailLine(mail: MailTeam): string {
  const sender = mail.everyone.find((r) => r.address === mail.senderAddress);
  const list = (copy: boolean) => {
    const some = firsts(mail.everyone.filter((r) => r !== sender && r.copy === copy));
    const all = sender && mail.you?.copy === copy ? ["you", ...some] : some;
    return all.length > 5 ? `${all.length} people` : names(all);
  };
  const [to, copy] = [list(false), list(true)];
  return [`From ${sender ? firstName(sender.name) : "you"}.`, to && `To ${to}.`, copy && `Copy ${copy}.`]
    .filter(Boolean)
    .join(" ");
}

/**
 * The people of an email, with their faces above each other. The IDs are in the
 * order of the names.
 */
export function PeopleAvatar(props: { names: string[]; ids: string[]; size?: number }) {
  const size = props.size ?? 46;
  const more = props.names.length > 3 ? props.names.length - 2 : 0;
  // Three circles are smaller than two, so that they do not cover each other.
  const small = more ? Math.round((size - 2) / 2) : Math.round(size * 0.575);
  const places = more
    ? [
        { left: 0, top: 2 },
        { right: 0, top: 2 },
        { left: (size - small) / 2, top: size / 2 },
      ]
    : [
        { left: 0, top: 0 },
        { right: 0, bottom: 0 },
      ];
  return (
    <View aria-hidden style={{ width: size, height: size }}>
      {places.map((place, i) => (
        <View key={JSON.stringify(place)} style={{ position: "absolute", ...place }}>
          <Avatar
            strong
            name={props.names[i] ?? ""}
            of={{ case: "personId", value: props.ids[i] ?? "" }}
            short={i === 2 ? `+${more}` : undefined}
            size={small}
            letters={more ? (i === 2 ? 9 : 8) : Math.max(9, small * 0.3)}
          />
        </View>
      ))}
    </View>
  );
}

/** The people of an email, or the photo of a chat. */
export function ChatAvatar(props: { chat: Chat; size: number; selected?: boolean }) {
  const { chat: c, size, selected } = props;
  return c.people.length > 1 ? (
    <PeopleAvatar names={c.people} ids={c.peopleIds} size={size} />
  ) : (
    <Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={size} selected={selected} />
  );
}

/** "Camille added Paul Girard", in the middle of the messages. */
export function AddedLine(props: { by: string; who: string }) {
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        justifyContent: "center",
        gap: 8,
        // The message below has this space above it.
        paddingTop: 14,
        paddingHorizontal: 24,
      }}
    >
      <Avatar name={props.who} size={26} />
      <T size={14} muted style={{ flexShrink: 1 }}>
        <T size={14} bold>
          {firstName(props.by)}
        </T>{" "}
        added{" "}
        <T size={14} bold>
          {props.who}
        </T>
      </T>
    </View>
  );
}

export type Reply = ReturnType<typeof useMailReply>;

const key = (list: Receiver[]) =>
  list
    .map((r) => r.address)
    .toSorted()
    .join();

/**
 * The address of the person who gets an answer to the sender of a discussion
 * only. The hub has the same rule for the last discussion of a team
 * (core.MailPeople), and a team can have many.
 */
export function senderOf(discussion: Message[], team: Team | undefined) {
  const [first] = discussion;
  const last = discussion.findLast((m) => !m.fromMe);
  const firstStays = team?.mail?.everyone.some((r) => r.address === first?.senderAddress);
  const lastIsNew = team?.members.some((m) => m.new && m.address === last?.senderAddress);
  return (firstStays && !lastIsNew ? first : last)?.senderAddress;
}

/** The people that the user selected for one email. */
export type Chosen = { team: string; list: Receiver[] };

/**
 * Who gets the next answer to an email. sender is the person of the message
 * that it answers, or of its thread. Without one, the last discussion decides.
 * The choice of the user lives with the draft, so that a private answer does not
 * go to everyone after the screen starts again.
 */
export function useMailReply(
  team: Team | undefined,
  sender: string | undefined,
  chosen: Chosen | undefined,
  setChosen: (next?: Chosen) => void,
) {
  const { mailReply, warnPeople } = usePrefs();
  const mail = team?.mail;
  if (!team || !mail) return undefined;
  const everyone = mail.everyone;
  const one = everyone.find((r) => r.address === (sender || mail.onlyAddress));
  const only = everyone.length > 1 && one ? [{ ...one, copy: false }] : undefined;
  const start =
    mailReply === MailReply.UNSPECIFIED || !only
      ? everyone
      : mailReply === MailReply.SENDER
        ? only
        : undefined;
  // A choice is for one email only.
  const list = chosen?.team === team.id ? chosen.list : start;
  const all = key(list ?? []) === key(everyone);
  const added = team.members.filter((m) => m.new && list?.some((r) => r.address === m.address));
  const out = everyone.filter((r) => !list?.some((x) => x.address === r.address));
  const extra = list?.filter((r) => !everyone.some((x) => x.address === r.address)) ?? [];
  const who = !list
    ? "Who gets this?"
    : list.length === 0
      ? "Nobody"
      : all && list.length > 3
        ? `All ${list.length}: ${firsts(list.slice(0, 2)).join(", ")} and ${list.length - 2} more`
        : list.length > 3
          ? `${list.length} people: ${firsts(list.slice(0, 2)).join(", ")} and ${list.length - 2} more`
          : list.length === 1 && list[0]?.address === only?.[0]?.address
            ? `Only ${firsts(list)[0]}`
            : names(firsts(list));
  const why = !list
    ? ""
    : out.length > 2
      ? `The other ${out.length} do not get it`
      : out.length > 0
        ? `${names(firsts(out))} ${out.length === 1 ? "does" : "do"} not get it`
        : extra.length > 0
          ? `${names(firsts(extra))} only for this reply`
          : added.length > 0
            ? `${names(firsts(added))} ${added.length === 1 ? "is" : "are"} new here`
            : "Everyone in this email";
  const outside = team.members.filter((m) => m.outside && list?.some((r) => r.address === m.address));
  const strangers = outside.filter((m) => m.new);
  const limit = warnPeople || 10;
  return {
    team,
    everyone,
    only,
    list,
    all,
    who,
    why,
    outside,
    strangers,
    company: mail.company,
    ready: Boolean(list?.length),
    /** The reason to ask before the message leaves. */
    warning:
      warnPeople < 0 || !list
        ? undefined
        : list.length > limit
          ? ("many" as const)
          : strangers.length > 0 && list.length > 1
            ? ("outside" as const)
            : undefined,
    choose: (next: Receiver[]) => setChosen({ team: team.id, list: next }),
    reset: () => setChosen(undefined),
  };
}

/** The line above the text, or beside the button that sends: who gets the answer. */
export function ReplyLine(props: {
  reply: NonNullable<Reply>;
  open: () => void;
  anchor?: Ref<ComponentRef<typeof View>>;
  /** The line is in the bar, above the text. */
  above?: boolean;
  /** The same line is in a panel in front of this one. */
  behind?: boolean;
  /** The list of the people is open. */
  expanded?: boolean;
}) {
  const t = useTheme();
  const { reply: r } = props;
  const { only } = r;
  // The two buttons of the question share the line.
  const side = r.list ? undefined : "narrow";
  const toOnly = only && (
    <Button
      small
      space={side}
      label={`Only ${firsts(only)[0]}`}
      hint={`Reply to only ${firsts(only)[0]}`}
      onPress={() => r.choose(only)}
    />
  );
  const toAll = (
    <Button
      small
      space={side}
      label="Everyone"
      hint="Reply to everyone"
      onPress={() => r.choose(r.everyone)}
    />
  );
  return (
    <View
      aria-hidden={props.behind}
      style={{
        flexDirection: "row",
        alignItems: "center",
        // The question must be complete beside its two buttons on a phone.
        gap: r.list ? 8 : 5,
        ...(props.above && {
          padding: 4,
          paddingRight: 6,
          borderBottomWidth: 1,
          borderColor: t.line,
        }),
      }}
    >
      <Tap
        ref={props.anchor}
        corner="bar"
        aria-haspopup="dialog"
        aria-expanded={props.expanded}
        label={`${r.list ? `This reply goes to ${r.who}. ${r.why}.` : r.who} Change people`}
        onPress={props.open}
        style={{
          flex: 1,
          minWidth: 0,
          minHeight: 46,
          flexDirection: "row",
          alignItems: "center",
          gap: r.list ? 10 : 6,
          paddingLeft: 8,
          paddingRight: r.list ? 8 : 0,
        }}
      >
        <Destination
          mark={<Net network="email" next={r.ready && !props.behind} />}
          title={r.who}
          note={r.why}
        />
      </Tap>
      {!r.list ? (
        <>
          {toAll}
          {toOnly}
        </>
      ) : r.all ? (
        toOnly
      ) : (
        toAll
      )}
    </View>
  );
}

const isAddress = (s: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s);

function PersonLine(props: { name: string; address: string; personId: string; children?: ReactNode }) {
  const t = useTheme();
  const { compact } = usePrefs();
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        minHeight: compact ? 58 : 71,
        borderBottomWidth: 1,
        borderColor: t.line,
      }}
    >
      <PersonName {...props} />
      {props.children}
    </View>
  );
}

/** The photo, the name, and the address of a person of an email. */
function PersonName(props: { name: string; address: string; personId: string }) {
  return (
    <>
      <Avatar name={props.name} of={{ case: "personId", value: props.personId }} size={34} letters={11} />
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium" lines={1}>
          {props.name}
        </T>
        <T size={13} muted lines={1}>
          {props.address}
        </T>
      </View>
    </>
  );
}

/** The people of a large email that the sheet shows before the user asks for the other ones. */
const shownPeople = 6;

/** Who gets this reply. Each person gets it, gets a copy, or is out. */
export function PeopleSheet(props: { reply: NonNullable<Reply>; anchor: Anchor; onClose: () => void }) {
  const { reply: r } = props;
  const phone = useWindowDimensions().width < 600;
  const { data } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
  const [text, setText] = useState("");
  const list = r.list ?? r.everyone;
  // A person who is out stays on the screen, so that the user can take them back.
  const [people, setPeople] = useState(() => [
    ...r.everyone,
    ...list.filter((x) => !r.everyone.some((y) => y.address === x.address)),
  ]);
  // One more person takes the space of the line that opens the others.
  const [open, setOpen] = useState(people.length <= shownPeople + 1);
  const others = open ? [] : people.slice(shownPeople);
  const place = (address: string) => list.find((x) => x.address === address);
  const change = (p: Receiver, to: "to" | "copy" | "out") => {
    const next = people.flatMap((x) => {
      if (x.address === p.address) return to === "out" ? [] : [{ ...x, copy: to === "copy" }];
      const now = place(x.address);
      return now ? [now] : [];
    });
    r.choose(next);
  };
  const words = text.trim().toLowerCase();
  const known = (data?.chats ?? [])
    .filter(
      (c) =>
        c.email &&
        (c.title.toLowerCase().includes(words) || c.email.includes(words)) &&
        !people.some((p) => p.address === c.email),
    )
    // Before the user types, the first person of the chat list is an example.
    .slice(0, words ? 4 : 1)
    .map((c) => ({ name: c.title, address: c.email, personId: c.target.value ?? "" }));
  const typed =
    isAddress(words) && !people.some((p) => p.address === words) && !known.some((k) => k.address === words)
      ? [{ name: words, address: words, personId: "" }]
      : [];
  const add = (x: { name: string; address: string }) => {
    const person = { ...x, personId: "", copy: true } as Receiver;
    setPeople([...people, person]);
    setOpen(true);
    r.choose([...list, person]);
    setText("");
  };
  const content = (
    <View style={{ gap: 10 }}>
      <View>
        {people.slice(0, people.length - others.length).map((p) => {
          const now = place(p.address);
          return (
            <PersonLine key={p.address} name={p.name} address={p.address} personId={p.personId}>
              <View role="group" aria-label={p.name}>
                <Segments<"to" | "copy" | "out">
                  side={10}
                  value={now ? (now.copy ? "copy" : "to") : "out"}
                  onChange={(to) => change(p, to)}
                  options={[
                    { label: "To", value: "to" },
                    { label: "Copy", value: "copy" },
                    { label: "Out", value: "out" },
                  ]}
                />
              </View>
            </PersonLine>
          );
        })}
        {others.length > 0 && (
          <Tap
            corner="control"
            label={`Show ${others.length} more people`}
            onPress={() => setOpen(true)}
            style={{ minHeight: 44, justifyContent: "center" }}
          >
            <T size={14} muted>
              and {others.length} more people{others.every((p) => place(p.address)?.copy) && " in copy"}
            </T>
          </Tap>
        )}
      </View>
      <View>
        <Field
          hideLabel
          label="Add a name or an address"
          placeholder="Add a name or an address"
          icon={Plus}
          autoCapitalize="none"
          value={text}
          onChangeText={setText}
          onSubmitEditing={() => {
            const first = [...typed, ...known][0];
            if (words && first) add(first);
          }}
        />
        {[...known, ...typed].map((x) => (
          <Tap
            key={x.address}
            corner="control"
            label={`Add ${x.name}`}
            onPress={() => add(x)}
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              minHeight: 52,
              paddingHorizontal: 6,
              paddingVertical: 4,
            }}
          >
            <PersonName {...x} />
            <T size={14} weight="medium">
              Add
            </T>
          </Tap>
        ))}
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
        <T size={13} muted style={{ flex: 1 }}>
          Only for this reply. The next one goes to everyone again.
        </T>
        <Button label="Everyone" hint="Select everyone" onPress={() => r.choose(r.everyone)} />
        <Button kind="solid" label="Done" onPress={props.onClose} />
      </View>
    </View>
  );
  if (phone) {
    return (
      <Sheet title="Who gets this reply" onClose={props.onClose}>
        {content}
      </Sheet>
    );
  }
  // The line is 5 inside the bar. The panel stands on the edge of the bar, and 8 above it.
  const { x, y, width, height } = props.anchor;
  const anchor = { x: x - 5, y: y - 7, width, height: height + 9 };
  return (
    <Popover
      dialog
      anchor={anchor}
      label="Who gets this reply"
      width={500}
      height={560}
      onClose={props.onClose}
    >
      <View style={{ paddingTop: 10, paddingBottom: 8, paddingHorizontal: 10, gap: 6 }}>
        <T bold heading>
          Who gets this reply
        </T>
        {content}
      </View>
    </Popover>
  );
}

/** Asks before many people, or a new person outside the company, get an answer. */
export function MailWarning(props: { reply: NonNullable<Reply>; onSend: () => void; onClose: () => void }) {
  const { reply: r } = props;
  const list = r.list ?? [];
  const [stranger] = r.strangers;
  const { only } = r;
  const change = (next: Receiver[]) => {
    r.choose(next);
    props.onClose();
  };
  if (r.warning === "many" || !stranger) {
    return (
      <Sheet title={`Send to ${list.length} people?`} onClose={props.onClose}>
        <Row gap={6}>
          {list.slice(0, 4).map((p) => (
            <Avatar key={p.address} name={p.name} of={{ case: "personId", value: p.personId }} size={26} />
          ))}
          {list.length > 4 && (
            <T size={14} muted>
              and {list.length - 4} more
            </T>
          )}
        </Row>
        <T>{r.all ? "Everyone in this email gets your reply." : `${r.why}.`}</T>
        {r.outside.length > 0 && (
          <T size={14} muted>
            {r.outside.length} of them {r.outside.length === 1 ? "is" : "are"} outside your company,{" "}
            {r.company}.
          </T>
        )}
        <View style={{ gap: 8 }}>
          <Button wide kind="solid" label={`Send to ${list.length} people`} onPress={props.onSend} />
          {only && <Button wide label={`Change to only ${firsts(only)[0]}`} onPress={() => change(only)} />}
        </View>
      </Sheet>
    );
  }
  const all = names(firsts(r.strangers));
  const many = r.strangers.length > 1;
  const without = list.filter((x) => !r.strangers.some((s) => s.address === x.address));
  return (
    <Sheet
      title={`${many ? all : stranger.name} ${many ? "are" : "is"} outside ${r.company}`}
      onClose={props.onClose}
    >
      {r.strangers.map((s) => (
        <View key={s.address} style={{ flexDirection: "row", alignItems: "center", gap: 10, minHeight: 34 }}>
          <PersonName name={s.name} address={s.address} personId={s.personId} />
        </View>
      ))}
      <T>
        {stranger.addedBy ? firstName(stranger.addedBy) : "You"} added {all} since your last reply to
        everyone. {all} {many ? "get" : "gets"} this one too.
      </T>
      <T size={14} muted>
        Tutti asks once for each new person.
      </T>
      <View style={{ gap: 8 }}>
        <Button wide kind="solid" label={r.all ? "Send to everyone" : "Send"} onPress={props.onSend} />
        {without.length > 0 && <Button wide label={`Leave ${all} out`} onPress={() => change(without)} />}
      </View>
    </Sheet>
  );
}
